package levelmgr

import (
	"context"
	"strings"
	"testing"
)

func sum(rs []Range) (s int) {
	for _, r := range rs {
		s += r.Pct
	}
	return
}

func TestPlan(t *testing.T) {
	cases := []struct {
		avg  int
		want []Range
	}{
		{30, []Range{{1, 19, 10}, {20, 40, 60}, {41, 80, 30}}},
		{5, []Range{{1, 15, 70}, {16, 80, 30}}},
		{78, []Range{{1, 67, 10}, {68, 80, 90}}},
		{80, []Range{{1, 69, 10}, {70, 80, 90}}},
		{0, []Range{{1, 11, 70}, {12, 80, 30}}},
	}
	for _, c := range cases {
		got := Plan(c.avg)
		if len(got) != len(c.want) {
			t.Fatalf("avg %d: %v want %v", c.avg, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("avg %d: %v want %v", c.avg, got, c.want)
			}
		}
		if sum(got) != 100 {
			t.Fatalf("avg %d: pct sum %d", c.avg, sum(got))
		}
	}
}

const sample = `Playerbots.LevelBrackets.Enabled = 0
Playerbots.LevelBrackets.NumRanges = 9
Playerbots.LevelBrackets.Dynamic.UseDynamicDistribution = 0
Playerbots.LevelBrackets.Alliance.Range1.Lower = 1
Playerbots.LevelBrackets.Alliance.Range1.Upper = 9
Playerbots.LevelBrackets.Alliance.Range1.Pct   = 12
Playerbots.LevelBrackets.Alliance.Range2.Lower = 10
Playerbots.LevelBrackets.Alliance.Range2.Upper = 19
Playerbots.LevelBrackets.Alliance.Range2.Pct   = 11
Playerbots.LevelBrackets.Horde.Range1.Lower = 1
Playerbots.LevelBrackets.Horde.Range1.Upper = 9
Playerbots.LevelBrackets.Horde.Range1.Pct   = 12
Playerbots.LevelBrackets.Horde.Range2.Lower = 10
Playerbots.LevelBrackets.Horde.Range2.Upper = 19
Playerbots.LevelBrackets.Horde.Range2.Pct   = 11
`

func TestApply(t *testing.T) {
	out, err := Apply(sample, []Range{{1, 29, 70}, {30, 80, 30}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Playerbots.LevelBrackets.Enabled = 1",
		"Playerbots.LevelBrackets.NumRanges = 2",
		"Playerbots.LevelBrackets.Alliance.Range1.Pct   = 70",
		"Playerbots.LevelBrackets.Horde.Range2.Lower = 30",
		"Playerbots.LevelBrackets.Horde.Range2.Upper = 80",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if _, err := Apply(sample, Plan(30)); err == nil {
		t.Fatal("expected an error when Range3 lines are missing")
	}
}

type fakeSrc struct {
	avg float64
	n   int
}

func (f fakeSrc) AvgLevel(context.Context) (float64, int, error) { return f.avg, f.n, nil }

func TestManagerApply(t *testing.T) {
	conf := sample + "Playerbots.LevelBrackets.Alliance.Range3.Lower = 20\nPlayerbots.LevelBrackets.Alliance.Range3.Upper = 29\nPlayerbots.LevelBrackets.Alliance.Range3.Pct = 11\nPlayerbots.LevelBrackets.Horde.Range3.Lower = 20\nPlayerbots.LevelBrackets.Horde.Range3.Upper = 29\nPlayerbots.LevelBrackets.Horde.Range3.Pct = 11\n"
	reloaded := false
	m := &Manager{Src: fakeSrc{30.4, 3}, Files: Files{
		Read:   func() (string, error) { return conf, nil },
		Write:  func(s string) error { conf = s; return nil },
		Reload: func(context.Context) error { reloaded = true; return nil },
	}}
	pv, err := m.Preview(context.Background())
	if err != nil || pv.Avg != 30 || pv.Applied || reloaded {
		t.Fatalf("preview %+v %v reloaded=%v", pv, err, reloaded)
	}
	r, err := m.Apply(context.Background())
	if err != nil || !r.Applied || !reloaded || m.Last().Avg != 30 {
		t.Fatalf("apply %+v %v", r, err)
	}
	if !strings.Contains(conf, "Alliance.Range2.Lower = 20") || !strings.Contains(conf, "Range3.Pct = 30") {
		t.Fatalf("conf not rewritten:\n%s", conf)
	}
}
