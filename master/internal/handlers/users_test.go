package handlers

import (
	"strings"
	"testing"
)

func TestValidatePassword(t *testing.T) {
	if validatePassword("short") == nil {
		t.Error("short password accepted")
	}
	if err := validatePassword("long-enough-1"); err != nil {
		t.Errorf("good password rejected: %v", err)
	}
	if validatePassword(strings.Repeat("a", 73)) == nil {
		t.Error("password over bcrypt's 72-byte limit accepted")
	}
	// Ten characters, counted as characters rather than bytes
	if err := validatePassword("ééééééééé1"); err != nil {
		t.Errorf("10-character password rejected: %v", err)
	}
}

func TestNormalizeEmail(t *testing.T) {
	if got := normalizeEmail("  Admin@Example.COM "); got != "admin@example.com" {
		t.Fatalf("normalizeEmail = %q", got)
	}
}
