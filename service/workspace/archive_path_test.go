package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/internal/testfs"
	"github.com/AlexGalhardo/stuarty/service/pathguard"
)

func archivePathCode(d Dir, path string, use ArchiveUse) string {
	_, err := d.ArchivePath(path, use)
	if err == nil {
		return ""
	}

	if pe, ok := errors.AsType[*pathguard.Error](err); ok {
		return pe.Code
	}

	return err.Error()
}

func TestArchivePathAcceptsAPlainFileOutsideTheWorkspace(t *testing.T) {
	t.Parallel()

	d := newDir(t)
	out := t.TempDir()
	writeFile(t, out, "have.ZIP", "x")

	for path, use := range map[string]ArchiveUse{
		filepath.Join(out, "new.zip"):               ArchiveWrite,
		filepath.Join(out, "not", "yet", "new.zip"): ArchiveWrite,
		filepath.Join(out, "have.ZIP"):              ArchiveRead,
		string(d) + "-beside.zip":                   ArchiveWrite,
	} {
		if code := archivePathCode(d, path, use); code != "" {
			t.Errorf("%s: %s", path, code)
		}
	}

	if code := archivePathCode(d, filepath.Join(out, "missing.zip"), ArchiveRead); code != pathguard.CodeFileNotFound {
		t.Errorf("a missing source = %q", code)
	}
}

func TestSecurity_ArchivePathRefusesTheWorkspaceHoweverItIsSpelled(t *testing.T) {
	t.Parallel()

	d := newDir(t)
	outside := t.TempDir()
	testfs.LinkDir(t, filepath.Join(outside, "direct"), string(d))
	testfs.LinkDir(t, filepath.Join(outside, "deep"), d.Path("exports"))

	paths := map[string]string{
		"at the root":              d.Path("b.zip"),
		"in a folder of it":        d.Path("exports", "b.zip"),
		"in a folder not made yet": d.Path("exports", "new", "b.zip"),
		"doubled separators":       string(d) + strings.Repeat(string(filepath.Separator), 2) + "b.zip",
		"through a link":           filepath.Join(outside, "direct", "b.zip"),
		"through a link to a part": filepath.Join(outside, "deep", "sub", "b.zip"),
	}

	upper := strings.ToUpper(string(d))
	if _, err := os.Stat(upper); err == nil {
		paths["in another case"] = filepath.Join(upper, "EXPORTS", "b.zip")
	}

	for name, path := range paths {
		// The workspace may be named with a separator at its end too.
		for _, ws := range []Dir{d, d + Dir(filepath.Separator)} {
			if code := archivePathCode(ws, path, ArchiveWrite); code != pathguard.CodePathNotAllowed {
				t.Errorf("%s: %s in %s = %q", name, path, ws, code)
			}
		}
	}

	writeFile(t, d.Path("exports"), "in.zip", "x")

	if code := archivePathCode(d, d.Path("exports", "in.zip"), ArchiveRead); code != pathguard.CodePathNotAllowed {
		t.Errorf("a source inside the workspace = %q", code)
	}
}

func TestSecurity_ArchivePathRefusesLinksFoldersAndOtherNames(t *testing.T) {
	t.Parallel()

	d := newDir(t)
	out := t.TempDir()
	writeFile(t, out, "real.zip", "x")

	if err := os.Mkdir(filepath.Join(out, "folder.zip"), 0o700); err != nil {
		t.Fatal(err)
	}

	testfs.LinkDir(t, filepath.Join(out, "link.zip"), t.TempDir())

	paths := []string{
		"", "relative.zip", filepath.Join(out, "real.txt"),
		filepath.Join(out, "folder.zip"), filepath.Join(out, "link.zip"),
	}

	if err := os.Symlink(filepath.Join(out, "real.zip"), filepath.Join(out, "file-link.zip")); err == nil {
		paths = append(paths, filepath.Join(out, "file-link.zip"))
	}

	if runtime.GOOS == "windows" {
		paths = append(paths, `\\server\share\b.zip`, `//server/share/b.zip`, `\\?\C:\b.zip`, `\\.\C:\b.zip`, `C:b.zip`)
	}

	for _, path := range paths {
		for _, use := range []ArchiveUse{ArchiveWrite, ArchiveRead} {
			if code := archivePathCode(d, path, use); code != pathguard.CodePathNotAllowed {
				t.Errorf("%q (use %d) = %q", path, use, code)
			}
		}
	}
}
