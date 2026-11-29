package mcp

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
)

// soundOptions is the member `options` of the image tool with domain=audio: the options HTTP and the CLI carry as
// members of a request, in one object so the tool definition stays inside the budget of NFR-020 (SDD-003 section
// 2.5.2). command_help with domain=audio lists them.
type soundOptions struct {
	ProjectID   string `json:"project_id"`
	SampleRate  int    `json:"sample_rate"`
	WaitMS      int    `json:"wait_ms"`
	ID          string `json:"id"`
	Cursor      string `json:"cursor"`
	Limit       int    `json:"limit"`
	BitDepth    int    `json:"bit_depth"`
	BitrateKbps int    `json:"bitrate_kbps"`
	VBRQuality  *int   `json:"vbr_quality"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	Album       string `json:"album"`
	Date        string `json:"date"`
	Comment     string `json:"comment"`
	ToLibrary   bool   `json:"to_library"`
	From        int64  `json:"from"`
	Until       int64  `json:"until"`
	Series      bool   `json:"series"`
	FxID        string `json:"fx_id"`
}

// soundOptionNames are the options each action uses; an option of another action is refused.
var soundOptionNames = map[string][]string{
	"create": {"project_id", "sample_rate", "wait_ms", "id"},
	"list":   {"project_id", "cursor", "limit"},
	"export": {
		"bit_depth", "bitrate_kbps", "vbr_quality", "title", "artist", "album", "date", "comment", "to_library",
	},
	"analyze": {"from", "until", "series", "fx_id"},
}

// parseSoundOptions reads `options` for an action: an unknown option, or one the action does not use, is refused
// by name.
func parseSoundOptions(action string, raw json.RawMessage) (soundOptions, error) {
	var (
		opts  soundOptions
		given map[string]json.RawMessage
	)

	if len(raw) == 0 {
		return opts, nil
	}

	if json.Unmarshal(raw, &given) != nil {
		return opts, &service.Error{
			Code: command.CodeValidation, Path: "options", Message: "options must be an object.",
		}
	}

	used := soundOptionNames[action]

	for _, name := range slices.Sorted(maps.Keys(given)) {
		if !slices.Contains(used, name) {
			hint := "the options of " + action + ": none"
			if len(used) > 0 {
				hint = "the options of " + action + " are " + strings.Join(used, ", ")
			}

			return opts, &service.Error{
				Code: command.CodeValidation, Path: "options." + name,
				Message: name + " is not an option of the action " + action + ".", Hint: hint,
			}
		}
	}

	if err := json.Unmarshal(raw, &opts); err != nil {
		refused := &service.Error{
			Code: command.CodeValidation, Path: "options", Message: "an option has the wrong type.",
			Hint: "command_help with domain=audio lists the options",
		}

		if te, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
			want := "text"

			if kind := te.Type.Kind(); kind == reflect.Bool {
				want = "true or false"
			} else if kind != reflect.String {
				want = "a whole number"
			}

			refused.Path, refused.Message = "options."+te.Field, te.Field+" must be "+want+"."
		}

		return opts, refused
	}

	return opts, nil
}
