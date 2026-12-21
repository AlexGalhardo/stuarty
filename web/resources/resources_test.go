package resources

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestEmbeddedLangCatalogs(t *testing.T) {
	t.Setenv("APP_ENV", "production")

	if _, err := fs.Stat(Lang(), "en.json"); err != nil {
		t.Errorf("Lang() has no en.json: %v", err)
	}

	if _, err := fs.Stat(Lang(), "pt-BR.json"); err != nil {
		t.Errorf("Lang() has no pt-BR.json: %v", err)
	}
}

func TestDirectoryWinsOnlyOutsideProduction(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "resources", "lang"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "resources", "lang", "marker.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Chdir(dir)

	t.Setenv("APP_ENV", "development")

	if _, err := fs.Stat(Lang(), "marker.json"); err != nil {
		t.Errorf("development did not use the directory: %v", err)
	}

	t.Setenv("APP_ENV", "production")

	if _, err := fs.Stat(Lang(), "marker.json"); err == nil {
		t.Error("production used the directory instead of the embedded files")
	}
}
