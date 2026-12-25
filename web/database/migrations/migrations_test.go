package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/internal/testfs"

	"github.com/AlexGalhardo/vukem/database"
	"github.com/AlexGalhardo/vukem/queue"
	"github.com/AlexGalhardo/vukem/schema"
)

func openMigrated(t *testing.T) *database.DB {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, "file:"+filepath.ToSlash(filepath.Join(testfs.TempDir(t), "db.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	qopts := queue.DatabaseOptions{Table: "queue_jobs", FailedTable: "queue_failed_jobs"}
	m, err := schema.NewMigrator(db, slices.Concat(queue.Migrations(qopts), All()))
	if err != nil {
		t.Fatal(err)
	}
	ran, err := m.Up(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 1+len(All()) {
		t.Fatalf("ran %d migrations, want %d", len(ran), 1+len(All()))
	}
	again, err := m.Up(ctx)
	if err != nil || len(again) != 0 {
		t.Fatalf("second Up = %v, %v; want nothing to migrate", again, err)
	}
	return db
}

// column is "name type notnull default pk" with - for no default.
func columns(t *testing.T, db *database.DB, table string) []string {
	t.Helper()
	rows, err := db.QueryContext(
		context.Background(),
		"SELECT name, type, \"notnull\", dflt_value, pk FROM pragma_table_info(?)",
		table,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var (
			name, typ string
			notNull   int
			dflt      sql.NullString
			pk        int
		)
		if err := rows.Scan(&name, &typ, &notNull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		d := "-"
		if dflt.Valid {
			d = dflt.String
		}
		out = append(out, fmt.Sprintf("%s %s %d %s %d", name, typ, notNull, d, pk))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTablesMatchSDD005Section5(t *testing.T) {
	db := openMigrated(t)

	want := map[string][]string{
		"projects": {
			"id TEXT 1 - 1", "name TEXT 1 - 0", "state TEXT 1 'active' 0", "created_ms INTEGER 1 - 0",
			"updated_ms INTEGER 1 - 0", "created_by TEXT 1 - 0", "owner_user_id TEXT 0 - 0",
			"trashed_ms INTEGER 0 - 0", "trashed_by TEXT 0 - 0", "description TEXT 1 '' 0", "goal_specific TEXT 1 '' 0",
			"goal_measurable TEXT 1 '' 0", "goal_achievable TEXT 1 '' 0", "goal_relevant TEXT 1 '' 0",
			"goal_time_bound TEXT 1 '' 0", "goal_due TEXT 1 '' 0", "kind TEXT 1 'undecided' 0",
			"skipped_steps TEXT 1 '' 0", "standalone INTEGER 1 0 0",
		},
		"project_items": {
			"id TEXT 1 - 1", "project_id TEXT 1 - 0", "kind TEXT 1 - 0", "title TEXT 1 - 0",
			"position INTEGER 1 - 0", "state TEXT 1 'active' 0", "ref TEXT 0 - 0", "body TEXT 1 '' 0",
			"format TEXT 0 - 0", "created_ms INTEGER 1 - 0", "updated_ms INTEGER 1 - 0", "created_by TEXT 1 - 0",
			"trashed_ms INTEGER 0 - 0", "text_kind TEXT 0 - 0",
		},
		"text_revisions": {
			"item_id TEXT 1 - 1", "revision INTEGER 1 - 2", "body TEXT 1 - 0", "actor TEXT 1 - 0",
			"source TEXT 1 - 0", "reverted_to INTEGER 0 - 0", "provider TEXT 0 - 0", "model TEXT 0 - 0",
			"cost_micros INTEGER 0 - 0", "currency TEXT 0 - 0", "job_id TEXT 0 - 0", "created_ms INTEGER 1 - 0",
		},
		"timelines": {
			"id TEXT 1 - 1", "name TEXT 1 - 0", "state TEXT 1 'active' 0", "revision INTEGER 1 0 0",
			"schema_version INTEGER 1 - 0", "document TEXT 1 - 0", "doc_sha256 TEXT 1 - 0",
			"width INTEGER 1 - 0", "height INTEGER 1 - 0", "fps_num INTEGER 1 - 0", "fps_den INTEGER 1 - 0",
			"duration_frames INTEGER 1 0 0", "track_count INTEGER 1 0 0", "item_count INTEGER 1 0 0",
			"asset_count INTEGER 1 0 0", "resync_floor INTEGER 1 0 0", "created_ms INTEGER 1 - 0",
			"updated_ms INTEGER 1 - 0", "created_by TEXT 1 - 0", "owner_user_id TEXT 0 - 0",
			"trashed_ms INTEGER 0 - 0", "trashed_by TEXT 0 - 0",
		},
		"operations": {
			"project_id TEXT 1 - 1", "revision INTEGER 1 - 2", "kind TEXT 1 - 0", "actor TEXT 1 - 0",
			"base_revision INTEGER 1 - 0", "target_revision INTEGER 0 - 0", "at_ms INTEGER 1 - 0",
			"ops TEXT 1 - 0", "inverse TEXT 1 - 0", "diff TEXT 1 - 0", "skipped TEXT 0 - 0",
			"schema_version INTEGER 1 - 0", "doc_sha256 TEXT 1 - 0", "closed_by INTEGER 0 - 0",
			"idempotency_key TEXT 0 - 0",
		},
		"idempotency_keys": {
			"project_id TEXT 1 - 1", "actor TEXT 1 - 2", "key TEXT 1 - 3", "request_hash TEXT 1 - 0",
			"revision INTEGER 1 - 0", "result TEXT 1 - 0", "created_ms INTEGER 1 - 0", "expires_ms INTEGER 1 - 0",
		},
		"assets": {
			"id TEXT 1 - 1",
			"kind TEXT 0 - 0",
			"size_bytes INTEGER 1 - 0",
			"original_name TEXT 1 - 0",
			"ingest_state TEXT 1 'pending' 0",
			"ingest_progress REAL 1 0 0",
			"ingest_error TEXT 0 - 0",
			"normalized_version INTEGER 0 - 0",
			"duration_ms INTEGER 0 - 0",
			"width INTEGER 0 - 0",
			"height INTEGER 0 - 0",
			"has_audio INTEGER 1 0 0",
			"frame_rate_num INTEGER 0 - 0",
			"frame_rate_den INTEGER 0 - 0",
			"frame_count INTEGER 0 - 0",
			"sample_count INTEGER 0 - 0",
			"created_ms INTEGER 1 - 0",
			"updated_ms INTEGER 1 - 0",
			"frame_delays TEXT 0 - 0",
			"has_alpha INTEGER 1 0 0",
		},
		"project_assets": {
			"project_id TEXT 1 - 1", "asset_id TEXT 1 - 2", "asset_hash TEXT 1 - 0", "state TEXT 1 - 0",
			"name TEXT 1 - 0", "snapshot TEXT 0 - 0", "imported_by TEXT 1 - 0", "imported_ms INTEGER 1 - 0",
			"trashed_by TEXT 0 - 0", "trashed_ms INTEGER 0 - 0",
		},
		"artifacts": {
			"asset_hash TEXT 1 - 1", "kind TEXT 1 - 2", "profile INTEGER 1 - 3", "variant TEXT 1 '' 4",
			"ext TEXT 1 - 5", "rel_path TEXT 1 - 0", "size_bytes INTEGER 1 - 0", "sha256 TEXT 1 - 0",
			"meta TEXT 0 - 0", "created_ms INTEGER 1 - 0",
		},
		"jobs": {
			"id TEXT 1 - 1", "kind TEXT 1 - 0", "project_id TEXT 0 - 0", "asset_hash TEXT 0 - 0",
			"actor TEXT 1 - 0", "state TEXT 1 'queued' 0", "progress REAL 1 0 0", "message TEXT 1 '' 0",
			"input TEXT 1 - 0", "result TEXT 0 - 0", "error TEXT 0 - 0", "cancel_requested INTEGER 1 0 0",
			"attempts INTEGER 1 0 0", "created_ms INTEGER 1 - 0", "updated_ms INTEGER 1 - 0",
			"started_ms INTEGER 0 - 0", "finished_ms INTEGER 0 - 0", "approval_id TEXT 0 - 0",
		},
		"templates": {
			"id TEXT 1 - 1", "name TEXT 1 - 0", "description TEXT 1 '' 0", "schema_version INTEGER 1 - 0",
			"document TEXT 1 - 0", "doc_sha256 TEXT 1 - 0", "slots TEXT 1 - 0", "width INTEGER 1 - 0",
			"height INTEGER 1 - 0", "fps_num INTEGER 1 - 0", "fps_den INTEGER 1 - 0",
			"duration_frames INTEGER 1 0 0", "source_project_id TEXT 0 - 0", "created_ms INTEGER 1 - 0",
			"created_by TEXT 1 - 0", "owner_user_id TEXT 0 - 0",
		},
		"document_backups": {
			"id INTEGER 0 - 1", "owner_kind TEXT 1 - 0", "owner_id TEXT 1 - 0", "revision INTEGER 1 - 0",
			"schema_version INTEGER 1 - 0", "document TEXT 1 - 0", "reason TEXT 1 - 0", "created_ms INTEGER 1 - 0",
		},
		"audit": {
			"id INTEGER 0 - 1", "at_ms INTEGER 1 - 0", "actor TEXT 1 - 0", "action TEXT 1 - 0",
			"project_id TEXT 0 - 0", "subject_id TEXT 0 - 0", "details TEXT 0 - 0",
		},
		"api_keys": {
			"id TEXT 1 - 1", "token_id TEXT 1 - 0", "user_id TEXT 1 - 0", "project_id TEXT 0 - 0",
			"name TEXT 1 - 0", "created_ms INTEGER 1 - 0",
		},
		"brand_kits": {
			"owner_user_id TEXT 1 - 1", "document TEXT 1 - 0", "updated_ms INTEGER 1 - 0", "updated_by TEXT 1 - 0",
		},
		"font_owners": {
			"hash TEXT 1 - 1", "owner_user_id TEXT 1 - 2", "created_ms INTEGER 1 - 0",
		},
		"connections": {
			"id TEXT 1 - 1", "kind TEXT 1 - 0", "label TEXT 1 - 0", "endpoint TEXT 1 - 0", "hosts TEXT 1 - 0",
			"accepts TEXT 1 - 0", "secret_ref TEXT 1 - 0", "created_ms INTEGER 1 - 0", "created_by TEXT 1 - 0",
			"last_used_ms INTEGER 0 - 0",
		},
		"approval_requests": {
			"id TEXT 1 - 1",
			"actor TEXT 1 - 0",
			"owner_user_id TEXT 0 - 0",
			"kind TEXT 1 - 0",
			"summary TEXT 1 - 0",
			"connection_id TEXT 0 - 0",
			"project_id TEXT 0 - 0",
			"job_id TEXT 0 - 0",
			"payload_ref TEXT 1 '' 0",
			"estimate_micros INTEGER 1 0 0",
			"currency TEXT 1 '' 0",
			"state TEXT 1 'pending' 0",
			"decided_by TEXT 0 - 0",
			"rule_id TEXT 0 - 0",
			"reason TEXT 1 '' 0",
			"created_ms INTEGER 1 - 0",
			"decided_ms INTEGER 0 - 0",
			"expires_ms INTEGER 1 - 0",
		},
		"approval_rules": {
			"id TEXT 1 - 1", "kind TEXT 1 - 0", "connection_id TEXT 0 - 0", "project_id TEXT 0 - 0",
			"currency TEXT 1 '' 0", "per_item_micros INTEGER 0 - 0", "per_day_micros INTEGER 0 - 0",
			"enabled INTEGER 1 1 0", "created_by TEXT 1 - 0", "created_ms INTEGER 1 - 0",
		},
		"cost_ceilings": {
			"project_id TEXT 1 '' 1", "currency TEXT 1 - 2", "per_item_micros INTEGER 0 - 0",
			"per_day_micros INTEGER 0 - 0", "updated_by TEXT 1 - 0", "updated_ms INTEGER 1 - 0",
		},
		"cost_ledger": {
			"id TEXT 1 - 1", "request_id TEXT 1 - 0", "job_id TEXT 1 - 0", "connection_id TEXT 1 '' 0",
			"project_id TEXT 1 '' 0", "kind TEXT 1 - 0", "currency TEXT 1 - 0", "estimate_micros INTEGER 1 - 0",
			"actual_micros INTEGER 0 - 0", "state TEXT 1 'reserved' 0", "day TEXT 1 - 0", "created_ms INTEGER 1 - 0",
			"settled_ms INTEGER 0 - 0",
		},
		// The index of the library is in memory (ADR-0053): its two tables are gone after the migrations.
		"library_entries": {},
		"library_fts":     {},
		"accounts": {
			"id INTEGER 1 - 1", "username TEXT 1 - 0", "email TEXT 1 - 0", "kdf TEXT 1 - 0", "verifier BLOB 1 - 0",
			"key_by_password BLOB 1 - 0", "key_by_recovery BLOB 1 - 0", "vault_key BLOB 1 - 0",
			"idle_lock_minutes INTEGER 1 0 0", "created_ms INTEGER 1 - 0", "updated_ms INTEGER 1 - 0",
			"seal_version INTEGER 1 0 0", "totp_secret BLOB 0 - 0", "totp_enabled INTEGER 1 0 0",
		},
	}
	for table, w := range want {
		if got := columns(t, db, table); !slices.Equal(got, w) {
			t.Errorf("table %s columns:\n got  %q\n want %q", table, got, w)
		}
	}
}

func TestIndexesAndTriggers(t *testing.T) {
	db := openMigrated(t)

	// name -> fragments the stored SQL must contain.
	want := map[string][]string{
		"timelines_state_updated_ms_index":            {"ON timelines (state, updated_ms)"},
		"projects_state_updated_ms_index":             {"ON projects (state, updated_ms)"},
		"projects_standalone_state_updated_ms_index":  {"ON projects (standalone, state, updated_ms)"},
		"project_items_project_id_position_index":     {"ON project_items (project_id, position)"},
		"project_items_timeline_ref_unique":           {"UNIQUE INDEX", "WHERE kind = 'timeline'"},
		"project_items_brief_unique":                  {"UNIQUE INDEX", "WHERE kind = 'brief' AND state = 'active'"},
		"operations_project_id_actor_revision_index":  {"ON operations (project_id, actor, revision)"},
		"operations_undo_idx":                         {"WHERE closed_by IS NULL AND kind IN ('edit','redo')"},
		"operations_redo_idx":                         {"WHERE closed_by IS NULL AND kind = 'undo'"},
		"idempotency_keys_expires_ms_index":           {"ON idempotency_keys (expires_ms)"},
		"project_assets_project_id_asset_hash_unique": {"UNIQUE INDEX", "(project_id, asset_hash)"},
		"project_assets_asset_hash_index":             {"ON project_assets (asset_hash)"},
		"jobs_project_id_created_ms_index":            {"ON jobs (project_id, created_ms)"},
		"jobs_kind_state_index":                       {"ON jobs (kind, state)"},
		"jobs_active_ingest_unique": {
			"UNIQUE INDEX",
			"WHERE kind = 'ingest' AND state IN ('queued','running')",
		},
		"templates_created_ms_index":                 {"ON templates (created_ms)"},
		"templates_owner_user_id_created_ms_index":   {"ON templates (owner_user_id, created_ms)"},
		"document_backups_owner_kind_owner_id_index": {"ON document_backups (owner_kind, owner_id)"},
		"audit_project_id_at_ms_index":               {"ON audit (project_id, at_ms)"},
		"audit_at_ms_index":                          {"ON audit (at_ms)"},
		"operations_append_only":                     {"BEFORE UPDATE ON operations"},
		"audit_no_update":                            {"BEFORE UPDATE ON audit"},
		"audit_no_delete":                            {"BEFORE DELETE ON audit"},
		"api_keys_token_id_unique":                   {"UNIQUE INDEX", "ON api_keys (token_id)"},
		"api_keys_user_id_index":                     {"ON api_keys (user_id)"},
	}
	for name, fragments := range want {
		var sqlText string
		err := db.QueryRowContext(context.Background(), "SELECT sql FROM sqlite_master WHERE name = ?", name).
			Scan(&sqlText)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, f := range fragments {
			if !strings.Contains(sqlText, f) {
				t.Errorf("%s: SQL %q lacks %q", name, sqlText, f)
			}
		}
	}
}

func TestChecksAndForeignKeys(t *testing.T) {
	db := openMigrated(t)
	ctx := context.Background()

	exec := func(q string, args ...any) error {
		_, err := db.ExecContext(ctx, q, args...)
		return err
	}
	if err := exec(
		`INSERT INTO timelines (id, name, schema_version, document, doc_sha256, width, height, fps_num, fps_den, created_ms, updated_ms, created_by)
 VALUES ('prj_a', 'a', 1, '{}', 'x', 1, 1, 30, 1, 1, 1, 'local:ui')`,
	); err != nil {
		t.Fatal(err)
	}

	bad := map[string]string{
		"project state":     `UPDATE timelines SET state = 'gone' WHERE id = 'prj_a'`,
		"operation kind":    `INSERT INTO operations VALUES ('prj_a', 1, 'nope', 'a', 0, NULL, 1, '[]', '[]', '[]', NULL, 1, 'x', NULL, NULL)`,
		"revision zero":     `INSERT INTO operations VALUES ('prj_a', 0, 'edit', 'a', 0, NULL, 1, '[]', '[]', '[]', NULL, 1, 'x', NULL, NULL)`,
		"orphan operation":  `INSERT INTO operations VALUES ('prj_zz', 1, 'edit', 'a', 0, NULL, 1, '[]', '[]', '[]', NULL, 1, 'x', NULL, NULL)`,
		"asset kind":        `INSERT INTO assets (id, kind, size_bytes, original_name, created_ms, updated_ms) VALUES ('sha256:a', 'doc', 1, 'n', 1, 1)`,
		"ingest progress":   `INSERT INTO assets (id, ingest_progress, size_bytes, original_name, created_ms, updated_ms) VALUES ('sha256:b', 2, 1, 'n', 1, 1)`,
		"job without owner": `INSERT INTO jobs (id, kind, actor, input, created_ms, updated_ms) VALUES ('job_a', 'export', 'a', '{}', 1, 1)`,
		"backup owner kind": `INSERT INTO document_backups (owner_kind, owner_id, revision, schema_version, document, reason, created_ms) VALUES ('x', 'a', 0, 1, '{}', 'r', 1)`,
	}
	for name, q := range bad {
		if err := exec(q); err == nil {
			t.Errorf("%s: the database accepted %s", name, q)
		}
	}

	if err := exec(
		`INSERT INTO operations VALUES ('prj_a', 1, 'edit', 'a', 0, NULL, 1, '[]', '[]', '[]', NULL, 1, 'x', NULL, NULL)`,
	); err != nil {
		t.Fatal(err)
	}
	if err := exec(`DELETE FROM timelines WHERE id = 'prj_a'`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM operations").Scan(&n); err != nil || n != 0 {
		t.Errorf("operations after the cascade = %d, %v; want 0", n, err)
	}
}

// SDD-005 section 18 check 36: the vukem queue tables exist, and the table
// named jobs is the editor's.
func TestQueueTablesAndEditorJobs(t *testing.T) {
	db := openMigrated(t)
	for _, name := range []string{"queue_jobs", "queue_failed_jobs", "jobs"} {
		var n int
		if err := db.QueryRowContext(context.Background(), "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", name).
			Scan(&n); err != nil ||
			n != 1 {
			t.Errorf("table %s: %d, %v", name, n, err)
		}
	}
	got := columns(t, db, "jobs")
	if len(got) == 0 || !strings.HasPrefix(got[1], "kind TEXT") {
		t.Errorf("the jobs table is not the editor table: %q", got)
	}
}

// Every Down must undo its Up: Reset runs them all and leaves no editor table
// behind, and the migrations can then run again on the same database.
func TestResetDropsEveryEditorTableAndUpRunsAgain(t *testing.T) {
	db := openMigrated(t)
	ctx := context.Background()

	m, err := schema.NewMigrator(db, slices.Concat(queue.Migrations(queue.DatabaseOptions{
		Table: "queue_jobs", FailedTable: "queue_failed_jobs",
	}), All()))
	if err != nil {
		t.Fatal(err)
	}

	tables := []string{
		"projects",
		"project_items",
		"timelines",
		"operations",
		"idempotency_keys",
		"assets",
		"jobs",
		"templates",
		"document_backups",
		"audit",
		"api_keys",
		"brand_kits",
		"font_owners",
		"connections",
		"image_documents",
		"image_operations",
		"audio_documents",
		"audio_operations",
		"audio_checkpoints",
		"approval_requests",
		"approval_rules",
		"cost_ceilings",
		"cost_ledger",
		"agent_profiles",
		"chat_sessions",
		"chat_events",
	}
	for _, table := range tables {
		if len(columns(t, db, table)) == 0 {
			t.Fatalf("table %s does not exist after Up: the list of this test is stale", table)
		}
	}

	rolled, err := m.Reset(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rolled) != 1+len(All()) {
		t.Fatalf("Reset rolled back %d migrations, want %d", len(rolled), 1+len(All()))
	}

	for _, table := range tables {
		if got := columns(t, db, table); len(got) != 0 {
			t.Errorf("table %s still has columns after Reset: %v", table, got)
		}
	}

	again, err := m.Up(ctx)
	if err != nil || len(again) != 1+len(All()) {
		t.Fatalf("Up after Reset = %v, %v; want all %d migrations", again, err, 1+len(All()))
	}
}

func TestOperationsAppendOnly(t *testing.T) {
	db := openMigrated(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO timelines (id, name, schema_version, document, doc_sha256, width, height, fps_num, fps_den, created_ms, updated_ms, created_by)
 VALUES ('prj_a', 'a', 1, '{}', 'x', 1, 1, 30, 1, 1, 1, 'local:ui')`,
		`INSERT INTO operations VALUES ('prj_a', 1, 'edit', 'a', 0, NULL, 1, '[]', '[]', '[]', NULL, 1, 'x', NULL, NULL)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	// SDD-005 section 5.3: DELETE is not guarded because the cascade of a hard
	// project delete needs it; every UPDATE that rewrites the record is.
	for _, q := range []string{
		`UPDATE operations SET diff = '[1]'`,
		`UPDATE operations SET actor = 'x', closed_by = 2`,
		`UPDATE operations SET closed_by = NULL`,
	} {
		if _, err := db.ExecContext(ctx, q); err == nil || !strings.Contains(err.Error(), "operations is append-only") {
			t.Errorf("%s: err = %v", q, err)
		}
	}
}

func TestAuditAppendOnly(t *testing.T) {
	db := openMigrated(t)
	ctx := context.Background()
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO audit (at_ms, actor, action) VALUES (1, 'local:ui', 'project.trash')`,
	); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`UPDATE audit SET actor = 'x'`, `DELETE FROM audit`} {
		if _, err := db.ExecContext(ctx, q); err == nil || !strings.Contains(err.Error(), "audit is append-only") {
			t.Errorf("%s: err = %v", q, err)
		}
	}
}

func TestAPIKeysCascadeWithProject(t *testing.T) {
	db := openMigrated(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO timelines (id, name, schema_version, document, doc_sha256, width, height, fps_num, fps_den, created_ms, updated_ms, created_by)
 VALUES ('prj_a', 'a', 1, '{}', 'x', 1, 1, 30, 1, 1, 1, 'u')`,
		`INSERT INTO api_keys VALUES ('key_1', 'tok_1', 'usr_1', 'prj_a', 'k', 1)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO api_keys VALUES ('key_2', 'tok_1', 'usr_1', NULL, 'k', 1)`,
	); err == nil {
		t.Error("a second key with the same token_id was accepted")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM timelines WHERE id = 'prj_a'`); err != nil {
		t.Fatal(err)
	}
	var n int
	// Since epic 56 the key names a project or a timeline with no foreign key (migration project_scoped_jobs):
	// the store deletes what an emptied project held, so the table itself keeps the row.
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM api_keys").Scan(&n); err != nil || n != 1 {
		t.Errorf("api_keys after the delete = %d, %v", n, err)
	}
}

func TestArtifactsAcceptSpeechAndBeats(t *testing.T) {
	db := openMigrated(t)
	ctx := context.Background()
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO assets (id, size_bytes, original_name, created_ms, updated_ms) VALUES ('sha256:a', 1, 'n', 1, 1)`,
	); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"probe", "speech", "beats", "frames", "chunks"} {
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO artifacts (asset_hash, kind, profile, ext, rel_path, size_bytes, sha256, created_ms) VALUES ('sha256:a', ?, 1, 'json', 'p', 1, 'x', 1)`,
			kind,
		); err != nil {
			t.Errorf("kind %q refused: %v", kind, err)
		}
	}
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO artifacts (asset_hash, kind, profile, ext, rel_path, size_bytes, sha256, created_ms) VALUES ('sha256:a', 'other', 1, 'json', 'p', 1, 'x', 1)`,
	); err == nil {
		t.Error("an unknown artifact kind was accepted")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM assets WHERE id = 'sha256:a'`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM artifacts").Scan(&n); err != nil || n != 0 {
		t.Errorf("artifacts after the cascade = %d, %v", n, err)
	}
}

// TASK-0254: an asset may be of kind lut; the other kinds stay closed, and the rows and cascades that
// hang from assets are untouched by the change of the check.
func TestAssetsAcceptLutKind(t *testing.T) {
	db := openMigrated(t)
	ctx := context.Background()

	exec := func(q string, args ...any) error {
		_, err := db.ExecContext(ctx, q, args...)
		return err
	}

	if err := exec(
		`INSERT INTO assets (id, kind, size_bytes, original_name, created_ms, updated_ms) VALUES ('sha256:lut', 'lut', 1, 'a.cube', 1, 1)`,
	); err != nil {
		t.Errorf("kind lut refused: %v", err)
	}

	if err := exec(
		`INSERT INTO assets (id, kind, size_bytes, original_name, created_ms, updated_ms) VALUES ('sha256:doc', 'doc', 1, 'n', 1, 1)`,
	); err == nil {
		t.Error("an unknown asset kind was accepted")
	}

	if err := exec(
		`INSERT INTO artifacts (asset_hash, kind, profile, ext, rel_path, size_bytes, sha256, created_ms) VALUES ('sha256:lut', 'probe', 1, 'json', 'p', 1, 'x', 1)`,
	); err != nil {
		t.Fatal(err)
	}

	if err := exec(`DELETE FROM assets WHERE id = 'sha256:lut'`); err != nil {
		t.Fatal(err)
	}

	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM artifacts").Scan(&n); err != nil || n != 0 {
		t.Errorf("artifacts after the cascade = %d, %v", n, err)
	}
}

// SDD-015 section 5: a job of a registered kind may wait for approval, and the indexes of the table
// survive its rebuild.
func TestJobsAcceptWaitingApprovalAndRegisteredKinds(t *testing.T) {
	db := openMigrated(t)
	ctx := context.Background()

	exec := func(q string) error {
		_, err := db.ExecContext(ctx, q)
		return err
	}

	if err := exec(
		`INSERT INTO timelines (id, name, schema_version, document, doc_sha256, width, height, fps_num, fps_den, created_ms, updated_ms, created_by)
 VALUES ('prj_a', 'a', 1, '{}', 'x', 1, 1, 30, 1, 1, 1, 'local:ui')`,
	); err != nil {
		t.Fatal(err)
	}

	if err := exec(
		`INSERT INTO jobs (id, kind, project_id, actor, state, input, approval_id, created_ms, updated_ms) VALUES ('job_a', 'publish.post', 'prj_a', 'a', 'waiting_approval', '{}', 'apr_a', 1, 1)`,
	); err != nil {
		t.Errorf("a waiting job of a registered kind was refused: %v", err)
	}

	for name, q := range map[string]string{
		"an unknown state":  `INSERT INTO jobs (id, kind, project_id, actor, state, input, created_ms, updated_ms) VALUES ('job_b', 'x', 'prj_a', 'a', 'paused', '{}', 1, 1)`,
		"a job of no owner": `INSERT INTO jobs (id, kind, actor, input, created_ms, updated_ms) VALUES ('job_c', 'publish.post', 'a', '{}', 1, 1)`,
	} {
		if err := exec(q); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name IN
 ('jobs_project_id_created_ms_index','jobs_kind_state_index','jobs_active_ingest_unique')`).Scan(&n); err != nil || n != 3 {
		t.Errorf("indexes of jobs after the rebuild = %d, %v; want 3", n, err)
	}
}

// The rebuild of jobs for SDD-015 keeps the rows of a workspace that already has jobs, with their
// values, and brings the state and the kinds along; Down puts the table back for the old kinds.
func TestJobsRebuildKeepsTheRowsOfAnExistingWorkspace(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, "file:"+filepath.ToSlash(filepath.Join(testfs.TempDir(t), "db.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Up to the rebuild of jobs and no further: a later migration would be the one a Rollback undoes.
	all := All()
	at := slices.IndexFunc(all, func(m schema.Migration) bool { return m.ID == "20261119140100_jobs_waiting_approval" })
	if at < 0 {
		t.Fatal("the rebuild of jobs is not registered: update this test")
	}
	all = all[:at+1]
	before := all[:at] // everything before the rebuild of jobs

	qopts := queue.DatabaseOptions{Table: "queue_jobs", FailedTable: "queue_failed_jobs"}
	old, err := schema.NewMigrator(db, slices.Concat(queue.Migrations(qopts), before))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Up(ctx); err != nil {
		t.Fatal(err)
	}

	for _, q := range []string{
		`INSERT INTO timelines (id, name, schema_version, document, doc_sha256, width, height, fps_num, fps_den, created_ms, updated_ms, created_by)
 VALUES ('prj_a', 'a', 1, '{}', 'x', 1, 1, 30, 1, 1, 1, 'local:ui')`,
		`INSERT INTO jobs (id, kind, project_id, actor, state, progress, message, input, result, cancel_requested, attempts, created_ms, updated_ms, started_ms, finished_ms)
 VALUES ('job_a', 'export', 'prj_a', 'local:cli', 'succeeded', 1, 'm', '{"k":1}', '{"r":2}', 0, 2, 10, 20, 11, 19)`,
		`INSERT INTO jobs (id, kind, project_id, actor, state, input, created_ms, updated_ms) VALUES ('job_b', 'frame', 'prj_a', 'local:cli', 'queued', '{}', 30, 30)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	full, err := schema.NewMigrator(db, slices.Concat(queue.Migrations(qopts), all))
	if err != nil {
		t.Fatal(err)
	}
	if ran, err := full.Up(ctx); err != nil || len(ran) != 1 {
		t.Fatalf("Up = %v, %v; want the one rebuild", ran, err)
	}

	var kind, state, input, result string
	var attempts int
	var approval sql.NullString
	err = db.QueryRowContext(ctx, `SELECT kind, state, input, result, attempts, approval_id FROM jobs WHERE id = 'job_a'`).
		Scan(&kind, &state, &input, &result, &attempts, &approval)
	if err != nil || kind != "export" || state != "succeeded" || input != `{"k":1}` || result != `{"r":2}` ||
		attempts != 2 || approval.Valid {
		t.Fatalf("job_a after the rebuild = %q %q %q %q %d %v, %v", kind, state, input, result, attempts, approval, err)
	}

	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM jobs`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("jobs after the rebuild = %d, %v; want 2", n, err)
	}

	// Down for the rebuild drops what the old table cannot hold (a waiting job, a registered kind).
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO jobs (id, kind, project_id, actor, state, input, created_ms, updated_ms)
 VALUES ('job_c', 'publish.post', 'prj_a', 'a', 'waiting_approval', '{}', 40, 40)`,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := full.Rollback(ctx, 1); err != nil {
		t.Fatalf("Rollback: %v", err)
	}

	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM jobs`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("jobs after Down = %d, %v; want the 2 the old table can hold", n, err)
	}
}

// Epic 107 task 4: the migration of the provider chat sessions keeps every row of a workspace that already has
// chat profiles, sessions and a cost ledger, and reads each as a local agent with its totals unchanged.
func TestChatProviderSessionsKeepsTheRowsAndTheTotalsOfAnExistingWorkspace(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, "file:"+filepath.ToSlash(filepath.Join(testfs.TempDir(t), "db.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	all := All()
	at := slices.IndexFunc(
		all,
		func(m schema.Migration) bool { return m.ID == "20261128200000_chat_provider_sessions" },
	)
	if at < 0 {
		t.Fatal("the migration is not registered: update this test")
	}

	qopts := queue.DatabaseOptions{Table: "queue_jobs", FailedTable: "queue_failed_jobs"}
	old, err := schema.NewMigrator(db, slices.Concat(queue.Migrations(qopts), all[:at]))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Up(ctx); err != nil {
		t.Fatal(err)
	}

	for _, q := range []string{
		`INSERT INTO timelines (id, name, schema_version, document, doc_sha256, width, height, fps_num, fps_den, created_ms, updated_ms, created_by)
 VALUES ('prj_a', 'a', 1, '{}', 'x', 1, 1, 30, 1, 1, 1, 'local:ui')`,
		`INSERT INTO agent_profiles (name, command, args_json, created_by, created_ms, updated_ms)
 VALUES ('claude-code', '/bin/agent', '["--acp"]', 'local:ui', 1, 2)`,
		`INSERT INTO cost_ledger (id, request_id, job_id, connection_id, project_id, kind, currency, estimate_micros, actual_micros, state, day, created_ms, settled_ms)
 VALUES ('led_a', 'apr_a', 'job_a', 'con_a', 'prj_a', 'text.generate', 'USD', 500, 420, 'settled', '2026-11-28', 1, 2),
        ('led_b', 'apr_b', 'job_b', 'con_a', 'prj_a', 'image.generate', 'USD', 900, NULL, 'reserved', '2026-11-28', 3, NULL),
        ('led_c', 'apr_c', 'job_c', 'con_a', 'prj_a', 'text.generate', 'USD', 300, NULL, 'released', '2026-11-28', 4, 5)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	spent := func() (n int64) {
		err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN state = 'settled' THEN COALESCE(actual_micros, 0)
 ELSE estimate_micros END), 0) FROM cost_ledger WHERE day = '2026-11-28' AND currency = 'USD' AND state IN ('reserved','settled')`).
			Scan(&n)
		if err != nil {
			t.Fatal(err)
		}

		return n
	}

	before := spent()

	full, err := schema.NewMigrator(db, slices.Concat(queue.Migrations(qopts), all[:at+1]))
	if err != nil {
		t.Fatal(err)
	}
	if ran, err := full.Up(ctx); err != nil || len(ran) != 1 {
		t.Fatalf("Up = %v, %v; want the one migration", ran, err)
	}

	if after := spent(); after != before || after != 420+900 {
		t.Fatalf("spent today = %d, was %d; want 1320 both times", after, before)
	}

	var mode, connection, model string
	if err := db.QueryRowContext(ctx, `SELECT mode, connection_id, model FROM agent_profiles WHERE name = 'claude-code'`).
		Scan(&mode, &connection, &model); err != nil ||
		mode != "local_acp" ||
		connection != "" ||
		model != "" {
		t.Fatalf("the old profile = %q %q %q, %v; want a local agent", mode, connection, model, err)
	}

	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM cost_ledger`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("ledger rows = %d, %v; want 3", n, err)
	}

	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name = 'cost_ledger_request_id_index'`).
		Scan(&n); err != nil || n != 1 {
		t.Fatalf("the index of the ledger by request is missing: %d, %v", n, err)
	}

	if _, err := full.Rollback(ctx, 1); err != nil {
		t.Fatal(err)
	}

	if after := spent(); after != before {
		t.Fatalf("after Down the spent today = %d, want %d", after, before)
	}
}
