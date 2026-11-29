package chat

import (
	"encoding/json"
	"fmt"
	"testing"
)

// escape is a character as a JSON escape. It is made here, not written in the cases, so that no editor can turn it
// into the character.
func escape(r rune) string { return fmt.Sprintf("%cu%04x", '\\', r) }

func TestCanonicalArguments(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ raw, want, action string }{
		{`{}`, `{}`, ""},
		{` { "b" : 1.50 , "a" : "<é>" } `, `{"a":"<é>","b":1.50}`, ""},
		{`{"action":"list"}`, `{"action":"list"}`, "list"},
		{`{"action":"write","action":"list"}`, `{"action":"list"}`, "list"},
		{`{"action":"list","action":null}`, `{"action":null}`, ""},
		{`{"` + escape('a') + `ction":"write"}`, `{"action":"write"}`, "write"},
		{`{"action":["list"]}`, `{"action":["list"]}`, ""},
		{`{"n":12345678901234567890}`, `{"n":12345678901234567890}`, ""},
		{
			`{"operations":[{"op":"a","op":"b","args":{"Name":1,"name":2}}]}`,
			`{"operations":[{"args":{"Name":1,"name":2},"op":"b"}]}`, "",
		},
		{`{"values":{"Name":"x","name":"y"}}`, `{"values":{"Name":"x","name":"y"}}`, ""},
	} {
		got, action, ok := CanonicalArguments(json.RawMessage(tc.raw))
		if !ok || string(got) != tc.want || action != tc.action {
			t.Errorf("%s = %s, %q, %v; want %s, %q", tc.raw, got, action, ok, tc.want, tc.action)
		}
	}

	for _, raw := range []string{
		``, `null`, `[]`, `"x"`, `{"a":1`, `{} {}`, `{"half`,
		`{"action":"list","Action":"write"}`, `{"ACTION":"write"}`, `{"":1}`, `{"project id":1}`,
		"{\"poſt\":1}", "{\"Kind\":1}",
		`{"operations":[{"op":"a"},{"op":"b","Op":"c"}]}`,
		`{"action":"list","` + escape('A') + `ction":"write"}`,
		// The long s and the Kelvin sign, which a decoder with no regard to case reads as s and k.
		`{"po` + escape(0x17F) + `t":1}`, `{"` + escape(0x212A) + `ind":1}`,
	} {
		if got, _, ok := CanonicalArguments(json.RawMessage(raw)); ok {
			t.Errorf("%s was accepted as %s", raw, got)
		}
	}
}
