package tiers

import (
	"context"
	"time"
)

type waitRecorderKey struct{}

func WithWaitRecorder(ctx context.Context, waited *time.Duration) context.Context {
	return context.WithValue(ctx, waitRecorderKey{}, waited)
}

func RecordWait(ctx context.Context, d time.Duration) {
	if waited, ok := ctx.Value(waitRecorderKey{}).(*time.Duration); ok && waited != nil {
		*waited += d
	}
}
