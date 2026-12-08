package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"example.com/orbit/backend/internal/recoveryguard"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var canonicalUUIDPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

const (
	AccessTokenTTL  = 15 * time.Minute
	RefreshTokenTTL = 30 * 24 * time.Hour
)

var (
	ErrInvalidInput            = errors.New("invalid input")
	ErrRegistrationDenied      = errors.New("registration denied")
	ErrInvalidCredentials      = errors.New("invalid credentials")
	ErrRateLimited             = errors.New("rate limited")
	ErrUnauthenticated         = errors.New("unauthenticated")
	ErrNotFound                = errors.New("not found")
	ErrOwnerAlreadyInitialized = errors.New("owner already initialized")
	ErrForbidden               = errors.New("forbidden")
	ErrMFAChallengeUnavailable = errors.New("MFA challenge unavailable")
	ErrConflict                = errors.New("conflict")
)

const (
	RegistrationInviteOnly = "invite_only"
	RegistrationOpen       = "open"
	RegistrationDisabled   = "disabled"
)

// maxConcurrentRegistrations bounds how many of the four shared Argon2 slots
// unauthenticated registration may hold at once (ADR 0029).
const maxConcurrentRegistrations = 1

const dummyPasswordHash = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

type User struct {
	ID string `json:"id"`
	// Username is the login identifier (ADR 0030). Only queries that need it
	// populate it; it is omitted from JSON when not loaded.
	Username    string    `json:"username,omitempty"`
	DisplayName string    `json:"display_name"`
	Status      string    `json:"status"`
	Role        string    `json:"role"`
	CreatedAt   time.Time `json:"created_at"`
	// InvitePermission is the stored per-user can_invite_users flag; never serialized directly.
	InvitePermission bool `json:"-"`
	// UsernameConfirmed is the stored flag; UserProfile serializes it.
	UsernameConfirmed bool `json:"-"`
}

type UserProfile struct {
	User
	Capabilities []Capability `json:"capabilities"`
	// CanInviteUsers is the effective UI hint; POST /registration-invitations rechecks it.
	CanInviteUsers bool `json:"can_invite_users"`
	// UsernameConfirmed is false for accounts migrated from email until the
	// user confirms or changes the generated username once.
	UsernameConfirmed bool `json:"username_confirmed"`
	// RecoveryCodesRemaining counts unused recovery codes (ADR 0030 §2);
	// omitted when the repository does not support recovery codes.
	RecoveryCodesRemaining *int `json:"recovery_codes_remaining,omitempty"`
	// RecoveryCooldownUntil is set while the 24 h post-recovery cooldown runs
	// (ADR 0030 §5); a UI hint only, every blocked endpoint rechecks it.
	RecoveryCooldownUntil *time.Time `json:"recovery_cooldown_until,omitempty"`
}

type AdminAccessInfo struct {
	InstanceID   string       `json:"instance_id"`
	Role         string       `json:"role"`
	Capabilities []Capability `json:"capabilities"`
}

type Credentials struct {
	User
	PasswordHash string
	AuthRevision int64
}

type Principal struct {
	SessionID string
	UserID    string
	DeviceID  *string
}

type AdminMFAChallengeData struct {
	UserID           string
	Username         string
	AuthRevision     int64
	SecretCiphertext []byte
	LastUsedStep     int64
}

type AdminSessionPrincipal struct {
	SessionID string
	UserID    string
}

type AdminLoginChallenge struct {
	Token     string
	ExpiresAt time.Time
}

type AdminLoginSession struct {
	Token     string
	CSRFToken string
	ExpiresAt time.Time
}

type AdminSessionRecord struct {
	SessionID string
	UserID    string
	Role      string
}

// AdminElevation is a short-lived credential for the Android management area.
// It is deliberately separate from AccessToken and can never authenticate
// normal API calls.
type AdminElevation struct {
	Token     string
	ExpiresAt time.Time
}

type ElevationPrincipal struct {
	ElevationID string
	SessionID   string
	UserID      string
	InstanceID  string
}

// AdminMutationPrincipal identifies either a Console session or an Android
// elevation. Persistence must revalidate the credential, current role and
// revision transactionally; sensitive mutations also require recent MFA.
type AdminMutationPrincipal struct {
	SessionID   string
	UserID      string
	ElevationID string
	InstanceID  string
}

type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
}

type RotationResult uint8

const (
	RotationInvalid RotationResult = iota
	RotationSucceeded
	RotationReused
)

// Repository is the persistence boundary for authentication. Implementations
// must make refresh rotation and replay revocation transactional.
type Repository interface {
	CreateUser(context.Context, string, string, string) (User, error)
	FindCredentials(context.Context, string) (Credentials, error)
	GetProfile(context.Context, string) (User, error)
	CreateSession(context.Context, string, int64, string, string, time.Time, time.Time, time.Time) error
	RotateRefresh(context.Context, string, string, string, time.Time, time.Time) (RotationResult, time.Time, error)
	AuthenticateAccess(context.Context, string, time.Time) (Principal, error)
	ChangeUserRole(context.Context, Principal, string, string, time.Time) (User, error)
	RevokeSession(context.Context, string, string, time.Time) error
	CleanupExpiredSessions(context.Context, time.Time) error
}

// InvitationRegistrationRepository is the transactional registration boundary
// for invite-only servers. Implementations consume the invitation and create
// the user in one database transaction. A static invite is retained only for
// legacy in-memory fixtures; production server settings do not provide one.
type InvitationRegistrationRepository interface {
	CreateUserWithInvitation(
		context.Context,
		string,
		string,
		string,
		[]byte,
		time.Time,
	) (User, error)
}

// InvitationAvailabilityRepository lets Register reject unknown, revoked,
// expired or exhausted invitation codes before spending an Argon2 hash on
// them (ADR 0029). It is advisory only: CreateUserWithInvitation rechecks and
// consumes the invitation under a row lock.
type InvitationAvailabilityRepository interface {
	InvitationAvailable(context.Context, []byte, time.Time) (bool, error)
}

type AdminRepository interface {
	GetMFASecret(context.Context, string) ([]byte, int64, error)
	CreateAdminMFAChallenge(context.Context, string, int64, string, time.Time, time.Time) error
	GetAdminMFAChallenge(context.Context, string, time.Time) (AdminMFAChallengeData, error)
	FailAdminMFAChallenge(context.Context, string, time.Time) error
	CompleteAdminMFALogin(context.Context, string, int64, string, string, time.Time, time.Time) (User, error)
	AuthenticateAdminSession(context.Context, string, time.Time) (AdminSessionRecord, error)
	LogoutAdminSession(context.Context, string, string, string, time.Time) error
}

// ElevationRepository is optional so existing Repository implementations only
// need to opt in when they support the Android admin step-up.
type ElevationRepository interface {
	GetCredentialsByID(context.Context, string) (Credentials, error)
	CreateAdminElevation(context.Context, Principal, string, string, int64, time.Time, time.Time) (string, error)
	AuthenticateAdminElevation(context.Context, string, time.Time) (ElevationPrincipal, error)
}

type AdminMutationRepository interface {
	ChangeAdminUserRole(context.Context, AdminMutationPrincipal, string, string, string, string, time.Time) (User, error)
	TransferAdminOwner(context.Context, AdminMutationPrincipal, string, int64, string, string, time.Time) (User, error)
}

type AdminUserSummary struct {
	ID             string    `json:"id"`
	DisplayName    string    `json:"display_name"`
	Status         string    `json:"status"`
	CanInviteUsers bool      `json:"can_invite_users"`
	CreatedAt      time.Time `json:"created_at"`
}

type AdminUserPage struct {
	Items      []AdminUserSummary `json:"items"`
	NextCursor *string            `json:"next_cursor"`
}

type AdminDeviceSummary struct {
	DeviceRef  string     `json:"device_ref"`
	Platform   string     `json:"platform"`
	AppVersion *string    `json:"app_version"`
	Status     string     `json:"status"`
	LastSeenAt *time.Time `json:"last_seen_at"`
	BatteryPct *int       `json:"battery_pct"`
}

type AdminDevicePage struct {
	Items      []AdminDeviceSummary `json:"items"`
	NextCursor *string              `json:"next_cursor"`
}

type AdminAuditEvent struct {
	ID         string    `json:"id"`
	ActorID    string    `json:"actor_id"`
	Action     string    `json:"action"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	Result     string    `json:"result"`
	RequestID  string    `json:"request_id"`
	OccurredAt time.Time `json:"occurred_at"`
}

type AdminAuditPage struct {
	Items      []AdminAuditEvent `json:"items"`
	NextCursor *string           `json:"next_cursor"`
}

type AdminUserRepository interface {
	ListAdminUsers(context.Context, AdminMutationPrincipal, int, string, time.Time) (AdminUserPage, error)
	ChangeAdminUserStatus(
		context.Context, AdminMutationPrincipal, string, string, string, string, time.Time,
	) error
}

type AdminAuditRepository interface {
	ListAdminAuditEvents(
		context.Context, AdminMutationPrincipal, int, string, time.Time,
	) (AdminAuditPage, error)
}

type AdminDeviceRepository interface {
	ListAdminDevices(
		context.Context, AdminMutationPrincipal, int, string, time.Time,
	) (AdminDevicePage, error)
}

type ServiceConfig struct {
	RegistrationMode string
	// DynamicRegistrationPolicy reads registration_mode/invitation_creators
	// from the repository on every request (ADR 0024) instead of using the
	// startup RegistrationMode. The production server enables it.
	DynamicRegistrationPolicy bool
	RegistrationInviteCode    string
	MapStyleURL               string
	HistoryRetentionMaxDays   int
	HistoryRetentionEnabled   bool
	PushProviderConfigured    bool
	Now                       func() time.Time
	LoginAttempts             int
	LoginWindow               time.Duration
	MFAEncryptionKey          []byte
}

type Service struct {
	repository              Repository
	adminRepository         AdminRepository
	elevationRepository     ElevationRepository
	adminMutationRepository AdminMutationRepository
	adminUserRepository     AdminUserRepository
	adminAuditRepository    AdminAuditRepository
	adminDeviceRepository   AdminDeviceRepository
	config                  ServiceConfig
	now                     func() time.Time
	limiter                 *loginLimiter
	hashSlots               chan struct{}
	registrationSlots       chan struct{}
	mfaKey                  []byte
	// recoveryGuard is nil when the repository does not record recovered_at.
	recoveryGuard *recoveryguard.Guard
}

func NewService(repository Repository, config ServiceConfig) *Service {
	now := config.Now
	if now == nil {
		now = time.Now
	}
	mode := config.RegistrationMode
	if mode == "" {
		mode = RegistrationInviteOnly
	}
	config.RegistrationMode = mode
	if config.HistoryRetentionMaxDays == 0 {
		config.HistoryRetentionMaxDays = 30
	}
	mfaKey := append([]byte(nil), config.MFAEncryptionKey...)
	config.MFAEncryptionKey = nil
	adminRepository, _ := repository.(AdminRepository)
	elevationRepository, _ := repository.(ElevationRepository)
	adminMutationRepository, _ := repository.(AdminMutationRepository)
	adminUserRepository, _ := repository.(AdminUserRepository)
	adminAuditRepository, _ := repository.(AdminAuditRepository)
	adminDeviceRepository, _ := repository.(AdminDeviceRepository)
	var guard *recoveryguard.Guard
	if source, ok := repository.(recoveryguard.Source); ok {
		guard = recoveryguard.New(source, now)
	}
	return &Service{
		recoveryGuard:           guard,
		repository:              repository,
		adminRepository:         adminRepository,
		elevationRepository:     elevationRepository,
		adminMutationRepository: adminMutationRepository,
		adminUserRepository:     adminUserRepository,
		adminAuditRepository:    adminAuditRepository,
		adminDeviceRepository:   adminDeviceRepository,
		config:                  config,
		now:                     now,
		limiter:                 newLoginLimiter(config.LoginAttempts, config.LoginWindow, now),
		hashSlots:               make(chan struct{}, 4),
		registrationSlots:       make(chan struct{}, maxConcurrentRegistrations),
		mfaKey:                  mfaKey,
	}
}

func (s *Service) Close() {
	clear(s.mfaKey)
}

func (s *Service) Register(ctx context.Context, username, password, displayName, inviteCode string) (User, error) {
	normalizedUsername, err := normalizeNewUsername(username)
	if errors.Is(err, ErrUsernameUnavailable) {
		return User{}, ErrUsernameUnavailable
	}
	if err != nil || !validPassword(password) || !validDisplayName(displayName) || utf8.RuneCountInString(inviteCode) > 128 {
		return User{}, ErrInvalidInput
	}
	policy, err := s.registrationPolicy(ctx)
	if err != nil {
		return User{}, err
	}
	mode := policy.RegistrationMode
	dynamic, hasDynamicInvitation := s.repository.(InvitationRegistrationRepository)
	if mode == RegistrationInviteOnly && hasDynamicInvitation {
		if strings.TrimSpace(inviteCode) == "" {
			return User{}, ErrRegistrationDenied
		}
	} else if !s.registrationAllowed(mode, inviteCode) {
		return User{}, ErrRegistrationDenied
	}
	codeHash := sha256.Sum256([]byte(inviteCode))
	if hasDynamicInvitation && mode == RegistrationInviteOnly {
		if checker, ok := s.repository.(InvitationAvailabilityRepository); ok {
			available, checkErr := checker.InvitationAvailable(ctx, codeHash[:], s.now().UTC())
			if checkErr != nil {
				return User{}, checkErr
			}
			if !available {
				return User{}, ErrRegistrationDenied
			}
		}
	}
	// Registration is unauthenticated, so it may occupy at most
	// maxConcurrentRegistrations of the shared hash slots; logins keep the rest.
	select {
	case s.registrationSlots <- struct{}{}:
	default:
		return User{}, ErrRateLimited
	}
	passwordHash, err := s.hashPassword(ctx, password)
	<-s.registrationSlots
	if err != nil {
		return User{}, err
	}
	var user User
	if hasDynamicInvitation && mode == RegistrationInviteOnly {
		user, err = dynamic.CreateUserWithInvitation(
			ctx,
			normalizedUsername,
			passwordHash,
			strings.TrimSpace(displayName),
			codeHash[:],
			s.now().UTC(),
		)
	} else {
		user, err = s.repository.CreateUser(ctx, normalizedUsername, passwordHash, strings.TrimSpace(displayName))
	}
	if errors.Is(err, ErrUsernameUnavailable) {
		return User{}, ErrUsernameUnavailable
	}
	if err != nil {
		return User{}, err
	}
	if user.Role != "user" {
		return User{}, errors.New("registration repository violated role invariant")
	}
	return user, nil
}

func (s *Service) Login(ctx context.Context, identifier, password string) (TokenPair, error) {
	normalizedIdentifier, err := normalizeLoginIdentifier(identifier)
	if err != nil || password == "" || utf8.RuneCountInString(password) > 128 {
		return TokenPair{}, ErrInvalidCredentials
	}
	if !s.limiter.allow(normalizedIdentifier) {
		return TokenPair{}, ErrRateLimited
	}

	credentials, lookupErr := s.repository.FindCredentials(ctx, normalizedIdentifier)
	if errors.Is(lookupErr, ErrNotFound) {
		_, _ = s.verifyPassword(ctx, dummyPasswordHash, password)
		return TokenPair{}, ErrInvalidCredentials
	}
	if lookupErr != nil {
		return TokenPair{}, lookupErr
	}
	passwordMatches, verifyErr := s.verifyPassword(ctx, credentials.PasswordHash, password)
	if verifyErr != nil {
		// Equalize the cost for malformed stored hashes; do not expose the row state.
		_, _ = s.verifyPassword(ctx, dummyPasswordHash, password)
		return TokenPair{}, ErrInvalidCredentials
	}
	if !passwordMatches || credentials.Status != "active" {
		return TokenPair{}, ErrInvalidCredentials
	}

	pair, accessHash, refreshHash, err := newTokenPair()
	if err != nil {
		return TokenPair{}, err
	}
	now := s.now().UTC()
	if err = s.repository.CreateSession(ctx, credentials.ID, credentials.AuthRevision,
		accessHash, refreshHash, now.Add(AccessTokenTTL), now.Add(RefreshTokenTTL), now); err != nil {
		if errors.Is(err, ErrUnauthenticated) {
			return TokenPair{}, ErrInvalidCredentials
		}
		return TokenPair{}, err
	}
	s.limiter.clear(normalizedIdentifier)
	return pair, nil
}

func (s *Service) BeginAdminLogin(ctx context.Context, identifier, password string) (AdminLoginChallenge, error) {
	if s.adminRepository == nil {
		return AdminLoginChallenge{}, ErrMFAChallengeUnavailable
	}
	normalizedIdentifier, err := normalizeLoginIdentifier(identifier)
	if err != nil || password == "" || utf8.RuneCountInString(password) > 128 {
		return AdminLoginChallenge{}, ErrInvalidCredentials
	}
	if !s.limiter.allow(normalizedIdentifier) {
		return AdminLoginChallenge{}, ErrRateLimited
	}
	credentials, lookupErr := s.repository.FindCredentials(ctx, normalizedIdentifier)
	if errors.Is(lookupErr, ErrNotFound) {
		_, _ = s.verifyPassword(ctx, dummyPasswordHash, password)
		return AdminLoginChallenge{}, ErrInvalidCredentials
	}
	if lookupErr != nil {
		return AdminLoginChallenge{}, lookupErr
	}
	passwordMatches, verifyErr := s.verifyPassword(ctx, credentials.PasswordHash, password)
	if verifyErr != nil {
		_, _ = s.verifyPassword(ctx, dummyPasswordHash, password)
		return AdminLoginChallenge{}, ErrInvalidCredentials
	}
	if !passwordMatches || credentials.Status != "active" ||
		(credentials.Role != RoleOwner && credentials.Role != RoleAdmin) {
		return AdminLoginChallenge{}, ErrInvalidCredentials
	}
	if len(s.mfaKey) != 32 {
		return AdminLoginChallenge{}, ErrMFAChallengeUnavailable
	}
	token, err := newOpaqueToken()
	if err != nil {
		return AdminLoginChallenge{}, err
	}
	now := s.now().UTC()
	expiresAt := now.Add(2 * time.Minute)
	if err = s.adminRepository.CreateAdminMFAChallenge(
		ctx, credentials.ID, credentials.AuthRevision, tokenHash(token), now, expiresAt,
	); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnauthenticated) {
			return AdminLoginChallenge{}, ErrInvalidCredentials
		}
		return AdminLoginChallenge{}, err
	}
	return AdminLoginChallenge{Token: token, ExpiresAt: expiresAt}, nil
}

func (s *Service) CompleteAdminLogin(ctx context.Context, challengeToken, code string) (AdminLoginSession, error) {
	if s.adminRepository == nil {
		return AdminLoginSession{}, ErrMFAChallengeUnavailable
	}
	if !validToken(challengeToken) || len(s.mfaKey) != 32 {
		return AdminLoginSession{}, ErrInvalidCredentials
	}
	now := s.now().UTC()
	challengeHash := tokenHash(challengeToken)
	challenge, err := s.adminRepository.GetAdminMFAChallenge(ctx, challengeHash, now)
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnauthenticated) {
			return AdminLoginSession{}, ErrInvalidCredentials
		}
		return AdminLoginSession{}, err
	}
	secret, err := DecryptMFASecret(s.mfaKey, challenge.UserID, challenge.SecretCiphertext)
	clear(challenge.SecretCiphertext)
	if err != nil {
		return AdminLoginSession{}, ErrMFAChallengeUnavailable
	}
	defer clear(secret)
	step, valid := VerifyTOTP(secret, code, now)
	if !valid || step <= challenge.LastUsedStep {
		if failErr := s.adminRepository.FailAdminMFAChallenge(ctx, challengeHash, now); failErr != nil &&
			!errors.Is(failErr, ErrNotFound) {
			return AdminLoginSession{}, failErr
		}
		return AdminLoginSession{}, ErrInvalidCredentials
	}
	sessionToken, err := newOpaqueToken()
	if err != nil {
		return AdminLoginSession{}, err
	}
	csrfToken, err := newOpaqueToken()
	if err != nil {
		return AdminLoginSession{}, err
	}
	expiresAt := now.Add(8 * time.Hour)
	if _, err = s.adminRepository.CompleteAdminMFALogin(
		ctx, challengeHash, step, tokenHash(sessionToken), tokenHash(csrfToken), now, expiresAt,
	); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnauthenticated) {
			return AdminLoginSession{}, ErrInvalidCredentials
		}
		return AdminLoginSession{}, err
	}
	s.limiter.clear(challenge.Username)
	return AdminLoginSession{Token: sessionToken, CSRFToken: csrfToken, ExpiresAt: expiresAt}, nil
}

func (s *Service) AuthenticateAdminSession(ctx context.Context, sessionToken string) (AdminSessionPrincipal, error) {
	if s.adminRepository == nil {
		return AdminSessionPrincipal{}, ErrUnauthenticated
	}
	if !validToken(sessionToken) {
		return AdminSessionPrincipal{}, ErrUnauthenticated
	}
	session, err := s.adminRepository.AuthenticateAdminSession(ctx, tokenHash(sessionToken), s.now().UTC())
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnauthenticated) {
			return AdminSessionPrincipal{}, ErrUnauthenticated
		}
		return AdminSessionPrincipal{}, err
	}
	return AdminSessionPrincipal{SessionID: session.SessionID, UserID: session.UserID}, nil
}

func (s *Service) AdminAccess(ctx context.Context, principal AdminSessionPrincipal, instanceID string) (AdminAccessInfo, error) {
	if principal.SessionID == "" || principal.UserID == "" || instanceID == "" {
		return AdminAccessInfo{}, ErrUnauthenticated
	}
	user, err := s.repository.GetProfile(ctx, principal.UserID)
	if errors.Is(err, ErrNotFound) {
		return AdminAccessInfo{}, ErrUnauthenticated
	}
	if err != nil {
		return AdminAccessInfo{}, err
	}
	if user.Role != RoleOwner && user.Role != RoleAdmin {
		return AdminAccessInfo{}, ErrUnauthenticated
	}
	return AdminAccessInfo{
		InstanceID:   instanceID,
		Role:         user.Role,
		Capabilities: CapabilitiesForRole(user.Role),
	}, nil
}

func (s *Service) LogoutAdminSession(ctx context.Context, principal AdminSessionPrincipal, csrfToken string) error {
	if s.adminRepository == nil {
		return ErrUnauthenticated
	}
	if principal.SessionID == "" || principal.UserID == "" || !validToken(csrfToken) {
		return ErrUnauthenticated
	}
	return s.adminRepository.LogoutAdminSession(
		ctx, principal.SessionID, principal.UserID, tokenHash(csrfToken), s.now().UTC(),
	)
}

// StepUpAdmin elevates an already authenticated owner/admin session for the
// Android management area. The supplied password and a fresh TOTP step are
// required; the resulting token lives for at most five minutes and is bound to
// the current user session, device, auth revision and Instance.
func (s *Service) StepUpAdmin(ctx context.Context, principal Principal, password, code, instanceID string) (AdminElevation, error) {
	if s.adminRepository == nil || s.elevationRepository == nil {
		return AdminElevation{}, ErrMFAChallengeUnavailable
	}
	if principal.SessionID == "" || principal.UserID == "" ||
		password == "" || utf8.RuneCountInString(password) > 128 || !validUUID(instanceID) {
		return AdminElevation{}, ErrInvalidCredentials
	}
	limiterKey := "elevation:" + principal.UserID
	if !s.limiter.allow(limiterKey) {
		return AdminElevation{}, ErrRateLimited
	}
	credentials, err := s.elevationRepository.GetCredentialsByID(ctx, principal.UserID)
	if errors.Is(err, ErrNotFound) {
		_, _ = s.verifyPassword(ctx, dummyPasswordHash, password)
		return AdminElevation{}, ErrInvalidCredentials
	}
	if err != nil {
		return AdminElevation{}, err
	}
	passwordMatches, verifyErr := s.verifyPassword(ctx, credentials.PasswordHash, password)
	if verifyErr != nil {
		_, _ = s.verifyPassword(ctx, dummyPasswordHash, password)
		return AdminElevation{}, ErrInvalidCredentials
	}
	if !passwordMatches || credentials.Status != "active" {
		return AdminElevation{}, ErrInvalidCredentials
	}
	if credentials.Role != RoleOwner && credentials.Role != RoleAdmin {
		return AdminElevation{}, ErrForbidden
	}
	if len(s.mfaKey) != 32 {
		return AdminElevation{}, ErrMFAChallengeUnavailable
	}
	ciphertext, lastUsedStep, err := s.adminRepository.GetMFASecret(ctx, principal.UserID)
	if errors.Is(err, ErrNotFound) {
		return AdminElevation{}, ErrForbidden
	}
	if err != nil {
		return AdminElevation{}, err
	}
	secret, err := DecryptMFASecret(s.mfaKey, principal.UserID, ciphertext)
	clear(ciphertext)
	if err != nil {
		return AdminElevation{}, ErrMFAChallengeUnavailable
	}
	defer clear(secret)
	now := s.now().UTC()
	step, valid := VerifyTOTP(secret, code, now)
	if !valid || step <= lastUsedStep {
		return AdminElevation{}, ErrInvalidCredentials
	}
	token, err := newOpaqueToken()
	if err != nil {
		return AdminElevation{}, err
	}
	expiresAt := now.Add(5 * time.Minute)
	if _, err = s.elevationRepository.CreateAdminElevation(
		ctx, principal, instanceID, tokenHash(token), step, now, expiresAt,
	); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnauthenticated) {
			return AdminElevation{}, ErrUnauthenticated
		}
		if errors.Is(err, ErrForbidden) {
			return AdminElevation{}, ErrForbidden
		}
		return AdminElevation{}, err
	}
	s.limiter.clear(limiterKey)
	return AdminElevation{Token: token, ExpiresAt: expiresAt}, nil
}

func (s *Service) AuthenticateAdminElevation(ctx context.Context, token string) (ElevationPrincipal, error) {
	if s.elevationRepository == nil || !validToken(token) {
		return ElevationPrincipal{}, ErrUnauthenticated
	}
	principal, err := s.elevationRepository.AuthenticateAdminElevation(ctx, tokenHash(token), s.now().UTC())
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnauthenticated) {
			return ElevationPrincipal{}, ErrUnauthenticated
		}
		return ElevationPrincipal{}, err
	}
	return principal, nil
}

func (s *Service) AdminAccessForElevation(ctx context.Context, principal ElevationPrincipal, instanceID string) (AdminAccessInfo, error) {
	if principal.ElevationID == "" || principal.SessionID == "" || principal.UserID == "" ||
		principal.InstanceID == "" || principal.InstanceID != instanceID {
		return AdminAccessInfo{}, ErrUnauthenticated
	}
	return s.AdminAccess(ctx, AdminSessionPrincipal{SessionID: principal.SessionID, UserID: principal.UserID}, instanceID)
}

func validUUID(value string) bool {
	return canonicalUUIDPattern.MatchString(value)
}

func IsCanonicalUUID(value string) bool {
	return validUUID(value)
}

func (s *Service) Refresh(ctx context.Context, refreshToken string) (TokenPair, error) {
	if !validToken(refreshToken) {
		return TokenPair{}, ErrUnauthenticated
	}
	pair, accessHash, refreshHash, err := newTokenPair()
	if err != nil {
		return TokenPair{}, err
	}
	now := s.now().UTC()
	result, accessExpiry, err := s.repository.RotateRefresh(ctx, tokenHash(refreshToken), accessHash, refreshHash,
		now.Add(AccessTokenTTL), now)
	if err != nil {
		return TokenPair{}, err
	}
	if result == RotationInvalid {
		return TokenPair{}, s.sessionRevoked(ctx, tokenHash(refreshToken), true)
	}
	if result != RotationSucceeded {
		return TokenPair{}, ErrUnauthenticated
	}
	pair.ExpiresIn = int64(accessExpiry.Sub(now).Seconds())
	if pair.ExpiresIn < 1 {
		return TokenPair{}, ErrUnauthenticated
	}
	return pair, nil
}

func (s *Service) Authenticate(ctx context.Context, accessToken string) (Principal, error) {
	if !validToken(accessToken) {
		return Principal{}, ErrUnauthenticated
	}
	principal, err := s.repository.AuthenticateAccess(ctx, tokenHash(accessToken), s.now().UTC())
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnauthenticated) {
			return Principal{}, s.sessionRevoked(ctx, tokenHash(accessToken), false)
		}
		return Principal{}, err
	}
	return principal, nil
}

func (s *Service) Profile(ctx context.Context, principal Principal) (UserProfile, error) {
	if principal.SessionID == "" || principal.UserID == "" {
		return UserProfile{}, ErrUnauthenticated
	}
	user, err := s.repository.GetProfile(ctx, principal.UserID)
	if errors.Is(err, ErrNotFound) {
		return UserProfile{}, ErrUnauthenticated
	}
	if err != nil {
		return UserProfile{}, err
	}
	canInvite := false
	if policy, policyErr := s.registrationPolicy(ctx); policyErr == nil {
		canInvite = CanCreateRegistrationInvitations(user.Role, user.Status, user.InvitePermission, policy)
	}
	remaining, err := s.recoveryCodesRemaining(ctx, user.ID)
	if err != nil {
		return UserProfile{}, err
	}
	cooldownUntil, err := s.recoveryGuard.Until(ctx, user.ID)
	if err != nil {
		return UserProfile{}, err
	}
	return UserProfile{
		User:                   user,
		Capabilities:           CapabilitiesForRole(user.Role),
		CanInviteUsers:         canInvite,
		UsernameConfirmed:      user.UsernameConfirmed,
		RecoveryCodesRemaining: remaining,
		RecoveryCooldownUntil:  cooldownUntil,
	}, nil
}

func (s *Service) ChangeUserRole(ctx context.Context, principal Principal, targetUserID, nextRole string) (User, error) {
	if principal.SessionID == "" || principal.UserID == "" || targetUserID == "" {
		return User{}, ErrUnauthenticated
	}
	if !assignableRole(nextRole) || targetUserID == principal.UserID {
		return User{}, ErrInvalidInput
	}
	actor, err := s.repository.GetProfile(ctx, principal.UserID)
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, err
	}
	if !HasCapability(actor.Role, CapabilityAdminRolesManage) {
		return User{}, ErrForbidden
	}
	return s.repository.ChangeUserRole(ctx, principal, targetUserID, nextRole, s.now().UTC())
}

func (s *Service) ChangeAdminUserRole(
	ctx context.Context,
	principal AdminMutationPrincipal,
	targetUserID, nextRole, reason, requestID string,
) (User, error) {
	if s.adminMutationRepository == nil {
		return User{}, ErrForbidden
	}
	if !validAdminMutationPrincipal(principal) ||
		!validUUID(targetUserID) || targetUserID == principal.UserID ||
		!assignableRole(nextRole) || !validAdminReason(reason) || !validRequestID(requestID) {
		return User{}, ErrInvalidInput
	}
	return s.adminMutationRepository.ChangeAdminUserRole(
		ctx, principal, targetUserID, nextRole, strings.TrimSpace(reason), requestID, s.now().UTC(),
	)
}

func (s *Service) ListAdminUsers(
	ctx context.Context,
	principal AdminMutationPrincipal,
	limit int,
	cursor string,
) (AdminUserPage, error) {
	if s.adminUserRepository == nil {
		return AdminUserPage{}, ErrForbidden
	}
	if !validAdminMutationPrincipal(principal) ||
		limit < 1 || limit > 100 || (cursor != "" && !validUUID(cursor)) {
		return AdminUserPage{}, ErrInvalidInput
	}
	page, err := s.adminUserRepository.ListAdminUsers(ctx, principal, limit, cursor, s.now().UTC())
	if err != nil {
		return AdminUserPage{}, err
	}
	if page.Items == nil {
		page.Items = []AdminUserSummary{}
	}
	return page, nil
}

func (s *Service) ListAdminAuditEvents(
	ctx context.Context,
	principal AdminMutationPrincipal,
	limit int,
	cursor string,
) (AdminAuditPage, error) {
	if s.adminAuditRepository == nil {
		return AdminAuditPage{}, ErrForbidden
	}
	if !validAdminMutationPrincipal(principal) || limit < 1 || limit > 100 ||
		!validAdminAuditCursor(cursor) {
		return AdminAuditPage{}, ErrInvalidInput
	}
	page, err := s.adminAuditRepository.ListAdminAuditEvents(
		ctx, principal, limit, cursor, s.now().UTC(),
	)
	if err != nil {
		return AdminAuditPage{}, err
	}
	if page.Items == nil {
		page.Items = []AdminAuditEvent{}
	}
	return page, nil
}

func (s *Service) ListAdminDevices(
	ctx context.Context,
	principal AdminMutationPrincipal,
	limit int,
	cursor string,
) (AdminDevicePage, error) {
	if s.adminDeviceRepository == nil {
		return AdminDevicePage{}, ErrForbidden
	}
	if !validAdminMutationPrincipal(principal) || limit < 1 || limit > 100 ||
		!ValidAdminDeviceCursor(cursor) {
		return AdminDevicePage{}, ErrInvalidInput
	}
	page, err := s.adminDeviceRepository.ListAdminDevices(
		ctx, principal, limit, cursor, s.now().UTC(),
	)
	if err != nil {
		return AdminDevicePage{}, err
	}
	if page.Items == nil {
		page.Items = []AdminDeviceSummary{}
	}
	return page, nil
}

func ValidAdminDeviceCursor(cursor string) bool {
	if cursor == "" {
		return true
	}
	decoded, err := hex.DecodeString(cursor)
	return err == nil && len(decoded) == sha256.Size && hex.EncodeToString(decoded) == cursor
}

func validAdminAuditCursor(cursor string) bool {
	if cursor == "" {
		return true
	}
	id, err := strconv.ParseInt(cursor, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == cursor
}

func (s *Service) ChangeAdminUserStatus(
	ctx context.Context,
	principal AdminMutationPrincipal,
	targetUserID, nextStatus, reason, requestID string,
) error {
	if s.adminUserRepository == nil {
		return ErrForbidden
	}
	if !validAdminMutationPrincipal(principal) || !validUUID(targetUserID) ||
		targetUserID == principal.UserID ||
		(nextStatus != "active" && nextStatus != "suspended") ||
		!validAdminReason(reason) || !validRequestID(requestID) {
		return ErrInvalidInput
	}
	return s.adminUserRepository.ChangeAdminUserStatus(
		ctx, principal, targetUserID, nextStatus, strings.TrimSpace(reason), requestID, s.now().UTC(),
	)
}

// TransferAdminOwner requires a target Admin to reauthenticate with their own
// password and fresh TOTP. The repository consumes that TOTP step and performs
// the two role changes, session revocations, and audit insert atomically.
func (s *Service) TransferAdminOwner(
	ctx context.Context,
	principal AdminMutationPrincipal,
	targetUserID, targetPassword, targetMFACode, reason, requestID string,
) (User, error) {
	if s.adminMutationRepository == nil || s.elevationRepository == nil || s.adminRepository == nil {
		return User{}, ErrMFAChallengeUnavailable
	}
	if !validAdminMutationPrincipal(principal) || !validUUID(targetUserID) ||
		targetUserID == principal.UserID || targetPassword == "" ||
		utf8.RuneCountInString(targetPassword) > 128 || !validAdminReason(reason) ||
		!validRequestID(requestID) {
		return User{}, ErrInvalidInput
	}
	credentials, err := s.elevationRepository.GetCredentialsByID(ctx, targetUserID)
	if errors.Is(err, ErrNotFound) {
		_, _ = s.verifyPassword(ctx, dummyPasswordHash, targetPassword)
		return User{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, err
	}
	if credentials.Status != "active" || credentials.Role != RoleAdmin {
		return User{}, ErrConflict
	}
	passwordMatches, err := s.verifyPassword(ctx, credentials.PasswordHash, targetPassword)
	if err != nil || !passwordMatches {
		return User{}, ErrInvalidCredentials
	}
	ciphertext, lastUsedStep, err := s.adminRepository.GetMFASecret(ctx, targetUserID)
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrForbidden
	}
	if err != nil {
		return User{}, err
	}
	if len(s.mfaKey) != 32 {
		clear(ciphertext)
		return User{}, ErrMFAChallengeUnavailable
	}
	secret, err := DecryptMFASecret(s.mfaKey, targetUserID, ciphertext)
	clear(ciphertext)
	if err != nil {
		return User{}, ErrMFAChallengeUnavailable
	}
	defer clear(secret)
	now := s.now().UTC()
	step, valid := VerifyTOTP(secret, targetMFACode, now)
	if !valid || step <= lastUsedStep || !TOTPStepWithinWindow(step, now) {
		return User{}, ErrInvalidCredentials
	}
	return s.adminMutationRepository.TransferAdminOwner(
		ctx, principal, targetUserID, step, strings.TrimSpace(reason), requestID, now,
	)
}

func validAdminMutationPrincipal(principal AdminMutationPrincipal) bool {
	if principal.UserID == "" || !validUUID(principal.UserID) {
		return false
	}
	consoleSession := principal.SessionID != "" && principal.ElevationID == "" && validUUID(principal.InstanceID)
	appElevation := principal.SessionID != "" && principal.ElevationID != "" && validUUID(principal.InstanceID)
	return consoleSession || appElevation
}

func validAdminReason(reason string) bool {
	trimmed := strings.TrimSpace(reason)
	if !utf8.ValidString(trimmed) || utf8.RuneCountInString(trimmed) < 5 ||
		utf8.RuneCountInString(trimmed) > 250 {
		return false
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validRequestID(requestID string) bool {
	if requestID == "" || len(requestID) > 128 {
		return false
	}
	for _, r := range requestID {
		if r < 0x21 || r > 0x7e {
			return false
		}
	}
	return true
}

func (s *Service) Logout(ctx context.Context, principal Principal) error {
	if principal.SessionID == "" || principal.UserID == "" {
		return ErrUnauthenticated
	}
	return s.repository.RevokeSession(ctx, principal.SessionID, principal.UserID, s.now().UTC())
}

func (s *Service) CleanupExpiredSessions(ctx context.Context) error {
	return s.repository.CleanupExpiredSessions(ctx, s.now().UTC())
}

func (s *Service) registrationAllowed(mode, inviteCode string) bool {
	switch mode {
	case RegistrationOpen:
		return true
	case RegistrationInviteOnly:
		configured := s.config.RegistrationInviteCode
		if configured == "" {
			return false
		}
		providedHash := sha256.Sum256([]byte(inviteCode))
		configuredHash := sha256.Sum256([]byte(configured))
		return subtle.ConstantTimeCompare(providedHash[:], configuredHash[:]) == 1
	default:
		return false
	}
}

func (s *Service) hashPassword(ctx context.Context, password string) (string, error) {
	select {
	case s.hashSlots <- struct{}{}:
		defer func() { <-s.hashSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return HashPassword(password)
}

func (s *Service) verifyPassword(ctx context.Context, encoded, password string) (bool, error) {
	select {
	case s.hashSlots <- struct{}{}:
		defer func() { <-s.hashSlots }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return VerifyPassword(encoded, password)
}

func normalizeEmail(raw string) (string, error) {
	email := strings.TrimSpace(raw)
	if email == "" || len(email) > 254 {
		return "", ErrInvalidInput
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || strings.ContainsAny(email, "\r\n\t ") {
		return "", ErrInvalidInput
	}
	return strings.ToLower(email), nil
}

func NormalizeEmail(raw string) (string, error) {
	return normalizeEmail(raw)
}

func validPassword(password string) bool {
	length := utf8.RuneCountInString(password)
	return utf8.ValidString(password) && length >= 12 && length <= 128
}

func ValidPassword(password string) bool {
	return validPassword(password)
}

func validDisplayName(displayName string) bool {
	trimmed := strings.TrimSpace(displayName)
	if !utf8.ValidString(trimmed) {
		return false
	}
	for _, character := range trimmed {
		if unicode.IsControl(character) {
			return false
		}
	}
	length := utf8.RuneCountInString(trimmed)
	return length >= 1 && length <= 80
}

func ValidDisplayName(displayName string) bool {
	return validDisplayName(displayName)
}

func newTokenPair() (TokenPair, string, string, error) {
	accessToken, err := newOpaqueToken()
	if err != nil {
		return TokenPair{}, "", "", err
	}
	refreshToken, err := newOpaqueToken()
	if err != nil {
		return TokenPair{}, "", "", err
	}
	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(AccessTokenTTL.Seconds()),
	}, tokenHash(accessToken), tokenHash(refreshToken), nil
}

func newOpaqueToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", errors.New("token generation unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func validToken(token string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(raw) == 32 && base64.RawURLEncoding.EncodeToString(raw) == token
}

func tokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}
