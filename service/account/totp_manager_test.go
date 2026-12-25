package account

import (
	"context"
	"errors"
	"testing"
	"time"

	rules "github.com/AlexGalhardo/stuarty/core/account"
)

func TestManagerTOTPLifecycle(t *testing.T) {
	t.Parallel()

	now := time.Unix(1_760_000_000, 0)
	store := &memStore{}
	m := NewManager(Options{
		Store:  store,
		Now:    func() time.Time { return now },
		Params: fastParams,
	})

	ctx := context.Background()

	codes, err := m.Create(ctx, rules.Input{
		Username:     "alex",
		Email:        "alex@example.com",
		Password:     "Secret-2026!",
		Confirmation: "Secret-2026!",
	}, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := m.Login(ctx, "alex", "Secret-2026!"); err != nil {
		t.Fatalf("Login before TOTP: %v", err)
	}

	secret, uri, err := m.SetupTOTP()
	if err != nil {
		t.Fatalf("SetupTOTP: %v", err)
	}

	if secret == "" || uri == "" {
		t.Fatalf("expected non-empty secret and uri")
	}

	if err := m.EnableTOTP(ctx, "000000"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("EnableTOTP(wrong) = %v, want ErrInvalidTOTP", err)
	}

	code, err := rules.TOTPCode(secret, now)
	if err != nil {
		t.Fatalf("TOTPCode: %v", err)
	}

	if err := m.EnableTOTP(ctx, code); err != nil {
		t.Fatalf("EnableTOTP: %v", err)
	}

	if !m.TOTPEnabled() {
		t.Fatalf("TOTPEnabled = false, want true")
	}

	m.Lock()

	// Password alone now asks for TOTP without unlocking.
	if err := m.Login(ctx, "alex", "Secret-2026!"); !errors.Is(err, ErrTOTPRequired) {
		t.Fatalf("Login without code = %v, want ErrTOTPRequired", err)
	}

	if m.State() != StateLocked {
		t.Fatalf("state = %s, want locked", m.State())
	}

	// Wrong code stays locked.
	if err := m.LoginWithTOTP(ctx, "alex", "Secret-2026!", "999999"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("LoginWithTOTP(wrong) = %v, want ErrInvalidTOTP", err)
	}

	// Valid code unlocks.
	if err := m.LoginWithTOTP(ctx, "alex", "Secret-2026!", code); err != nil {
		t.Fatalf("LoginWithTOTP(valid): %v", err)
	}

	if m.State() != StateUnlocked {
		t.Fatalf("state = %s, want unlocked", m.State())
	}

	// Disable TOTP with password.
	if err := m.DisableTOTP(ctx, "Secret-2026!"); err != nil {
		t.Fatalf("DisableTOTP: %v", err)
	}

	if m.TOTPEnabled() {
		t.Fatalf("TOTPEnabled = true after disable, want false")
	}

	// Re-enable and confirm Recover clears TOTP.
	secret2, _, err := m.SetupTOTP()
	if err != nil {
		t.Fatalf("SetupTOTP #2: %v", err)
	}

	code2, err := rules.TOTPCode(secret2, now)
	if err != nil {
		t.Fatalf("TOTPCode #2: %v", err)
	}

	if err := m.EnableTOTP(ctx, code2); err != nil {
		t.Fatalf("EnableTOTP #2: %v", err)
	}

	m.Lock()

	if err := m.Recover(ctx, codes[0], "Recovered-2026!", "Recovered-2026!"); err != nil {
		t.Fatalf("Recover: %v", err)
	}

	if m.TOTPEnabled() {
		t.Fatalf("TOTPEnabled = true after Recover, want false")
	}
}
