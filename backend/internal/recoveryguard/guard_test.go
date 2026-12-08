package recoveryguard

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeSource struct {
	recoveredAt *time.Time
	err         error
	calls       int
}

func (f *fakeSource) RecoveredAt(context.Context, string) (*time.Time, error) {
	f.calls++
	return f.recoveredAt, f.err
}

const userID = "11111111-1111-4111-8111-111111111111"

func TestGuardBlocksForTwentyFourHoursAfterRecovery(t *testing.T) {
	recovered := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	now := recovered
	source := &fakeSource{recoveredAt: &recovered}
	guard := New(source, func() time.Time { return now })

	for _, offset := range []time.Duration{0, time.Hour, Cooldown - time.Millisecond} {
		now = recovered.Add(offset)
		err := guard.Check(context.Background(), userID)
		var cooldown *CooldownError
		if !errors.Is(err, ErrCooldown) || !errors.As(err, &cooldown) {
			t.Fatalf("offset %s: err=%v, want cooldown", offset, err)
		}
		if !cooldown.Until.Equal(recovered.Add(Cooldown)) || cooldown.RetryAfter < 1 ||
			cooldown.RetryAfter > int64(Cooldown/time.Second) {
			t.Fatalf("offset %s: until=%s retry_after=%d", offset, cooldown.Until, cooldown.RetryAfter)
		}
	}
	now = recovered.Add(Cooldown - time.Millisecond)
	var cooldown *CooldownError
	_ = errors.As(guard.Check(context.Background(), userID), &cooldown)
	if cooldown.RetryAfter != 1 {
		t.Fatalf("sub-second remainder retry_after=%d, want 1", cooldown.RetryAfter)
	}
	now = recovered.Add(Cooldown)
	if err := guard.Check(context.Background(), userID); err != nil {
		t.Fatalf("after cooldown err=%v", err)
	}
	if until, err := guard.Until(context.Background(), userID); err != nil || until != nil {
		t.Fatalf("after cooldown until=%v err=%v", until, err)
	}
}

func TestGuardFailsClosedAndIgnoresAccountsThatNeverRecovered(t *testing.T) {
	guard := New(&fakeSource{}, nil)
	if err := guard.Check(context.Background(), userID); err != nil {
		t.Fatalf("never recovered err=%v", err)
	}
	lookupErr := errors.New("database unavailable")
	guard = New(&fakeSource{err: lookupErr}, nil)
	if err := guard.Check(context.Background(), userID); !errors.Is(err, lookupErr) {
		t.Fatalf("lookup failure err=%v, want it returned", err)
	}
	source := &fakeSource{}
	guard = New(source, nil)
	if err := guard.Check(context.Background(), "not-a-uuid"); err == nil || source.calls != 0 {
		t.Fatalf("invalid id err=%v calls=%d", err, source.calls)
	}
	var disabled *Guard
	if err := disabled.Check(context.Background(), userID); err != nil {
		t.Fatalf("nil guard err=%v", err)
	}
}
