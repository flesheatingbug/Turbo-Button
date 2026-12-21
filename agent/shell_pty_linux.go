//go:build linux

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

func ioctl(f *os.File, req uintptr, p unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, uintptr(p)); e != 0 {
		return e
	}
	return nil
}

func openPTY() (master, slave *os.File, err error) {
	fd, err := syscall.Open("/dev/ptmx", syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	master = os.NewFile(uintptr(fd), "ptmx")
	var n, unlock int32
	if err = ioctl(master, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err == nil {
		err = ioctl(master, syscall.TIOCGPTN, unsafe.Pointer(&n))
	}
	if err == nil {
		slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	}
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	size := [4]uint16{40, 140} // rows, columns
	ioctl(slave, syscall.TIOCSWINSZ, unsafe.Pointer(&size))
	var t syscall.Termios
	if ioctl(slave, syscall.TCGETS, unsafe.Pointer(&t)) == nil {
		t.Oflag &^= syscall.OPOST // plain \n line ends
		ioctl(slave, syscall.TCSETS, unsafe.Pointer(&t))
	}
	return master, slave, nil
}

// runShell runs the command on a terminal of its own, because many programs only ask their questions
// (and only hide a typed password) when they have one.
func runShell(cmd *exec.Cmd, w io.Writer, stdin func(io.WriteCloser)) error {
	m, s, err := openPTY()
	if err != nil {
		return runPiped(cmd, w, stdin)
	}
	defer m.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = s, s, s
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	err = cmd.Start()
	s.Close()
	if err != nil {
		return err
	}
	stdin(m)
	done := make(chan struct{})
	go func() { io.Copy(w, m); close(done) }() // ends with an error once nothing holds the terminal
	err = cmd.Wait()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	return err
}
