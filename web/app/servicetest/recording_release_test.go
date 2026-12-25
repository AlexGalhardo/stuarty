package servicetest

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/AlexGalhardo/stuarty/engine/capturehost"
	"github.com/AlexGalhardo/stuarty/service"
)

// The helper process can hold the files of a recording until it is gone, so the service closes it before it reads
// them, however the recording ended: on Windows an open file can be read half written.
func TestRecordingClosesTheHelperBeforeItReadsTheFile(t *testing.T) {
	for name, end := range map[string]capturehost.Event{
		"finished": capturehost.Finished{Reason: "stopped", Frames: 60, DurationMS: 2000, Bytes: 20},
		"failed":   capturehost.Failed{Code: "encoder", Message: "it broke"},
		"lost":     capturehost.Lost{Err: capturehost.ErrLost},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRecEnv(t)

			var open atomic.Bool

			r.cap.inspect = func(string) (service.CaptureInfo, error) {
				open.Store(r.cap.last().released.Load() == 0)

				return service.CaptureInfo{DurationMS: 2000, Width: 320, Height: 240}, nil
			}

			rec := r.start(t, r.newProject("p"))
			r.cap.last().end(end)
			r.waitState(t, rec.ID, "ready")

			if open.Load() {
				t.Error("the file was read while the helper was still there")
			}
		})
	}
}

// The files of a recording that is thrown away go after the helper: Windows removes no file that a process has open,
// and what the person discarded would stay on the disk.
func TestRecordingDiscardRemovesTheFilesAfterTheHelperIsGone(t *testing.T) {
	r := newRecEnv(t)
	rec := r.start(t, r.newProject("p"))
	s := r.cap.last()
	folder := filepath.Dir(s.out)

	var (
		held   *os.File
		early  atomic.Bool
		opened error
	)

	// The helper has the file open until its process ends, which is what Close waits for.
	held, opened = os.Open(s.out)
	if opened != nil {
		t.Fatal(opened)
	}

	s.onRelease = func() {
		if _, err := os.Stat(s.out); err != nil {
			early.Store(true)
		}

		_ = held.Close()
	}

	got, err := r.svc.RecordingCancel(personCtx(), service.RecordingRef{ID: rec.ID})
	if err != nil || got.State != "cancelled" {
		t.Fatalf("RecordingCancel = %+v, %v", got, err)
	}

	if early.Load() {
		t.Error("the files were removed while the helper was still there")
	}

	if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder of the discarded recording is still there: %v", err)
	}

	if n := s.released.Load(); n != 1 {
		t.Errorf("the session was closed %d times", n)
	}
}
