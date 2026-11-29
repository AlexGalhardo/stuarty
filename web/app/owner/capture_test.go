package owner

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/service/config"
)

func TestLocateCaptureHelper(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "stuarty-capture.exe")

	if got := locateCaptureHelper("", dir, "windows"); got != "" {
		t.Errorf("nothing there, got %q", got)
	}

	if err := os.WriteFile(helper, []byte("x"), 0o700); err != nil {
		t.Fatal(err)
	}

	if got := locateCaptureHelper("", dir, "windows"); got != helper {
		t.Errorf("next to the binary: got %q", got)
	}

	if got := locateCaptureHelper("", dir, "linux"); got != "" {
		t.Errorf("another system looks for another name: got %q", got)
	}

	if got := locateCaptureHelper(helper, "", "windows"); got != helper {
		t.Errorf("configured: got %q", got)
	}

	if got := locateCaptureHelper("relative/stuarty-capture", dir, "windows"); got != "" {
		t.Errorf("a relative configured path is refused: got %q", got)
	}

	if got := locateCaptureHelper("", "relative", "windows"); got != "" {
		t.Errorf("a relative exec dir is refused: got %q", got)
	}
}

func TestRecordingSeconds(t *testing.T) {
	for raw, want := range map[string]int{"": 0, "60": 60, "1": 1, "14400": 14400} {
		if got, err := recordingSeconds(raw); err != nil || got != want {
			t.Errorf("%q: %d %v", raw, got, err)
		}
	}

	for _, raw := range []string{"0", "-1", "14401", "abc", "1.5"} {
		if _, err := recordingSeconds(raw); err == nil {
			t.Errorf("%q must be refused", raw)
		}
	}
}

// The reason there is no capture is what RecordingList answers without an error (SDD-025 section 21.8), so each
// reason is settled where the owner decides it.
func TestBuildCaptureSaysWhyThereIsNone(t *testing.T) {
	network := (&Owner{mode: config.ModeNetwork}).buildCapture(
		Config{Getenv: func(string) string { return "" }},
		nil,
		nil,
		ffmpeg.DetectOptions{},
		"",
	)
	if network.capturer != nil || network.reason != "network_mode" {
		t.Errorf("network mode: %+v", network)
	}

	local := (&Owner{mode: config.ModeLocal}).buildCapture(
		Config{Getenv: func(string) string { return "" }},
		nil,
		nil,
		ffmpeg.DetectOptions{},
		"",
	)
	want := "platform"
	if runtime.GOOS == "windows" {
		want = "ffmpeg_missing"
	}

	if local.capturer != nil || local.reason != want {
		t.Errorf("local without FFmpeg: %+v, want %q", local, want)
	}
}
