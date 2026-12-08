package auth

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

type invitationCheckRepository struct {
	*memoryRepository
	available bool
	checks    int
	consumed  int
}

func (r *invitationCheckRepository) InvitationAvailable(context.Context, []byte, time.Time) (bool, error) {
	r.checks++
	return r.available, nil
}

func (r *invitationCheckRepository) CreateUserWithInvitation(
	ctx context.Context, email, passwordHash, displayName string, _ []byte, _ time.Time,
) (User, error) {
	if !r.available {
		return User{}, ErrRegistrationDenied
	}
	r.consumed++
	return r.CreateUser(ctx, email, passwordHash, displayName)
}

// Saturating the shared hash slots proves Register did not try to hash.
func occupyHashSlots(service *Service) func() {
	for i := 0; i < cap(service.hashSlots); i++ {
		service.hashSlots <- struct{}{}
	}
	return func() {
		for i := 0; i < cap(service.hashSlots); i++ {
			<-service.hashSlots
		}
	}
}

func TestRegisterRejectsUnavailableInvitationBeforeHashing(t *testing.T) {
	repository := &invitationCheckRepository{memoryRepository: newMemoryRepository()}
	service := NewService(repository, ServiceConfig{RegistrationMode: RegistrationInviteOnly})
	defer service.Close()
	release := occupyHashSlots(service)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := service.Register(ctx, "person", "long synthetic password", "Person", "unknown-code")
	release()
	if !errors.Is(err, ErrRegistrationDenied) {
		t.Fatalf("unknown invitation: got %v, want ErrRegistrationDenied without hashing", err)
	}
	if repository.checks != 1 || repository.consumed != 0 {
		t.Fatalf("checks=%d consumed=%d", repository.checks, repository.consumed)
	}

	repository.available = true
	if _, err = service.Register(context.Background(), "person", "long synthetic password", "Person", "valid-code"); err != nil {
		t.Fatalf("available invitation rejected: %v", err)
	}
	if repository.consumed != 1 {
		t.Fatalf("invitation not consumed transactionally, consumed=%d", repository.consumed)
	}
}

func TestRegisterCannotOccupyAllHashSlots(t *testing.T) {
	repository := newMemoryRepository()
	service := NewService(repository, ServiceConfig{RegistrationMode: RegistrationOpen})
	defer service.Close()
	if _, err := service.Register(context.Background(), "existing", "long synthetic password", "Existing", ""); err != nil {
		t.Fatal(err)
	}
	// Simulate in-flight registrations holding every registration slot.
	for i := 0; i < cap(service.registrationSlots); i++ {
		service.registrationSlots <- struct{}{}
	}
	if _, err := service.Register(context.Background(), "new", "long synthetic password", "New", ""); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("registration beyond the concurrency budget: got %v, want ErrRateLimited", err)
	}
	if cap(service.registrationSlots) >= cap(service.hashSlots) {
		t.Fatal("registration must leave hash slots for logins")
	}
	if _, err := service.Login(context.Background(), "existing", "long synthetic password"); err != nil {
		t.Fatalf("login must still work while registration is saturated: %v", err)
	}
}

func TestLoginLimiterFullTableDoesNotLockEveryoneOut(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	limiter := newLoginLimiter(2, 15*time.Minute, func() time.Time { return now })
	limiter.maxBuckets = 4
	limiter.allow("victim")
	limiter.allow("victim")
	if limiter.allow("victim") {
		t.Fatal("victim bucket should be saturated")
	}
	for i := 0; i < 50; i++ {
		now = now.Add(time.Second)
		if !limiter.allow(fmt.Sprintf("flood-%d@example.invalid", i)) {
			t.Fatalf("flood address %d denied: a full table must not deny new accounts", i)
		}
	}
	if !limiter.allow("legitimate") {
		t.Fatal("legitimate user locked out after table flood")
	}
	if limiter.allow("victim") {
		t.Fatal("flooding must not evict a saturated bucket while unsaturated ones exist")
	}
	if len(limiter.buckets) > limiter.maxBuckets {
		t.Fatalf("bucket table grew to %d, cap %d", len(limiter.buckets), limiter.maxBuckets)
	}
}
