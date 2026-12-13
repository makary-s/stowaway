package execution

import (
	"os/signal"

	"golang.org/x/sys/unix"
)

// Count signals in the kernel, including those received while the writer is stopped.
func watchSignals() (func() int, func(), error) {
	fd, err := unix.Kqueue()
	if err != nil {
		return nil, nil, err
	}
	changes := []unix.Kevent_t{
		{Ident: uint64(unix.SIGINT), Filter: unix.EVFILT_SIGNAL, Flags: unix.EV_ADD},
		{Ident: uint64(unix.SIGTERM), Filter: unix.EVFILT_SIGNAL, Flags: unix.EV_ADD},
	}
	if _, err := unix.Kevent(fd, changes, nil, nil); err != nil {
		unix.Close(fd)
		return nil, nil, err
	}
	signal.Ignore(unix.SIGINT, unix.SIGTERM)
	code := 0
	return func() int {
		if code == 0 {
			var events [1]unix.Kevent_t
			if n, _ := unix.Kevent(fd, nil, events[:], &unix.Timespec{}); n > 0 {
				code = 128 + int(events[0].Ident)
			}
		}
		return code
	}, func() { signal.Reset(unix.SIGINT, unix.SIGTERM); unix.Close(fd) }, nil
}
