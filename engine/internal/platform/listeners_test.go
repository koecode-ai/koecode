// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// TestParseProcNetTCP reads sample tables with sockets of the user (uid
// 1000) and of another user (999), the engine's own (by inode), a socket
// that is not listening and addresses that dialling loopback never
// reaches.
func TestParseProcNetTCP(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	own := map[uint64]bool{41003: true}
	got := parseProcNetTCP(read("proc_net_tcp"), 1000, own, binary.LittleEndian)
	got = append(got, parseProcNetTCP(read("proc_net_tcp6"), 1000, own, binary.LittleEndian)...)
	want := []ListenSocket{
		{Family: FamilyV4, Addr: AddrLoopback, Port: 8080, Owner: OwnerSelf},
		{Family: FamilyV4, Addr: AddrWildcard, Port: 5432, Owner: OwnerOther},
		{Family: FamilyV4, Addr: AddrLoopback, Port: 8765, Owner: OwnerSelf, Engine: true},
		{Family: FamilyV4, Addr: AddrOther, Port: 8081, Owner: OwnerSelf}, // 127.0.0.2
		{Family: FamilyV4, Addr: AddrOther, Port: 8083, Owner: OwnerSelf}, // 192.168.1.10
		{Family: FamilyV6, Addr: AddrLoopback, Port: 5173, Owner: OwnerSelf},
		{Family: FamilyV6, Addr: AddrWildcard, Port: 3000, Owner: OwnerOther},
		{Family: FamilyV4, Addr: AddrLoopback, Port: 5174, Owner: OwnerSelf}, // ::ffff:127.0.0.1
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parse:\n got %+v\nwant %+v", got, want)
	}
}

func TestSocketInode(t *testing.T) {
	for link, want := range map[string]uint64{
		"socket:[12345]": 12345, "pipe:[3]": 0, "/dev/null": 0, "socket:[x]": 0,
	} {
		if got := socketInode(link); got != want {
			t.Errorf("socketInode(%q) = %d, want %d", link, got, want)
		}
	}
}

// listenerPorts is what the helper child prints: the ports it listens on.
type listenerPorts struct{ V4, V6, Any int }

// TestListenerHelper is not a test: TestReadListenersReal runs the test
// binary again with KOE_TEST_LISTENER set, and this child listens on
// 127.0.0.1, ::1 and every interface until its stdin closes.
func TestListenerHelper(t *testing.T) {
	if os.Getenv("KOE_TEST_LISTENER") == "" {
		t.Skip("helper process")
	}
	port := func(network, addr string) int {
		l, err := net.Listen(network, addr)
		if err != nil {
			fmt.Println("{}")
			os.Exit(1)
		}
		return l.Addr().(*net.TCPAddr).Port
	}
	p := listenerPorts{V4: port("tcp4", "127.0.0.1:0"), V6: port("tcp6", "[::1]:0"), Any: port("tcp", ":0")}
	b, _ := json.Marshal(p)
	fmt.Println(string(b))
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

// TestReadListenersReal reads the real table: a child of the user that
// listens on 127.0.0.1, ::1 and every interface shows up as the user's, and
// a socket of this very process as the engine's.
func TestReadListenersReal(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no reader run on " + runtime.GOOS)
	}
	if _, ok := ReadListeners(); !ok {
		if runtime.GOOS == "darwin" {
			t.Skip("built without cgo: no reader")
		}
		t.Fatal("no reader")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestListenerHelper$")
	cmd.Env = append(os.Environ(), "KOE_TEST_LISTENER=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var p listenerPorts
	if err := json.Unmarshal([]byte(line), &p); err != nil || p.V4 == 0 {
		t.Fatalf("helper said %q", line)
	}
	own, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	ownPort := own.Addr().(*net.TCPAddr).Port

	has := func(rows []ListenSocket, want ListenSocket) bool {
		for _, r := range rows {
			if r == want {
				return true
			}
		}
		return false
	}
	start := time.Now()
	rows, ok := ReadListeners()
	t.Logf("one read: %d sockets in %v", len(rows), time.Since(start))
	if !ok {
		t.Fatal("no table")
	}
	for _, want := range []ListenSocket{
		{Family: FamilyV4, Addr: AddrLoopback, Port: p.V4, Owner: OwnerSelf},
		{Family: FamilyV6, Addr: AddrLoopback, Port: p.V6, Owner: OwnerSelf},
		{Family: FamilyV6, Addr: AddrWildcard, Port: p.Any, Owner: OwnerSelf},
		{Family: FamilyV4, Addr: AddrLoopback, Port: ownPort, Owner: OwnerSelf, Engine: true},
	} {
		if !has(rows, want) {
			t.Errorf("missing %+v", want)
		}
	}
	if runtime.GOOS == "darwin" {
		// A dual-stack socket on :: serves IPv4 too.
		if !has(rows, ListenSocket{Family: FamilyV4, Addr: AddrWildcard, Port: p.Any, Owner: OwnerSelf}) {
			t.Errorf("dual-stack :%d has no IPv4 row", p.Any)
		}
	}
}

// BenchmarkReadListeners measures one read of the real table, the cost of
// each poll while a device follows the list of ports.
func BenchmarkReadListeners(b *testing.B) {
	if _, ok := ReadListeners(); !ok {
		b.Skip("no reader on this system")
	}
	for b.Loop() {
		ReadListeners()
	}
}
