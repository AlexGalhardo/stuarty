package contract

import (
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/web/contract/testenv"
)

// Where native capture is not here (SDD-025 section 21.8), the list of recordings says why, in the same words,
// through the Service, HTTP, the CLI and the MCP tool, with no error, with no recording, with one and for one
// project. Its text is the one of the service on each of them (SDD-003 section 1.2 rule 3). The sources keep their
// error on the surfaces that have them (the MCP server has no tool for them): web/app/servicetest and web/app/http
// test that.
func TestRecordingCaptureStateScenarioIsTheSameThroughEverySurface(t *testing.T) {
	for _, reason := range []string{"platform", "network_mode", "helper_missing"} {
		t.Run(reason, func(t *testing.T) {
			steps, fixtures := loadScenario(t, "recording-capture-state")
			o := testenv.Options{CaptureReason: reason}

			want := run(t, newDirectWith(t, o), steps, fixtures)
			capture := `"capture":{"available":false,"reason":"` + reason + `"}`
			one := "1 recording(s)\nRecording rec_0seed00001 is in the project as asset ast_3c5v8n2w6d"

			for step, text := range map[int]string{0: "0 recording(s)", 5: one, 6: one} {
				got := want[step]
				if got.fail != "" || !strings.Contains(got.result, capture) || !strings.HasPrefix(got.text, text) {
					t.Fatalf("step %d: the list = %q, %q, %q", step, got.result, got.text, got.fail)
				}
			}

			sameThroughEverySurfaceWith(t, "recording-capture-state", o)
		})
	}
}
