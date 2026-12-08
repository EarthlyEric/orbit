package auth

import (
	"context"
	"errors"
	"testing"
)

func TestCanCreateRegistrationInvitationsPolicy(t *testing.T) {
	allowlist := RegistrationPolicy{RegistrationMode: RegistrationInviteOnly, InvitationCreators: InvitationCreatorsAllowlist}
	allUsers := RegistrationPolicy{RegistrationMode: RegistrationInviteOnly, InvitationCreators: InvitationCreatorsAllUsers}
	open := RegistrationPolicy{RegistrationMode: RegistrationOpen, InvitationCreators: InvitationCreatorsAllUsers}
	disabled := RegistrationPolicy{RegistrationMode: RegistrationDisabled, InvitationCreators: InvitationCreatorsAllUsers}
	cases := []struct {
		name       string
		role       string
		status     string
		permission bool
		policy     RegistrationPolicy
		want       bool
	}{
		{"owner without flag", RoleOwner, "active", false, allowlist, true},
		{"admin without flag", RoleAdmin, "active", false, allowlist, true},
		{"allowlisted user", RoleUser, "active", true, allowlist, true},
		{"user not on allowlist", RoleUser, "active", false, allowlist, false},
		{"any user when all users allowed", RoleUser, "active", false, allUsers, true},
		{"suspended user when all users allowed", RoleUser, "suspended", false, allUsers, false},
		{"suspended allowlisted user", RoleUser, "suspended", true, allowlist, false},
		{"suspended owner", RoleOwner, "suspended", false, allowlist, false},
		{"owner in open mode", RoleOwner, "active", true, open, false},
		{"user in open mode", RoleUser, "active", true, open, false},
		{"admin when disabled", RoleAdmin, "active", true, disabled, false},
		{"unknown role", "operator", "active", true, allUsers, false},
		{"empty role", "", "active", true, allUsers, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanCreateRegistrationInvitations(tc.role, tc.status, tc.permission, tc.policy); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRegistrationPolicyValidation(t *testing.T) {
	valid := []RegistrationPolicy{
		{RegistrationInviteOnly, InvitationCreatorsAllowlist},
		{RegistrationOpen, InvitationCreatorsAllUsers},
		{RegistrationDisabled, InvitationCreatorsAllowlist},
	}
	for _, policy := range valid {
		if !policy.Valid() {
			t.Fatalf("%+v must be valid", policy)
		}
	}
	invalid := []RegistrationPolicy{
		{"", InvitationCreatorsAllowlist},
		{"public", InvitationCreatorsAllowlist},
		{RegistrationInviteOnly, ""},
		{RegistrationInviteOnly, "admins"},
	}
	for _, policy := range invalid {
		if policy.Valid() {
			t.Fatalf("%+v must be invalid", policy)
		}
	}
}

type policyRepository struct {
	Repository
	policy RegistrationPolicy
	err    error
}

func (r policyRepository) LoadRegistrationPolicy(context.Context) (RegistrationPolicy, error) {
	return r.policy, r.err
}

func TestRegistrationModeUsesRepositoryOnlyWhenDynamic(t *testing.T) {
	repository := policyRepository{policy: RegistrationPolicy{RegistrationOpen, InvitationCreatorsAllUsers}}
	static := NewService(repository, ServiceConfig{RegistrationMode: RegistrationDisabled})
	defer static.Close()
	if got := static.RegistrationMode(context.Background()); got != RegistrationDisabled {
		t.Fatalf("static mode=%q", got)
	}
	dynamic := NewService(repository, ServiceConfig{RegistrationMode: RegistrationDisabled, DynamicRegistrationPolicy: true})
	defer dynamic.Close()
	if got := dynamic.RegistrationMode(context.Background()); got != RegistrationOpen {
		t.Fatalf("dynamic mode=%q", got)
	}
	failing := NewService(policyRepository{err: errors.New("unavailable")}, ServiceConfig{DynamicRegistrationPolicy: true})
	defer failing.Close()
	if got := failing.RegistrationMode(context.Background()); got != "" {
		t.Fatalf("unreadable policy must not be advertised, got %q", got)
	}
	corrupt := NewService(policyRepository{policy: RegistrationPolicy{"public", "everyone"}}, ServiceConfig{DynamicRegistrationPolicy: true})
	defer corrupt.Close()
	if _, err := corrupt.Register(context.Background(), "person", "synthetic password long", "Person", ""); err == nil {
		t.Fatal("registration must fail closed on an invalid stored policy")
	}
}
