package chat

import (
	"encoding/json"
	"testing"
)

func TestCanonicalArguments(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ raw, want, action string }{
		{`{}`, `{}`, ""},
		{` { "b" : 1.50 , "a" : "<é>" } `, `{"a":"<é>","b":1.50}`, ""},
		{`{"action":"list"}`, `{"action":"list"}`, "list"},
		{`{"action":"write","action":"list"}`, `{"action":"list"}`, "list"},
		{`{"action":"list","action":null}`, `{"action":null}`, ""},
		{`{"action":"write"}`, `{"action":"write"}`, "write"},
		{`{"action":["list"]}`, `{"action":["list"]}`, ""},
		{`{"n":12345678901234567890}`, `{"n":12345678901234567890}`, ""},
		{`{"operations":[{"op":"a","op":"b","args":{"Name":1,"name":2}}]}`,
			`{"operations":[{"args":{"Name":1,"name":2},"op":"b"}]}`, ""},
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
	} {
		if got, _, ok := CanonicalArguments(json.RawMessage(raw)); ok {
			t.Errorf("%s was accepted as %s", raw, got)
		}
	}
}
