// Package recoveryguard enforces the 24-hour cooldown after a password reset
// (ADR 0030 §5). It is a leaf package so the auth, social, location and
// invitation services can share one policy without depending on each other.
package recoveryguard

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Cooldown is measured from users.recovered_at.
const Cooldown = 24 * time.Hour

// ErrCooldown matches every *CooldownError with errors.Is.
var ErrCooldown = errors.New("account recovery cooldown")

// CooldownError carries when the cooldown ends, for the retry_after field of
// 403 ACCOUNT_RECOVERY_COOLDOWN.
type CooldownError struct {
	Until time.Time
	// RetryAfter is the remaining cooldown in whole seconds (≥ 1), computed
	// with the guard's clock when the request was checked.
	RetryAfter int64
}

func (e *CooldownError) Error() string { return ErrCooldown.Error() }

func (e *CooldownError) Is(target error) bool { return target == ErrCooldown }

// Source reads users.recovered_at; nil when the account never recovered.
type Source interface {
	RecoveredAt(ctx context.Context, userID string) (*time.Time, error)
}

// Guard evaluates the cooldown against current database state on every call.
type Guard struct {
	source Source
	now    func() time.Time
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func New(source Source, now func() time.Time) *Guard {
	if now == nil {
		now = time.Now
	}
	return &Guard{source: source, now: now}
}

// Until returns when the cooldown ends, or nil when none is running.
func (g *Guard) Until(ctx context.Context, userID string) (*time.Time, error) {
	if g == nil || g.source == nil {
		return nil, nil
	}
	userID = strings.ToLower(userID)
	if !uuidPattern.MatchString(userID) {
		return nil, errors.New("recovery cooldown: invalid user id")
	}
	recoveredAt, err := g.source.RecoveredAt(ctx, userID)
	if err != nil || recoveredAt == nil {
		return nil, err
	}
	until := recoveredAt.UTC().Add(Cooldown)
	if !g.now().UTC().Before(until) {
		return nil, nil
	}
	return &until, nil
}

// Check returns a *CooldownError while the cooldown runs. Lookup failures are
// returned as errors, so callers fail closed.
func (g *Guard) Check(ctx context.Context, userID string) error {
	until, err := g.Until(ctx, userID)
	if err != nil {
		return err
	}
	if until != nil {
		return &CooldownError{Until: *until, RetryAfter: retryAfterSeconds(until.Sub(g.now().UTC()))}
	}
	return nil
}

func retryAfterSeconds(remaining time.Duration) int64 {
	seconds := int64(remaining / time.Second)
	if remaining%time.Second > 0 {
		seconds++
	}
	if seconds < 1 {
		seconds = 1
	}
	return seconds
}
