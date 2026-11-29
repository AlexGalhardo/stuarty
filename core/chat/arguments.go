package chat

import (
	"bytes"
	"encoding/json"
)

// CanonicalArguments is the one form of the arguments of a call that a model wrote: it is what the call is
// classified by, what the person is shown and what the server receives, so none of them can read another value
// (SDD-017 section 14.4). A member written twice keeps one value, at every level. It also returns the action, ""
// when there is none, and false when the arguments are not a JSON object or hold a member that a decoder with no
// regard to case could take for another one ("Action", or an s written as the long s): the members of the arguments
// and of each operation of an edit have plain lower-case names. The names inside a value (the fields of a template)
// are the creator's, and any name is good there.
func CanonicalArguments(raw json.RawMessage) (json.RawMessage, string, bool) {
	if !json.Valid(raw) {
		return nil, "", false
	}

	// The numbers are kept as they were written.
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	var members map[string]any
	if dec.Decode(&members) != nil || members == nil || !plainNames(members) {
		return nil, "", false
	}

	operations, _ := members["operations"].([]any)
	for _, o := range operations {
		if op, ok := o.(map[string]any); ok && !plainNames(op) {
			return nil, "", false
		}
	}

	var out bytes.Buffer

	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(members); err != nil {
		return nil, "", false
	}

	action, _ := members["action"].(string)

	return bytes.TrimSpace(out.Bytes()), action, true
}

// plainNames reports whether every member of an object has a name of a to z, 0 to 9 and _.
func plainNames(members map[string]any) bool {
	for name := range members {
		if name == "" {
			return false
		}

		for i := range len(name) {
			if c := name[i]; (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
				return false
			}
		}
	}

	return true
}
