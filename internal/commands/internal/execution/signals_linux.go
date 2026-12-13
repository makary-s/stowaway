package execution

import (
	"os"
	"os/signal"
	"syscall"
)

func watchSignals() (func() int, func(), error) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)

	interrupted := 0
	return func() int {
		if interrupted == 0 {
			select {
			case sig := <-signals:
				interrupted = 128 + int(sig.(syscall.Signal))
			default:
			}
		}
		return interrupted
	}, func() { signal.Stop(signals) }, nil
}
