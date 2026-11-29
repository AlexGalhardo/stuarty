package mcpclient

import (
	"bytes"
	"encoding/json"
	"strconv"
)

// message is a JSON-RPC 2.0 message in either direction.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code int `json:"code"`
}

// isResponse says whether m answers a request of the client.
func (m *message) isResponse() bool { return m.Method == "" && (m.Result != nil || m.Error != nil) }

// isServerRequest says whether m is a request of the server to the client (it has an id and a method).
func (m *message) isServerRequest() bool { return m.Method != "" && len(m.ID) > 0 }

// answers says whether m is the response to the request with this id.
func (m *message) answers(id int64) bool {
	return m.isResponse() && string(bytes.TrimSpace(m.ID)) == strconv.FormatInt(id, 10)
}

// outcome turns the response to a request into its result or its error. The text of an error of the
// server is not kept: it is untrusted and a code says all that is needed.
func (m *message) outcome() (json.RawMessage, error) {
	if m.Error != nil {
		return nil, &Error{Kind: KindServer, Code: m.Error.Code}
	}

	if m.Result == nil {
		return json.RawMessage("{}"), nil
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

// refuseServerRequest answers a request of the server with "method not found": the client declares no
// capability (no roots, sampling or elicitation), so there is nothing it could do for one.
func refuseServerRequest(id json.RawMessage) []byte {
	// The id is a JSON value the server sent, valid because the message was decoded; it goes back as it came.
	return []byte(
		`{"jsonrpc":"2.0","id":` + string(bytes.TrimSpace(id)) + `,"error":{"code":-32601,"message":"not supported"}}`,
	)
}
