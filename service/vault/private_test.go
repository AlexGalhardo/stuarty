package vault

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/AlexGalhardo/stuarty/service/workspace"
)

func TestSecurity_VaultFileIsOwnerOnly(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "vault.json")
	key := filepath.Join(t.TempDir(), "master.key")

	if err := workspace.WritePrivate(key, []byte(FormatKey(bytes.Repeat([]byte{1}, KeySize)))); err != nil {
		t.Fatal(err)
	}

	if err := Open(path, FileProvider{Path: key}).Put("conn.one", []byte("secret")); err != nil {
		t.Fatal(err)
	}

	if err := workspace.CheckPrivateFile(path); err != nil {
		t.Error(err)
	}
}
