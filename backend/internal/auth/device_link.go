package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"time"
)

// QR device link (ADR 0030 §6, ACCOUNT-06).
//
// A new device starts a request and receives two secrets: a pairing code it
// shows as a QR (orbit://device-link) and a claim token it keeps. A signed-in
// device of the account approves the pairing code; the new device then
// exchanges the claim token for its own session. Knowing the pairing code
// alone (for example from a photo of the QR) never yields a session, and no
// password is changed or revealed.
const (
	// DeviceLinkTTL bounds the whole exchange: show, scan, approve, claim.
	DeviceLinkTTL = 3 * time.Minute
	// DeviceLinkPollInterval is the claim polling hint for the new device.
	DeviceLinkPollInterval = 2 * time.Second
	// MaxOutstandingDeviceLinks caps unexpired, unclaimed requests on the
	// whole server, so the unauthenticated start endpoint cannot grow the
	// table without bound (ADR 0029). Over the cap, start returns
	// ErrRateLimited; password login is unaffected.
	MaxOutstandingDeviceLinks = 200
	// DeviceLinkApprovedReason is the fixed audit reason.
	DeviceLinkApprovedReason = "device link approved from a signed-in device"

	deviceLinkLimiterKeyPrefix = "device-link-approve:"
)

var (
	// ErrDeviceLinkFailed is the single error for an unknown, expired,
	// already approved or already claimed request, so neither endpoint
	// reveals which.
	ErrDeviceLinkFailed = errors.New("device link failed")
	// ErrDeviceLinkPending means the request exists but is not approved yet.
	ErrDeviceLinkPending = errors.New("device link pending")
)

// DeviceLinkStart is returned once to the new device. Code is shown as a QR;
// ClaimToken must stay on the new device.
type DeviceLinkStart struct {
	Code                string    `json:"code"`
	ClaimToken          string    `json:"claim_token"`
	ExpiresAt           time.Time `json:"expires_at"`
	PollIntervalSeconds int       `json:"poll_interval_seconds"`
}

// DeviceLinkApproval is returned to the approving device.
type DeviceLinkApproval struct {
	DeviceName *string   `json:"device_name"`
	ApprovedAt time.Time `json:"approved_at"`
}

// DeviceLinkRepository is optional: Repository implementations opt in when
// they store device link requests (migration 023).
type DeviceLinkRepository interface {
	// CreateDeviceLink stores a request unless MaxOutstandingDeviceLinks
	// unexpired, unclaimed requests exist (ErrRateLimited).
	CreateDeviceLink(ctx context.Context, codeHash, claimHash []byte, deviceName *string, now, expiresAt time.Time) error
	// ApproveDeviceLink binds an unexpired, unapproved request to the
	// approving session's account and auth revision and writes
	// auth.device_link.approved, in one transaction. ErrDeviceLinkFailed
	// when the request is not approvable; ErrUnauthenticated when the
	// approving session or account is no longer valid.
	ApproveDeviceLink(ctx context.Context, principal Principal, codeHash []byte, requestID string, now time.Time) (DeviceLinkApproval, error)
	// ClaimDeviceLink creates the new session and marks the request claimed,
	// in one transaction. It requires the approving session to still be
	// live and the account to be active at the approved auth revision.
	// ErrDeviceLinkPending before approval; ErrDeviceLinkFailed otherwise.
	ClaimDeviceLink(
		ctx context.Context, claimHash []byte, accessHash, refreshHash string,
		accessExpiresAt, expiresAt, now time.Time,
	) error
}

// StartDeviceLink opens a pairing request for a device that is not signed in.
func (s *Service) StartDeviceLink(ctx context.Context, deviceName string) (DeviceLinkStart, error) {
	repository, ok := s.repository.(DeviceLinkRepository)
	if !ok {
		return DeviceLinkStart{}, ErrNotFound
	}
	var name *string
	if trimmed := strings.TrimSpace(deviceName); deviceName != "" {
		if !validDisplayName(trimmed) {
			return DeviceLinkStart{}, ErrInvalidInput
		}
		name = &trimmed
	}
	code, codeHash, err := newOneTimeCode()
	if err != nil {
		return DeviceLinkStart{}, err
	}
	claimToken, err := newOpaqueToken()
	if err != nil {
		return DeviceLinkStart{}, err
	}
	now := s.now().UTC()
	expiresAt := now.Add(DeviceLinkTTL)
	if err = repository.CreateDeviceLink(ctx, codeHash, deviceLinkClaimHash(claimToken), name, now, expiresAt); err != nil {
		return DeviceLinkStart{}, err
	}
	return DeviceLinkStart{
		Code:                code,
		ClaimToken:          claimToken,
		ExpiresAt:           expiresAt,
		PollIntervalSeconds: int(DeviceLinkPollInterval / time.Second),
	}, nil
}

// ApproveDeviceLink lets a signed-in device approve a pairing code. It is
// blocked during the post-recovery cooldown (ADR 0030 §5): a freshly
// recovered account must not be able to multiply its sessions.
func (s *Service) ApproveDeviceLink(ctx context.Context, principal Principal, code, requestID string) (DeviceLinkApproval, error) {
	repository, ok := s.repository.(DeviceLinkRepository)
	if !ok {
		return DeviceLinkApproval{}, ErrNotFound
	}
	if principal.SessionID == "" || principal.UserID == "" {
		return DeviceLinkApproval{}, ErrUnauthenticated
	}
	if !validRequestID(requestID) {
		return DeviceLinkApproval{}, ErrInvalidInput
	}
	if err := s.checkRecoveryCooldown(ctx, principal.UserID); err != nil {
		return DeviceLinkApproval{}, err
	}
	limiterKey := deviceLinkLimiterKeyPrefix + principal.UserID
	if !s.limiter.allow(limiterKey) {
		return DeviceLinkApproval{}, ErrRateLimited
	}
	normalized, ok := NormalizeRecoveryCode(code)
	if !ok {
		return DeviceLinkApproval{}, ErrDeviceLinkFailed
	}
	approval, err := repository.ApproveDeviceLink(ctx, principal, recoveryCodeHash(normalized), requestID, s.now().UTC())
	if err != nil {
		return DeviceLinkApproval{}, err
	}
	s.limiter.clear(limiterKey)
	return approval, nil
}

// ClaimDeviceLink exchanges the new device's claim token for its own token
// pair once the request is approved. It can succeed only once.
func (s *Service) ClaimDeviceLink(ctx context.Context, claimToken string) (TokenPair, error) {
	repository, ok := s.repository.(DeviceLinkRepository)
	if !ok {
		return TokenPair{}, ErrDeviceLinkFailed
	}
	if !validToken(claimToken) {
		return TokenPair{}, ErrDeviceLinkFailed
	}
	pair, accessHash, refreshHash, err := newTokenPair()
	if err != nil {
		return TokenPair{}, err
	}
	now := s.now().UTC()
	if err = repository.ClaimDeviceLink(ctx, deviceLinkClaimHash(claimToken), accessHash, refreshHash,
		now.Add(AccessTokenTTL), now.Add(RefreshTokenTTL), now); err != nil {
		return TokenPair{}, err
	}
	return pair, nil
}

func deviceLinkClaimHash(claimToken string) []byte {
	digest := sha256.Sum256([]byte("device-link-claim:" + claimToken))
	return digest[:]
}
