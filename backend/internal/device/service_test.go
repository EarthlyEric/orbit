package device

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

func TestRegisterDeviceValidatesAndNormalizesPublicID(t *testing.T) {
	now := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	repository := &testRepository{}
	service := NewService(repository, func() time.Time { return now })
	principal := auth.Principal{
		SessionID: "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA",
		UserID:    "BBBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB",
	}
	got, err := service.Register(context.Background(), principal, RegisterInput{
		ID:       "CCCCCCCC-CCCC-4CCC-8CCC-CCCCCCCCCCCC",
		Name:     " Orbit Android ",
		Platform: "ANDROID",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "cccccccc-cccc-4ccc-8ccc-cccccccccccc" ||
		repository.registeredPrincipal.UserID != "BBBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB" ||
		!repository.registeredAt.Equal(now) {
		t.Fatalf("registration was not normalized/passed through: got=%+v repository=%+v", got, repository)
	}
}

func TestRegisterDeviceRejectsInvalidOrIncompleteInput(t *testing.T) {
	service := NewService(&testRepository{}, nil)
	principal := auth.Principal{
		SessionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		UserID:    "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
	}
	tests := []struct {
		name  string
		input RegisterInput
	}{
		{name: "invalid id", input: RegisterInput{ID: "not-a-uuid", Name: "Phone", Platform: "android"}},
		{name: "empty name", input: RegisterInput{ID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc", Name: " ", Platform: "android"}},
		{name: "non android platform", input: RegisterInput{ID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc", Name: "Phone", Platform: "ios"}},
		{name: "control character", input: RegisterInput{ID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc", Name: "Phone\nName", Platform: "android"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := service.Register(context.Background(), principal, test.input); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("error = %v, want invalid input", err)
			}
		})
	}
}

func TestDeviceOperationsRequireAuthenticatedPrincipal(t *testing.T) {
	service := NewService(&testRepository{}, nil)
	if _, err := service.List(context.Background(), auth.Principal{}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("list error = %v, want unauthenticated", err)
	}
}

func TestUpdateRequiresAtLeastOnePreference(t *testing.T) {
	service := NewService(&testRepository{}, nil)
	principal := auth.Principal{
		SessionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		UserID:    "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
	}
	id := "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	if _, err := service.Update(context.Background(), principal, id, UpdateInput{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("update error = %v, want invalid input", err)
	}
}

type testRepository struct {
	registeredPrincipal auth.Principal
	registeredAt        time.Time
}

func (r *testRepository) ListDevices(context.Context, string) ([]Device, error) {
	return nil, nil
}

func (r *testRepository) RegisterDevice(_ context.Context, principal auth.Principal, input RegisterInput, now time.Time) (Device, error) {
	r.registeredPrincipal = principal
	r.registeredAt = now
	return Device{ID: input.ID, Name: input.Name, Platform: input.Platform, Status: "active"}, nil
}

func (r *testRepository) UpdateDevice(_ context.Context, _ string, id string, _ UpdateInput, _ time.Time) (Device, error) {
	return Device{ID: id}, nil
}

func (r *testRepository) RevokeDevice(context.Context, string, string, time.Time) error {
	return nil
}
