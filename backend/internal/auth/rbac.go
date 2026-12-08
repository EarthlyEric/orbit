package auth

type Capability string

const (
	RoleOwner = "owner"
	RoleAdmin = "admin"
	RoleUser  = "user"

	CapabilityConsoleLogin           Capability = "console.login"
	CapabilityAppAdminStepUp         Capability = "app.admin.step_up"
	CapabilityAdminOverviewRead      Capability = "admin.overview.read"
	CapabilityAdminServicesRead      Capability = "admin.services.read"
	CapabilityAdminUserStatusManage  Capability = "admin.users.status"
	CapabilityAdminDevicesRead       Capability = "admin.devices.read"
	CapabilityAdminAuditRead         Capability = "admin.audit.read"
	CapabilityAdminSettingsRead      Capability = "admin.settings.read"
	CapabilityAdminSettingsWrite     Capability = "admin.settings.write"
	CapabilityAdminSettingsLimited   Capability = "admin.settings.write.limited"
	CapabilityAdminBackupsRead       Capability = "admin.backups.read"
	CapabilityAdminBackupsOperate    Capability = "admin.backups.operate"
	CapabilityAdminLogsRead          Capability = "admin.logs.read"
	CapabilityAdminNotificationsRead Capability = "admin.notifications.read"
	CapabilityAdminRolesManage       Capability = "admin.roles.manage"
	CapabilityAdminInvitationsManage Capability = "admin.invitations.manage"
	// CapabilityAdminUsersPasswordReset issues and revokes one-time password
	// reset codes (ADR 0030 §3). CanIssuePasswordReset narrows the targets.
	CapabilityAdminUsersPasswordReset Capability = "admin.users.password_reset"
)

var capabilitiesByRole = map[string][]Capability{
	RoleOwner: {
		CapabilityConsoleLogin,
		CapabilityAppAdminStepUp,
		CapabilityAdminOverviewRead,
		CapabilityAdminServicesRead,
		CapabilityAdminUserStatusManage,
		CapabilityAdminDevicesRead,
		CapabilityAdminAuditRead,
		CapabilityAdminSettingsRead,
		CapabilityAdminSettingsWrite,
		CapabilityAdminBackupsRead,
		CapabilityAdminBackupsOperate,
		CapabilityAdminLogsRead,
		CapabilityAdminNotificationsRead,
		CapabilityAdminRolesManage,
		CapabilityAdminInvitationsManage,
		CapabilityAdminUsersPasswordReset,
	},
	RoleAdmin: {
		CapabilityConsoleLogin,
		CapabilityAppAdminStepUp,
		CapabilityAdminOverviewRead,
		CapabilityAdminServicesRead,
		CapabilityAdminUserStatusManage,
		CapabilityAdminDevicesRead,
		CapabilityAdminAuditRead,
		CapabilityAdminSettingsRead,
		CapabilityAdminSettingsLimited,
		CapabilityAdminBackupsRead,
		CapabilityAdminLogsRead,
		CapabilityAdminNotificationsRead,
		CapabilityAdminInvitationsManage,
		CapabilityAdminUsersPasswordReset,
	},
	RoleUser: {},
}

// CapabilitiesForRole returns a new slice of administrative UI hints. These
// hints never replace server-side authorization and contain no private-location
// or private-Place read capability.
func CapabilitiesForRole(role string) []Capability {
	capabilities := capabilitiesByRole[role]
	result := make([]Capability, len(capabilities))
	copy(result, capabilities)
	return result
}

func HasCapability(role string, capability Capability) bool {
	for _, granted := range capabilitiesByRole[role] {
		if granted == capability {
			return true
		}
	}
	return false
}

func CanChangeRole(actorRole, targetRole, nextRole string) bool {
	if actorRole != RoleOwner || targetRole == nextRole {
		return false
	}
	return assignableRole(targetRole) && assignableRole(nextRole)
}

// CanIssuePasswordReset reports whether an actor role may issue a reset code
// for a target role: Owner → Admin/User, Admin → User. Nobody targets an
// Owner (Owner recovery is the host CLI, ADR 0030 §4); self-targeting is
// rejected separately by user ID.
func CanIssuePasswordReset(actorRole, targetRole string) bool {
	switch actorRole {
	case RoleOwner:
		return targetRole == RoleAdmin || targetRole == RoleUser
	case RoleAdmin:
		return targetRole == RoleUser
	default:
		return false
	}
}

func assignableRole(role string) bool {
	return role == RoleUser || role == RoleAdmin
}
