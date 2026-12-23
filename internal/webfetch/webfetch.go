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

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

const (
	maxBody   = 512 << 10 // bytes read from the network
	MaxRunes  = 3000      // text returned to the model
	userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36"
)

// Fetcher downloads pages. The zero value is NOT usable; call New.
type Fetcher struct {
	client     *http.Client
	noRedirect *http.Client // for resolving search-engine redirect links
	// Engines names the search engines to use (default: DefaultEngines).
	Engines []string
}

func New() *Fetcher { return newWithGuard(blockInternal) }

func newWithGuard(guard func(network, address string, c syscall.RawConn) error) *Fetcher {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: guard}
	tr := &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 6 * time.Second}
	f := &Fetcher{client: &http.Client{
		Timeout:   8 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			return checkScheme(req.URL)
		},
	}}
	f.noRedirect = &http.Client{Timeout: 5 * time.Second, Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return f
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
	dropBlocks = regexp.MustCompile(`(?is)<(script|style|noscript|svg|head|nav|footer|aside|form|iframe|button|select)\b[^>]*>.*?</(script|style|noscript|svg|head|nav|footer|aside|form|iframe|button|select)>`)
	comments   = regexp.MustCompile(`(?s)<!--.*?-->`)
	// elements whose class/id says they are page chrome, not content
	chromeRe   = regexp.MustCompile(`(?is)<(div|section|ul|header)\b[^>]*(?:class|id)\s*=\s*["'][^"']*(?:nav|menu|footer|sidebar|comment|advert|\bad\b|banner|cookie|share|related|breadcrumb)[^"']*["'][^>]*>.*?</(?:div|section|ul|header)>`)
	mainRe     = regexp.MustCompile(`(?is)<(article|main)\b[^>]*>(.*)</(?:article|main)>`)
	tags       = regexp.MustCompile(`(?s)<[^>]*>`)
	spaces     = regexp.MustCompile(`[ \t\r\f\v]+`)
	blankLines = regexp.MustCompile(`\n\s*\n+`)
	heading    = regexp.MustCompile(`(?is)<h([1-6])[^>]*>`)
	cell       = regexp.MustCompile(`(?i)</t[dh]>`)
	li         = regexp.MustCompile(`(?i)<li[^>]*>`)
	blockEnd   = regexp.MustCompile(`(?i)</?(p|div|br|tr|table|ul|ol|pre|blockquote|section|h[1-6])\b[^>]*>`)
)

// htmlToText is a small readability pass: drop scripts/chrome, prefer the
// <article>/<main> region when present, keep headings, list items, table rows
// and code as line-structured plain text.
func htmlToText(s string) string {
	s = comments.ReplaceAllString(s, "")
	s = dropBlocks.ReplaceAllString(s, " ")
	if m := mainRe.FindStringSubmatch(s); m != nil && len(m[2]) > 400 {
		s = m[2]
	}
	s = chromeRe.ReplaceAllString(s, " ")
	s = heading.ReplaceAllString(s, "\n\n## ")
	s = li.ReplaceAllString(s, "\n- ")
	s = cell.ReplaceAllString(s, " | ")
	s = blockEnd.ReplaceAllString(s, "\n")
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

var charsetRe = regexp.MustCompile(`(?i)charset\s*=\s*["']?([\w-]+)`)

// decode converts the body to UTF-8 using the charset from the Content-Type
// header or, failing that, a <meta> tag. GBK/GB2312/GB18030 and Big5 are
// handled (common on Chinese sites); anything else is assumed UTF-8.
func decode(body []byte, contentType string) string {
	label := ""
	if m := charsetRe.FindStringSubmatch(contentType); m != nil {
		label = m[1]
	} else if m := charsetRe.FindStringSubmatch(string(body[:min(len(body), 2048)])); m != nil {
		label = m[1]
	}
	var enc encoding.Encoding
	switch strings.ToLower(label) {
	case "gbk", "gb2312", "gb18030", "x-gbk":
		enc = simplifiedchinese.GB18030 // superset of GBK/GB2312
	case "big5", "big5-hkscs":
		enc = traditionalchinese.Big5
	}
	if enc != nil {
		if out, err := enc.NewDecoder().Bytes(body); err == nil {
			return string(out)
		}
	}
	return string(body)
}
