package audio

import (
	"math"
	"strings"
	"sync"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/timeline"
)

// Range is a stretch of a file, in samples of the document rate; the end is exclusive.
type Range struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

// Env is what a batch needs from outside, so that the core stays pure: the same document, operations and
// environment always give the same result.
type Env struct {
	// NewIDs makes an identifier for a prefix; a command uses it only when the caller supplied no id.
	NewIDs func(prefix string) string
	// Asset says whether a content hash is a ready audio file, and gives what the core needs of it. Without it
	// every clip.add is refused with E_NOT_FOUND.
	Asset func(hash string) (AssetRef, bool)
	// Silences gives the stretches of [from, to) of a file that stay under thresholdDB for at least minSamples.
	// Without it clip.remove_silences is E_INVALID_STATE.
	Silences func(hash string, from, to int64, thresholdDB float64, minSamples int64) []Range
}

func (e Env) command() command.Env { return command.Env{NewIDs: e.NewIDs, Extra: &e} }

func envOf(c *command.Context) *Env {
	if e, ok := c.Env.Extra.(*Env); ok {
		return e
	}

	return &Env{NewIDs: c.Env.NewIDs}
}

var (
	registryOnce sync.Once
	registry     *command.Registry
	catalogue    []command.Command
)

// register adds a command to the catalogue; the command files call it from init.
func register(cs ...command.Command) { catalogue = append(catalogue, cs...) }

// Registry is the registry of the commands of domain audio (SDD-026 section 3).
func Registry() *command.Registry {
	registryOnce.Do(func() {
		registry = command.NewRegistry(command.DomainAudio)
		registry.MustRegister(catalogue...)
	})

	return registry
}

func invalid(path, format string, a ...any) *command.Error {
	return command.Errorf(command.CodeValidation, format, a...).WithPath(path)
}

func notFound(kind, id, path string) *command.Error {
	return command.Errorf(command.CodeNotFound, "The %s %s does not exist.", kind, id).
		WithHint("Use the id of a %s listed by the description of the sound.", kind).
		WithDetail("kind", kind).WithDetail("id", id).WithPath(path)
}

func idForm(prefix, path, id string) *command.Error {
	if id != "" && !timeline.ValidID(prefix, id) {
		return command.Errorf(command.CodeValidation, "%s %q is not a valid id.", path, id).
			WithHint("An id is %s_ and 10 characters from 0-9 and a-z, without i, l, o and u.", prefix).WithPath(path)
	}

	return nil
}

// trackFor finds a track a command is going to change: it must exist and not be locked.
func trackFor(d *Document, id, path string) (*Track, *command.Error) {
	if err := idForm(PrefixTrack, path, id); err != nil {
		return nil, err
	}

	t, ok := FindTrack(d, id)
	if !ok {
		return nil, notFound("track", id, path)
	}

	return t, nil
}

func editableTrack(d *Document, id, path string) (*Track, *command.Error) {
	t, err := trackFor(d, id, path)
	if err != nil {
		return nil, err
	}

	if t.Locked {
		return nil, command.Errorf(command.CodeInvalidState, "Track %s is locked.", id).
			WithHint("Unlock it with track.update (locked false), then change it.").WithPath(path)
	}

	return t, nil
}

// clipFor finds a clip to change, on a track that is not locked.
func clipFor(d *Document, id string) (*Clip, *Track, *command.Error) {
	const path = "args.clip_id"

	if err := idForm(PrefixClip, path, id); err != nil {
		return nil, nil, err
	}

	c, t, ok := FindClip(d, id)
	if !ok {
		return nil, nil, notFound("clip", id, path)
	}

	if t.Locked {
		return nil, nil, command.Errorf(command.CodeInvalidState, "Track %s is locked.", t.ID).
			WithHint("Unlock it with track.update (locked false), then change its clips.").WithPath(path)
	}

	return c, t, nil
}

func limit(what string, have, ceiling int) *command.Error {
	if have < ceiling {
		return nil
	}

	return command.Errorf(command.CodeLimit, "The document already has %d %s; the limit is %d.", have, what, ceiling).
		WithHint("Remove %s that you no longer need, or put the work in another sound.", what).
		WithDetail("limit", what).WithDetail("value", have).WithDetail("ceiling", ceiling)
}

// newID is the id of a new object: the caller's, which must be free, or a generated one.
func newID(c *command.Context, d *Document, prefix, supplied string) (string, *command.Error) {
	const path = "args.id"

	if err := idForm(prefix, path, supplied); err != nil {
		return "", err
	}

	id, err := c.NewID(prefix, supplied)
	if err != nil {
		return "", err
	}

	if taken(d, id) {
		return "", command.Errorf(command.CodeIDExists, "%s already exists.", id).
			WithHint("Omit id, and a new one is made.").WithPath(path)
	}

	return id, nil
}

func taken(d *Document, id string) bool {
	if _, ok := FindTrack(d, id); ok {
		return true
	}

	if _, _, ok := FindClip(d, id); ok {
		return true
	}

	if _, _, _, ok := FindFx(d, id); ok {
		return true
	}

	_, ok := FindMarker(d, id)

	return ok
}

// roundTo rounds to a number of decimals, half away from zero, so a stored value never carries float noise.
func roundTo(v float64, places int) float64 {
	p := math.Pow(10, float64(places))

	return math.Round(v*p) / p
}

// Seconds names a position in samples as seconds with milliseconds, for the text view and the messages.
func Seconds(rate int, samples int64) string {
	neg := samples < 0
	if neg {
		samples = -samples
	}

	ms := (samples*1000 + int64(rate)/2) / int64(rate)
	s := ms / 1000
	out := strings.Join([]string{pad(s/60, 1), ":", pad(s%60, 2), ".", pad(ms%1000, 3)}, "")

	if neg {
		return "-" + out
	}

	return out
}

func pad(n int64, width int) string {
	s := ""
	for v := n; ; v /= 10 {
		s = string(rune('0'+v%10)) + s

		if v < 10 {
			break
		}
	}

	for len(s) < width {
		s = "0" + s
	}

	return s
}

// MsToSamples converts milliseconds to samples of a rate, half up.
func MsToSamples(rate int, ms float64) int64 { return int64(math.Round(ms * float64(rate) / 1000)) }
