package soap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExecuteCommandSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("SOAPAction") != "urn:AC#executeCommand" {
			t.Fatalf("unexpected SOAPAction: %q", r.Header.Get("SOAPAction"))
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "gmaccount" || pass != "secret" {
			t.Fatalf("unexpected/missing basic auth: %q %q %v", user, pass, ok)
		}

		w.Header().Set("Content-Type", "text/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0"?>
<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/">
  <SOAP-ENV:Body>
    <ns1:executeCommandResponse xmlns:ns1="urn:AC">
      <result>Account list follows...</result>
    </ns1:executeCommandResponse>
  </SOAP-ENV:Body>
</SOAP-ENV:Envelope>`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "gmaccount", "secret")
	result, err := c.ExecuteCommand(context.Background(), "account list")
	if err != nil {
		t.Fatalf("ExecuteCommand: %v", err)
	}
	if result != "Account list follows..." {
		t.Fatalf("unexpected result: %q", result)
	}
}

func TestExecuteCommandFault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0"?>
<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/">
  <SOAP-ENV:Body>
    <SOAP-ENV:Fault>
      <faultstring>Unauthorized</faultstring>
    </SOAP-ENV:Fault>
  </SOAP-ENV:Body>
</SOAP-ENV:Envelope>`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "gmaccount", "wrong")
	_, err := c.ExecuteCommand(context.Background(), "account list")
	if err == nil || !strings.Contains(err.Error(), "Unauthorized") {
		t.Fatalf("expected fault error mentioning Unauthorized, got %v", err)
	}
}

func TestExecuteCommandEscapesCommandText(t *testing.T) {
	var capturedBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		capturedBody = string(buf[:n])
		w.Header().Set("Content-Type", "text/xml")
		_, _ = w.Write([]byte(`<Envelope><Body><executeCommandResponse><result>ok</result></executeCommandResponse></Body></Envelope>`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "u", "p")
	if _, err := c.ExecuteCommand(context.Background(), `playerbots exec "Bob" say <hi>`); err != nil {
		t.Fatalf("ExecuteCommand: %v", err)
	}
	if strings.Contains(capturedBody, "<hi>") {
		t.Fatalf("expected command text to be XML-escaped, got raw body: %s", capturedBody)
	}
}
