package admin

import (
	"context"
	"time"
)

// BackupStatus contains only application-visible backup metadata.
// The repository currently has no backup runner or state manifest, so this
// service fails closed and does not infer that backups exist.
type BackupStatus struct {
	Status        string     `json:"status"`
	LastSuccessAt *time.Time `json:"last_success_at"`
	ExpiresAt     *time.Time `json:"expires_at"`
}

type BackupsService struct{}

func NewBackupsService() *BackupsService {
	return &BackupsService{}
}

func (*BackupsService) Snapshot(_ context.Context) BackupStatus {
	return BackupStatus{
		Status:        "not_configured",
		LastSuccessAt: nil,
		ExpiresAt:     nil,
	}
}
