package connection

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// ErrAmbiguousJSON is a document that two parsers may read differently.
var ErrAmbiguousJSON = errors.New("connection: the JSON is not one unambiguous document")

// level is one open object or array of a document; names is nil for an array.
type level struct {
	names map[string]bool
	// value says that the next token of an object is the value of a member, not its name.
	value bool
}

// CheckJSON accepts raw only when every parser reads the same thing in it: valid UTF-8, one value with
// nothing after it, and no object that names a member twice. encoding/json takes the last of two equal
// members, merges nested ones and ignores the first, so a document could be shown as one thing and used
// as another.
func CheckJSON(raw []byte) error {
	if !utf8.Valid(raw) {
		return ErrAmbiguousJSON
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	var open []level

	for {
		tok, err := dec.Token()
		if err != nil {
			return ErrAmbiguousJSON
		}

		switch d, isDelim := tok.(json.Delim); {
		case isDelim && (d == '{' || d == '['):
			l := level{}
			if d == '{' {
				l.names = map[string]bool{}
			}

			open = append(open, l)

			continue
		case isDelim:
			open = open[:len(open)-1]
		case len(open) > 0 && open[len(open)-1].names != nil && !open[len(open)-1].value:
			name, _ := tok.(string)
			if open[len(open)-1].names[name] {
				return ErrAmbiguousJSON
			}

			open[len(open)-1].names[name] = true
			open[len(open)-1].value = true

			continue
		}

		// A value has ended: of the document, or of a member whose object expects a name next.
		if len(open) == 0 {
			break
		}

		open[len(open)-1].value = false
	}

	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return ErrAmbiguousJSON
	}

	return nil
}

// decode reads a credential document strictly: one JSON object of at most MaxSecretDocument bytes that
// CheckJSON accepts, with no unknown member. encoding/json also matches a member without regard to the
// case ("Command" sets command); the members of a document are lower-case ASCII, so any other spelling is
// refused.
func decode(raw []byte, into any) *FieldError {
	if len(raw) == 0 || len(raw) > MaxSecretDocument {
		return bad("secret", "must be a JSON document of 1 to %d bytes", MaxSecretDocument)
	}

	// The text of a decoding error can quote the input, which holds a credential: say only where.
	var members map[string]json.RawMessage
	if CheckJSON(raw) != nil || json.Unmarshal(raw, &members) != nil || members == nil {
		return bad("secret", "is not a valid credential document")
	}

	for name := range members {
		if strings.ContainsFunc(name, func(r rune) bool { return (r < 'a' || r > 'z') && r != '_' }) {
			return bad("secret", "is not a valid credential document")
		}
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if dec.Decode(into) != nil {
		return bad("secret", "is not a valid credential document")
	}

	return nil
}
