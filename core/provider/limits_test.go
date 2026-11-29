package provider

import (
	"reflect"
	"testing"
)

func TestBounds_ImageIsTheLimitsOfTheProductLaidUnderTheAdapters(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   ImageLimits
		want ImageBounds
	}{
		{"none documented", ImageLimits{}, ImageBounds{
			PromptChars: 4000, MinSide: 64, MaxSide: 4096, MaxCount: 10,
		}},
		{"sizes and one image", ImageLimits{Sizes: []string{"1024x1024", "1792x1024"}, MaxCount: 1}, ImageBounds{
			PromptChars: 4000, Sizes: []string{"1024x1024", "1792x1024"}, MinSide: 64, MaxSide: 4096, MaxCount: 1,
		}},
		{"a count above the product's is held to it", ImageLimits{MaxCount: 99}, ImageBounds{
			PromptChars: 4000, MinSide: 64, MaxSide: 4096, MaxCount: 10,
		}},
		{"a shorter prompt", ImageLimits{MaxPrompt: 1000}, ImageBounds{
			PromptChars: 1000, MinSide: 64, MaxSide: 4096, MaxCount: 10,
		}},
		{"a longer prompt is held to the product's", ImageLimits{MaxPrompt: 9000}, ImageBounds{
			PromptChars: 4000, MinSide: 64, MaxSide: 4096, MaxCount: 10,
		}},
	}

	for _, c := range cases {
		if got := c.in.Bounds(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestBounds_VideoKeepsOnlyTheAspectsTheProductKnows(t *testing.T) {
	t.Parallel()

	got := VideoLimits{
		MinSeconds:   2,
		MaxSeconds:   10,
		Aspects:      []string{"9:16", "16:9", "21:9"},
		NoFirstFrame: true,
		MaxPrompt:    1000,
	}.Bounds()
	want := VideoBounds{
		PromptChars: 1000, MinSeconds: 2, MaxSeconds: 10, Aspects: []string{"16:9", "9:16"}, FirstFrame: false,
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	if all := (VideoLimits{}).Bounds(); all.MinSeconds != 1 || all.MaxSeconds != 60 || len(all.Aspects) != 5 ||
		!all.FirstFrame {
		t.Errorf("nothing documented = %+v", all)
	}

	if over := (VideoLimits{MinSeconds: 0, MaxSeconds: 600}).Bounds(); over.MaxSeconds != 60 {
		t.Errorf("a length above the product's is held to it: %+v", over)
	}
}

func TestBounds_VoiceFormats(t *testing.T) {
	t.Parallel()

	got := VoiceLimits{MaxChars: 5000, Formats: []string{"wav", "mp3", "ogg"}}.Bounds()
	if got.TextChars != 5000 || !reflect.DeepEqual(got.Formats, []string{"mp3", "wav"}) {
		t.Errorf("got %+v", got)
	}

	if def := (VoiceLimits{}).Bounds(); def.TextChars != 4096 || len(def.Formats) != 5 {
		t.Errorf("nothing documented = %+v", def)
	}
}

// What a screen shows is what a request is checked against: a request at the edge of the bounds is accepted and one
// past it is refused, by the same validators the service uses.
func TestBounds_AreTheLimitsOfTheValidators(t *testing.T) {
	t.Parallel()

	long := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = 'a'
		}

		return string(b)
	}

	il := ImageLimits{MaxPrompt: 1000, MaxCount: 2}
	ib := il.Bounds()

	if f := ValidateImage(
		ImageRequest{Model: "m", Prompt: long(ib.PromptChars), Size: "1024x1024", Count: ib.MaxCount},
		il,
	); f != nil {
		t.Errorf("the edge of the image bounds is refused: %v", f)
	}

	if f := ValidateImage(
		ImageRequest{Model: "m", Prompt: long(ib.PromptChars + 1), Size: "1024x1024", Count: 1},
		il,
	); f == nil {
		t.Error("a prompt past the bound is accepted")
	}

	vl := VideoLimits{MaxPrompt: 1000, MinSeconds: 2, MaxSeconds: 10}
	vb := vl.Bounds()

	if f := ValidateVideo(
		VideoRequest{Model: "m", Prompt: long(vb.PromptChars), Seconds: vb.MaxSeconds, Aspect: "16:9"},
		vl,
	); f != nil {
		t.Errorf("the edge of the video bounds is refused: %v", f)
	}

	if f := ValidateVideo(
		VideoRequest{Model: "m", Prompt: long(vb.PromptChars + 1), Seconds: 5, Aspect: "16:9"},
		vl,
	); f == nil {
		t.Error("a video prompt past the bound is accepted")
	}
}
