package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	core "github.com/AlexGalhardo/stuarty/core/approval"
	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/internal/testfs"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/bfl"
	"github.com/AlexGalhardo/stuarty/service/providers/elevenlabs"
	"github.com/AlexGalhardo/stuarty/service/providers/fal"
	"github.com/AlexGalhardo/stuarty/service/providers/higgsfield"
	"github.com/AlexGalhardo/stuarty/service/providers/ideogram"
	"github.com/AlexGalhardo/stuarty/service/providers/luma"
	"github.com/AlexGalhardo/stuarty/service/providers/recraft"
	"github.com/AlexGalhardo/stuarty/service/providers/replicate"
	"github.com/AlexGalhardo/stuarty/service/providers/runway"
)

// Epic 109: the nine native providers go through the same estimate and approval path as every other provider.
// The connection points at a port nothing listens on, so a Prepare that opened a connection would fail.

type nativeCase struct {
	p        providers.Provider
	capab    string
	model    string
	argsTail string
	unit     string
}

func nativeCases() []nativeCase {
	return []nativeCase{
		{higgsfield.New(), provider.CapabilityImage, higgsfield.ImageModel, `"size":"1024x1024"`, provider.UnitImage},
		{
			higgsfield.New(),
			provider.CapabilityVideo,
			higgsfield.VideoModel,
			`"seconds":5,"aspect":"16:9"`,
			provider.UnitSecond,
		},
		{fal.New(), provider.CapabilityImage, fal.ImageModel, `"size":"1024x1024"`, provider.UnitImage},
		{fal.New(), provider.CapabilityVideo, fal.VideoModel, `"seconds":5,"aspect":"16:9"`, provider.UnitSecond},
		{replicate.New(), provider.CapabilityImage, replicate.ImageModel, `"size":"1024x1024"`, provider.UnitImage},
		{
			replicate.New(),
			provider.CapabilityVideo,
			replicate.VideoModel,
			`"seconds":5,"aspect":"16:9"`,
			provider.UnitSecond,
		},
		{runway.New(), provider.CapabilityVideo, runway.Model, `"seconds":5,"aspect":"16:9"`, provider.UnitSecond},
		{luma.New(), provider.CapabilityImage, luma.ImageModel, `"size":"1024x1024"`, provider.UnitImage},
		{luma.New(), provider.CapabilityVideo, luma.VideoModel, `"seconds":5,"aspect":"16:9"`, provider.UnitSecond},
		{bfl.New(), provider.CapabilityImage, "flux-2-pro", `"size":"1024x1024"`, provider.UnitImage},
		{ideogram.New(), provider.CapabilityImage, ideogram.Model, `"size":"1024x1024"`, provider.UnitImage},
		{recraft.New(), provider.CapabilityImage, recraft.ModelV4, `"size":"1024x1024"`, provider.UnitImage},
		{
			elevenlabs.New(),
			provider.CapabilityVoice,
			"eleven_multilingual_v2",
			`"voice":"Rachel01","format":"mp3"`,
			provider.UnitMChar,
		},
	}
}

func TestNativeProviders_PrepareEstimatesFromThePersonsPriceAndOpensNothing(t *testing.T) {
	t.Parallel()

	for _, tc := range nativeCases() {
		id := tc.p.Descriptor().ID

		t.Run(id+"/"+tc.capab, func(t *testing.T) {
			t.Parallel()

			h := connectionstest.New(t, id, "http://127.0.0.1:1", "key-0123456789")
			book := providers.NewPriceBook(filepath.Join(testfs.TempDir(t), providers.PriceFile))
			reg := providers.NewRegistry(h.Manager, book, time.Now)

			if err := reg.Register(tc.p); err != nil {
				t.Fatal(err)
			}

			s := &svc{conns: h.Manager, providers: reg}
			args := `{"connection_id":"` + connectionstest.ID + `","model":"` + tc.model + `","prompt":"A red fox in the snow",`

			var prep func(context.Context, JobStartRequest) (Prepared, error)

			switch tc.capab {
			case provider.CapabilityImage:
				prep = func(ctx context.Context, r JobStartRequest) (Prepared, error) { return s.prepareImage(ctx, r) }
				args += `"count":1,` + tc.argsTail + `}`
			case provider.CapabilityVideo:
				prep = func(ctx context.Context, r JobStartRequest) (Prepared, error) { return s.prepareVideo(ctx, r) }
				args += tc.argsTail + `}`
			default:
				prep = func(ctx context.Context, r JobStartRequest) (Prepared, error) { return s.prepareVoice(ctx, r) }
				args = `{"connection_id":"` + connectionstest.ID + `","model":"` + tc.model + `","text":"Hello there",` + tc.argsTail + `}`
			}

			start := JobStartRequest{Kind: kindOf(tc.capab), Args: []byte(args)}

			// With no price the request is refused, never estimated at zero (SDD-016 section 4.2).
			if _, err := prep(context.Background(), start); err == nil {
				t.Fatal("a model with no price was estimated")
			}

			if _, err := book.Set(provider.PriceEntry{
				Provider:   id,
				Model:      tc.model,
				Currency:   "USD",
				Unit:       tc.unit,
				UnitMicros: 50_000,
			}); err != nil {
				t.Fatal(err)
			}

			got, err := prep(context.Background(), start)
			if err != nil {
				t.Fatal(err)
			}

			if got.Estimate.Micros <= 0 || got.Estimate.Currency != "USD" || got.ConnectionID != connectionstest.ID {
				t.Fatalf("prepared = %+v", got)
			}

			if !core.ValidSummary(got.Summary) {
				t.Errorf("the summary is not valid for a person: %q", got.Summary)
			}
		})
	}
}

func kindOf(capab string) string {
	switch capab {
	case provider.CapabilityImage:
		return JobImageGenerate
	case provider.CapabilityVideo:
		return JobVideoGenerate
	}

	return JobVoiceGenerate
}
