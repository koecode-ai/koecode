// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed conpty/LICENSE
var consoleLicense []byte

// Keep both images pinned for the lifetime of the engine. A newer engine
// can start next to it without replacing a running OpenConsole or changing
// which host the old engine uses for its next session.
type consoleAPI struct {
	path                          string
	createProc, resizeProc, close *windows.Proc
	images                        []*os.File
}

var loadConsole = sync.OnceValues(func() (*consoleAPI, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return openConsoleAPI(filepath.Dir(exe))
})

// ConsoleRuntime prepares the same host used by NewConsole for startup and doctor.
func ConsoleRuntime() (string, error) {
	api, err := loadConsole()
	if err != nil {
		return "", err
	}
	return api.path, nil
}

const payload = "conpty/" + runtime.GOARCH + "/"
const runtimePrefix = "koecode-conpty-"

var images = [...]string{"conpty.dll", "OpenConsole.exe"}

func openConsoleAPI(root string) (*consoleAPI, error) {
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("ConPTY needs an absolute engine path: %s", root)
	}
	sums, err := consoleFiles.ReadFile(payload + "SHA256SUMS")
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, fmt.Sprintf("%s%x", runtimePrefix, sha256.Sum256(sums)))
	if err := installConsole(root, dir); err != nil {
		return nil, err
	}
	api := &consoleAPI{path: dir}
	ok := false
	defer func() {
		if !ok {
			for _, f := range api.images {
				f.Close()
			}
		}
	}()
	directory, err := pinImage(dir, true)
	if err != nil {
		return nil, err
	}
	api.images = append(api.images, directory)
	for _, name := range images {
		path := filepath.Join(dir, name)
		f, err := pinImage(path, false)
		if err != nil {
			return nil, fmt.Errorf("ConPTY: %s: %w", path, err)
		}
		api.images = append(api.images, f)
		data, err := io.ReadAll(io.LimitReader(f, 2<<20))
		if err != nil {
			return nil, err
		}
		if !strings.Contains(string(sums), fmt.Sprintf("%x  %s", sha256.Sum256(data), name)) {
			return nil, fmt.Errorf("ConPTY SHA-256 mismatch: %s", path)
		}
	}
	path := filepath.Join(dir, images[0])
	h, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", path, err)
	}
	dll := &windows.DLL{Name: path, Handle: h}
	for name, proc := range map[string]**windows.Proc{"ConptyCreatePseudoConsole": &api.createProc, "ConptyResizePseudoConsole": &api.resizeProc, "ConptyClosePseudoConsole": &api.close} {
		*proc, err = dll.FindProc(name)
		if err != nil {
			dll.Release()
			return nil, err
		}
	}
	ok = true
	removeOldConsoles(root, dir)
	return api, nil
}

// Publish a whole pair at once, including when doctor and serve race.
func installConsole(root, dir string) error {
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		return err
	}
	stage, err := os.MkdirTemp(root, ".conpty-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, name := range images {
		data, err := consoleFiles.ReadFile(payload + name)
		if err != nil {
			return fmt.Errorf("missing bundled %s: run go -C engine run ./tools/conpty before building: %w", name, err)
		}
		if err := os.WriteFile(filepath.Join(stage, name), data, 0600); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(stage, "LICENSE"), consoleLicense, 0600); err != nil {
		return err
	}
	if err := os.Rename(stage, dir); err != nil {
		if _, other := os.Lstat(dir); other != nil {
			return err
		}
	}
	return nil
}

// Deny replacement between validation and use, including later launches.
func pinImage(path string, directory bool) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	flags := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT)
	share := uint32(windows.FILE_SHARE_READ)
	if directory {
		flags |= windows.FILE_FLAG_BACKUP_SEMANTICS
		share |= windows.FILE_SHARE_WRITE
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return nil, err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory {
		windows.CloseHandle(h)
		return nil, fmt.Errorf("unsafe ConPTY path: %s", path)
	}
	return os.NewFile(uintptr(h), path), nil
}

// RemoveConsoleRuntime removes the app's unpacked copies on uninstall.
// The standalone installation has a different bin directory.
func RemoveConsoleRuntime() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return requestConsoleRemoval(filepath.Dir(exe))
}

const removalRequest = ".koecode-conpty.remove"

// Publish the request before trying to rename. If the service is still
// using the directory, its supervisor retries after the child exits.
func requestConsoleRemoval(root string) error {
	f, err := os.OpenFile(filepath.Join(root, removalRequest), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		f.Close()
	} else if !os.IsExist(err) {
		return err
	}
	FinishConsoleRemoval(root)
	return nil
}

// FinishConsoleRemoval runs in the app supervisor, which never loads ConPTY.
func FinishConsoleRemoval(root string) {
	marker := filepath.Join(root, removalRequest)
	if FileExists(marker) && removeOldConsoles(root, "") {
		_ = os.Remove(marker)
	}
}

func removeOldConsoles(root, keep string) bool {
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	done := true
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".old")
		if !entry.IsDir() || !strings.HasPrefix(name, runtimePrefix) || len(name) != len(runtimePrefix)+64 {
			continue
		}
		dir := filepath.Join(root, name)
		if _, err := hex.DecodeString(name[len(runtimePrefix):]); err != nil || dir == keep {
			continue
		}
		// Never remove half a pair when another engine has it open.
		// A pinned directory denies a rename until the last engine exits.
		retired := dir + ".old"
		if entry.Name() == name {
			if err := os.Rename(dir, retired); err != nil {
				done = false
				continue
			}
		}
		dir = retired
		for _, image := range images {
			_ = os.Remove(filepath.Join(dir, image))
		}
		_ = os.Remove(filepath.Join(dir, "LICENSE"))
		if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
			done = false
		}
	}
	return done
}

func coord(cols, rows uint16) uintptr { return uintptr(cols) | uintptr(rows)<<16 }

func (a *consoleAPI) create(cols, rows uint16, in, out windows.Handle, h *windows.Handle) error {
	hr, _, _ := a.createProc.Call(coord(cols, rows), uintptr(in), uintptr(out), 0, uintptr(unsafe.Pointer(h)))
	if int32(hr) < 0 {
		return fmt.Errorf("ConptyCreatePseudoConsole: %w", syscall.Errno(hr))
	}
	return nil
}

func (a *consoleAPI) resize(h windows.Handle, cols, rows uint16) error {
	hr, _, _ := a.resizeProc.Call(uintptr(h), coord(cols, rows))
	if int32(hr) < 0 {
		return fmt.Errorf("ConptyResizePseudoConsole: %w", syscall.Errno(hr))
	}
	return nil
}
