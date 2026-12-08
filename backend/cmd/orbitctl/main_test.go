package main

import (
	"os"
	"testing"
)

func TestOwnerAndAdminCommandsRequireExactInteractiveSubcommand(t *testing.T) {
	input, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	getenvCalled := false
	getenv := func(string) string {
		getenvCalled = true
		return ""
	}
	for _, args := range [][]string{
		nil,
		{"owner"},
		{"owner", "init"},
		{"owner", "init", "password"},
		{"owner", "init", "--password=secret"},
		{"admin", "mfa", "enroll"},
		{"admin", "mfa", "enroll", "password"},
		{"admin", "mfa", "enroll", "--password=secret"},
		{"admin", "provision"},
		{"admin", "provision", "password"},
		{"admin", "provision", "--password=secret"},
		{"owner", "reset-password"},
		{"owner", "reset-password", "new-password"},
		{"owner", "reset-password", "--password=secret"},
		{"owner", "mfa"},
		{"owner", "mfa", "reset"},
		{"owner", "mfa", "reset", "123456"},
		{"owner", "mfa", "enroll"},
		{"user", "reset-password"},
	} {
		if code := runWith(args, input, output, getenv, output, output); code != 2 {
			t.Fatalf("arguments %q returned %d, want usage/non-interactive error", args, code)
		}
	}
	if getenvCalled {
		t.Fatal("invalid/non-interactive invocation read credentials from environment")
	}
}
