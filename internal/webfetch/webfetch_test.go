package webfetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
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

func TestDecodeGBKFromHeaderAndMeta(t *testing.T) {
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("治疗石"))
	if err != nil {
		t.Fatal(err)
	}
	if got := decode(gbk, "text/html; charset=gbk"); got != "治疗石" {
		t.Fatalf("header charset: %q", got)
	}
	page := append([]byte(`<html><head><meta charset="gb2312"></head><body>`), gbk...)
	if got := decode(page, "text/html"); !strings.Contains(got, "治疗石") {
		t.Fatalf("meta charset: %q", got)
	}
	if got := decode([]byte("plain utf8 中文"), "text/html; charset=utf-8"); got != "plain utf8 中文" {
		t.Fatalf("utf8 untouched: %q", got)
	}
}

func TestHTMLToTextKeepsStructureDropsChrome(t *testing.T) {
	page := `<html><body><nav>首页 登录</nav><div class="sidebar">广告位</div>
<article><h1>治疗石</h1><p>` + strings.Repeat("恢复生命。", 100) + `</p><ul><li>一阶</li><li>二阶</li></ul>
<table><tr><td>等级</td><td>5</td></tr></table></article><footer>版权</footer></body></html>`
	out := collapse(htmlToText(page))
	for _, want := range []string{"## 治疗石", "- 一阶", "- 二阶", "等级 | 5"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	for _, bad := range []string{"首页", "广告位", "版权"} {
		if strings.Contains(out, bad) {
			t.Fatalf("chrome %q leaked:\n%s", bad, out)
		}
	}
}
