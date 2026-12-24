package botnames

import "testing"

func TestValid(t *testing.T) {
	good := []string{
		"德鲁浮生千寻", "战士－浮生有雨", "法师＿逐日无痕", "猎人．挽风梦回", "丶德鲁",
		"小德之神", "Hello", "Abcdef",
	}
	for _, s := range good {
		if !Valid(s) {
			t.Errorf("Valid(%q) = false, want true", s)
		}
	}
	bad := []string{
		"德鲁-浮生千寻", "法师·逐日无痕", "猎人_挽风", "德鲁•浮生", "法师．逐日!",
		"Bot1", "1234", "战士 浮生", "德鲁<浮生", "德鲁'浮生",
		"德鲁浮生A", "阿阿阿", "aaa", "A", "十三个字的名字十三个字的名字",
	}
	for _, s := range bad {
		if Valid(s) {
			t.Errorf("Valid(%q) = true, want false", s)
		}
	}
	if len(separators) == 0 {
		t.Fatal("no separators")
	}
	for _, sep := range separators {
		if !Valid("法师" + sep + "逐日无痕") {
			t.Errorf("separator %q is not accepted by Valid", sep)
		}
	}
}

func TestPoolValid(t *testing.T) {
	pool := Pool()
	if len(pool) == 0 {
		t.Fatal("empty pool")
	}
	for _, n := range pool {
		if !Valid(n) {
			t.Errorf("pool name %q fails Valid", n)
		}
	}
}
