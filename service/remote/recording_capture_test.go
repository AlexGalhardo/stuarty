package remote

import (
	"errors"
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
