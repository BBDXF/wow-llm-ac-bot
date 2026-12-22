package agent

import "testing"

func TestShouldForwardToModel(t *testing.T) {
	link := "|cffffffff|Hitem:3087:0:0:0:0:0:0:0:1|h[一杯微光酒]|h|r"
	cases := []struct {
		text string
		want bool
	}{
		{"你在干啥", true},
		{"  你好 hi", true},
		{"看看这个 " + link, true},
		{link + " 你觉得呢", true},
		{" " + link, false},
		{"stats", false},
		{"cast 45927", false},
		{"c", false},
		{"+tank", false},
		{"hi 你好", false},
		{"", false},
	}
	for _, c := range cases {
		if got, _ := ShouldForwardToModel(c.text, true); got != c.want {
			t.Errorf("%q: got %v want %v", c.text, got, c.want)
		}
	}
	if ok, _ := ShouldForwardToModel("stats", false); !ok {
		t.Error("filter must be off when require_cjk=false")
	}
}
