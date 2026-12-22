package account

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestSecurity_T103_ABackupCodeWorksOnce(t *testing.T) {
	ctx := context.Background()
	m, st, _, code := created(t)

	// Typed in lower case, with spaces in place of the dashes.
	typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	if err := m.Recover(ctx, typed, otherPass, otherPass); err != nil {
		t.Fatal(err)
	}

	m.Lock()

	if err := m.Recover(ctx, code, goodPassword, goodPassword); !errors.Is(err, ErrWrongBackupCode) {
		t.Fatalf("a spent code = %v, want ErrWrongBackupCode", err)
	}

	rec, err := st.Get(ctx)
	if err != nil || BackupCodesLeft(rec) != BackupCodes-1 {
		t.Fatalf("%d codes left, want %d (%v)", BackupCodesLeft(rec), BackupCodes-1, err)
	}
}

// VV-382: new codes are made with the password; the old ones stop opening the account, the password and the data
// stay as they are.
func TestNewBackupCodesReplaceTheOldOnes(t *testing.T) {
	m, st, _, first := created(t)
	ctx := context.Background()

	if _, err := m.NewBackupCodes(ctx, goodPassword); !errors.Is(err, ErrLocked) {
		t.Fatalf("while locked = %v, want ErrLocked", err)
	}

	if err := m.Login(ctx, "stuart", goodPassword); err != nil {
		t.Fatal(err)
	}

	before, err := st.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := m.NewBackupCodes(ctx, otherPass); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("with a wrong password = %v, want ErrWrongPassword", err)
	}

	codes, err := m.NewBackupCodes(ctx, goodPassword)
	if err != nil {
		t.Fatal(err)
	}

	rec, err := st.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := OpenWithBackupCode(rec, first); !errors.Is(err, ErrWrongBackupCode) {
		t.Errorf("an old code = %v, want ErrWrongBackupCode", err)
	}

	keys, _, err := OpenWithBackupCode(rec, codes[BackupCodes-1])
	if err != nil {
		t.Fatalf("a new code does not open: %v", err)
	}

	oldKeys, err := OpenWithPassword(before, goodPassword)
	if err != nil || !bytes.Equal(keys.Data, oldKeys.Data) || !bytes.Equal(keys.Vault, oldKeys.Vault) {
		t.Fatalf("the keys changed: %v", err)
	}
}

// An account made before the backup codes keeps opening with its recovery key, until codes are made.
func TestTheRecoveryKeyOfAnOlderAccountWorksUntilCodesAreMade(t *testing.T) {
	m, st, _, _ := created(t)
	ctx := context.Background()

	rec, err := st.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}

	keys, err := OpenWithPassword(rec, goodPassword)
	if err != nil {
		t.Fatal(err)
	}

	raw := bytes.Repeat([]byte{9}, KeySize)

	kek, err := recoveryKEK(raw)
	if err != nil {
		t.Fatal(err)
	}

	if rec.KeyByRecovery, err = wrap(kek, wrapAAD("data-by-recovery"), keys.Data); err != nil {
		t.Fatal(err)
	}

	if err := st.Update(ctx, rec); err != nil {
		t.Fatal(err)
	}

	old := FormatRecoveryKey(raw)

	if BackupCodesLeft(rec) != 0 {
		t.Fatal("a recovery key was counted as a backup code")
	}

	if err := m.Recover(ctx, old, otherPass, otherPass); err != nil {
		t.Fatalf("the recovery key of an older account = %v", err)
	}

	if _, err := m.NewBackupCodes(ctx, otherPass); err != nil {
		t.Fatal(err)
	}

	m.Lock()

	if err := m.Recover(ctx, old, goodPassword, goodPassword); !errors.Is(err, ErrWrongBackupCode) {
		t.Fatalf("the recovery key after codes were made = %v", err)
	}
}

func TestChangeUsername(t *testing.T) {
	ctx := context.Background()
	m, _, _, _ := created(t)

	if err := m.ChangeUsername(ctx, goodPassword, "newname"); !errors.Is(err, ErrLocked) {
		t.Fatalf("while locked = %v, want ErrLocked", err)
	}

	if err := m.Login(ctx, "stuart", goodPassword); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{"abc", strings.Repeat("a", 17), "New", "name1", "na me", "nome_"} {
		var ve *ValidationError
		if err := m.ChangeUsername(ctx, goodPassword, bad); !errors.As(err, &ve) {
			t.Errorf("%q = %v, want a validation error", bad, err)
		}
	}

	if err := m.ChangeUsername(ctx, otherPass, "newname"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("with a wrong password = %v", err)
	}

	if err := m.ChangeUsername(ctx, goodPassword, "newname"); err != nil || m.Username() != "newname" {
		t.Fatalf("rename = %v, username %q", err, m.Username())
	}

	m.Lock()

	if err := m.Login(ctx, "stuart", goodPassword); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("the old username = %v", err)
	}

	if err := m.Login(ctx, "newname", goodPassword); err != nil {
		t.Fatal(err)
	}
}
