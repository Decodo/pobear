package tiers_test

import (
	"context"
	"testing"
	"time"

	"github.com/Decodo/pobear/services/core/internal/fetch/tiers"
)

func TestRecordWait(t *testing.T) {
	tiers.RecordWait(context.Background(), time.Second)

	var waited time.Duration
	ctx := tiers.WithWaitRecorder(context.Background(), &waited)
	tiers.RecordWait(ctx, 300*time.Millisecond)
	tiers.RecordWait(ctx, 200*time.Millisecond)
	if waited != 500*time.Millisecond {
		t.Fatalf("waited = %v, want 500ms (waits add up)", waited)
	}
}
