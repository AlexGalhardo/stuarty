package cli

import (
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service"
)

// The text of provider:models says the limits its JSON and the Generate dialog say.
func TestProviderModelsText_SaysTheLimits(t *testing.T) {
	t.Parallel()

	image := provider.ImageLimits{Sizes: []string{"1024x1024"}, MaxCount: 1, MaxPrompt: 1000}.Bounds()
	luma := provider.VideoLimits{Lengths: []int{5, 10}, FirstFrameSeconds: 5, Aspects: []string{"16:9"}}.Bounds()
	runway := provider.VideoLimits{
		MinSeconds:   2,
		MaxSeconds:   10,
		MaxPrompt:    1000,
		PromptUTF16:  true,
		NoFirstFrame: true,
		Aspects:      []string{"9:16"},
	}.Bounds()
	voice := provider.VoiceLimits{Formats: []string{"mp3"}}.Bounds()

	out := providerModelsText(&service.ProviderModelsResult{Models: []service.ModelView{
		{ID: "a", Limits: &provider.ModelLimits{Image: &image, Video: &luma}},
		{ID: "b", Limits: &provider.ModelLimits{Video: &runway, Voice: &voice}},
		{ID: "text-only"},
	}})

	for _, want := range []string{
		"image: prompt up to 1000 characters; sizes: 1024x1024; up to 1 per request",
		"video: prompt up to 4000 characters; 5 or 10 seconds; aspects: 16:9; a first frame only with 5 seconds",
		"video: prompt up to 1000 UTF-16 code units; 2 to 10 seconds; aspects: 9:16; no first frame",
		"voice: text up to 4096 characters; formats: mp3",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the text has no %q:\n%s", want, out)
		}
	}
}
