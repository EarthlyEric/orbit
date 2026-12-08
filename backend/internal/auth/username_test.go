package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNormalizeUsernameFormat(t *testing.T) {
	valid := map[string]string{
		"abc":                   "abc",
		"  Alice.Wu ":           "alice.wu",
		"user_01":               "user_01",
		"a-b":                   "a-b",
		strings.Repeat("a", 32): strings.Repeat("a", 32),
	}
	for input, want := range valid {
		got, err := normalizeUsername(input)
		if err != nil || got != want {
			t.Fatalf("normalizeUsername(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	invalid := []string{
		"", "ab", strings.Repeat("a", 33), "-abc", "abc-", ".abc", "abc_",
		"a..b", "a._b", "a--b", "has space", "name@example.invalid",
		"ålice", "аlice", // Latin å and Cyrillic а are rejected (ASCII only)
		"tab\tname", "new\nline",
	}
	for _, input := range invalid {
		if _, err := normalizeUsername(input); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("normalizeUsername(%q) accepted: %v", input, err)
		}
	}
}

func TestReservedUsernamesAreUnavailable(t *testing.T) {
	for _, name := range []string{"admin", "Owner", "ROOT", "orbit", "support", "anonymous"} {
		if _, err := normalizeNewUsername(name); !errors.Is(err, ErrUsernameUnavailable) {
			t.Fatalf("reserved %q: %v", name, err)
		}
	}
	if _, err := normalizeNewUsername("admin-alice"); err != nil {
		t.Fatalf("names containing a reserved word are allowed: %v", err)
	}
}

func TestRegisterRejectsReservedAndTakenUsernamesWithSameError(t *testing.T) {
	repository := newMemoryRepository()
	service := testService(repository)
	ctx := context.Background()
	if _, err := service.Register(ctx, "taken-name", "long synthetic password", "Taken", ""); err != nil {
		t.Fatal(err)
	}
	_, takenErr := service.Register(ctx, "Taken-Name", "long synthetic password", "Again", "")
	_, reservedErr := service.Register(ctx, "admin", "long synthetic password", "Reserved", "")
	if !errors.Is(takenErr, ErrUsernameUnavailable) || !errors.Is(reservedErr, ErrUsernameUnavailable) {
		t.Fatalf("taken=%v reserved=%v", takenErr, reservedErr)
	}
	if _, err := service.Register(ctx, "person@example.invalid", "long synthetic password", "Email", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("email registration must be rejected: %v", err)
	}
}

func TestLoginIdentifierAcceptsUsernameOrLegacyEmail(t *testing.T) {
	if got, err := normalizeLoginIdentifier(" Alice "); err != nil || got != "alice" {
		t.Fatalf("username login: %q %v", got, err)
	}
	if got, err := normalizeLoginIdentifier("Legacy@Example.invalid"); err != nil || got != "legacy@example.invalid" {
		t.Fatalf("legacy email login: %q %v", got, err)
	}
	if _, err := normalizeLoginIdentifier("a"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("short identifier accepted: %v", err)
	}
}

func TestChangeUsernameRequiresSessionPasswordAndSupport(t *testing.T) {
	repository := newMemoryRepository()
	service := testService(repository)
	ctx := context.Background()
	if _, err := service.ChangeUsername(ctx, Principal{}, "pw", "new-name"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("missing principal: %v", err)
	}
	principal := Principal{SessionID: "session", UserID: "user"}
	if _, err := service.ChangeUsername(ctx, principal, "pw", "new-name"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("repository without username support must fail closed: %v", err)
	}
}
