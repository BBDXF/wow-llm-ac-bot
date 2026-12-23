// Package webfetch is the bot agent's "http_get" tool: fetch a web page and
// return readable text, so the model can look up WoW facts itself. Any public
// http(s) site is allowed (no allowlist), but connections to loopback,
// private, link-local and other internal addresses are refused so the tool
// cannot be turned against the host or the LAN (SSRF).
package webfetch

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	maxBody   = 512 << 10 // bytes read from the network
	MaxRunes  = 3000      // text returned to the model
	userAgent = "Mozilla/5.0 (compatible; wow-llm-ac-bot/1.0)"
)

// Fetcher downloads pages. The zero value is NOT usable; call New.
type Fetcher struct {
	client *http.Client
}

func New() *Fetcher { return newWithGuard(blockInternal) }

func newWithGuard(guard func(network, address string, c syscall.RawConn) error) *Fetcher {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: guard}
	tr := &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 6 * time.Second}
	return &Fetcher{client: &http.Client{
		Timeout:   8 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			return checkScheme(req.URL)
		},
	}}
}

func checkScheme(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("only http/https URLs are allowed, got %q", u.Scheme)
	}
	if u.Hostname() == "" {
		return errors.New("URL has no host")
	}
	return nil
}

// blockInternal runs after DNS resolution, on the actual address about to be
// connected to, so DNS tricks and redirects cannot bypass it.
func blockInternal(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("refusing non-IP address %q", host)
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return fmt.Errorf("refusing to connect to internal address %s", ip)
	}
	return nil
}

// Get fetches rawURL and returns its readable text, truncated.
func (f *Fetcher) Get(ctx context.Context, rawURL string) (string, error) {
	text, err := f.raw(ctx, rawURL)
	if err != nil {
		return "", err
	}
	if strings.Contains(strings.ToLower(text[:min(len(text), 1024)]), "<html") || strings.Contains(text, "</div>") {
		text = htmlToText(text)
	}
	return truncate(collapse(text), MaxRunes), nil
}

// raw returns the response body as text, without any HTML processing.
func (f *Fetcher) raw(ctx context.Context, rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("bad URL: %w", err)
	}
	if err := checkScheme(u); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,text/plain,application/json;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.6")
	resp, err := f.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return "", err
	}
	return decode(body, resp.Header.Get("Content-Type")), nil
}

var (
	dropBlocks = regexp.MustCompile(`(?is)<(script|style|noscript|svg|head|nav|footer)[^>]*>.*?</(script|style|noscript|svg|head|nav|footer)>`)
	tags       = regexp.MustCompile(`(?s)<[^>]*>`)
	spaces     = regexp.MustCompile(`[ \t\r\f\v]+`)
	blankLines = regexp.MustCompile(`\n\s*\n+`)
)

func htmlToText(s string) string {
	s = dropBlocks.ReplaceAllString(s, " ")
	s = regexp.MustCompile(`(?i)</?(p|div|br|li|tr|h[1-6]|table|ul|ol)[^>]*>`).ReplaceAllString(s, "\n")
	s = tags.ReplaceAllString(s, " ")
	return html.UnescapeString(s)
}

func collapse(s string) string {
	s = spaces.ReplaceAllString(s, " ")
	s = regexp.MustCompile(` ?\n ?`).ReplaceAllString(s, "\n")
	return strings.TrimSpace(blankLines.ReplaceAllString(s, "\n"))
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " …(truncated)"
}

// decode: pages are assumed UTF-8 (true for wowhead, bing, duckduckgo...).
// GBK-only sites would need golang.org/x/text; not worth a new dependency yet.
func decode(body []byte, _ string) string { return string(body) }
