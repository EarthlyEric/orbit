package invitation

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

type fakeRepository struct {
	createdCodeHash []byte
	createdBy       string
	policyUpdates   int
	policyReason    string
	policyRequestID string
}

func (f *fakeRepository) CreateInvitation(
	_ context.Context,
	creatorID string,
	codeHash []byte,
	expiresAt, now time.Time,
) (Invitation, error) {
	f.createdBy = creatorID
	f.createdCodeHash = append([]byte(nil), codeHash...)
	return Invitation{
		ID:        "11111111-1111-4111-8111-111111111111",
		CreatorID: creatorID,
		CreatedAt: now,
		ExpiresAt: expiresAt,
		MaxUses:   1,
	}, nil
}

func (f *fakeRepository) ListInvitations(context.Context, string, int) ([]Invitation, error) {
	return []Invitation{}, nil
}

func (f *fakeRepository) RevokeInvitation(context.Context, string, string, time.Time) error {
	return nil
}

func (f *fakeRepository) SetInvitePermission(
	context.Context,
	auth.AdminMutationPrincipal,
	string,
	bool,
	string,
	string,
	time.Time,
) error {
	return nil
}

func (f *fakeRepository) LoadRegistrationPolicy(context.Context) (auth.RegistrationPolicy, error) {
	return auth.RegistrationPolicy{
		RegistrationMode:   auth.RegistrationInviteOnly,
		InvitationCreators: auth.InvitationCreatorsAllowlist,
	}, nil
}

func (f *fakeRepository) UpdateRegistrationPolicy(
	_ context.Context,
	_ auth.AdminMutationPrincipal,
	next auth.RegistrationPolicy,
	reason, requestID string,
	_ time.Time,
) (auth.RegistrationPolicy, error) {
	f.policyUpdates++
	f.policyReason = reason
	f.policyRequestID = requestID
	return next, nil
}

func TestSetPolicyValidatesBeforeReachingRepository(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository, time.Now)
	principal := auth.AdminMutationPrincipal{}
	valid := auth.RegistrationPolicy{
		RegistrationMode:   auth.RegistrationInviteOnly,
		InvitationCreators: auth.InvitationCreatorsAllUsers,
	}
	invalid := []struct {
		policy auth.RegistrationPolicy
		reason string
	}{
		{auth.RegistrationPolicy{RegistrationMode: "public", InvitationCreators: auth.InvitationCreatorsAllowlist}, "Valid reason"},
		{auth.RegistrationPolicy{RegistrationMode: auth.RegistrationOpen, InvitationCreators: "admins"}, "Valid reason"},
		{valid, "shrt"},
		{valid, "   "},
	}
	for _, tc := range invalid {
		if _, err := service.SetPolicy(context.Background(), principal, tc.policy, tc.reason, "req-1"); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("policy=%+v reason=%q err=%v, want invalid input", tc.policy, tc.reason, err)
		}
	}
	if repository.policyUpdates != 0 {
		t.Fatal("invalid policy reached the repository")
	}
	got, err := service.SetPolicy(context.Background(), principal, valid, "  Open invitations to members  ", "")
	if err != nil || got != valid {
		t.Fatalf("SetPolicy=%+v err=%v", got, err)
	}
	if repository.policyReason != "Open invitations to members" || repository.policyRequestID != "registration-policy" {
		t.Fatalf("reason=%q request=%q", repository.policyReason, repository.policyRequestID)
	}
}

func TestCreateGeneratesOpaqueOneTimeCodeAndNeverStoresPlaintext(t *testing.T) {
	repository := &fakeRepository{}
	now := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	service := NewService(repository, func() time.Time { return now })
	created, err := service.Create(context.Background(), auth.Principal{
		SessionID: "22222222-2222-4222-8222-222222222222",
		UserID:    "33333333-3333-4333-8333-333333333333",
	}, CreateInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(created.Code) != 22 || len(repository.createdCodeHash) != 32 {
		t.Fatalf("unexpected code/hash length: code=%d hash=%d", len(created.Code), len(repository.createdCodeHash))
	}
	if string(repository.createdCodeHash) == created.Code {
		t.Fatal("plain invitation code was passed to repository")
	}
	if repository.createdBy != "33333333-3333-4333-8333-333333333333" {
		t.Fatalf("creator binding=%q", repository.createdBy)
	}
	if !created.ExpiresAt.Equal(now.Add(DefaultLifetime)) {
		t.Fatalf("expiry=%s", created.ExpiresAt)
	}
}

func TestCreateRejectsInvalidLifetimeAndPrincipal(t *testing.T) {
	service := NewService(&fakeRepository{}, time.Now)
	_, err := service.Create(context.Background(), auth.Principal{
		SessionID: "not-a-uuid",
		UserID:    "33333333-3333-4333-8333-333333333333",
	}, CreateInput{})
	if !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("invalid principal error=%v", err)
	}
	_, err = service.Create(context.Background(), auth.Principal{
		SessionID: "22222222-2222-4222-8222-222222222222",
		UserID:    "33333333-3333-4333-8333-333333333333",
	}, CreateInput{Lifetime: MaxLifetime + time.Second})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid lifetime error=%v", err)
	}
}
