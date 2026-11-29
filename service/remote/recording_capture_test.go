package remote

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

// The remote client carries `capture` of the list of recordings, and the error of the sources as it is
// (SDD-025 section 21.8).
func TestRemoteRecordingListCarriesTheStateOfCapture(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		body string
		want service.CaptureState
	}{
		"missing":   {`{"recordings":[],"capture":{"available":false,"reason":"helper_missing"}}`, service.CaptureState{Reason: "helper_missing"}},
		"available": {`{"recordings":[],"capture":{"available":true}}`, service.CaptureState{Available: true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var got seen

			c := server(t, 200, tc.body, &got)

			res, err := c.RecordingList(asCLI("cli"), service.RecordingListRequest{})
			if err != nil || res.Capture != tc.want {
				t.Fatalf("capture = %+v, %v, want %+v", res, err, tc.want)
			}

			if got.method != "GET" || got.path != "/api/v1/recordings" {
				t.Errorf("request = %+v", got)
			}
		})
	}
}

// A server older than `capture` did not say whether capture is here, so the client does not say it either, and the
// CLI and the MCP tool still have a text to print.
func TestRemoteRecordingListOfAnOlderServer(t *testing.T) {
	t.Parallel()

	var got seen

	const body = `{"recordings":[{"recording_id":"rec_0123456789","text":"Recording rec_0123456789 is ready."}]}`

	c := server(t, 200, body, &got)

	res, err := c.RecordingList(asCLI("cli"), service.RecordingListRequest{ProjectID: "prj_a"})
	if err != nil {
		t.Fatal(err)
	}

	if want := "1 recording(s)\nRecording rec_0123456789 is ready."; res.Text != want {
		t.Errorf("text = %q, want %q", res.Text, want)
	}

	raw, err := json.Marshal(res)
	if err != nil || strings.Contains(string(raw), `"capture"`) {
		t.Errorf("the client says something about capture: %s, %v", raw, err)
	}

	if got.path != "/api/v1/projects/prj_a/recordings" {
		t.Errorf("path = %s", got.path)
	}
}

func TestRemoteRecordingSourcesKeepsTheCaptureError(t *testing.T) {
	t.Parallel()

	var got seen

	c := server(t, 503, `{"type":"urn:stuarty:error:E_CAPTURE_UNAVAILABLE","title":"E_CAPTURE_UNAVAILABLE","status":503,
		"code":"E_CAPTURE_UNAVAILABLE","message":"screen capture is not available here: the capture helper is not installed.",
		"details":{"reason":"helper_missing"}}`, &got)

	_, err := c.RecordingSources(asCLI("cli"), service.RecordingSourcesRequest{})

	var se *service.Error
	if !errors.As(err, &se) || se.Code != "E_CAPTURE_UNAVAILABLE" || se.Details["reason"] != "helper_missing" {
		t.Fatalf("err = %#v", err)
	}

	if got.path != "/api/v1/recording/sources" {
		t.Errorf("path = %s", got.path)
	}
}
