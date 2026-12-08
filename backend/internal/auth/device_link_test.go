package auth

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/recoveryguard"
)

type fakeDeviceLink struct {
	codeHash, claimHash []byte
	deviceName          *string
	expiresAt           time.Time
	approvedBy          string
	claimed             bool
}

// deviceLinkRepository is an in-memory DeviceLinkRepository. Session
// liveness and auth-revision checks at claim time belong to the Postgres
// repository and are covered by its integration test.
type deviceLinkRepository struct {
	*memoryRepository
	links        []*fakeDeviceLink
	approveCalls int
	claimCalls   int
	recoveredAt  map[string]time.Time
}

func (r *deviceLinkRepository) CreateDeviceLink(
	_ context.Context, codeHash, claimHash []byte, deviceName *string, now, expiresAt time.Time,
) error {
	outstanding := 0
	for _, link := range r.links {
		if link.expiresAt.After(now) && !link.claimed {
			outstanding++
		}
	}
	if outstanding >= MaxOutstandingDeviceLinks {
		return ErrRateLimited
	}
	r.links = append(r.links, &fakeDeviceLink{
		codeHash: codeHash, claimHash: claimHash, deviceName: deviceName, expiresAt: expiresAt,
	})
	return nil
}

func (r *deviceLinkRepository) ApproveDeviceLink(
	_ context.Context, principal Principal, codeHash []byte, _ string, now time.Time,
) (DeviceLinkApproval, error) {
	r.approveCalls++
	for _, link := range r.links {
		if bytes.Equal(link.codeHash, codeHash) && link.approvedBy == "" && link.expiresAt.After(now) {
			link.approvedBy = principal.UserID
			return DeviceLinkApproval{DeviceName: link.deviceName, ApprovedAt: now}, nil
		}
	}
	return DeviceLinkApproval{}, ErrDeviceLinkFailed
}

func (r *deviceLinkRepository) ClaimDeviceLink(
	ctx context.Context, claimHash []byte, accessHash, refreshHash string, accessExpiresAt, expiresAt, now time.Time,
) error {
	r.claimCalls++
	for _, link := range r.links {
		if !bytes.Equal(link.claimHash, claimHash) || link.claimed || !link.expiresAt.After(now) {
			continue
		}
		if link.approvedBy == "" {
			return ErrDeviceLinkPending
		}
		credentials, ok := r.credentialsByID(link.approvedBy)
		if !ok {
			return ErrDeviceLinkFailed
		}
		link.claimed = true
		return r.CreateSession(ctx, link.approvedBy, credentials.AuthRevision, accessHash, refreshHash,
			accessExpiresAt, expiresAt, now)
	}
	return ErrDeviceLinkFailed
}

func (r *deviceLinkRepository) RecoveredAt(_ context.Context, userID string) (*time.Time, error) {
	if at, ok := r.recoveredAt[userID]; ok {
		return &at, nil
	}
	return nil, nil
}

var _ recoveryguard.Source = (*deviceLinkRepository)(nil)

const deviceLinkUserID = "33333333-3333-4333-8333-333333333333"

func newDeviceLinkService(t *testing.T) (*Service, *deviceLinkRepository, Principal, *time.Time) {
	t.Helper()
	repository := &deviceLinkRepository{memoryRepository: newMemoryRepository(), recoveredAt: map[string]time.Time{}}
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	service := NewService(repository, ServiceConfig{
		RegistrationMode: RegistrationOpen,
		Now:              func() time.Time { return now },
	})
	t.Cleanup(service.Close)
	if _, err := service.Register(context.Background(), "link-person", "long synthetic password", "Person", ""); err != nil {
		t.Fatal(err)
	}
	// The cooldown guard takes canonical UUIDs; the shared fake uses "user-N".
	credentials := repository.users["link-person"]
	credentials.ID = deviceLinkUserID
	repository.users["link-person"] = credentials
	pair, err := service.Login(context.Background(), "link-person", "long synthetic password")
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Authenticate(context.Background(), pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	return service, repository, principal, &now
}

func TestDeviceLinkStartApproveClaim(t *testing.T) {
	service, repository, principal, _ := newDeviceLinkService(t)
	ctx := context.Background()

	started, err := service.StartDeviceLink(ctx, "  Synthetic Pixel  ")
	if err != nil {
		t.Fatal(err)
	}
	if len(started.Code) != 19 || strings.Count(started.Code, "-") != 3 || !validToken(started.ClaimToken) {
		t.Fatalf("unexpected secrets shape: code=%d claim=%v", len(started.Code), validToken(started.ClaimToken))
	}
	if started.PollIntervalSeconds != 2 || started.ExpiresAt.Sub(time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)) != DeviceLinkTTL {
		t.Fatalf("unexpected expiry or poll interval: %+v", started)
	}
	stored := repository.links[0]
	if *stored.deviceName != "Synthetic Pixel" {
		t.Fatalf("device name not trimmed: %q", *stored.deviceName)
	}
	normalized, _ := NormalizeRecoveryCode(started.Code)
	if bytes.Contains(stored.codeHash, []byte(normalized)) || bytes.Equal(stored.codeHash, stored.claimHash) {
		t.Fatal("stored digests must not contain the plaintext and must differ")
	}

	// The pairing code is not a claim token, and the claim token is not a pairing code.
	if _, err = service.ClaimDeviceLink(ctx, started.Code); !errors.Is(err, ErrDeviceLinkFailed) {
		t.Fatalf("pairing code claimed: %v", err)
	}
	if _, err = service.ClaimDeviceLink(ctx, started.ClaimToken); !errors.Is(err, ErrDeviceLinkPending) {
		t.Fatalf("claim before approval: %v", err)
	}
	if _, err = service.ApproveDeviceLink(ctx, principal, started.ClaimToken, "req-link-1"); !errors.Is(err, ErrDeviceLinkFailed) {
		t.Fatalf("claim token approved as code: %v", err)
	}

	approval, err := service.ApproveDeviceLink(ctx, principal, strings.ToLower(started.Code), "req-link-2")
	if err != nil {
		t.Fatal(err)
	}
	if approval.DeviceName == nil || *approval.DeviceName != "Synthetic Pixel" {
		t.Fatalf("approval missing device name: %+v", approval)
	}
	if _, err = service.ApproveDeviceLink(ctx, principal, started.Code, "req-link-3"); !errors.Is(err, ErrDeviceLinkFailed) {
		t.Fatalf("second approval: %v", err)
	}

	pair, err := service.ClaimDeviceLink(ctx, started.ClaimToken)
	if err != nil {
		t.Fatal(err)
	}
	linked, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil || linked.UserID != principal.UserID || linked.SessionID == principal.SessionID {
		t.Fatalf("linked session: %+v err=%v", linked, err)
	}
	if _, err = service.ClaimDeviceLink(ctx, started.ClaimToken); !errors.Is(err, ErrDeviceLinkFailed) {
		t.Fatalf("second claim: %v", err)
	}
}

func TestDeviceLinkRejectsMalformedInputWithoutRepositoryWork(t *testing.T) {
	service, repository, principal, _ := newDeviceLinkService(t)
	ctx := context.Background()
	if _, err := service.StartDeviceLink(ctx, "bad\x00name"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("control character accepted: %v", err)
	}
	if _, err := service.StartDeviceLink(ctx, strings.Repeat("n", 81)); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("overlong name accepted: %v", err)
	}
	started, err := service.StartDeviceLink(ctx, "")
	if err != nil || repository.links[0].deviceName != nil {
		t.Fatalf("empty device name: %v", err)
	}
	_ = started
	if _, err = service.ClaimDeviceLink(ctx, "not-a-token"); !errors.Is(err, ErrDeviceLinkFailed) || repository.claimCalls != 0 {
		t.Fatalf("malformed claim reached repository: %v calls=%d", err, repository.claimCalls)
	}
	if _, err = service.ApproveDeviceLink(ctx, principal, "short", "req-link-4"); !errors.Is(err, ErrDeviceLinkFailed) || repository.approveCalls != 0 {
		t.Fatalf("malformed code reached repository: %v calls=%d", err, repository.approveCalls)
	}
	if _, err = service.ApproveDeviceLink(ctx, Principal{}, started.Code, "req-link-5"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("anonymous approval: %v", err)
	}
	if _, err = service.ApproveDeviceLink(ctx, principal, started.Code, ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing request id: %v", err)
	}
}

func TestDeviceLinkApprovalLimiterAndExpiry(t *testing.T) {
	service, _, principal, now := newDeviceLinkService(t)
	ctx := context.Background()
	started, err := service.StartDeviceLink(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < defaultLoginAttempts; i++ {
		if _, err = service.ApproveDeviceLink(ctx, principal, "AAAA-AAAA-AAAA-AAAA", "req-guess"); !errors.Is(err, ErrDeviceLinkFailed) {
			t.Fatalf("guess %d: %v", i, err)
		}
	}
	if _, err = service.ApproveDeviceLink(ctx, principal, started.Code, "req-real"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("limiter did not engage: %v", err)
	}
	*now = now.Add(defaultLoginWindow)
	// The request expired meanwhile: approval and claim both fail generically.
	if _, err = service.ApproveDeviceLink(ctx, principal, started.Code, "req-late"); !errors.Is(err, ErrDeviceLinkFailed) {
		t.Fatalf("expired approval: %v", err)
	}
	if _, err = service.ClaimDeviceLink(ctx, started.ClaimToken); !errors.Is(err, ErrDeviceLinkFailed) {
		t.Fatalf("expired claim: %v", err)
	}
}

func TestDeviceLinkApprovalBlockedDuringRecoveryCooldown(t *testing.T) {
	service, repository, principal, now := newDeviceLinkService(t)
	ctx := context.Background()
	started, err := service.StartDeviceLink(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	repository.recoveredAt[principal.UserID] = now.Add(-time.Hour)
	_, err = service.ApproveDeviceLink(ctx, principal, started.Code, "req-cooldown")
	var cooldown *recoveryguard.CooldownError
	if !errors.As(err, &cooldown) || repository.approveCalls != 0 {
		t.Fatalf("approval during cooldown: %v calls=%d", err, repository.approveCalls)
	}
	repository.recoveredAt[principal.UserID] = now.Add(-recoveryguard.Cooldown)
	if _, err = service.ApproveDeviceLink(ctx, principal, started.Code, "req-after"); err != nil {
		t.Fatalf("approval after cooldown: %v", err)
	}
}

func TestDeviceLinkOutstandingCap(t *testing.T) {
	service, _, _, _ := newDeviceLinkService(t)
	ctx := context.Background()
	for i := 0; i < MaxOutstandingDeviceLinks; i++ {
		if _, err := service.StartDeviceLink(ctx, ""); err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
	}
	if _, err := service.StartDeviceLink(ctx, ""); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("cap not enforced: %v", err)
	}
}
