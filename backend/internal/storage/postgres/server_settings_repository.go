package postgres

import (
	"context"

	"example.com/orbit/backend/internal/settings"
)

func (s Store) LoadServerSettings(ctx context.Context) (settings.ServerSettings, error) {
	var result settings.ServerSettings
	err := s.Pool.QueryRow(ctx, `
		SELECT instance_id::text, console_origin, registration_mode, map_style_url,
		       history_retention_max_days, geofence_cooldown_seconds,
		       unifiedpush_subscriber, unifiedpush_vapid_public_key
		FROM server_settings
		WHERE singleton=true`,
	).Scan(
		&result.InstanceID,
		&result.ConsoleOrigin,
		&result.RegistrationMode,
		&result.MapStyleURL,
		&result.HistoryRetentionMaxDays,
		&result.GeofenceCooldownSeconds,
		&result.UnifiedPushSubscriber,
		&result.UnifiedPushVAPIDPublicKey,
	)
	if err != nil {
		return settings.ServerSettings{}, err
	}
	if err = result.Validate(); err != nil {
		return settings.ServerSettings{}, err
	}
	return result, nil
}
