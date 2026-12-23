package cmd

import (
	"context"
	"os/signal"
	"syscall"
)

// cancelOnSignal returns a context that is done when we are asked to stop.
// orusapi.Server does not handle signals itself: without this a SIGTERM would kill us
// before the shutdown callbacks, leaving stars! and its virtual screen running.
func cancelOnSignal(ctx context.Context) context.Context {
	// no need to restore the default behaviour of the signals: we exit after this
	ctx, _ = signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	return ctx
}
