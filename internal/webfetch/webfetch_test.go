package webfetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
)

func TestHTMLToTextAndTruncate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<html><head><title>x</title></head><body><script>evil()</script><h1>治疗石</h1><p>恢复 &amp; 生命</p>` + strings.Repeat("长", 5000) + `</body></html>`))
	}))
	defer srv.Close()
	f := newWithGuard(func(string, string, syscall.RawConn) error { return nil }) // test server is on loopback
	out, err := f.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "治疗石") || !strings.Contains(out, "恢复 & 生命") || strings.Contains(out, "evil") || strings.Contains(out, "<") {
		t.Fatalf("html not reduced to text: %.120s", out)
	}
	if len([]rune(out)) > MaxRunes+20 {
		t.Fatalf("not truncated: %d runes", len([]rune(out)))
	}
}

func TestRefusesInternalAndBadSchemes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("secret")) }))
	defer srv.Close()
	f := New() // real guard
	if _, err := f.Get(context.Background(), srv.URL); err == nil {
		t.Fatal("loopback server must be refused")
	}
	for _, u := range []string{"file:///etc/passwd", "ftp://x/y", "http://169.254.169.254/latest/meta-data", "http://10.0.0.1/", "gopher://x"} {
		if _, err := f.Get(context.Background(), u); err == nil {
			t.Fatalf("%s must be refused", u)
		}
	}
}
