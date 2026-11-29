package provider

import "slices"

// ModelLimits is what a screen shows of the limits of one model before a person generates (SDD-016 section 5.6):
// each member is present only for a kind of file the model may make. It is the limits the adapter documents laid over
// the limits of the product, so a number here is the one a request is checked against, and a page keeps no list of
// its own.
type ModelLimits struct {
	Image *ImageBounds `json:"image,omitempty"`
	Video *VideoBounds `json:"video,omitempty"`
	Voice *VoiceBounds `json:"voice,omitempty"`
}

// ImageBounds are the limits of an image request.
type ImageBounds struct {
	// PromptChars is the longest prompt, in characters.
	PromptChars int `json:"prompt_chars"`
	// Sizes are the only sizes the model makes ("<width>x<height>"); empty when any size within MinSide and MaxSide
	// is accepted.
	Sizes   []string `json:"sizes,omitempty"`
	MinSide int      `json:"min_side"`
	MaxSide int      `json:"max_side"`
	// MaxCount is the most images in one request.
	MaxCount int `json:"max_count"`
}

// VideoBounds are the limits of a video request.
type VideoBounds struct {
	PromptChars int `json:"prompt_chars"`
	// PromptUTF16 is true when the prompt is counted in UTF-16 code units, so an emoji counts as two or more.
	PromptUTF16 bool `json:"prompt_utf16,omitempty"`
	MinSeconds  int  `json:"min_seconds"`
	MaxSeconds  int  `json:"max_seconds"`
	// Lengths are the only lengths the model makes, in seconds; empty when every whole second within MinSeconds and
	// MaxSeconds is accepted.
	Lengths []int `json:"lengths,omitempty"`
	// Aspects are the aspect ratios the model makes.
	Aspects []string `json:"aspects"`
	// FirstFrame is true when the model takes an image as the first frame.
	FirstFrame bool `json:"first_frame"`
	// FirstFrameSeconds is the only length of a clip with a first frame; absent when any accepted length takes one.
	FirstFrameSeconds int `json:"first_frame_seconds,omitempty"`
}

// VoiceBounds are the limits of a speech request.
type VoiceBounds struct {
	// TextChars is the longest text, in characters.
	TextChars int      `json:"text_chars"`
	Formats   []string `json:"formats"`
}

// Bounds is the limit of an image request that ValidateImage applies for the limits the adapter documents.
func (l ImageLimits) Bounds() ImageBounds {
	b := ImageBounds{
		PromptChars: MaxImagePrompt, Sizes: slices.Clone(l.Sizes), MinSide: MinImageSide, MaxSide: MaxImageSide,
		MaxCount: MaxImageCount,
	}

	if l.MaxPrompt > 0 {
		b.PromptChars = min(b.PromptChars, l.MaxPrompt)
	}

	if l.MaxCount > 0 {
		b.MaxCount = min(b.MaxCount, l.MaxCount)
	}

	return b
}

// Bounds is the limit of a video request that ValidateVideo applies for the limits the adapter documents.
func (l VideoLimits) Bounds() VideoBounds {
	b := VideoBounds{
		PromptChars: MaxVideoPrompt, MinSeconds: MinVideoSeconds, MaxSeconds: MaxVideoSeconds,
		PromptUTF16: l.PromptUTF16, Lengths: slices.Clone(l.Lengths),
		Aspects: slices.Clone(VideoAspects), FirstFrame: !l.NoFirstFrame,
	}

	if b.FirstFrame {
		b.FirstFrameSeconds = l.FirstFrameSeconds
	}

	if len(l.Lengths) > 0 {
		b.MinSeconds = max(b.MinSeconds, slices.Min(l.Lengths))
		b.MaxSeconds = min(b.MaxSeconds, slices.Max(l.Lengths))
	}

	if l.MaxPrompt > 0 {
		b.PromptChars = min(b.PromptChars, l.MaxPrompt)
	}

	if l.MinSeconds > 0 {
		b.MinSeconds = max(b.MinSeconds, l.MinSeconds)
	}

	if l.MaxSeconds > 0 {
		b.MaxSeconds = min(b.MaxSeconds, l.MaxSeconds)
	}

	if len(l.Aspects) > 0 {
		b.Aspects = slices.DeleteFunc(
			slices.Clone(VideoAspects),
			func(a string) bool { return !slices.Contains(l.Aspects, a) },
		)
	}

	return b
}

// Bounds is the limit of a speech request that ValidateVoice applies for the limits the adapter documents.
func (l VoiceLimits) Bounds() VoiceBounds {
	b := VoiceBounds{TextChars: DefaultVoiceChars, Formats: slices.Clone(VoiceFormats)}

	if l.MaxChars > 0 {
		b.TextChars = l.MaxChars
	}

	if len(l.Formats) > 0 {
		b.Formats = slices.DeleteFunc(
			slices.Clone(VoiceFormats),
			func(f string) bool { return !slices.Contains(l.Formats, f) },
		)
	}

	return b
}
