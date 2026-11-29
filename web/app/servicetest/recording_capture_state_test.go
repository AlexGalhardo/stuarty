package servicetest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/AlexGalhardo/stuarty/engine/capturehost"
	"github.com/AlexGalhardo/stuarty/service"
)

// Whether native capture is here is part of the answer of RecordingList, and never an error (SDD-025 section
// 21.8). The operations that need the helper keep the error codes they always had.

// probedCapture is a fake helper that says whether it is installed and counts the times it was asked for sources:
// listing the recordings must never start it.
type probedCapture struct {
	*fakeCapture
	installed  bool
	sources    atomic.Int64
	sourcesErr error
}

func (p *probedCapture) Installed() bool { return p.installed }

func (p *probedCapture) Sources(ctx context.Context) (capturehost.Sources, error) {
	p.sources.Add(1)

	if p.sourcesErr != nil {
		return capturehost.Sources{}, p.sourcesErr
	}

	return p.fakeCapture.Sources(ctx)
}

func newProbedEnv(t *testing.T, p *probedCapture) *mediaEnv {
	t.Helper()

	return newMediaEnv(t, mediaCfg{with: func(_ *env, o *service.Options) { o.Capture = p }})
}

func TestRecordingListSaysWhyThereIsNoCapture(t *testing.T) {
	for _, reason := range []string{"platform", "web", "network_mode", "ffmpeg_missing", "helper_missing"} {
		t.Run(reason, func(t *testing.T) {
			m := newMediaEnv(t, mediaCfg{with: func(_ *env, o *service.Options) { o.CaptureReason = reason }})

			list, err := m.svc.RecordingList(m.as(agent), service.RecordingListRequest{})
			if err != nil {
				t.Fatalf("RecordingList must not fail where there is no capture: %v", err)
			}

			if list.Capture.Available || list.Capture.Reason != reason {
				t.Errorf("capture = %+v, want unavailable for %q", list.Capture, reason)
			}

			// the operation that needs the capture says the same thing as an error, as before
			_, err = m.svc.RecordingSources(m.as(agent), service.RecordingSourcesRequest{})

			se := serviceError(t, err)
			if se.Code != "E_CAPTURE_UNAVAILABLE" || se.Details["reason"] != reason {
				t.Errorf("sources = %+v, want E_CAPTURE_UNAVAILABLE with reason %q", se, reason)
			}
		})
	}
}

func TestRecordingListWithNoReasonSaysPlatform(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{})

	list, err := m.svc.RecordingList(m.as(agent), service.RecordingListRequest{})
	if err != nil || list.Capture.Available || list.Capture.Reason != "platform" {
		t.Fatalf("capture = %+v, %v", list, err)
	}
}

func TestRecordingListAHelperThatIsNotInstalledIsAReasonNotAnError(t *testing.T) {
	p := &probedCapture{fakeCapture: &fakeCapture{}, installed: false}
	m := newProbedEnv(t, p)

	list, err := m.svc.RecordingList(m.as(agent), service.RecordingListRequest{})
	if err != nil || list.Capture.Available || list.Capture.Reason != "helper_missing" {
		t.Fatalf("capture = %+v, %v", list, err)
	}

	if p.sources.Load() != 0 || p.starts.Load() != 0 {
		t.Errorf(
			"asking whether capture is here started the helper: %d sources, %d starts",
			p.sources.Load(),
			p.starts.Load(),
		)
	}
}

// The capturer of the product looks at the file each time: a helper put in its place or taken away while the server
// runs shows in the next list, and the sources agree with the list when there is none.
func TestRecordingListFollowsTheHelperFileOfTheProduct(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stuarty-capture.exe")
	m := newMediaEnv(t, mediaCfg{with: func(_ *env, o *service.Options) {
		// with no Runner, anything that tried to start the helper would panic
		o.Capture = service.NewLiveCapturer(&capturehost.Live{HelperPath: path})
	}})

	missing := func(when string) {
		t.Helper()

		list, err := m.svc.RecordingList(m.as(agent), service.RecordingListRequest{})
		if err != nil || list.Capture != (service.CaptureState{Reason: "helper_missing"}) {
			t.Fatalf("%s: capture = %+v, %v", when, list, err)
		}

		_, err = m.svc.RecordingSources(m.as(agent), service.RecordingSourcesRequest{})
		if se := serviceError(t, err); se.Code != "E_CAPTURE_UNAVAILABLE" || se.Details["reason"] != "helper_missing" {
			t.Errorf("%s: sources = %+v", when, se)
		}
	}

	missing("before it is installed")

	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	list, err := m.svc.RecordingList(m.as(agent), service.RecordingListRequest{})
	if err != nil || list.Capture != (service.CaptureState{Available: true}) {
		t.Fatalf("installed: capture = %+v, %v", list, err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	missing("after it is removed")
}

func TestRecordingListAWorkingHelperIsAvailableAndIsNotStarted(t *testing.T) {
	p := &probedCapture{fakeCapture: &fakeCapture{}, installed: true}
	m := newProbedEnv(t, p)

	for range 3 {
		list, err := m.svc.RecordingList(m.as(agent), service.RecordingListRequest{})
		if err != nil || !list.Capture.Available || list.Capture.Reason != "" {
			t.Fatalf("capture = %+v, %v", list, err)
		}
	}

	if p.sources.Load() != 0 {
		t.Errorf("the list asked the helper for sources %d times", p.sources.Load())
	}

	if _, err := m.svc.RecordingSources(m.as(agent), service.RecordingSourcesRequest{}); err != nil {
		t.Errorf("sources: %v", err)
	}

	if p.sources.Load() != 1 {
		t.Errorf("sources asked the helper %d times, want 1", p.sources.Load())
	}
}

// A helper that is there and fails is a real failure: the list does not hide it, the operation that asks the
// helper still answers with its own code, status and reason.
func TestRecordingFailingHelperStillFailsWhereItIsAsked(t *testing.T) {
	for _, c := range []struct {
		name, code, reason string
		err                error
	}{
		{"protocol version", "E_CAPTURE_UNAVAILABLE", "protocol_version", capturehost.ErrProtocolVersion},
		{"cannot start", "E_CAPTURE_UNAVAILABLE", "helper_missing", capturehost.ErrUnavailable},
		{"broke its protocol", "E_CAPTURE_FAILED", "protocol", capturehost.ErrProtocol},
		{"crashed", "E_CAPTURE_FAILED", "helper_lost", errors.New("exit status 3")},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := &probedCapture{fakeCapture: &fakeCapture{}, installed: true, sourcesErr: c.err}
			m := newProbedEnv(t, p)

			list, err := m.svc.RecordingList(m.as(agent), service.RecordingListRequest{})
			if err != nil || !list.Capture.Available {
				t.Fatalf("the list does not start the helper, so it cannot know: %+v, %v", list.Capture, err)
			}

			_, err = m.svc.RecordingSources(m.as(agent), service.RecordingSourcesRequest{})

			se := serviceError(t, err)
			if se.Code != c.code || se.Details["reason"] != c.reason {
				t.Errorf("sources = %s %v, want %s %q", se.Code, se.Details, c.code, c.reason)
			}
		})
	}
}

func TestRecordingListCaptureNeedsTheReadScopeLikeTheSources(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{with: func(_ *env, o *service.Options) { o.CaptureReason = "helper_missing" }})
	nothing := service.WithCaller(
		context.Background(),
		service.Caller{Actor: agent, Scopes: []string{service.ScopeEdit}},
	)

	list, err := m.svc.RecordingList(nothing, service.RecordingListRequest{})
	if code(err) != "E_FORBIDDEN" || list != nil {
		t.Errorf("list without read = %v, %v", list, err)
	}

	if _, err := m.svc.RecordingSources(nothing, service.RecordingSourcesRequest{}); code(err) != "E_FORBIDDEN" {
		t.Errorf("sources without read = %v", err)
	}
}

// A server in network mode never captures its own screen. A signed-in user asks as before and learns the one
// reason RecordingSources would give, nothing else.
func TestRecordingListInNetworkModeSaysNetworkMode(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{with: func(_ *env, o *service.Options) { o.CaptureReason = "network_mode" }})
	user := service.WithCaller(
		context.Background(),
		service.Caller{Actor: "user:u1", Scopes: service.AllScopes, OwnerUserID: "u1", Browser: true},
	)

	list, err := m.svc.RecordingList(user, service.RecordingListRequest{})
	if err != nil || list.Capture.Available || list.Capture.Reason != "network_mode" {
		t.Fatalf("capture = %+v, %v", list, err)
	}

	if _, err := m.svc.RecordingSources(
		user,
		service.RecordingSourcesRequest{},
	); serviceError(t, err).Details["reason"] != "network_mode" {
		t.Errorf("sources = %v", err)
	}
}
