package suite

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

func init() {
	// The side of a new pseudo terminal that a program reads from, and how to
	// close both.
	openTerminal = func() (*os.File, func(), error) {
		control, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
		if err != nil {
			return nil, nil, err
		}
		var number, unlock uint32
		for request, value := range map[uintptr]*uint32{syscall.TIOCGPTN: &number, syscall.TIOCSPTLCK: &unlock} {
			if _, _, failed := syscall.Syscall(syscall.SYS_IOCTL, control.Fd(), request, uintptr(unsafe.Pointer(value))); failed != 0 {
				control.Close()
				return nil, nil, failed
			}
		}
		terminal, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
		if err != nil {
			control.Close()
			return nil, nil, err
		}
		return terminal, func() { terminal.Close(); control.Close() }, nil
	}
}
