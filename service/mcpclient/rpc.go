package mcpclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
)

const methodInitialize = "initialize"

// maxServerID is the longest id of a request of the server that is sent back to it.
const maxServerID = 256

var errNotAMessage = errors.New("mcpclient: not a JSON-RPC message")

// message is a JSON-RPC 2.0 message in either direction.
type message struct {
	// ID is the JSON text of the id, a string or a number; empty when there is none, or when it is null.
	ID     string
	Method string
	// Result is set for a result, and Error for an error: a response has exactly one of them.
	Result json.RawMessage
	Error  *rpcError
}

type rpcError struct {
	Code int `json:"code"`
}

// parseMessage reads a message of the server. Its members are taken by their exact names from a document
// that CheckJSON accepts, so "ID" or a second "id" never decides which request a message answers.
func parseMessage(raw []byte) (message, error) {
	var members map[string]json.RawMessage
	if coreconn.CheckJSON(raw) != nil || json.Unmarshal(raw, &members) != nil {
		return message{}, errNotAMessage
	}

	if string(members["jsonrpc"]) != `"2.0"` {
		return message{}, errNotAMessage
	}

	var m message

	if method, ok := members["method"]; ok && (json.Unmarshal(method, &m.Method) != nil || m.Method == "") {
		return message{}, errNotAMessage
	}

	if id := string(members["id"]); id != "" && id != "null" {
		if id[0] != '"' && id[0] != '-' && (id[0] < '0' || id[0] > '9') || len(id) > maxServerID {
			return message{}, errNotAMessage
		}

		m.ID = id
	}

	if e := members["error"]; len(e) > 0 && string(e) != "null" {
		if json.Unmarshal(e, &m.Error) != nil {
			return message{}, errNotAMessage
		}
	}

	m.Result = members["result"]

	// Every result of MCP is an object, so a null is not one: read as a result, it would be an empty success.
	if len(m.Result) > 0 && m.Result[0] != '{' {
		return message{}, errNotAMessage
	}

	answers := 0
	if m.Error != nil {
		answers++
	}

	if len(m.Result) > 0 {
		answers++
	}

	if m.Method != "" && answers != 0 || m.Method == "" && answers != 1 {
		return message{}, errNotAMessage
	}

	return m, nil
}

// isServerRequest says whether m is a request of the server to the client (it has an id and a method).
func (m *message) isServerRequest() bool { return m.Method != "" && m.ID != "" }

// answers says whether m is the response to the request with this id.
func (m *message) answers(id int64) bool {
	return m.Method == "" && m.ID == strconv.FormatInt(id, 10)
}

// outcome turns the response to a request into its result or its error. The text of an error of the
// server is not kept: it is untrusted and a code says all that is needed.
func (m *message) outcome() (json.RawMessage, error) {
	if m.Error != nil {
		return nil, &Error{Kind: KindServer, Code: m.Error.Code}
	}

	return m.Result, nil
}

// requestLine is the request of the client as one JSON document.
func requestLine(id int64, method string, params any) ([]byte, error) {
	m := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		m["params"] = params
	}

	return json.Marshal(m)
}

// notificationLine is a notification of the client: a request with no id.
func notificationLine(method string, params any) ([]byte, error) {
	m := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		m["params"] = params
	}

	return json.Marshal(m)
}

// cancelLine is the notification that a request was given up on. The specification forbids it for
// initialize.
func cancelLine(id int64, method string) ([]byte, error) {
	if method == methodInitialize {
		return nil, errNotAMessage
	}

	return notificationLine("notifications/cancelled", map[string]any{"requestId": id, "reason": "ended by the client"})
}

// replyTo answers a request of the server. A ping gets its empty result, as the specification requires.
// Anything else gets "method not found": the client declares no capability (no roots, sampling or
// elicitation), so there is nothing it could do for one.
func replyTo(m *message) []byte {
	answer := `"error":{"code":-32601,"message":"not supported"}`
	if m.Method == "ping" {
		answer = `"result":{}`
	}

	// The id is the text of a JSON string or number: parseMessage checked it, and it goes back as it came.
	var b bytes.Buffer

	b.WriteString(`{"jsonrpc":"2.0","id":`)
	b.WriteString(m.ID)
	b.WriteString("," + answer + "}")

	return b.Bytes()
}
