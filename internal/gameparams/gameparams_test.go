package gameparams

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidate(t *testing.T) {
	ok := [][2]string{{"WOW_RATE_XP", "2.5"}, {"WOW_RANDOM_BOTS", "60"}, {"WOW_WARDEN", "0"}, {"WOW_RATE_XP", ""}}
	for _, c := range ok {
		if err := Validate(c[0], c[1]); err != nil {
			t.Errorf("%v: %v", c, err)
		}
	}
	bad := [][2]string{{"WOW_RATE_XP", "0"}, {"WOW_RATE_XP", "abc"}, {"WOW_RATE_XP", "1e3"}, {"WOW_RANDOM_BOTS", "1.5"},
		{"WOW_RANDOM_BOTS", "9999"}, {"WOW_WARDEN", "2"}, {"PATH", "1"}, {"WOW_RATE_XP", "1; rm -rf /"}, {"WOW_RATE_XP", "-3"}}
	for _, c := range bad {
		if Validate(c[0], c[1]) == nil {
			t.Errorf("%v should be rejected", c)
		}
	}
}

func TestSaveLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "g.env")
	if err := Save(p, map[string]string{"WOW_RATE_XP": "3", "WOW_WARDEN": "", "WOW_RANDOM_BOTS": "80"}); err != nil {
		t.Fatal(err)
	}
	got := Load(p)
	if len(got) != 2 || got["WOW_RATE_XP"] != "3" || got["WOW_RANDOM_BOTS"] != "80" {
		t.Fatalf("load = %v", got)
	}
	if err := Save(p, map[string]string{"WOW_RATE_XP": "x"}); err == nil {
		t.Fatal("invalid value saved")
	}
	// a hand-edited file with junk is filtered on load
	os.WriteFile(p, []byte("WOW_RATE_XP=2\nEVIL=$(id)\nWOW_RANDOM_BOTS=abc\n"), 0o644)
	if got := Load(p); len(got) != 1 || got["WOW_RATE_XP"] != "2" {
		t.Fatalf("junk not filtered: %v", got)
	}
}
