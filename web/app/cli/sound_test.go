package cli

import (
	"context"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

type soundFake struct {
	service.Service

	analyze service.SoundAnalyzeRequest
}

func (f *soundFake) SoundAnalyze(
	_ context.Context, r service.SoundAnalyzeRequest,
) (*service.SoundAnalyzeResult, error) {
	f.analyze = r

	return &service.SoundAnalyzeResult{Text: "measured"}, nil
}

// sound:analyze takes every option the HTTP API and the image tool take.
func TestSoundAnalyzeSendsEveryOption(t *testing.T) {
	t.Parallel()

	f := &soundFake{}
	h := newHarness(t)
	h.res.svc = f

	code := h.run("sound:analyze", "aud_aaaaaaaaaa", "--fx", "afx_aaaaaaaaaa", "--series", "--from", "480",
		"--until", "960")

	want := service.SoundAnalyzeRequest{
		SoundID: "aud_aaaaaaaaaa", FxID: "afx_aaaaaaaaaa", Series: true, From: 480, Until: 960,
	}
	if code != ExitOK || f.analyze != want {
		t.Errorf("sound:analyze: exit %d, %+v, want %+v", code, f.analyze, want)
	}
}
