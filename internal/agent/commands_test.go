package agent

import "testing"

func TestIsPlayerbotCommand(t *testing.T) {
	cmds := []string{"follow", "Follow", "co +tank", "nc -dps,+heal", "rti skull", "stats", "e [item]", "t", "  stay  ", "follow\\\\attack", "wait for attack time 5", "help me", "autogear bis"}
	for _, c := range cmds {
		if !IsPlayerbotCommand(c, nil) {
			t.Errorf("%q should be a command", c)
		}
	}
	chat := []string{"你好", "来一起打副本吧", "hello there", "what a day", "", "   ", "跟我走 follow"}
	for _, c := range chat {
		if IsPlayerbotCommand(c, nil) {
			t.Errorf("%q should not be a command", c)
		}
	}
	if IsPlayerbotCommand("mycmd 1", nil) || !IsPlayerbotCommand("mycmd 1", []string{"MyCmd"}) {
		t.Error("extra commands not honoured")
	}
}
