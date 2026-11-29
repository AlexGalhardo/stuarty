package providers_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/bfl"
	"github.com/AlexGalhardo/stuarty/service/providers/fal"
	"github.com/AlexGalhardo/stuarty/service/providers/google"
	"github.com/AlexGalhardo/stuarty/service/providers/higgsfield"
	"github.com/AlexGalhardo/stuarty/service/providers/ideogram"
	"github.com/AlexGalhardo/stuarty/service/providers/luma"
	"github.com/AlexGalhardo/stuarty/service/providers/openai"
	"github.com/AlexGalhardo/stuarty/service/providers/recraft"
	"github.com/AlexGalhardo/stuarty/service/providers/replicate"
	"github.com/AlexGalhardo/stuarty/service/providers/runway"
)

// countDoer counts the requests an adapter would have sent, and sends none.
type countDoer struct{ sent int }

func (d *countDoer) Do(*http.Request) (*http.Response, error) {
	d.sent++

	return nil, outbound.ErrDestination
}

func countingCredential() (*countDoer, connections.Credential) {
	d := &countDoer{}

	return d, connections.Credential{
		Connection: connections.Connection{Endpoint: "http://127.0.0.1:1"}, Secret: []byte("k"), Client: d,
	}
}

// What the service accepts before a person is asked is what the adapter sends: for every length of a clip, with and
// without a first frame, of every model it lists and of one it does not know (SDD-016 section 5.6). A request that is
// accepted and then refused by the adapter would fail only after a person approved it.
func TestVideoLimits_AcceptOnlyWhatTheAdapterSends(t *testing.T) {
	t.Parallel()

	cases := []struct {
		gen    providers.VideoGenerator
		models []string
	}{
		{fal.New(), []string{fal.VideoModel, "owner/app"}},
		{replicate.New(), []string{replicate.VideoModel, "owner/name"}},
		{luma.New(), []string{luma.VideoModel, "another"}},
		{higgsfield.New(), []string{higgsfield.VideoModel, "owner/name"}},
		{runway.New(), []string{runway.Model}},
		{google.New(), []string{google.Model, "another"}},
	}

	prompts := []string{"fox", strings.Repeat("a", 1000), strings.Repeat("\U0001F98A", 501)}

	for _, c := range cases {
		for _, model := range c.models {
			limits := c.gen.VideoLimits(model)
			accepted := 0

			for seconds := provider.MinVideoSeconds; seconds <= provider.MaxVideoSeconds; seconds++ {
				for _, frame := range []string{"", "ast_1"} {
					for _, prompt := range prompts {
						req := provider.VideoRequest{
							Model: model, Prompt: prompt, Seconds: seconds, Aspect: limits.Bounds().Aspects[0],
							FirstFrame: frame,
						}

						if provider.ValidateVideo(req, limits) != nil {
							continue
						}

						accepted++

						var img *providers.VideoFrame
						if frame != "" {
							img = &providers.VideoFrame{Data: []byte("png"), Format: "png"}
						}

						d, cred := countingCredential()

						if _, err := c.gen.Submit(context.Background(), cred, req, img); d.sent != 1 {
							t.Errorf(
								"%s, %s, %d s, frame %q, a prompt of %d bytes: accepted before a person is asked, "+
									"and the adapter refuses it: %v",
								c.gen.Descriptor().ID,
								model,
								seconds,
								frame,
								len(prompt),
								err,
							)
						}
					}
				}
			}

			if accepted == 0 {
				t.Errorf("%s, %s: no length is accepted", c.gen.Descriptor().ID, model)
			}
		}
	}
}

// Every size and count a model shows passes the check of the request, at its longest prompt.
func TestImageLimits_EveryShownSizeAndCountIsAccepted(t *testing.T) {
	t.Parallel()

	cases := []struct {
		gen    providers.ImageGenerator
		models []string
	}{
		{bfl.New(), []string{"flux-2-pro", "flux-2-max", "flux-2-klein-4b", "flux-pro-1.1", "another"}},
		{fal.New(), []string{fal.ImageModel, "owner/app"}},
		{replicate.New(), []string{replicate.ImageModel, "owner/name"}},
		{luma.New(), []string{luma.ImageModel, luma.ImageMaxModel}},
		{higgsfield.New(), []string{higgsfield.ImageModel, "owner/name"}},
		{ideogram.New(), []string{ideogram.Model}},
		{recraft.New(), []string{recraft.ModelV3, recraft.ModelV4}},
		{openai.New(), []string{"gpt-image-1.5", "dall-e-2", "dall-e-3", "another"}},
	}

	for _, c := range cases {
		for _, model := range c.models {
			limits := c.gen.ImageLimits(model)
			b := limits.Bounds()

			sizes := b.Sizes
			if len(sizes) == 0 {
				sizes = []string{"64x64", "4096x4096"}
			}

			for _, size := range sizes {
				req := provider.ImageRequest{
					Model: model, Prompt: strings.Repeat("a", b.PromptChars), Size: size, Count: b.MaxCount,
				}

				if f := provider.ValidateImage(req, limits); f != nil {
					t.Errorf("%s, %s, %s: shown and refused: %v", c.gen.Descriptor().ID, model, size, f)
				}
			}
		}
	}
}

// The longest prompt a page documents below the 4,000 characters of the product (Recraft's appendix, and the page of
// Kling 3.0 Pro at Higgsfield, which cuts a longer one).
func TestLimits_TheShorterDocumentedPromptsAreShown(t *testing.T) {
	t.Parallel()

	if got := recraft.New().ImageLimits(recraft.ModelV3).Bounds().PromptChars; got != 1000 {
		t.Errorf("Recraft V3 = %d, want 1000", got)
	}

	if got := recraft.New().ImageLimits(recraft.ModelV4).Bounds().PromptChars; got != provider.MaxImagePrompt {
		t.Errorf("Recraft V4.1 = %d, want the limit of the product", got)
	}

	if got := higgsfield.New().VideoLimits(higgsfield.VideoModel).Bounds().PromptChars; got != 2500 {
		t.Errorf("Kling 3.0 Pro at Higgsfield = %d, want 2500", got)
	}
}
