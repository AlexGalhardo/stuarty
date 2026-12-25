package servicetest

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/service"
)

// runAfterACrash runs a job whose first attempt died and left its run directory tmp/<prefix><job id> behind, which
// is what a job requeued by the next start finds (SDD-005 section 14.5). It must succeed and leave nothing in tmp/.
func runAfterACrash(
	t *testing.T,
	cfg mediaCfg,
	prefix string,
	start func(m *mediaEnv, project, asset string) (*service.Job, error),
) {
	t.Helper()

	cfg.with = func(_ *env, o *service.Options) {
		runner, err := ffmpeg.NewRunner(&ffmpeg.Installation{}, o.Workspace)
		if err != nil {
			t.Fatal(err)
		}

		o.Media.Runner = runner
	}

	m := newMediaEnv(t, cfg)
	project, _, _, hash := m.speechProject()

	m.hold.Store(true) // the row is committed and nothing delivers it: the test is the worker

	job, err := start(m, project, m.projectAssetOf(project, hash))
	if err != nil || job.State != service.JobQueued {
		t.Fatalf("start = %+v, %v", job, err)
	}

	left := filepath.Join(m.ws, "tmp", prefix+job.JobID)
	if err := os.MkdirAll(left, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(left, "half-written.wav"), []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := m.runner.RunJob(context.Background(), job.JobID); err != nil {
		t.Fatal(err)
	}

	got, err := m.svc.JobGet(m.as(ui), service.JobGetRequest{JobID: job.JobID})
	if err != nil || got.State != service.JobSucceeded {
		t.Fatalf("the retried job is %s with %+v (%v), want succeeded", got.State, got.Error, err)
	}

	if _, err := os.Stat(left); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the run directory is still there: %v", err)
	}
}

func TestTranscribeRunsAgainOverTheRunDirectoryOfACrash(t *testing.T) {
	runAfterACrash(t, mediaCfg{transcriber: &stubProvider{}}, "transcribe-",
		func(m *mediaEnv, project, asset string) (*service.Job, error) {
			return m.startTranscribe(m.as(ui), project, asset)
		})
}

func TestFaceTrackRunsAgainOverTheRunDirectoryOfACrash(t *testing.T) {
	runAfterACrash(t, mediaCfg{faces: &stubFaces{}}, "facetrack-",
		func(m *mediaEnv, project, asset string) (*service.Job, error) {
			return m.faceJob(m.as(ui), project, asset, "")
		})
}

func TestVideoAnalysisRunsAgainOverTheRunDirectoryOfACrash(t *testing.T) {
	runAfterACrash(t, mediaCfg{analyzer: &stubAnalyzer{}}, "videoanalysis-",
		func(m *mediaEnv, project, asset string) (*service.Job, error) {
			return m.analysisJob(project, asset, `"analysis":"stabilize"`)
		})
}
