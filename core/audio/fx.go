package audio

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/AlexGalhardo/stuarty/core/timeline"
)

// The kinds of effect: the six processors of SDD-004 section 7.1 and the two of SDD-026 section 5.
const (
	FxEQ             = timeline.ProcEQ
	FxCompressor     = timeline.ProcCompressor
	FxDeEsser        = timeline.ProcDeEsser
	FxGate           = timeline.ProcGate
	FxNoiseReduction = timeline.ProcNoiseReduction
	FxLimiter        = timeline.ProcLimiter
	FxReverb         = "reverb"
	FxDelay          = "delay"
)

// FxKinds lists the kinds of effect in the order of SDD-000 section 21.
var FxKinds = []string{
	FxEQ, FxCompressor, FxDeEsser, FxGate, FxNoiseReduction, FxLimiter, FxReverb, FxDelay,
}

// ValidFxKind reports whether kind is an effect of an audio document.
func ValidFxKind(kind string) bool { return slices.Contains(FxKinds, kind) }

// EQBands is the number of bands of the equaliser.
const EQBands = 6

var ownParams = map[string][]timeline.ParamSpec{
	FxReverb: {
		{Name: "room", Unit: "fraction", Min: 0, Max: 1, Default: 0.5},
		{Name: "damping", Unit: "fraction", Min: 0, Max: 1, Default: 0.5},
		{Name: "mix", Unit: "fraction", Min: 0, Max: 1, Default: 0.2},
		{Name: "predelay_ms", Unit: "ms", Min: 0, Max: 200, Default: 0},
	},
	FxDelay: {
		{Name: "time_ms", Unit: "ms", Min: 1, Max: 2000, Default: 350},
		{Name: "feedback", Unit: "fraction", Min: 0, Max: 0.95, Default: 0.35},
		{Name: "mix", Unit: "fraction", Min: 0, Max: 1, Default: 0.25},
		{Name: "lowpass_hz", Unit: "Hz", Min: 200, Max: 20000, Default: 8000},
	},
}

// FxParams lists the parameters of a kind with their unit, range and default, or nil for an unknown kind. The
// equaliser has, besides the parameters of SDD-004, the type of each band: 0 bell, 1 low shelf, 2 high shelf.
func FxParams(kind string) []timeline.ParamSpec {
	if p, ok := ownParams[kind]; ok {
		return slices.Clone(p)
	}

	out := timeline.ProcessorParams(kind)
	if kind == FxEQ {
		for n := 1; n <= EQBands; n++ {
			out = append(out, timeline.ParamSpec{
				Name: "b" + strconv.Itoa(n) + "_type", Unit: "type", Min: 0, Max: 2, Default: 0,
			})
		}
	}

	return out
}

func paramSpec(kind, name string) (timeline.ParamSpec, bool) {
	for _, s := range FxParams(kind) {
		if s.Name == name {
			return s, true
		}
	}

	return timeline.ParamSpec{}, false
}

// CheckFx returns the first problem of an effect as a message, or "": an unknown kind or parameter, or a value
// out of its range.
func CheckFx(f Fx) string {
	if !ValidFxKind(f.Kind) {
		return fmt.Sprintf("kind %q is not one of %v", f.Kind, FxKinds)
	}

	for _, name := range slices.Sorted(maps.Keys(f.Params)) {
		spec, ok := paramSpec(f.Kind, name)
		if !ok {
			return f.Kind + " has a parameter it does not define"
		}

		if msg := spec.Check(f.Params[name]); msg != "" {
			return msg
		}

		if len(name) == 7 && name[0] == 'b' && name[2:] == "_type" && f.Params[name] != float64(int(f.Params[name])) {
			return name + " must be 0, 1 or 2"
		}
	}

	if f.Kind == FxNoiseReduction {
		a, b := f.Params["profile_start_ms"], f.Params["profile_end_ms"]
		if (a != 0 || b != 0) && b-a < timeline.MinProfileMS {
			return fmt.Sprintf("the noise profile must end at least %d ms after it starts", timeline.MinProfileMS)
		}
	}

	return ""
}

// NormalizeParams removes the values equal to their default and turns an empty map into nil, so two equal effects
// have the same encoding, and rounds each value to 3 decimals.
func NormalizeParams(kind string, params map[string]float64) map[string]float64 {
	var out map[string]float64

	for name, v := range params {
		v = roundTo(v, 3)

		if s, ok := paramSpec(kind, name); ok && v == s.Default {
			continue
		}

		if out == nil {
			out = map[string]float64{}
		}

		out[name] = v
	}

	return out
}

// Value is the value of a parameter of an effect: the stored one, or its default.
func (f Fx) Value(name string) float64 {
	if v, ok := f.Params[name]; ok {
		return v
	}

	if s, ok := paramSpec(f.Kind, name); ok {
		return s.Default
	}

	return 0
}

// FullParams is every parameter of the effect with its value, stored or default.
func (f Fx) FullParams() map[string]float64 {
	out := map[string]float64{}
	for _, s := range FxParams(f.Kind) {
		out[s.Name] = f.Value(s.Name)
	}

	return out
}

// FxPresets are the names of fx.apply_preset, in the order of SDD-000 section 21.
var FxPresets = []string{
	"voice", "voice_with_music", "podcast", "clean_noisy_room", "studio", "broadcast", "room_rescue", "warm_room",
	"smooth_deesser",
}

// PresetChain is the chain of effects of a preset, with the ids empty (the command gives them), or nil for an
// unknown name. Every call returns a new slice.
func PresetChain(name string) []Fx {
	var procs []timeline.Processor

	switch name {
	case "voice", "voice_with_music", "podcast", "clean_noisy_room":
		procs = timeline.PresetChain(name)
	case "studio", "broadcast", "room_rescue":
		procs = timeline.VoicePresetChain(name)
	case "warm_room":
		return []Fx{
			{Kind: FxEQ, Enabled: true, Params: map[string]float64{
				"hp_hz": 70, "b1_hz": 120, "b1_gain_db": 2, "b1_type": 1, "b4_hz": 3500, "b4_gain_db": 1.5,
			}},
			{
				Kind:    FxCompressor,
				Enabled: true,
				Params:  map[string]float64{"threshold_db": -22, "ratio": 2.5, "makeup_db": 2},
			},
			{Kind: FxReverb, Enabled: true, Params: map[string]float64{"room": 0.35, "mix": 0.12}},
		}
	case "smooth_deesser":
		return []Fx{
			{Kind: FxDeEsser, Enabled: true, Params: map[string]float64{"threshold_db": -34, "ratio": 5}},
			{Kind: FxEQ, Enabled: true, Params: map[string]float64{"b6_hz": 9000, "b6_gain_db": -2, "b6_type": 2}},
		}
	default:
		return nil
	}

	out := make([]Fx, 0, len(procs))
	for _, p := range procs {
		out = append(out, Fx{Kind: p.Kind, Enabled: !p.Disabled, Params: maps.Clone(p.Params)})
	}

	return out
}

// LoudnessPresets are the targets of loudness.normalize (SDD-026 section 3).
var LoudnessPresets = map[string]float64{
	"youtube": -14, "podcast_stereo": -16, "podcast_mono": -19, "broadcast": -23,
}

// LoudnessPresetNames lists them in the order of SDD-000 section 21.
var LoudnessPresetNames = []string{"youtube", "podcast_stereo", "podcast_mono", "broadcast"}
