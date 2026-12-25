package account

import (
	"errors"
	"runtime"
	"sync"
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

	ctx := t.Context()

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

	// Replaying the enrollment code in the same step is rejected (RFC 6238 §5.2).
	if err := m.LoginWithTOTP(ctx, "alex", "Secret-2026!", code); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("LoginWithTOTP(replayed enrollment code) = %v, want ErrInvalidTOTP", err)
	}

	// Wrong code stays locked.
	if err := m.LoginWithTOTP(ctx, "alex", "Secret-2026!", "999999"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("LoginWithTOTP(wrong) = %v, want ErrInvalidTOTP", err)
	}

	// Valid code from the next 30-second step unlocks.
	now = now.Add(30 * time.Second)

	nextCode, err := rules.TOTPCode(secret, now)
	if err != nil {
		t.Fatalf("TOTPCode(next): %v", err)
	}

	if err := m.LoginWithTOTP(ctx, "alex", "Secret-2026!", nextCode); err != nil {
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

func TestEnableTOTPThrottlesAfterFiveFailures(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	m, _, clk, _ := created(t)

	if err := m.Login(ctx, "stuart", goodPassword); err != nil {
		t.Fatalf("Login: %v", err)
	}

	secret, _, err := m.SetupTOTP()
	if err != nil {
		t.Fatalf("SetupTOTP: %v", err)
	}

	validCode, err := rules.TOTPCode(secret, clk.now())
	if err != nil {
		t.Fatalf("TOTPCode: %v", err)
	}

	wrongCode := "000000"
	if validCode == wrongCode {
		wrongCode = "111111"
	}

	for i := range maxFailures {
		if err := m.EnableTOTP(ctx, wrongCode); !errors.Is(err, ErrInvalidTOTP) {
			t.Fatalf("attempt %d: EnableTOTP = %v, want ErrInvalidTOTP", i+1, err)
		}
	}

	var rl *RateLimitedError
	if err := m.EnableTOTP(ctx, validCode); !errors.As(err, &rl) || rl.RetryAfter <= 0 {
		t.Fatalf("6th EnableTOTP = %v, want *RateLimitedError", err)
	}

	if m.TOTPEnabled() {
		t.Fatal("TOTPEnabled = true after rate-limited attempt")
	}

	clk.t = clk.t.Add(failureWindow)

	freshCode, err := rules.TOTPCode(secret, clk.now())
	if err != nil {
		t.Fatalf("TOTPCode after window: %v", err)
	}

	if err := m.EnableTOTP(ctx, freshCode); err != nil {
		t.Fatalf("EnableTOTP after failureWindow: %v", err)
	}
}

func TestEnableTOTPReturnsErrLockedWhenLockRacesBeforeKeyWrap(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	m, _, clk, _ := created(t)

	if err := m.Login(ctx, "stuart", goodPassword); err != nil {
		t.Fatalf("Login: %v", err)
	}

	secret, _, err := m.SetupTOTP()
	if err != nil {
		t.Fatalf("SetupTOTP: %v", err)
	}

	code, err := rules.TOTPCode(secret, clk.now())
	if err != nil {
		t.Fatalf("TOTPCode: %v", err)
	}

	// Hold m.derive so EnableTOTP passes m.Check() while unlocked, then Lock() wipes the keys
	// before EnableTOTP acquires m.mu.
	m.derive.Lock()

	errCh := make(chan error, 1)

	go func() {
		errCh <- m.EnableTOTP(ctx, code)
	}()

	for range 10 {
		runtime.Gosched()
	}

	time.Sleep(5 * time.Millisecond)
	m.Lock()
	m.derive.Unlock()

	if err := <-errCh; !errors.Is(err, ErrLocked) {
		t.Fatalf("EnableTOTP during racing Lock = %v, want ErrLocked", err)
	}

	if m.TOTPEnabled() {
		t.Fatal("TOTPEnabled = true after racing Lock")
	}

	// Also exercise concurrent Lock and EnableTOTP under the race detector.
	if err := m.Login(ctx, "stuart", goodPassword); err != nil {
		t.Fatalf("re-Login: %v", err)
	}

	secret2, _, err := m.SetupTOTP()
	if err != nil {
		t.Fatalf("SetupTOTP #2: %v", err)
	}

	code2, err := rules.TOTPCode(secret2, clk.now())
	if err != nil {
		t.Fatalf("TOTPCode #2: %v", err)
	}

	var wg sync.WaitGroup

	wg.Go(func() { m.Lock() })
	wg.Go(func() {
		if err := m.EnableTOTP(ctx, code2); err != nil && !errors.Is(err, ErrLocked) {
			t.Errorf("concurrent EnableTOTP = %v, want nil or ErrLocked", err)
		}
	})
	wg.Wait()
}

func TestLoginWithTOTPRejectsReplayWithinWindowAndAcceptsNextStep(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	m, _, clk, _ := created(t)

	if err := m.Login(ctx, "stuart", goodPassword); err != nil {
		t.Fatalf("Login: %v", err)
	}

	secret, _, err := m.SetupTOTP()
	if err != nil {
		t.Fatalf("SetupTOTP: %v", err)
	}

	enrollCode, err := rules.TOTPCode(secret, clk.now())
	if err != nil {
		t.Fatalf("TOTPCode(enroll): %v", err)
	}

	if err := m.EnableTOTP(ctx, enrollCode); err != nil {
		t.Fatalf("EnableTOTP: %v", err)
	}

	m.Lock()

	// Step +1 unlocks.
	clk.t = clk.t.Add(30 * time.Second)

	step1Code, err := rules.TOTPCode(secret, clk.now())
	if err != nil {
		t.Fatalf("TOTPCode(step1): %v", err)
	}

	if err := m.LoginWithTOTP(ctx, "stuart", goodPassword, step1Code); err != nil {
		t.Fatalf("LoginWithTOTP(step1): %v", err)
	}

	m.Lock()

	// Replaying step1Code immediately fails.
	if err := m.LoginWithTOTP(ctx, "stuart", goodPassword, step1Code); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("LoginWithTOTP(immediate replay) = %v, want ErrInvalidTOTP", err)
	}

	// Replaying step1Code 30s later (still valid as -1 skew in the 90s window) also fails.
	clk.t = clk.t.Add(30 * time.Second)

	if err := m.LoginWithTOTP(ctx, "stuart", goodPassword, step1Code); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("LoginWithTOTP(skew-window replay) = %v, want ErrInvalidTOTP", err)
	}

	// The fresh code for the new 30-second step succeeds.
	step2Code, err := rules.TOTPCode(secret, clk.now())
	if err != nil {
		t.Fatalf("TOTPCode(step2): %v", err)
	}

	if err := m.LoginWithTOTP(ctx, "stuart", goodPassword, step2Code); err != nil {
		t.Fatalf("LoginWithTOTP(step2): %v", err)
	}
}
