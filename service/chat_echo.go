package service

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/AlexGalhardo/stuarty/core/chat"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// maxEscapeLevels is how many times the escapes of a JSON text are read. Each level is JSON inside a string of the
// one before; a run of backslashes takes one for each power of two.
const maxEscapeLevels = 16

// stepEchoes reports whether any part of an answer holds the credential it was asked with (SDD-016 section 13.3): a
// server that speaks the protocol may repeat the key it was sent. Not only the text: the arguments of a call are
// written into the project, and the raw turn goes back to the provider. The arguments are read both as they came,
// which is what the history keeps, and in the canonical form, which is what runs.
func stepEchoes(c connections.Credential, res *providers.ChatStepResult) bool {
	if textEchoes(c, res.Text) || jsonEchoes(c, res.Raw) {
		return true
	}

	for _, call := range res.ToolCalls {
		if textEchoes(c, call.ID) || textEchoes(c, call.Name) || jsonEchoes(c, call.Arguments) {
			return true
		}

		if args, _, ok := chat.CanonicalArguments(call.Arguments); ok && jsonEchoes(c, args) {
			return true
		}
	}

	return false
}

// textEchoes looks for the credential in a text as it came and as the transcript keeps it: the recorder removes
// characters that Credential.Echoes does not, so a key with one between its characters would be whole again there.
func textEchoes(c connections.Credential, text string) bool {
	return c.Echoes(text) || c.Echoes(chat.CleanText(text))
}

// jsonEchoes looks for the credential in a JSON text as it was written and as any reader could read it. It decodes
// nothing: a decoder may stop, refuse a number, or keep one of two members, where another reader of the same text
// does not. The escapes are replaced in place and all the rest stays, so every value and member name is searched, of
// duplicates, after the end and in a text that is not JSON too. It is read again while there are escapes left, since
// a string may hold JSON; a text that still has some after the last level is taken as an echo.
func jsonEchoes(c connections.Credential, raw json.RawMessage) bool {
	text := string(raw)

	for range maxEscapeLevels {
		if textEchoes(c, text) {
			return true
		}

		next := unescapeJSON(text)
		if next == text {
			return false
		}

		text = next
	}

	return true
}

// unescapeJSON replaces each escape of a JSON string by its character, wherever it is in the text. What is not an
// escape of JSON, or is cut, stays as it is, and half of a surrogate pair is the replacement character.
func unescapeJSON(text string) string {
	if !strings.Contains(text, `\`) {
		return text
	}

	var out strings.Builder

	out.Grow(len(text))

	for len(text) > 0 {
		at := strings.IndexByte(text, '\\')
		if at < 0 {
			break
		}

		out.WriteString(text[:at])
		text = text[at:]

		plain, size := readEscape(text)
		out.WriteString(plain)

		text = text[size:]
	}

	out.WriteString(text)

	return out.String()
}

// readEscape reads the escape that text starts with: what it stands for and how long it is. The backslash alone
// stands for itself.
func readEscape(text string) (string, int) {
	if len(text) < 2 {
		return text, len(text)
	}

	switch text[1] {
	case '"', '\\', '/':
		return text[1:2], 2
	case 'b':
		return "\b", 2
	case 'f':
		return "\f", 2
	case 'n':
		return "\n", 2
	case 'r':
		return "\r", 2
	case 't':
		return "\t", 2
	}

	first, ok := readUnit(text)
	if !ok {
		return `\`, 1
	}

	if !utf16.IsSurrogate(first) {
		return string(first), 6
	}

	if second, ok := readUnit(text[6:]); ok {
		if r := utf16.DecodeRune(first, second); r != utf8.RuneError {
			return string(r), 12
		}
	}

	return string(utf8.RuneError), 6
}

// readUnit reads the four hexadecimal digits of an escape of one UTF-16 unit.
func readUnit(text string) (rune, bool) {
	if len(text) < 6 || text[0] != '\\' || text[1] != 'u' {
		return 0, false
	}

	n, err := strconv.ParseUint(text[2:6], 16, 16)

	return rune(n), err == nil
}
