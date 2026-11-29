package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/service/connections"
)

func TestUnescapeJSONReplacesEachEscapeInPlace(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		``:                          ``,
		`plain`:                     `plain`,
		`\"\\\/\b\f\n\r\t`:          "\"\\/\b\f\n\r\t",
		`a\u0062c\u00E9`:            "abcé",
		`\ud83d\ude00!`:             "😀!",
		`\ud83d!`:                   "\ufffd!",
		`\ud83d\u0041`:              "\ufffdA",
		`\\u0041`:                   `\u0041`,
		`\u12`:                      `\u12`,
		`\u+041 \x \`:               `\u+041 \x \`,
		`{"a":1e400,"a":"\u0062"} `: `{"a":1e400,"a":"b"} `,
	} {
		if got := unescapeJSON(text); got != want {
			t.Errorf("unescapeJSON(%q) = %q, want %q", text, got, want)
		}
	}

	// For one JSON string it is what the decoder reads.
	for _, text := range []string{`"\u0073\u006b-\"x\\"`, `"\ud83d\ude00 \n"`, `"\ude00 \ud83d"`} {
		var want string
		if err := json.Unmarshal([]byte(text), &want); err != nil {
			t.Fatal(err)
		}

		if got := unescapeJSON(text[1 : len(text)-1]); got != want {
			t.Errorf("unescapeJSON(%s) = %q, the decoder reads %q", text, got, want)
		}
	}
}

// A text whose escapes go deeper than the check reads is taken as an echo, and an ordinary one is not.
func TestSecurity_T203_EscapesDeeperThanTheCheckReadsAreAnEcho(t *testing.T) {
	t.Parallel()

	c := connections.Credential{Secret: []byte("sk-fake-CANARY-1234567890")}

	nested := func(text string, levels int) json.RawMessage {
		for range levels {
			raw, err := json.Marshal(text)
			if err != nil {
				t.Fatal(err)
			}

			text = string(raw)
		}

		return json.RawMessage(text)
	}

	if !jsonEchoes(c, json.RawMessage(`"`+strings.Repeat(`\`, 1<<(maxEscapeLevels+1))+`"`)) {
		t.Error("a text that still has escapes after the last level must be taken as an echo")
	}

	// The whole key as escapes, some levels down: no part of it is in the text as it came.
	var hidden strings.Builder
	for _, r := range string(c.Secret) {
		fmt.Fprintf(&hidden, "%cu%04x", '\\', r)
	}

	deep := nested(hidden.String(), 4)
	if textEchoes(c, string(deep)) {
		t.Fatal("the case must hide the key from a search of the text")
	}

	if !jsonEchoes(c, deep) {
		t.Error("a key that is all escapes must be found inside JSON in a string")
	}

	// And with some characters as they are.
	if !jsonEchoes(c, nested(`\u0073k-fake-\u0043ANARY\u002d1234567890`, 4)) {
		t.Error("a key inside JSON in a string must be found")
	}

	for _, raw := range []json.RawMessage{
		nil, json.RawMessage(`{}`), json.RawMessage(`{"n":1e400,"path":"C:\\new\\user\\table"}`),
		nested(`{"a":"b \"c\" \\ d"}`, 4),
	} {
		if jsonEchoes(c, raw) {
			t.Errorf("%s has no key", raw)
		}
	}
}
