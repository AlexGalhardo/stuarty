package account_test

import (
	"strings"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/account"
)

func TestTOTPGenerateVerifyAndSkew(t *testing.T) {
	t.Parallel()

	secret, err := account.GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}

	if len(secret) != 32 {
		t.Fatalf("secret length = %d, want 32", len(secret))
	}

	uri := account.OTPAuthURI("", "alex", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/Stuarty:alex?") || !strings.Contains(uri, "secret="+secret) {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}

	now := time.Unix(1_760_000_000, 0)

	code, err := account.TOTPCode(secret, now)
	if err != nil {
		t.Fatalf("TOTPCode: %v", err)
	}

	if !account.VerifyTOTP(secret, code, now) {
		t.Fatalf("VerifyTOTP rejected current code %s", code)
	}

	if !account.VerifyTOTP(secret, code[:3]+" "+code[3:], now.Add(30*time.Second)) {
		t.Fatalf("VerifyTOTP rejected ±1 step skew with spacing")
	}

	if account.VerifyTOTP(secret, code, now.Add(90*time.Second)) {
		t.Fatalf("VerifyTOTP accepted expired code (+90s)")
	}

	if account.VerifyTOTP(secret, "000000", now) && code != "000000" {
		t.Fatalf("VerifyTOTP accepted wrong code")
	}
}

func TestVerifyTOTPStepOffsetsAndInvalidCodes(t *testing.T) {
	t.Parallel()

	secret, err := account.GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}

	now := time.Unix(1_760_000_000, 0)
	baseStep := now.Unix() / account.TOTPPeriodSeconds

	for _, delta := range []int64{-1, 0, 1} {
		at := now.Add(time.Duration(delta) * account.TOTPPeriodSeconds * time.Second)

		code, err := account.TOTPCode(secret, at)
		if err != nil {
			t.Fatalf("TOTPCode(delta=%d): %v", delta, err)
		}

		step, ok := account.VerifyTOTPStep(secret, code, now)
		if !ok || step != baseStep+delta {
			t.Fatalf("VerifyTOTPStep(delta=%d) = (%d, %v), want (%d, true)", delta, step, ok, baseStep+delta)
		}
	}

	expiredCode, err := account.TOTPCode(secret, now.Add(-2*account.TOTPPeriodSeconds*time.Second))
	if err != nil {
		t.Fatalf("TOTPCode(expired): %v", err)
	}

	for _, tc := range []struct {
		name   string
		secret string
		code   string
	}{
		{name: "expired -2 step", secret: secret, code: expiredCode},
		{name: "too short", secret: secret, code: "12345"},
		{name: "empty code", secret: secret, code: ""},
		{name: "non-digits", secret: secret, code: "abcdef"},
		{name: "invalid secret", secret: "!!!", code: "123456"},
	} {
		step, ok := account.VerifyTOTPStep(tc.secret, tc.code, now)
		if ok || step != 0 {
			t.Errorf("%s: VerifyTOTPStep = (%d, %v), want (0, false)", tc.name, step, ok)
		}
	}
}
