package bootstrap

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"time"

	"example.com/orbit/backend/internal/auth"
)

const (
	challengeTTL      = 10 * time.Minute
	challengeMaxTries = 5
	createWindow      = time.Minute
	maxCreateAttempts = 5
)

var (
	ErrDisabled         = errors.New("bootstrap unavailable")
	ErrInvalidInput     = errors.New("invalid bootstrap input")
	ErrInvalidToken     = errors.New("invalid bootstrap token")
	ErrInvalidChallenge = errors.New("invalid bootstrap challenge")
	ErrRateLimited      = errors.New("bootstrap rate limited")
)

const (
	StateSetupRequired = "setup_required"
	StateInitialized   = "initialized"
)

type OwnerRepository interface {
	OwnerInitialized(context.Context) (bool, error)
	InitializeOwner(
		context.Context,
		string,
		string,
		string,
		[]byte,
		[]byte,
		int64,
		time.Time,
	) (auth.User, error)
}

type Status struct {
	State string `json:"state"`
}

type ChallengeInput struct {
	Username             string
	DisplayName          string
	Password             string
	PasswordConfirmation string
}

type Challenge struct {
	Token           string    `json:"challenge_token"`
	ProvisioningURI string    `json:"provisioning_uri"`
	ExpiresAt       time.Time `json:"expires_at"`
}

type challengeRecord struct {
	tokenHash    [32]byte
	username     string
	displayName  string
	passwordHash string
	totpSecret   []byte
	expiresAt    time.Time
	attempts     int
}

type Service struct {
	repository    OwnerRepository
	encryptionKey []byte
	tokenHash     [32]byte
	enabled       bool
	now           func() time.Time

	mu             sync.Mutex
	challenge      *challengeRecord
	createWindowAt time.Time
	createAttempts int
}

func NewService(repository OwnerRepository, encryptionKey []byte, bootstrapToken string) *Service {
	key := append([]byte(nil), encryptionKey...)
	tokenHash := sha256.Sum256([]byte(bootstrapToken))
	return &Service{
		repository:    repository,
		encryptionKey: key,
		tokenHash:     tokenHash,
		enabled:       len(key) == 32 && bootstrapToken != "",
		now:           time.Now,
	}
}

func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.encryptionKey)
	clear(s.tokenHash[:])
	s.clearChallengeLocked()
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	if s.repository == nil {
		return Status{}, errors.New("bootstrap repository unavailable")
	}
	initialized, err := s.repository.OwnerInitialized(ctx)
	if err != nil {
		return Status{}, errors.New("bootstrap state unavailable")
	}
	if initialized {
		return Status{State: StateInitialized}, nil
	}
	return Status{State: StateSetupRequired}, nil
}

func (s *Service) CreateChallenge(ctx context.Context, token string, input ChallengeInput) (Challenge, error) {
	if !s.enabled {
		return Challenge{}, ErrDisabled
	}
	if !s.validToken(token) {
		return Challenge{}, ErrInvalidToken
	}
	initialized, err := s.repository.OwnerInitialized(ctx)
	if err != nil {
		return Challenge{}, errors.New("bootstrap state unavailable")
	}
	if initialized {
		return Challenge{}, auth.ErrOwnerAlreadyInitialized
	}
	username, err := auth.NormalizeNewUsername(input.Username)
	if err != nil || !auth.ValidDisplayName(input.DisplayName) ||
		!auth.ValidPassword(input.Password) ||
		input.Password != input.PasswordConfirmation {
		return Challenge{}, ErrInvalidInput
	}
	passwordHash, err := auth.HashPassword(input.Password)
	if err != nil {
		return Challenge{}, err
	}
	totpSecret, err := auth.GenerateTOTPSecret()
	if err != nil {
		return Challenge{}, err
	}
	provisioningURI, err := auth.TOTPProvisioningURI(username, totpSecret)
	if err != nil {
		clear(totpSecret)
		return Challenge{}, err
	}
	challengeToken, err := randomToken()
	if err != nil {
		clear(totpSecret)
		return Challenge{}, err
	}
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.createWindowAt.IsZero() || now.Sub(s.createWindowAt) >= createWindow {
		s.createWindowAt = now
		s.createAttempts = 0
	}
	if s.createAttempts >= maxCreateAttempts {
		clear(totpSecret)
		return Challenge{}, ErrRateLimited
	}
	s.createAttempts++
	s.clearChallengeLocked()
	hash := sha256.Sum256([]byte(challengeToken))
	s.challenge = &challengeRecord{
		tokenHash:    hash,
		username:     username,
		displayName:  strings.TrimSpace(input.DisplayName),
		passwordHash: passwordHash,
		totpSecret:   totpSecret,
		expiresAt:    now.Add(challengeTTL),
	}
	return Challenge{
		Token:           challengeToken,
		ProvisioningURI: provisioningURI,
		ExpiresAt:       now.Add(challengeTTL),
	}, nil
}

func (s *Service) Complete(ctx context.Context, bootstrapToken, challengeToken, code string) error {
	if !s.enabled || !s.validToken(bootstrapToken) {
		return ErrInvalidToken
	}
	if len(code) != 6 {
		return ErrInvalidChallenge
	}
	now := s.now().UTC()
	s.mu.Lock()
	if s.challenge == nil || now.After(s.challenge.expiresAt) {
		s.clearChallengeLocked()
		s.mu.Unlock()
		return ErrInvalidChallenge
	}
	challengeHash := sha256.Sum256([]byte(challengeToken))
	if subtle.ConstantTimeCompare(challengeHash[:], s.challenge.tokenHash[:]) != 1 {
		s.mu.Unlock()
		return ErrInvalidChallenge
	}
	step, valid := auth.VerifyTOTP(s.challenge.totpSecret, code, now)
	if !valid {
		s.challenge.attempts++
		if s.challenge.attempts >= challengeMaxTries {
			s.clearChallengeLocked()
		}
		s.mu.Unlock()
		return ErrInvalidChallenge
	}
	username := s.challenge.username
	displayName := s.challenge.displayName
	passwordHash := s.challenge.passwordHash
	totpSecret := append([]byte(nil), s.challenge.totpSecret...)
	s.clearChallengeLocked()
	s.mu.Unlock()

	_, err := s.repository.InitializeOwner(
		ctx,
		username,
		passwordHash,
		displayName,
		totpSecret,
		s.encryptionKey,
		step,
		now,
	)
	clear(totpSecret)
	if errors.Is(err, auth.ErrOwnerAlreadyInitialized) {
		return auth.ErrOwnerAlreadyInitialized
	}
	if err != nil {
		return errors.New("owner initialization failed")
	}
	return nil
}

func (s *Service) validToken(token string) bool {
	return token != "" && s.tokenHashMatches(token)
}

func (s *Service) tokenHashMatches(token string) bool {
	hash := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(hash[:], s.tokenHash[:]) == 1
}

func (s *Service) clearChallengeLocked() {
	if s.challenge == nil {
		return
	}
	clear(s.challenge.totpSecret)
	s.challenge = nil
}

func randomToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		clear(raw)
		return "", errors.New("bootstrap token unavailable")
	}
	defer clear(raw)
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
