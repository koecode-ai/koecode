// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package textsave

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

// Of many saves of one version, by whatever folder they reach the file, one
// is made and the others are told.
func TestWriteTogether(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sub", "f.txt")
	if err := os.WriteFile(path, []byte("read"), 0o644); err != nil {
		t.Fatal(err)
	}
	read := Version([]byte("read"))
	var s Saves
	errs := make([]error, 16)
	var wg sync.WaitGroup
	for i := range errs {
		folder, name := dir, filepath.Join("sub", "f.txt")
		if i%2 == 0 {
			folder, name = filepath.Join(dir, "sub"), "f.txt"
		}
		r, err := os.OpenRoot(folder)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		wg.Go(func() {
			_, errs[i] = s.Write(r, name, strconv.Itoa(i), &read, func() ([]byte, error) { return os.ReadFile(path) })
		})
	}
	wg.Wait()
	won := -1
	for i, err := range errs {
		switch {
		case err == nil && won >= 0:
			t.Fatalf("%d and %d were both written", won, i)
		case err == nil:
			won = i
		case !errors.Is(err, ErrChanged):
			t.Fatalf("%d: %v, want ErrChanged", i, err)
		}
	}
	if won < 0 {
		t.Fatal("none was written")
	}
	if got, _ := os.ReadFile(path); string(got) != strconv.Itoa(won) {
		t.Fatalf("the file has %q, want %d's", got, won)
	}
	if n := len(s.paths); n != 0 {
		t.Fatalf("%d locks left", n)
	}
}
