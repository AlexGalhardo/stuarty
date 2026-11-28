package migrations

import (
	"context"
	"slices"
	"testing"

	"github.com/AlexGalhardo/vukem/schema"
)

const videoAnalysisKindID = "20261128100000_artifacts_videoanalysis_kind"

// TestArtifactsVideoanalysisKindKeepsEveryArtifactAndTakesTheAnalysis: the rebuild keeps the artifacts a workspace
// has, accepts the new kind and still refuses an unknown one; Down drops only the analyses.
func TestArtifactsVideoanalysisKindKeepsEveryArtifactAndTakesTheAnalysis(t *testing.T) {
	db := openWith(t, before(videoAnalysisKindID))
	ctx := context.Background()

	execAll(
		t,
		db,
		`INSERT INTO assets (id, kind, size_bytes, original_name, created_ms, updated_ms) VALUES ('sha256:a', 'video', 1, 'a.mp4', 1, 1)`,
		`INSERT INTO artifacts (asset_hash, kind, profile, variant, ext, rel_path, size_bytes, sha256, created_ms)
 VALUES ('sha256:a', 'facetrack', 1, 'abc', 'json', 'artifacts/a/f.json', 10, 'aa', 1)`,
	)

	if ran := upTo(t, db, through(videoAnalysisKindID)); !slices.Equal(ran, []string{videoAnalysisKindID}) {
		t.Fatalf("ran %v", ran)
	}

	if n := count(t, db, `SELECT count(*) FROM artifacts WHERE kind = 'facetrack'`); n != 1 {
		t.Errorf("%d face tracks survived the rebuild, want 1", n)
	}

	execAll(
		t,
		db,
		`INSERT INTO artifacts (asset_hash, kind, profile, variant, ext, rel_path, size_bytes, sha256, created_ms)
 VALUES ('sha256:a', 'videoanalysis', 1, 'stabilize-15-0-2000', 'json', 'artifacts/a/v.json', 10, 'aa', 2)`,
	)

	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO artifacts (asset_hash, kind, profile, variant, ext, rel_path, size_bytes, sha256, created_ms)
 VALUES ('sha256:a', 'depth', 1, '', 'json', 'artifacts/a/d.json', 10, 'aa', 3)`,
	); err == nil {
		t.Error("an artifact of an unknown kind was accepted")
	}

	if err := m20261128100000ArtifactsVideoanalysisKind().Down(schema.New(ctx, db)); err != nil {
		t.Fatal(err)
	}

	if n := count(t, db, `SELECT count(*) FROM artifacts`); n != 1 {
		t.Errorf("%d artifacts after Down, want only the face track", n)
	}

	if err := m20261128100000ArtifactsVideoanalysisKind().Up(schema.New(ctx, db)); err != nil {
		t.Fatalf("Up after Down: %v", err)
	}
}
