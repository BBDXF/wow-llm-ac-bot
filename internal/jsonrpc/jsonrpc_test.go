package jsonrpc

import "testing"

func TestKindRequest(t *testing.T) {
	m, err := NewRequest("abc", "echo.call", map[string]int{"value": 42})
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if m.Kind() != KindRequest {
		t.Fatalf("expected KindRequest, got %v", m.Kind())
	}

	encoded, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	decoded, err := Decode(encoded)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if decoded.Kind() != KindRequest {
		t.Fatalf("round-tripped message lost its kind: %v", decoded.Kind())
	}
	if decoded.Method != "echo.call" {
		t.Fatalf("method mismatch: %q", decoded.Method)
	}
	if decoded.ID.String() != "abc" {
		t.Fatalf("id mismatch: %q", decoded.ID.String())
	}
}

func TestKindNotification(t *testing.T) {
	m, err := NewNotification("bot.say", map[string]any{"botGuid": 1, "text": "hi"})
	if err != nil {
		t.Fatalf("NewNotification: %v", err)
	}
	if m.Kind() != KindNotification {
		t.Fatalf("expected KindNotification, got %v", m.Kind())
	}
}

func TestKindResponse(t *testing.T) {
	id := NewID("stub-ping-1")
	m, err := NewResult(id, map[string]any{"pong": true})
	if err != nil {
		t.Fatalf("NewResult: %v", err)
	}
	if m.Kind() != KindResponse {
		t.Fatalf("expected KindResponse, got %v", m.Kind())
	}

	errMsg := NewError(id, CodeMethodNotFound, "method not found")
	if errMsg.Kind() != KindResponse {
		t.Fatalf("expected error message to also be KindResponse, got %v", errMsg.Kind())
	}
}

func TestDecodeMalformed(t *testing.T) {
	if _, err := Decode([]byte("not json")); err == nil {
		t.Fatal("expected error decoding malformed JSON")
	}
}
