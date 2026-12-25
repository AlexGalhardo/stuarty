package account

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP requires HMAC-SHA1 for authenticator app compatibility.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// TOTPSecretBytes is the RFC 4226 / RFC 6238 160-bit secret size.
	TOTPSecretBytes = 20
	// TOTPPeriodSeconds is the standard 30-second time step.
	TOTPPeriodSeconds = 30
	// TOTPDigits is the standard 6-digit authenticator code length.
	TOTPDigits = 6
	// TOTPIssuer names the application in authenticator apps.
	TOTPIssuer = "Stuarty"
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// ErrInvalidTOTPSecret reports a malformed Base32 TOTP secret.
var ErrInvalidTOTPSecret = errors.New("account: invalid TOTP secret")

// GenerateTOTPSecret returns a cryptographically random 160-bit Base32 secret (no padding).
func GenerateTOTPSecret() (string, error) {
	raw := make([]byte, TOTPSecretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	return base32NoPad.EncodeToString(raw), nil
}

// OTPAuthURI builds the standard otpauth://totp URI scanned by authenticator apps.
func OTPAuthURI(issuer, username, secret string) string {
	if issuer == "" {
		issuer = TOTPIssuer
	}

	label := url.PathEscape(issuer + ":" + username)
	q := url.Values{}
	q.Set("secret", strings.ToUpper(strings.TrimSpace(secret)))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")

	return "otpauth://totp/" + label + "?" + q.Encode()
}

// TOTPCode computes the 6-digit RFC 6238 TOTP code for secret at timestamp at.
func TOTPCode(secret string, at time.Time) (string, error) {
	return totpAtStep(secret, at.Unix()/TOTPPeriodSeconds)
}

func totpAtStep(secret string, step int64) (string, error) {
	clean := strings.ToUpper(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}

		return r
	}, secret))
	if clean == "" {
		return "", ErrInvalidTOTPSecret
	}

	key, err := base32NoPad.DecodeString(strings.TrimRight(clean, "="))
	if err != nil || len(key) == 0 {
		return "", ErrInvalidTOTPSecret
	}

	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step)) //nolint:gosec // step is Unix time / 30 >= 0.

	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(counter[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])

	return fmt.Sprintf("%06d", code%1_000_000), nil
}

// VerifyTOTPStep checks a 6-digit code against secret across the current 30-second window and ±1 adjacent step,
// returning the matched 30-second counter step and true on match, or (0, false) otherwise.
func VerifyTOTPStep(secret, code string, now time.Time) (int64, bool) {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}

		return -1
	}, code)
	if len(digits) != TOTPDigits {
		return 0, false
	}

	baseStep := now.Unix() / TOTPPeriodSeconds

	var (
		matched     int
		matchedStep int64
	)

	for _, delta := range []int64{-1, 0, 1} {
		candidate := baseStep + delta
		if candidate < 0 {
			continue
		}

		expected, err := totpAtStep(secret, candidate)
		if err != nil {
			return 0, false
		}

		if subtle.ConstantTimeCompare([]byte(digits), []byte(expected)) == 1 {
			matched = 1
			matchedStep = candidate
		}
	}

	if matched == 1 {
		return matchedStep, true
	}

	return 0, false
}

// VerifyTOTP checks a 6-digit code against secret across the current 30-second window and ±1 adjacent step.
func VerifyTOTP(secret, code string, at time.Time) bool {
	_, ok := VerifyTOTPStep(secret, code, at)

	return ok
}
