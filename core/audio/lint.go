package audio

import (
	"fmt"
	"math"
	"slices"

	"github.com/AlexGalhardo/stuarty/core/lint"
)

// The lint codes of an audio document (SDD-026 section 6). The findings are those of core/lint; the rules are not
// in its catalogue, which is the video's.
const (
	CodeClipping   = "L_AUDIO_CLIPPING"
	CodeLUFSTarget = "L_AUDIO_LUFS_TARGET"
	CodeDeadAir    = "L_AUDIO_DEAD_AIR"
	CodeMonoCompat = "L_AUDIO_MONO_COMPAT"
	CodeEmpty      = "L_AUDIO_EMPTY"
)

// The thresholds of the rules.
const (
	ClippingDBTP   = -0.1 // a true peak above this is clipping
	LUFSTolerance  = 1.0  // LU away from the target before the lint says so
	DeadAirSeconds = 3    // a stretch with no clip sounding that is longer than this
	MonoLossDB     = 3.0  // the mono sum this far under the stereo level is a phase problem
)

// LintRule describes a rule for the surfaces.
type LintRule struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Blocking bool   `json:"blocking"`
}

// LintCatalog lists the rules.
func LintCatalog() []LintRule {
	return []LintRule{
		{CodeEmpty, "warning", false},
		{CodeClipping, "warning", false},
		{CodeLUFSTarget, "warning", false},
		{CodeDeadAir, "warning", false},
		{CodeMonoCompat, "warning", false},
	}
}

// Blocking reports whether a finding refuses an export: none does, an audio export never refuses a mix.
func Blocking(string) bool { return false }

// Levels is what the rules that need samples read: the render of the mix measured by the caller.
type Levels struct {
	IntegratedLUFS *float64
	TruePeakDBTP   *float64
	// MonoLossDB is how far the level of the mono sum is under the level of the stereo mix, in dB; 0 when the
	// channels are the same.
	MonoLossDB float64
}

// LintEnv is what the rules read besides the document.
type LintEnv struct {
	// Measure gives the levels of the mix; without it only the rules that read the structure run.
	Measure func(d *Document) (Levels, bool)
}

// Lint runs the rules on a document. Findings come in the order of the catalogue, so the same document always
// gives the same list.
func Lint(d *Document, env LintEnv) []lint.Finding {
	var out []lint.Finding

	add := func(code, item, msg, hint string, r *lint.Range) {
		out = append(out, lint.Finding{Code: code, Severity: "warning", Item: item, Range: r, Message: msg, Hint: hint})
	}

	if _, clips := Counts(d); clips == 0 {
		add(CodeEmpty, d.ID, "The sound has no clip.", "Add a clip with clip.add, or import a file.", nil)

		return out
	}

	if lv, ok := levels(d, env); ok {
		if lv.TruePeakDBTP != nil && *lv.TruePeakDBTP > ClippingDBTP {
			add(
				CodeClipping,
				d.ID,
				fmt.Sprintf(
					"The mix peaks at %.1f dBTP, above %.1f dBTP: it may clip.",
					*lv.TruePeakDBTP,
					ClippingDBTP,
				),
				"Lower the gain, or add a limiter at the end of the master chain.",
				nil,
			)
		}

		if t := d.Master.TargetLUFS; t != nil && lv.IntegratedLUFS != nil &&
			math.Abs(*lv.IntegratedLUFS-*t) > LUFSTolerance {
			add(CodeLUFSTarget, d.ID,
				fmt.Sprintf("The mix is at %.1f LUFS and its target is %.1f LUFS.", *lv.IntegratedLUFS, *t),
				"The export applies the gain to reach the target; loudness.normalize sets it.", nil)
		}

		if lv.MonoLossDB > MonoLossDB {
			add(
				CodeMonoCompat,
				d.ID,
				fmt.Sprintf(
					"The mono sum of the mix is %.1f dB under the stereo level: the channels cancel each other.",
					lv.MonoLossDB,
				),
				"Check the phase of the stereo files; a mono playback would sound hollow.",
				nil,
			)
		}
	}

	for _, g := range deadAir(d) {
		add(CodeDeadAir, d.ID,
			fmt.Sprintf("Nothing sounds from %s to %s.", Seconds(d.SampleRate, g.From), Seconds(d.SampleRate, g.To)),
			"Close the gap with clip.delete (ripple) or trim the clips around it.",
			&lint.Range{Start: g.From, End: g.To})
	}

	return out
}

func levels(d *Document, env LintEnv) (Levels, bool) {
	if env.Measure == nil {
		return Levels{}, false
	}

	return env.Measure(d)
}

// deadAir lists the stretches longer than DeadAirSeconds between the first and the last clip where no unmuted
// track has a clip.
func deadAir(d *Document) []Range {
	var spans []Range

	for i := range d.Tracks {
		if d.Tracks[i].Mute {
			continue
		}

		for _, c := range d.Tracks[i].Clips {
			spans = append(spans, Range{c.Start, c.End()})
		}
	}

	if len(spans) < 2 {
		return nil
	}

	slices.SortFunc(spans, func(a, b Range) int { return cmpInt64(a.From, b.From) })

	var out []Range

	limit := int64(DeadAirSeconds) * int64(d.SampleRate)
	reach := spans[0].To

	for _, s := range spans[1:] {
		if s.From-reach > limit {
			out = append(out, Range{reach, s.From})
		}

		reach = max(reach, s.To)
	}

	return out
}
