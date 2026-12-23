package webfetch

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Hit is one search result.
type Hit struct {
	Title, URL, Snippet string
}

// engine fetches one results page for a query and parses it.
type engine struct {
	name  string
	url   func(q string) string
	parse func(body string) []Hit
}

var (
	tagRe      = regexp.MustCompile(`(?s)<[^>]*>`)
	bingItemRe = regexp.MustCompile(`(?s)<li class="b_algo".*?</li>`)
	bingLinkRe = regexp.MustCompile(`(?s)<h2[^>]*>\s*<a[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
	bingSnipRe = regexp.MustCompile(`(?s)<p[^>]*>(.*?)</p>`)
	ddgLinkRe  = regexp.MustCompile(`(?s)<a[^>]+class="result__a"[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
	ddgSnipRe  = regexp.MustCompile(`(?s)<a[^>]+class="result__snippet"[^>]*>(.*?)</a>`)
	sogouRe    = regexp.MustCompile(`(?s)<h3[^>]*>\s*<a[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
)

func clean(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tagRe.ReplaceAllString(s, ""))), " ")
}

func parseBing(body string) []Hit {
	var out []Hit
	for _, item := range bingItemRe.FindAllString(body, -1) {
		m := bingLinkRe.FindStringSubmatch(item)
		if m == nil {
			continue
		}
		h := Hit{URL: html.UnescapeString(m[1]), Title: clean(m[2])}
		if s := bingSnipRe.FindStringSubmatch(item); s != nil {
			h.Snippet = clean(s[1])
		}
		if strings.HasPrefix(h.URL, "http") {
			out = append(out, h)
		}
	}
	return out
}

func parseDDG(body string) []Hit {
	links := ddgLinkRe.FindAllStringSubmatch(body, -1)
	snips := ddgSnipRe.FindAllStringSubmatch(body, -1)
	var out []Hit
	for i, m := range links {
		u := html.UnescapeString(m[1])
		if p, err := url.Parse(u); err == nil && p.Query().Get("uddg") != "" { // redirect wrapper
			u = p.Query().Get("uddg")
		}
		u = strings.TrimPrefix(u, "//")
		if !strings.HasPrefix(u, "http") {
			continue
		}
		h := Hit{URL: u, Title: clean(m[2])}
		if i < len(snips) {
			h.Snippet = clean(snips[i][1])
		}
		out = append(out, h)
	}
	return out
}

func parseSogou(body string) []Hit {
	var out []Hit
	for _, m := range sogouRe.FindAllStringSubmatch(body, -1) {
		u := html.UnescapeString(m[1])
		if strings.HasPrefix(u, "/link?") {
			u = "https://www.sogou.com" + u // redirect page; kept as-is, fetch follows it
		}
		if strings.HasPrefix(u, "http") {
			out = append(out, Hit{URL: u, Title: clean(m[2])})
		}
	}
	return out
}

func engines(q string) []engine {
	e := url.QueryEscape(q)
	return []engine{
		{"bing-cn", func(string) string { return "https://cn.bing.com/search?ensearch=0&q=" + e }, parseBing},
		{"bing", func(string) string { return "https://www.bing.com/search?q=" + e }, parseBing},
		{"duckduckgo", func(string) string { return "https://html.duckduckgo.com/html/?q=" + e }, parseDDG},
		{"sogou", func(string) string { return "https://www.sogou.com/web?query=" + e }, parseSogou},
	}
}

// lowQuality domains are demoted (not removed): content farms / UGC reposts.
var lowQuality = []string{"baijiahao.baidu.com", "zhihu.com", "csdn.net", "so.com", "pinterest.", "quora.com"}

// trusted domains are promoted for WoW queries.
var trusted = []string{"wowhead.com", "wowpedia.fandom.com", "warcraft.wiki.gg", "blizzard.com", "nga.cn", "wowchina", "battle.net"}

func domainOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func hasSuffixAny(d string, list []string) bool {
	for _, s := range list {
		if strings.Contains(d, s) {
			return true
		}
	}
	return false
}

// fuse merges per-engine rankings with reciprocal rank fusion, dedupes by
// URL, demotes low-quality domains and promotes WoW sources.
func fuse(lists [][]Hit, n int) []Hit {
	const k = 60.0
	score := map[string]float64{}
	best := map[string]Hit{}
	for _, l := range lists {
		for rank, h := range l {
			key := strings.TrimSuffix(strings.ToLower(h.URL), "/")
			score[key] += 1 / (k + float64(rank+1))
			if cur, ok := best[key]; !ok || len(h.Snippet) > len(cur.Snippet) {
				best[key] = h
			}
		}
	}
	for key := range score {
		d := domainOf(best[key].URL)
		switch {
		case hasSuffixAny(d, lowQuality):
			score[key] *= 0.5
		case hasSuffixAny(d, trusted):
			score[key] *= 1.5
		}
	}
	keys := make([]string, 0, len(score))
	for key := range score {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return score[keys[i]] > score[keys[j]] })
	if n > 0 && len(keys) > n {
		keys = keys[:n]
	}
	out := make([]Hit, 0, len(keys))
	for _, key := range keys {
		out = append(out, best[key])
	}
	return out
}

// Search queries several free engines in parallel (no API key) and returns
// the fused top results as text. domain, if non-empty, restricts to that site.
func (f *Fetcher) Search(ctx context.Context, query, domain string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("empty query")
	}
	if domain = strings.TrimSpace(domain); domain != "" {
		query += " site:" + domain
	}
	engs := engines(query)
	results := make([][]Hit, len(engs))
	errs := make([]error, len(engs))
	var wg sync.WaitGroup
	for i, e := range engs {
		wg.Add(1)
		go func(i int, e engine) {
			defer wg.Done()
			body, err := f.raw(ctx, e.url(query))
			if err != nil {
				errs[i] = fmt.Errorf("%s: %w", e.name, err)
				return
			}
			results[i] = e.parse(body)
		}(i, e)
	}
	wg.Wait()
	hits := fuse(results, 8)
	if domain != "" {
		var kept []Hit
		for _, h := range hits {
			if strings.HasSuffix(domainOf(h.URL), strings.TrimPrefix(strings.ToLower(domain), "www.")) {
				kept = append(kept, h)
			}
		}
		hits = kept
	}
	if len(hits) == 0 {
		var msgs []string
		for _, e := range errs {
			if e != nil {
				msgs = append(msgs, e.Error())
			}
		}
		return "", fmt.Errorf("no results (%s)", strings.Join(msgs, "; "))
	}
	var b strings.Builder
	for i, h := range hits {
		fmt.Fprintf(&b, "%d. %s\n   %s\n", i+1, h.Title, h.URL)
		if h.Snippet != "" {
			fmt.Fprintf(&b, "   %s\n", truncate(h.Snippet, 200))
		}
	}
	return b.String(), nil
}
