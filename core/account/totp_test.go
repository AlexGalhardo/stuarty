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
