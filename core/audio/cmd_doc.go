package audio

import (
	"strings"

	"github.com/AlexGalhardo/stuarty/core/command"
)

func init() {
	register(
		command.DefineIn(command.Spec{
			Name:    "audio.create",
			Summary: "Sets the name and the sample rate of a new, empty sound.",
			Description: "The service issues it when it makes a document; the rate is 48000 (the default) or 44100 and " +
				"cannot change once the sound has a clip.",
			Example: `{"name": "Episode 12", "sample_rate": 48000}`,
			Errors:  []string{command.CodeValidation, command.CodeInvalidState},
			Scope:   command.ScopeEdit,
		}, applyCreate),
		command.DefineIn(command.Spec{
			Name:        "audio.set",
			Summary:     "Renames the sound.",
			Description: "Changes the name of the sound, which is also the title of an exported file.",
			Example:     `{"name": "Episode 12, final"}`,
			Errors:      []string{command.CodeValidation},
			Scope:       command.ScopeEdit,
		}, applySet),
	)
}

type createArgs struct {
	Name       string `json:"name,omitempty"        max:"120"`
	SampleRate *int   `json:"sample_rate,omitempty" max:"48000" min:"44100" desc:"48000 (default) or 44100."`
}

func applyCreate(_ *command.Context, d *Document, a *createArgs) error {
	if a.SampleRate != nil {
		if *a.SampleRate != Rate48k && *a.SampleRate != Rate44k {
			return invalid("args.sample_rate", "args.sample_rate %d is not 44100 or 48000.", *a.SampleRate).
				WithHint("Send 48000 or 44100.")
		}

		if _, clips := Counts(d); clips > 0 && *a.SampleRate != d.SampleRate {
			return command.Errorf(command.CodeInvalidState, "The sound already has clips, so its rate cannot change.").
				WithHint("Make a new sound at the other rate.").WithPath("args.sample_rate")
		}

		d.SampleRate = *a.SampleRate
	}

	if d.SampleRate == 0 {
		d.SampleRate = Rate48k
	}

	name := strings.TrimSpace(a.Name)
	if name == "" && d.Name == "" {
		name = "Untitled sound"
	}

	if name != "" {
		d.Name = name
	}

	return nil
}

type setArgs struct {
	Name string `json:"name" min:"1" max:"120"`
}

func applySet(_ *command.Context, d *Document, a *setArgs) error {
	name := strings.TrimSpace(a.Name)
	if name == "" {
		return invalid("args.name", "args.name is empty.").WithHint("Send a name of 1 to 120 characters.")
	}

	d.Name = name

	return nil
}
