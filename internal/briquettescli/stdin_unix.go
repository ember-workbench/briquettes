//go:build unix

package briquettescli

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// A shell's inherited stdin is usually blocking and os.Stdin is not registered
// with Go's poller. Use a nonblocking duplicate so context cancellation can
// interrupt a pipe read. Restore the shared descriptor flags before returning.
func inputStdin() (*os.File, func(), error) {
	original := int(os.Stdin.Fd())
	flags, err := unix.FcntlInt(uintptr(original), unix.F_GETFL, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("inspect stdin: %w", err)
	}
	duplicate, err := unix.Dup(original)
	if err != nil {
		return nil, nil, fmt.Errorf("duplicate stdin: %w", err)
	}
	unix.CloseOnExec(duplicate)
	if err := unix.SetNonblock(duplicate, true); err != nil {
		_ = unix.Close(duplicate)
		return nil, nil, err
	}
	file := os.NewFile(uintptr(duplicate), os.Stdin.Name())
	cleanup := func() { _ = file.Close(); _ = unix.SetNonblock(original, flags&unix.O_NONBLOCK != 0) }
	return file, cleanup, nil
}
