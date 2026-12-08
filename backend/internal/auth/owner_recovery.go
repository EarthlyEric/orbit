package auth

// Owner recovery runs only through the host CLI (ADR 0030 §4): there is no
// network path that resets an Owner's password or MFA. The host operator has
// the same trust level as `orbitctl owner init` (database access and the MFA
// encryption key).
const (
	// PasswordRecoveredByHostCLIReason is the fixed audit reason of
	// `orbitctl owner reset-password` (action auth.password_recovered).
	PasswordRecoveredByHostCLIReason = "password recovery (host_cli)"
	// OwnerMFAResetByHostCLIReason is the fixed audit reason of
	// `orbitctl owner mfa reset` (action auth.mfa_reset).
	OwnerMFAResetByHostCLIReason = "owner MFA re-enrollment (host_cli)"
)
