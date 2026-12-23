package webfetch

import (
	"context"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Hit is one search result.
type Hit struct {
	Title, URL, Snippet string
	Excerpt             string // opening text of the page, filled for the top hits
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
	h3LinkRe   = regexp.MustCompile(`(?s)<h3[^>]*>\s*<a[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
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

// parseH3Links handles Baidu and 360 (so.com): results are <h3><a href> whose
// href is a redirect wrapper (resolved later by resolveWrappers). Widget
// links (ai./image./video. subdomains, relative links) are dropped.
func parseH3Links(body string) []Hit {
	var out []Hit
	for _, m := range h3LinkRe.FindAllStringSubmatch(body, -1) {
		u := html.UnescapeString(m[1])
		title := clean(m[2])
		if !strings.HasPrefix(u, "http") || title == "" {
			continue
		}
		if d := domainOf(u); strings.HasPrefix(d, "ai.") || strings.HasPrefix(d, "image.") || strings.HasPrefix(d, "video.") {
			continue
		}
		out = append(out, Hit{URL: u, Title: title})
	}
	return out
}

// DefaultEngines are the engines used when none are configured: the ones
// that work from mainland-China networks without a key. "bing" (international)
// and "duckduckgo" are available by name but off by default (often blocked
// there). Baidu and Sogou are not offered: their result pages are
// anti-bot protected and did not parse reliably.
var DefaultEngines = []string{"so360", "bing-cn"}

func engines(q string, enabled []string) []engine {
	e := url.QueryEscape(q)
	all := map[string]engine{
		"so360":      {"so360", func(string) string { return "https://www.so.com/s?q=" + e }, parseH3Links},
		"bing-cn":    {"bing-cn", func(string) string { return "https://cn.bing.com/search?ensearch=0&q=" + e }, parseBing},
		"bing":       {"bing", func(string) string { return "https://www.bing.com/search?q=" + e }, parseBing},
		"duckduckgo": {"duckduckgo", func(string) string { return "https://html.duckduckgo.com/html/?q=" + e }, parseDDG},
	}
	if len(enabled) == 0 {
		enabled = DefaultEngines
	}
	var out []engine
	for _, n := range enabled {
		if en, ok := all[strings.ToLower(strings.TrimSpace(n))]; ok {
			out = append(out, en)
		}
	}
	return out
}

var wowTerms = []string{"魔兽", "wow", "warcraft", "巫妖王", "wotlk", "艾泽拉斯", "暗影国度", "plus"}

// withWowContext appends "魔兽世界" to queries that do not mention the game:
// general Chinese engines otherwise read "治疗石" as medicine.
func withWowContext(q string) string {
	l := strings.ToLower(q)
	for _, t := range wowTerms {
		if strings.Contains(l, t) {
			return q
		}
	}
	return q + " 魔兽世界"
}

// lowQuality domains are demoted (not removed): content farms / UGC reposts.
var jsRedirectRe = regexp.MustCompile(`(?i)(?:location\.replace\(\s*["\x27]|URL=["\x27]?)(https?://[^"\x27>\s)]+)`)

// wotlkDB is the Chinese WotLK 3.3.5 item/spell database (reachable in CN).
const wotlkDB = "db.nfuwow.com"

var lowQuality = []string{"baijiahao.baidu.com", "zhihu.com", "csdn.net", "pinterest.", "quora.com", "tieba.baidu.com/p"}

// trusted domains are promoted for WoW queries.
var trusted = []string{"nfuwow.com", "huijiwiki.com", "wowhead.com", "warcraft.wiki.gg", "blizzard.cn", "blizzard.com", "nga.cn", "178.com", "gamersky.com", "3dmgame.com", "gamekee.com", "ali213.net", "wowpedia"}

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
			if strings.Contains(strings.ToLower(best[key].URL), "nfuwow.com/80/") {
				score[key] *= 1.3 // the WotLK 3.3.5 database
			}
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
	} else {
		query = withWowContext(query)
	}
	engs := engines(query, f.Engines)
	if len(engs) == 0 {
		return "", fmt.Errorf("no search engines enabled")
	}
	// Unrestricted queries also get a site-restricted pass over the WotLK
	// item/spell database, which general engines rank poorly on their own.
	if domain == "" {
		for _, e := range engs {
			if e.name == "so360" || e.name == "bing-cn" {
				extra := engines(query+" site:"+wotlkDB, []string{e.name})
				extra[0].name += "+db"
				engs = append(engs, extra...)
			}
		}
	}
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
			hits := e.parse(body)
			if len(hits) == 0 {
				errs[i] = fmt.Errorf("%s: no parsable results (blocked or page changed)", e.name)
			}
			results[i] = f.resolveWrappers(ctx, hits)
			log.Printf("websearch: %s -> %d results", e.name, len(hits))
		}(i, e)
	}
	wg.Wait()
	for i := range results {
		results[i] = demoteIrrelevant(results[i], query)
	}
	hits := fuse(results, 8)
	if domain != "" {
		want := strings.TrimPrefix(strings.ToLower(domain), "www.")
		var kept []Hit
		for _, h := range hits {
			if strings.HasSuffix(domainOf(h.URL), want) {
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
	f.attachExcerpts(ctx, hits, 2)
	var b strings.Builder
	for i, h := range hits {
		fmt.Fprintf(&b, "%d. %s\n   %s\n", i+1, h.Title, h.URL)
		if h.Excerpt != "" {
			fmt.Fprintf(&b, "   [page text] %s\n", h.Excerpt)
		}
		if h.Snippet != "" {
			fmt.Fprintf(&b, "   %s\n", truncate(h.Snippet, 200))
		}
	}
	return b.String(), nil
}

// resolveWrappers replaces Baidu/360 redirect URLs with their real targets
// (one non-following request each, in parallel, short timeout) so results can
// be deduplicated and ranked by real domain. On failure the wrapper is kept;
// fetching it later follows the redirect anyway.
func (f *Fetcher) resolveWrappers(ctx context.Context, hits []Hit) []Hit {
	var wg sync.WaitGroup
	for i := range hits {
		d := domainOf(hits[i].URL)
		if d != "baidu.com" && d != "www.baidu.com" && d != "so.com" {
			continue
		}
		wg.Add(1)
		go func(h *Hit) {
			defer wg.Done()
			rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(rctx, http.MethodGet, h.URL, nil)
			if err != nil {
				return
			}
			req.Header.Set("User-Agent", userAgent)
			resp, err := f.noRedirect.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if loc := resp.Header.Get("Location"); strings.HasPrefix(loc, "http") {
				h.URL = loc
				return
			}
			// 360 answers 200 with a JS/meta redirect page.
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
			if m := jsRedirectRe.FindSubmatch(body); m != nil {
				h.URL = html.UnescapeString(string(m[1]))
			}
		}(&hits[i])
	}
	wg.Wait()
	return hits
}

// demoteIrrelevant moves results whose title/snippet contain none of the
// query's keywords to the end of the engine's list (general engines read
// "治疗石" as medicine). Order is otherwise preserved.
func demoteIrrelevant(hits []Hit, query string) []Hit {
	var toks []string
	for _, t := range strings.Fields(strings.ToLower(query)) {
		if strings.HasPrefix(t, "site:") || containsAny(t, wowTerms) {
			continue
		}
		toks = append(toks, t)
	}
	if len(toks) == 0 {
		return hits
	}
	var good, bad []Hit
	for _, h := range hits {
		text := strings.ToLower(h.Title + " " + h.Snippet)
		hit := false
		for _, t := range toks {
			if strings.Contains(text, t) {
				hit = true
				break
			}
		}
		if hit {
			good = append(good, h)
		} else {
			bad = append(bad, h)
		}
	}
	if len(good) >= 3 {
		return good // enough relevant results: drop the rest
	}
	return append(good, bad...)
}

func containsAny(s string, list []string) bool {
	for _, x := range list {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

// attachExcerpts reads the first n hits in parallel (short timeout) and keeps
// the opening ~600 characters of each page, so one web_search call already
// carries real content and small models need not chain http_get calls.
func (f *Fetcher) attachExcerpts(ctx context.Context, hits []Hit, n int) {
	var wg sync.WaitGroup
	for i := 0; i < n && i < len(hits); i++ {
		wg.Add(1)
		go func(h *Hit) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			if text, err := f.Get(cctx, h.URL); err == nil {
				h.Excerpt = truncate(strings.Join(strings.Fields(text), " "), 600)
			}
		}(&hits[i])
	}
	wg.Wait()
}
