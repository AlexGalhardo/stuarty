package cli_test

import (
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
)

// workspaceFiles returns the sorted relative paths of persistent files in dir,
// skipping transient SQLite WAL sidecars (db.sqlite-wal, db.sqlite-shm) whose
// presence after an in-process command closes depends on whether SQLite could
// unlink them immediately on Windows under load.
func workspaceFiles(t *testing.T, dir string) []string {
	t.Helper()

	var files []string

	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return rerr
		}

		rel = filepath.ToSlash(rel)
		if rel == "db.sqlite-wal" || rel == "db.sqlite-shm" {
			return nil
		}

		files = append(files, rel)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	slices.Sort(files)

	return files
}

func missingFiles(before, after []string) []string {
	present := make(map[string]struct{}, len(after))
	for _, f := range after {
		present[f] = struct{}{}
	}

	var missing []string
	for _, f := range before {
		if _, ok := present[f]; !ok {
			missing = append(missing, f)
		}
	}

	return missing
}

func trashedInList(t *testing.T, listed map[string]any, asset string) bool {
	t.Helper()

	entries, _ := listed["assets"].([]any)

	for _, e := range entries {
		m, _ := e.(map[string]any)
		if m["asset_id"] == asset {
			return m["trashed"] == true
		}
	}

	t.Fatalf("%s is not in the list: %v", asset, listed)

	return false
}

// TestCLITrashNeverDeletes: media:trash then media:inspect shows the asset as
// trashed, media:restore brings it back, and no file leaves the workspace
// (RF-131).
func TestCLITrashNeverDeletes(t *testing.T) {
	s := newSession(t)

	project := str(
		t,
		s.ok(
			"",
			"project:create",
			"--name",
			"Trash",
			"--description",
			ctxDescription,
			"--specific",
			ctxSpecific,
			"--measurable",
			ctxMeasurable,
			"--achievable",
			ctxAchievable,
			"--relevant",
			ctxRelevant,
			"--time-bound",
			ctxTimeBound,
			"--due",
			ctxDue,
		),
		"project_id",
	)
	s.ok("", "item:add", "--project", project, "--kind", "timeline", "--title", "Trash")

	imported := s.ok("", "media:import", s.clip(), "--project", project)
	assets, _ := imported["assets"].([]any)

	if len(assets) != 1 {
		t.Fatalf("media:import: %v", imported)
	}

	first, _ := assets[0].(map[string]any)
	asset := str(t, first, "asset_id")

	before := workspaceFiles(t, s.home)

	if trashed := s.ok("", "media:trash", asset, "--project", project); trashed["state"] != "trashed" {
		t.Fatalf("media:trash: %v", trashed)
	}

	if after := workspaceFiles(t, s.home); !slices.Equal(before, after) {
		t.Errorf("workspace files changed during trash: missing=%v, before=%d, after=%d",
			missingFiles(before, after), len(before), len(after))
	}

	if !trashedInList(t, s.ok("", "media:list", "--project", project), asset) {
		t.Error("media:list does not show the asset as trashed")
	}

	if restored := s.ok("", "media:restore", asset, "--project", project); restored["state"] != "active" {
		t.Fatalf("media:restore: %v", restored)
	}

	if after := workspaceFiles(t, s.home); len(missingFiles(before, after)) > 0 {
		t.Errorf("files left the workspace after restore: missing=%v", missingFiles(before, after))
	}

	if trashedInList(t, s.ok("", "media:list", "--project", project), asset) {
		t.Error("the asset is still trashed after the restore")
	}

	code, missing := s.do("", "media:trash", "ast_0000000000", "--project", project)
	if code != 1 || missing["code"] != "E_NOT_FOUND" {
		t.Errorf("an unknown asset: exit %d, %v", code, missing)
	}
}
