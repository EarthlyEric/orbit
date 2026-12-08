package auth

// AdminSettingsSnapshot contains only effective, non-secret configuration.
// Values are loaded from server_settings at startup; callers must not expose
// RegistrationInviteCode or any UnifiedPush private key.
type AdminSettingsSnapshot struct {
	RegistrationMode                 string  `json:"registration_mode"`
	RegistrationInviteCodeConfigured bool    `json:"registration_invite_code_configured"`
	HistoryRetentionMaxDays          int     `json:"history_retention_max_days"`
	HistoryRetentionEnabled          bool    `json:"history_retention_enabled"`
	MapStyleURL                      *string `json:"map_style_url"`
	PushProviderConfigured           bool    `json:"push_provider_configured"`
	RequiresRedeploy                 bool    `json:"requires_redeploy"`
}

func (s *Service) AdminSettingsSnapshot() AdminSettingsSnapshot {
	var mapStyleURL *string
	if s.config.MapStyleURL != "" {
		value := s.config.MapStyleURL
		mapStyleURL = &value
	}
	return AdminSettingsSnapshot{
		RegistrationMode:                 s.config.RegistrationMode,
		RegistrationInviteCodeConfigured: s.config.RegistrationInviteCode != "",
		HistoryRetentionMaxDays:          s.config.HistoryRetentionMaxDays,
		HistoryRetentionEnabled:          s.config.HistoryRetentionEnabled,
		MapStyleURL:                      mapStyleURL,
		PushProviderConfigured:           s.config.PushProviderConfigured,
		RequiresRedeploy:                 true,
	}
}
