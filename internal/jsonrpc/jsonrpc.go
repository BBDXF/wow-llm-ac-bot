// Package jsonrpc implements the small subset of JSON-RPC 2.0 used on the
// wire between this gateway and mod-llm-bridge: requests (have "id" and
// "method"), responses (have "id" and either "result" or "error"), and
// notifications (have "method" but no "id").
//
// This mirrors exactly what mod-llm-bridge's C++ side and
// test/gateway_stub.py already speak (see RpcEmit/RpcCall/
// RpcRegisterHandler/RpcRegisterNotification in the mod-llm-bridge repo) --
// this package is the Go-side counterpart of that wire format, not a new
// protocol.
package jsonrpc

import "encoding/json"

const Version = "2.0"

// Message is the envelope used to both encode outgoing messages and decode
// incoming ones generically before dispatching on its shape.
type Message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *ID             `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// ID holds a JSON-RPC id, which per spec may be a string, a number, or null.
// mod-llm-bridge's C++ side always sends string ids; we accept either on
// decode but always emit strings ourselves for simplicity.
type ID struct {
	raw json.RawMessage
}

func NewID(s string) *ID {
	b, _ := json.Marshal(s)
	return &ID{raw: b}
}

func (i *ID) String() string {
	if i == nil {
		return ""
	}
	var s string
	if err := json.Unmarshal(i.raw, &s); err == nil {
		return s
	}
	return string(i.raw)
}

func (i ID) MarshalJSON() ([]byte, error) {
	if i.raw == nil {
		return []byte("null"), nil
	}
	return i.raw, nil
}

func (i *ID) UnmarshalJSON(data []byte) error {
	i.raw = append(i.raw[:0], data...)
	return nil
}

// Error is a standard JSON-RPC 2.0 error object.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
)

// Kind classifies a decoded Message for dispatch purposes.
type Kind int

const (
	KindInvalid Kind = iota
	KindRequest
	KindNotification
	KindResponse
)

func (m Message) Kind() Kind {
	switch {
	case m.Method != "" && m.ID != nil:
		return KindRequest
	case m.Method != "" && m.ID == nil:
		return KindNotification
	case m.Method == "" && m.ID != nil && (m.Result != nil || m.Error != nil):
		return KindResponse
	default:
		return KindInvalid
	}
}

// NewNotification builds a fire-and-forget message (no id).
func NewNotification(method string, params any) (Message, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return Message{}, err
	}
	return Message{JSONRPC: Version, Method: method, Params: raw}, nil
}

// NewRequest builds a message expecting a reply with the given id.
func NewRequest(id string, method string, params any) (Message, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return Message{}, err
	}
	return Message{JSONRPC: Version, ID: NewID(id), Method: method, Params: raw}, nil
}

// NewResult builds a successful response to a request with the given id.
func NewResult(id *ID, result any) (Message, error) {
	raw, err := json.Marshal(result)
	if err != nil {
		return Message{}, err
	}
	return Message{JSONRPC: Version, ID: id, Result: raw}, nil
}

// NewError builds an error response to a request with the given id.
func NewError(id *ID, code int, msg string) Message {
	return Message{JSONRPC: Version, ID: id, Error: &Error{Code: code, Message: msg}}
}

func Decode(data []byte) (Message, error) {
	var m Message
	err := json.Unmarshal(data, &m)
	return m, err
}

func Encode(m Message) ([]byte, error) {
	return json.Marshal(m)
}
