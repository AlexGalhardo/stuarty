package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AlexGalhardo/stuarty/engine/capturehost"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/workspace"
	"github.com/AlexGalhardo/stuarty/web/app/events"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"
)

// Whether native capture is here is part of the list of recordings, and a machine with no helper is not an error
// (SDD-025 section 21.8). The route of the sources keeps its error.

// stubCapture is a helper that is installed or not and counts the times it was asked for sources.
type stubCapture struct {
	installed bool
	sources   atomic.Int64
}

func (s *stubCapture) Installed() bool { return s.installed }

func (s *stubCapture) Sources(context.Context) (capturehost.Sources, error) {
	s.sources.Add(1)

	return capturehost.Sources{
		Displays: []capturehost.Source{{ID: "d1", Name: "Display 1", Width: 1920, Height: 1080}},
	}, nil
}

func (s *stubCapture) Start(context.Context, service.CaptureStart) (service.CaptureSession, error) {
	return nil, capturehost.ErrUnavailable
}

func (s *stubCapture) Inspect(context.Context, string) (service.CaptureInfo, error) {
	return service.CaptureInfo{}, nil
}

func captureHarness(t *testing.T, mutate func(*service.Options)) *harness {
	t.Helper()

	return newHarnessBuilt(
		t,
		events.Options{},
		nil,
		httpapi.RateLimits{},
		func(_ workspace.Dir, o *service.Options) { mutate(o) },
	)
}

func TestRecordingListRoutesSayWhyThereIsNoCaptureWithoutAnError(t *testing.T) {
	t.Parallel()

	for _, reason := range []string{"platform", "web", "network_mode", "ffmpeg_missing", "helper_missing"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()

			h := captureHarness(t, func(o *service.Options) { o.CaptureReason = reason })

			for _, path := range []string{"/api/v1/recordings", "/api/v1/projects/" + h.newProject("p") + "/recordings"} {
				res := h.do(req{path: path})
				if res.status != http.StatusOK {
					t.Fatalf("GET %s = %d %s", path, res.status, res.body)
				}

				capture, _ := res.json(t)["capture"].(map[string]any)
				if capture["available"] != false || capture["reason"] != reason {
					t.Errorf("GET %s: capture = %v", path, capture)
				}
			}

			// the route that needs the capture keeps its status, code and reason
			res := h.do(req{path: "/api/v1/recording/sources"})
			if res.status != http.StatusServiceUnavailable {
				t.Fatalf("sources = %d %s", res.status, res.body)
			}

			if body := string(
				res.body,
			); !strings.Contains(body, "E_CAPTURE_UNAVAILABLE") ||
				!strings.Contains(body, `"`+reason+`"`) {
				t.Errorf("sources body = %s", body)
			}
		})
	}
}

func TestRecordingListRouteWithAHelperDoesNotStartIt(t *testing.T) {
	t.Parallel()

	for _, installed := range []bool{true, false} {
		stub := &stubCapture{installed: installed}
		h := captureHarness(t, func(o *service.Options) { o.Capture = stub })

		res := h.do(req{path: "/api/v1/recordings"})
		if res.status != http.StatusOK {
			t.Fatalf("installed=%v: %d %s", installed, res.status, res.body)
		}

		capture, _ := res.json(t)["capture"].(map[string]any)
		if capture["available"] != installed {
			t.Errorf("installed=%v: capture = %v", installed, capture)
		}

		if installed && capture["reason"] != nil || !installed && capture["reason"] != "helper_missing" {
			t.Errorf("installed=%v: reason = %v", installed, capture["reason"])
		}

		if stub.sources.Load() != 0 {
			t.Errorf("installed=%v: the list asked the helper for sources", installed)
		}
	}
}
