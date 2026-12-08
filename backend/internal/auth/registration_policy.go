package auth

import "context"

// Invitation creator scopes for invite_only registration (ADR 0024).
const (
	InvitationCreatorsAllowlist = "allowlist"
	InvitationCreatorsAllUsers  = "all_users"
)

// RegistrationPolicy is the Console-managed registration policy stored in
// server_settings. It is read per request so changes apply without restart.
type RegistrationPolicy struct {
	RegistrationMode   string `json:"registration_mode"`
	InvitationCreators string `json:"invitation_creators"`
}

func (p RegistrationPolicy) Valid() bool {
	switch p.RegistrationMode {
	case RegistrationInviteOnly, RegistrationOpen, RegistrationDisabled:
	default:
		return false
	}
	return p.InvitationCreators == InvitationCreatorsAllowlist ||
		p.InvitationCreators == InvitationCreatorsAllUsers
}

// RegistrationPolicyRepository is implemented by persistent stores. Without
// it the Service falls back to its startup configuration and an allowlist.
type RegistrationPolicyRepository interface {
	LoadRegistrationPolicy(context.Context) (RegistrationPolicy, error)
}

// CanCreateRegistrationInvitations is the single invitation-creation policy.
// Invitations exist only in invite_only mode. Active Owner/Admin always may;
// an active User may when the policy allows all users or they are allowlisted.
func CanCreateRegistrationInvitations(role, status string, invitePermission bool, policy RegistrationPolicy) bool {
	if status != "active" || policy.RegistrationMode != RegistrationInviteOnly {
		return false
	}
	switch role {
	case RoleOwner, RoleAdmin:
		return true
	case RoleUser:
		return policy.InvitationCreators == InvitationCreatorsAllUsers || invitePermission
	default:
		return false
	}
}

func (s *Service) registrationPolicy(ctx context.Context) (RegistrationPolicy, error) {
	if repository, ok := s.repository.(RegistrationPolicyRepository); ok && s.config.DynamicRegistrationPolicy {
		policy, err := repository.LoadRegistrationPolicy(ctx)
		if err != nil {
			return RegistrationPolicy{}, err
		}
		if !policy.Valid() {
			return RegistrationPolicy{}, ErrInvalidInput
		}
		return policy, nil
	}
	return RegistrationPolicy{
		RegistrationMode:   s.config.RegistrationMode,
		InvitationCreators: InvitationCreatorsAllowlist,
	}, nil
}

// RegistrationMode reports the current mode as a discovery UI hint. It
// returns "" when the policy cannot be read; registration still fails closed.
func (s *Service) RegistrationMode(ctx context.Context) string {
	policy, err := s.registrationPolicy(ctx)
	if err != nil {
		return ""
	}
	return policy.RegistrationMode
}
