package account

import (
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
)

// BackupCodes is how many codes an account is given at a time.
const BackupCodes = 5

const (
	// backupCodeLength is 20 characters of Crockford base32: 100 bits, too many to guess offline, so the key of a
	// code needs no Argon2id.
	backupCodeLength = 20
	labelBackupCode  = "stuarty-account-backup-code-v1"
	aadBackupCode    = "data-by-backup-code"
	// codesVersion starts the column key_by_recovery of an account with backup codes. The column of an older
	// account holds the one wrapping by its recovery key, of exactly wrappedSize bytes; 1+n*wrappedSize never is.
	codesVersion = 2
	wrappedSize  = NonceSize + KeySize + 16
)

// ErrWrongBackupCode is a backup code (or the recovery key of an older account) that does not open the account.
var ErrWrongBackupCode = errors.New("account: the backup code is not right")

// FormatBackupCode groups a code of 20 characters as XXXXX-XXXXX-XXXXX-XXXXX.
func FormatBackupCode(code string) string {
	groups := make([]string, 0, len(code)/5)
	for i := 0; i < len(code); i += 5 {
		groups = append(groups, code[i:min(i+5, len(code))])
	}

	return strings.Join(groups, "-")
}

// parseBackupCode reads what a person typed or pasted, folded as ParseRecoveryKey folds it.
func parseBackupCode(text string) (string, bool) {
	code := foldCrockford(text)
	if len(code) != backupCodeLength || strings.Trim(code, recoveryAlphabet) != "" {
		return "", false
	}

	return code, true
}

func foldCrockford(text string) string {
	var clean strings.Builder

	for _, r := range strings.ToUpper(text) {
		switch r {
		case '-', ' ', '\t', '\r', '\n':
			continue
		case 'I', 'L':
			r = '1'
		case 'O':
			r = '0'
		}

		clean.WriteRune(r)
	}

	return clean.String()
}

func backupKEK(code string) ([]byte, error) {
	return hkdf.Key(sha256.New, []byte(code), nil, labelBackupCode, KeySize)
}

// newBackupCodes makes a new set of codes, each wrapping the data key, and returns the column and the codes to
// show once.
func newBackupCodes(dataKey []byte) (column []byte, codes []string, err error) {
	column = []byte{codesVersion}

	for range BackupCodes {
		raw, err := random(backupCodeLength)
		if err != nil {
			return nil, nil, err
		}

		// The alphabet has 32 characters, so the low five bits of a random byte pick one of them evenly.
		for i := range raw {
			raw[i] = recoveryAlphabet[raw[i]&31]
		}

		code := string(raw)
		wipe(raw)

		kek, err := backupKEK(code)
		if err != nil {
			return nil, nil, err
		}

		wrapped, err := wrap(kek, wrapAAD(aadBackupCode), dataKey)
		wipe(kek)

		if err != nil {
			return nil, nil, err
		}

		column = append(column, wrapped...)
		codes = append(codes, FormatBackupCode(code))
	}

	return column, codes, nil
}

// BackupCodesLeft is how many unused codes the account has; 0 for an older account that still has its recovery key.
func BackupCodesLeft(rec Record) int {
	column := rec.KeyByRecovery
	if len(column) == 0 || column[0] != codesVersion || (len(column)-1)%wrappedSize != 0 {
		return 0
	}

	return (len(column) - 1) / wrappedSize
}

// OpenWithBackupCode unwraps the keys with a backup code and returns the record with that code spent. An older
// account is opened by its recovery key, which stays valid until the person makes backup codes.
func OpenWithBackupCode(rec Record, text string) (Keys, Record, error) {
	if len(rec.KeyByRecovery) == wrappedSize {
		keys, err := openWithRecoveryKey(rec, text)

		return keys, rec, err
	}

	code, ok := parseBackupCode(text)
	if !ok {
		return Keys{}, rec, ErrWrongBackupCode
	}

	kek, err := backupKEK(code)
	if err != nil {
		return Keys{}, rec, err
	}

	defer wipe(kek)

	for i := range BackupCodesLeft(rec) {
		start := 1 + i*wrappedSize

		data, err := unwrap(kek, wrapAAD(aadBackupCode), rec.KeyByRecovery[start:start+wrappedSize])
		if err != nil {
			continue
		}

		keys, err := openVault(rec, data)
		if err != nil {
			return Keys{}, rec, err
		}

		rec.KeyByRecovery = slices.Delete(slices.Clone(rec.KeyByRecovery), start, start+wrappedSize)

		return keys, rec, nil
	}

	return Keys{}, rec, ErrWrongBackupCode
}
