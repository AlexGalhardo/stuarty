package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type sweepJobsFake struct {
	JobRepo
	rows map[string]JobRow
}

func (f sweepJobsFake) Get(_ context.Context, id string) (JobRow, error) {
	if r, ok := f.rows[id]; ok {
		return r, nil
	}

	return JobRow{}, ErrNotFound
}

type sweepStoreFake struct {
	Store
	jobs JobRepo
}

func (f sweepStoreFake) Jobs() JobRepo { return f.jobs }

// Plan 015: sweepRunDirs removes leftover run folders for exports (job_*) as well as transcription,
// face tracking, and video analysis jobs while protecting queued/running jobs, recent unknown folders,
// and any unrelated folder under tmp/.
func TestSweepRunDirsRemovesLeftoverMediaJobFoldersAndKeepsActiveOrUnrelated(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	tmp := filepath.Join(dir, "tmp")

	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	startedAt := now.Add(-1 * time.Minute)
	old := now.Add(-30 * time.Minute)
	recentBeforeStart := now.Add(-2 * time.Minute) // predates startedAt, younger than exportTempAge

	jobs := sweepJobsFake{
		rows: map[string]JobRow{
			"job_done":    {ID: "job_done", State: JobSucceeded},
			"job_failed":  {ID: "job_failed", State: JobFailed},
			"job_running": {ID: "job_running", State: JobRunning},
			"job_queued":  {ID: "job_queued", State: JobQueued},
		},
	}

	cases := []struct {
		name      string
		modTime   time.Time
		wantExist bool
	}{
		// Finished jobs: swept across all four prefixes.
		{name: "job_done", modTime: old, wantExist: false},
		{name: "job_done-c1", modTime: old, wantExist: false},
		{name: "transcribe-job_done", modTime: old, wantExist: false},
		{name: "facetrack-job_failed", modTime: old, wantExist: false},
		{name: "videoanalysis-job_done", modTime: old, wantExist: false},

		// Unknown jobs older than exportTempAge: swept across all prefixes.
		{name: "job_unknown_old", modTime: old, wantExist: false},
		{name: "transcribe-job_unknown_old", modTime: old, wantExist: false},
		{name: "facetrack-job_unknown_old", modTime: old, wantExist: false},
		{name: "videoanalysis-job_unknown_old", modTime: old, wantExist: false},

		// Unknown jobs younger than exportTempAge: kept.
		{name: "transcribe-job_unknown_new", modTime: recentBeforeStart, wantExist: true},

		// Running and queued jobs: always kept.
		{name: "job_running", modTime: old, wantExist: true},
		{name: "transcribe-job_running", modTime: old, wantExist: true},
		{name: "facetrack-job_queued", modTime: old, wantExist: true},
		{name: "videoanalysis-job_running", modTime: old, wantExist: true},

		// Folders created after startedAt: kept.
		{name: "transcribe-job_done-after", modTime: now, wantExist: true},

		// Unrelated folders: never touched.
		{name: "backup-zip-1234", modTime: old, wantExist: true},
		{name: "restore-stage-1234", modTime: old, wantExist: true},
		{name: "unrelated-folder", modTime: old, wantExist: true},
		{name: "transcribe-", modTime: old, wantExist: true},
	}

	for _, tc := range cases {
		p := filepath.Join(tmp, tc.name)
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(p, "frame.bin"), []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := os.Chtimes(p, tc.modTime, tc.modTime); err != nil {
			t.Fatal(err)
		}
	}

	s := &svc{
		workspace: dir,
		startedAt: startedAt,
		store:     sweepStoreFake{jobs: jobs},
	}

	removed := s.sweepRunDirs(context.Background(), now)
	if removed != 9 {
		t.Fatalf("sweepRunDirs removed %d folders, want 9", removed)
	}

	for _, tc := range cases {
		_, err := os.Stat(filepath.Join(tmp, tc.name))
		exists := err == nil
		if exists != tc.wantExist {
			t.Errorf("%s: exists = %v, want %v", tc.name, exists, tc.wantExist)
		}
	}
}
