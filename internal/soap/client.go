// Package soap is a minimal client for AzerothCore's built-in SOAP command
// interface (worldserver.conf.dist's SOAP.Enabled/SOAP.IP/SOAP.Port),
// used to implement the "bot_exec_command"/"bot_inspect" MCP tools
// (docs/design.md section 7.2, referencing azerothcore/azerothMCP's design
// as the reference implementation for this same idea).
//
// This is a SEPARATE connection from internal/bridge: SOAP is a native AC
// core feature (not mod-llm-bridge), reached directly over HTTP with Basic
// Auth against a GM account, independent of whether mod-llm-bridge is even
// connected.
//
// IMPORTANT -- needs on-server verification: the exact SOAP envelope/
// namespace below follows the long-standing MaNGOS/TrinityCore/AzerothCore
// convention (POST to the SOAP port, SOAPAction "urn:AC#executeCommand",
// a <command> string, a <result> string in the response) but has not been
// exercised against a live worldserver in this project (no AzerothCore
// server is available in this repo's own CI -- see docs/repos.md). Treat
// first real deployment as the acceptance test and adjust the envelope if
// the live server's XML shape differs.
package soap

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Client struct {
	// URL of the worldserver's SOAP endpoint, e.g. "http://127.0.0.1:7878/".
	URL      string
	Username string
	Password string

	HTTPClient *http.Client
}

func NewClient(url, username, password string) *Client {
	return &Client{
		URL:        url,
		Username:   username,
		Password:   password,
		HTTPClient: &http.Client{Timeout: 15 * time.Second},
	}
}

const envelopeTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/" xmlns:ns1="urn:AC">
  <SOAP-ENV:Body>
    <ns1:executeCommand>
      <command>%s</command>
    </ns1:executeCommand>
  </SOAP-ENV:Body>
</SOAP-ENV:Envelope>`

type envelope struct {
	XMLName xml.Name `xml:"Envelope"`
	Body    struct {
		Fault *struct {
			FaultString string `xml:"faultstring"`
		} `xml:"Fault"`
		ExecuteCommandResponse *struct {
			Result string `xml:"result"`
		} `xml:"executeCommandResponse"`
	} `xml:"Body"`
}

// ExecuteCommand runs a server console command via SOAP (the same command
// syntax you'd type at the worldserver console or in a GM's chat with a
// leading "."), returning whatever text the server printed.
func (c *Client) ExecuteCommand(ctx context.Context, command string) (string, error) {
	body := fmt.Sprintf(envelopeTemplate, xmlEscape(command))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader([]byte(body)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "text/xml; charset=utf-8")
	req.Header.Set("SOAPAction", "urn:AC#executeCommand")
	req.SetBasicAuth(c.Username, c.Password)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("soap: unexpected status %d: %s", resp.StatusCode, string(data))
	}

	var env envelope
	if err := xml.Unmarshal(data, &env); err != nil {
		return "", fmt.Errorf("soap: decoding response: %w (raw: %s)", err, string(data))
	}
	if env.Body.Fault != nil {
		return "", fmt.Errorf("soap: server fault: %s", env.Body.Fault.FaultString)
	}
	if env.Body.ExecuteCommandResponse == nil {
		return "", fmt.Errorf("soap: response had neither a result nor a fault (raw: %s)", string(data))
	}
	return env.Body.ExecuteCommandResponse.Result, nil
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}
