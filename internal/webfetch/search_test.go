package webfetch

import (
	"strings"
	"testing"
)

func TestParseBingAndDDG(t *testing.T) {
	bing := `<ol><li class="b_algo"><h2><a href="https://www.wowhead.com/wotlk/cn/item=3087">治疗石 - 魔兽</a></h2><div><p>恢复 &amp; 生命</p></div></li></ol>`
	h := parseBing(bing)
	if len(h) != 1 || h[0].Title != "治疗石 - 魔兽" || h[0].Snippet != "恢复 & 生命" {
		t.Fatalf("bing: %+v", h)
	}
	ddg := `<a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fwowpedia.fandom.com%2Fwiki%2FX&rut=1">X wiki</a><a class="result__snippet" href="#">about X</a>`
	d := parseDDG(ddg)
	if len(d) != 1 || d[0].URL != "https://wowpedia.fandom.com/wiki/X" || d[0].Snippet != "about X" {
		t.Fatalf("ddg: %+v", d)
	}
}

func TestFuseDedupesRanksAndDemotes(t *testing.T) {
	a := []Hit{{URL: "https://zhihu.com/q/1", Title: "z"}, {URL: "https://www.wowhead.com/x", Title: "w"}}
	b := []Hit{{URL: "https://zhihu.com/q/1/", Title: "z"}, {URL: "https://other.com/", Title: "o"}}
	out := fuse([][]Hit{a, b}, 10)
	if len(out) != 3 {
		t.Fatalf("expected dedupe to 3, got %+v", out)
	}
	if out[0].Title != "w" {
		t.Fatalf("trusted wow source should rank first, got %+v", out)
	}
}

func TestParseH3LinksDropsWidgets(t *testing.T) {
	body := `<h3 class="c-title"><a href="http://www.baidu.com/link?url=abc">治疗石 - <em>魔兽</em>世界</a></h3>
<h3><a href="https://image.so.com/i?q=x">图片</a></h3><h3><a href="/s?q=rel">相关</a></h3>`
	h := parseH3Links(body)
	if len(h) != 1 || h[0].Title != "治疗石 - 魔兽世界" {
		t.Fatalf("%+v", h)
	}
}

func TestWithWowContextAndEngines(t *testing.T) {
	if got := withWowContext("治疗石"); got != "治疗石 魔兽世界" {
		t.Fatal(got)
	}
	if got := withWowContext("WotLK 治疗石"); got != "WotLK 治疗石" {
		t.Fatal(got)
	}
	names := func(l []engine) (o []string) {
		for _, e := range l {
			o = append(o, e.name)
		}
		return
	}
	if got := strings.Join(names(engines("q", nil)), ","); got != "so360,bing-cn" {
		t.Fatalf("defaults must exclude duckduckgo: %s", got)
	}
	if got := strings.Join(names(engines("q", []string{"duckduckgo", "nope"})), ","); got != "duckduckgo" {
		t.Fatal(got)
	}
}
