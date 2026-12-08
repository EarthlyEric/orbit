package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory      = 19 * 1024
	argonIterations  = 2
	argonParallelism = 1
	argonSaltBytes   = 16
	argonKeyBytes    = 32
)

// HashPassword returns a bounded Argon2id PHC string. Password bytes are never
// persisted by this package.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", errors.New("password salt unavailable")
	}
	key := argon2.IDKey([]byte(password), salt, argonIterations, argonMemory, argonParallelism, argonKeyBytes)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory, argonIterations, argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword accepts only Argon2id PHC strings whose resource costs are
// bounded, including when a stored database value is malformed or corrupted.
func VerifyPassword(encoded, password string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false, errors.New("invalid password hash")
	}
	memory, iterations, parallelism, err := parseArgonParameters(parts[3])
	if err != nil || memory < 8*1024 || memory > 64*1024 || iterations < 1 || iterations > 4 || parallelism < 1 || parallelism > 4 {
		return false, errors.New("invalid password hash")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 16 || len(salt) > 32 {
		return false, errors.New("invalid password hash")
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) != argonKeyBytes {
		return false, errors.New("invalid password hash")
	}
	actual := argon2.IDKey([]byte(password), salt, uint32(iterations), uint32(memory), uint8(parallelism), uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

func parseArgonParameters(raw string) (memory, iterations, parallelism int, err error) {
	values := strings.Split(raw, ",")
	if len(values) != 3 {
		return 0, 0, 0, errors.New("invalid Argon2 parameters")
	}
	parsed := make(map[string]int, 3)
	for _, value := range values {
		key, text, ok := strings.Cut(value, "=")
		if !ok || (key != "m" && key != "t" && key != "p") {
			return 0, 0, 0, errors.New("invalid Argon2 parameter")
		}
		number, parseErr := strconv.Atoi(text)
		if parseErr != nil {
			return 0, 0, 0, errors.New("invalid Argon2 parameter")
		}
		if _, duplicate := parsed[key]; duplicate {
			return 0, 0, 0, errors.New("duplicate Argon2 parameter")
		}
		parsed[key] = number
	}
	if len(parsed) != 3 {
		return 0, 0, 0, errors.New("missing Argon2 parameter")
	}
	return parsed["m"], parsed["t"], parsed["p"], nil
}
