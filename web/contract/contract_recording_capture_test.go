package contract

import (
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/web/contract/testenv"
)

// Where native capture is not here (SDD-025 section 21.8), the list of recordings says why, in the same words,
// through the Service, HTTP, the CLI and the MCP tool, with no error. The sources keep their error on the surfaces
// that have them (the MCP server has no tool for them): web/app/servicetest and web/app/http test that.
func TestRecordingCaptureStateScenarioIsTheSameThroughEverySurface(t *testing.T) {
	for _, reason := range []string{"platform", "network_mode", "helper_missing"} {
		t.Run(reason, func(t *testing.T) {
			steps, _ := loadScenario(t, "recording-capture-state")
			o := testenv.Options{CaptureReason: reason}

			want := run(t, newDirectWith(t, o), steps, nil)

			if want[0].fail != "" ||
				!strings.Contains(want[0].result, `"capture":{"available":false,"reason":"`+reason+`"}`) {
				t.Fatalf("the list = %q, %q", want[0].result, want[0].fail)
			}

			sameThroughEverySurfaceWith(t, "recording-capture-state", o)
		})
	}
}
