package command

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/Decodo/pobear/pkg/exitcode"
)

const StoppingMessage = "pobear: stopping; press Ctrl-C again to quit now"

var stopSignals = []syscall.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM}

type interruption struct{ signal syscall.Signal }

func (i *interruption) Error() string { return "stopped by signal: " + i.signal.String() }

func WithInterrupt(parent context.Context, onStop func()) (ctx context.Context, release func()) {
	ctx, cancel := context.WithCancelCause(parent)
	signals := make(chan os.Signal, 1)
	for _, s := range stopSignals {
		if !signal.Ignored(s) {
			signal.Notify(signals, s)
		}
	}
	whileStopping := make(chan os.Signal, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer signal.Stop(signals)
		select {
		case s := <-signals:
			for _, other := range stopSignals {
				if other != syscall.SIGINT && !signal.Ignored(other) {
					signal.Notify(whileStopping, other)
				}
			}
			signal.Stop(signals)
			onStop()
			if sig, ok := s.(syscall.Signal); ok {
				cancel(&interruption{signal: sig})
			}
		case <-ctx.Done():
		}
	}()
	return ctx, func() {
		cancel(nil)
		<-done
		signal.Stop(whileStopping)
	}
}

func InterruptCode(ctx context.Context) (code int, interrupted bool) {
	i, ok := errors.AsType[*interruption](context.Cause(ctx))
	if !ok {
		return 0, false
	}
	return exitcode.FromSignal(int(i.signal)), true
}
