// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// lowPipeEnv names the pipe TestIntegrityHelper makes, lowDialEnv the
// one it dials, and acceptEnv the one it makes to accept one client, when
// this test binary runs as that helper.
const (
	lowPipeEnv = "KOECODE_TEST_LOW_PIPE"
	lowDialEnv = "KOECODE_TEST_LOW_DIAL"
	acceptEnv  = "KOECODE_TEST_ACCEPT_PIPE"
)

// TestIntegrityHelper is not a test: run at another integrity level by
// the tests below (startLow, startMedium), it makes the pipe of lowPipeEnv,
// says so and waits; or dials the pipe of lowDialEnv and says what it got;
// or makes the pipe of acceptEnv, says so, and says what PeerCredentials
// reads of its first client.
func TestIntegrityHelper(t *testing.T) {
	if name := os.Getenv(acceptEnv); name != "" {
		l, _, err := ListenLocal(name)
		if err != nil {
			fmt.Println("error", err)
			return
		}
		defer l.Close()
		fmt.Println("listening")
		c, err := l.Accept()
		if err != nil {
			fmt.Println("error", err)
			return
		}
		defer c.Close()
		cred, err := PeerCredentials(c)
		fmt.Printf("peer sid=%s integrity=%#x elevated=%v proc=%v same=%v err=%v\n",
			cred.SID, cred.Integrity, cred.Elevated, cred.Proc != nil, cred.SameUser(), err)
		return
	}
	if name := os.Getenv(lowDialEnv); name != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, err := DialLocal(ctx, name)
		if err != nil {
			fmt.Println("refused", err)
			return
		}
		c.Close()
		fmt.Println("connected")
		return
	}
	name := os.Getenv(lowPipeEnv)
	if name == "" {
		t.Skip("the helper of the integrity tests")
	}
	l, _, err := ListenLocal(name)
	if err != nil {
		fmt.Println("error", err)
		return
	}
	defer l.Close()
	fmt.Println("listening")
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("impostor\n"))
		}
	}()
	time.Sleep(time.Minute)
}

// startLow runs TestIntegrityHelper at low integrity, a process of this
// user as a sandboxed browser's is, with env, and returns its output.
func startLow(t *testing.T, env string) *bufio.Scanner {
	t.Helper()
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY, &tok); err != nil {
		t.Fatal(err)
	}
	defer tok.Close()
	var low windows.Token
	if err := windows.DuplicateTokenEx(tok, windows.TOKEN_ALL_ACCESS, nil, windows.SecurityImpersonation, windows.TokenPrimary, &low); err != nil {
		t.Fatal(err)
	}
	defer low.Close()
	setIntegrity(t, low, "S-1-16-4096") // low mandatory level
	return startHelper(t, low, env)
}

// procCreateRestrictedToken is what x/sys does not declare.
var procCreateRestrictedToken = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")

// startMedium runs TestIntegrityHelper as this elevated process's user
// runs without elevation: its token filtered as UAC filters it (the
// administrators only to deny, no privilege beyond change notify), at
// medium integrity. Its logon SID is only to deny too, as the engine of
// the user's desktop session has another one than an administrator's SSH
// session: an elevated process allows the administrators, SYSTEM and its
// logon session, so neither can open the other's process. It skips the
// test in a process that is not elevated.
func startMedium(t *testing.T, env string) *bufio.Scanner {
	t.Helper()
	if ownIntegrity() <= mandatoryMediumRID {
		t.Skip("needs an elevated test process (an administrator's PowerShell or SSH session, or the CI runner)")
	}
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &tok); err != nil {
		t.Fatal(err)
	}
	defer tok.Close()
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		t.Fatal(err)
	}
	deny := []windows.SIDAndAttributes{{Sid: admins}}
	groups, err := tok.GetTokenGroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups.AllGroups() {
		if g.Attributes&windows.SE_GROUP_LOGON_ID == windows.SE_GROUP_LOGON_ID {
			deny = append(deny, windows.SIDAndAttributes{Sid: g.Sid})
		}
	}
	const disableMaxPrivilege = 0x1
	var medium windows.Token
	if r, _, e := procCreateRestrictedToken.Call(uintptr(tok), disableMaxPrivilege, uintptr(len(deny)), uintptr(unsafe.Pointer(&deny[0])),
		0, 0, 0, 0, uintptr(unsafe.Pointer(&medium))); r == 0 {
		t.Fatalf("CreateRestrictedToken: %v", e)
	}
	defer medium.Close()
	setIntegrity(t, medium, "S-1-16-8192") // medium mandatory level
	return startHelper(t, medium, env)
}

// setIntegrity sets tok's integrity level to the label sid.
func setIntegrity(t *testing.T, tok windows.Token, sid string) {
	t.Helper()
	label, err := windows.StringToSid(sid)
	if err != nil {
		t.Fatal(err)
	}
	ml := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: label, Attributes: windows.SE_GROUP_INTEGRITY}}
	if err := windows.SetTokenInformation(tok, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&ml)), ml.Size()); err != nil {
		t.Fatal(err)
	}
}

// startHelper runs TestIntegrityHelper with tok and env, and returns its
// output.
func startHelper(t *testing.T, tok windows.Token, env string) *bufio.Scanner {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestIntegrityHelper$", "-test.v")
	cmd.Env = append(os.Environ(), env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(tok)}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return bufio.NewScanner(out)
}

// An engine that runs without elevation reads an elevated client of its
// user from the connection: its user and its integrity level, with
// Elevated set and no Proc, since Windows does not let the engine open its
// process.
func TestEngineReadsAnElevatedClient(t *testing.T) {
	name := fmt.Sprintf(`\\.\pipe\koecode-test-elevated-%d`, os.Getpid())
	r := startMedium(t, acceptEnv+"="+name)
	for r.Scan() && !strings.HasPrefix(r.Text(), "listening") {
		if strings.HasPrefix(r.Text(), "error") {
			t.Fatalf("the helper: %s", r.Text())
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialLocal(ctx, name)
	if err != nil {
		t.Fatalf("an elevated client could not dial an engine at medium: %v", err)
	}
	defer c.Close()
	me, _ := userSID()
	want := fmt.Sprintf("peer sid=%s integrity=%#x elevated=true proc=false same=true err=<nil>", me, ownIntegrity())
	for r.Scan() {
		if line := r.Text(); strings.HasPrefix(line, "peer ") {
			if line != want {
				t.Fatalf("the engine read %q, want %q", line, want)
			}
			return
		}
	}
	t.Fatal("the helper said nothing")
}

// A process of this user at low integrity that makes the engine's pipe
// first is not taken for the engine.
func TestDialRefusesALowIntegrityServer(t *testing.T) {
	name := fmt.Sprintf(`\\.\pipe\koecode-test-low-%d`, os.Getpid())
	r := startLow(t, lowPipeEnv+"="+name)
	for r.Scan() && !strings.HasPrefix(r.Text(), "listening") {
		if strings.HasPrefix(r.Text(), "error") {
			t.Fatalf("the helper: %s", r.Text())
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialLocal(ctx, name)
	if err == nil {
		c.Close()
		t.Fatal("a pipe made at low integrity was taken for the engine")
	}
	if !strings.Contains(err.Error(), "below medium") {
		t.Fatalf("err = %v, want the integrity refusal", err)
	}
}

// A process of this user at low integrity cannot open the engine's pipe:
// the pipe has no label of its own, and the system's default (medium, no
// write up) refuses a writer below it.
func TestLowIntegrityClientCannotOpenThePipe(t *testing.T) {
	name := testPipe(t)
	l, _, err := ListenLocal(name)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	r := startLow(t, lowDialEnv+"="+name)
	for r.Scan() {
		switch line := r.Text(); {
		case strings.HasPrefix(line, "connected"):
			t.Fatal("a process at low integrity opened the engine's pipe")
		case strings.HasPrefix(line, "refused"):
			if !strings.Contains(line, "Access is denied") {
				t.Errorf("the low integrity client: %s, want access denied", line)
			}
			return
		}
	}
	t.Fatal("the helper said nothing")
}
