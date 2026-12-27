// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import "golang.org/x/sys/unix"

// inputUnread reports whether input written to the PTY whose master is
// master waits for the program to read it. On Linux FIONREAD on the master
// counts the program's output, not its input, so the slave is asked: opened
// for the question (TIOCGPTPEER) and closed. It is asked with poll, not
// FIONREAD: a write to the master hands its bytes to the slave's queue from
// a kernel worker, after the write returned, and poll waits for that worker
// before it answers. False when the slave cannot be asked (a kernel older
// than 4.13, a terminal that hung up).
func inputUnread(master int) bool {
	slave, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(master), unix.TIOCGPTPEER, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC)
	if errno != 0 {
		return false
	}
	defer unix.Close(int(slave))
	fds := []unix.PollFd{{Fd: int32(slave), Events: unix.POLLIN}} //nolint:gosec // TIOCGPTPEER succeeded and returned a Linux file descriptor (signed C int).
	for {
		_, err := unix.Poll(fds, 0)
		if err == unix.EINTR {
			continue
		}
		return err == nil && fds[0].Revents&unix.POLLIN != 0 && fds[0].Revents&(unix.POLLHUP|unix.POLLERR) == 0
	}
}
