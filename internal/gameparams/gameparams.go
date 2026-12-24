// Package gameparams stores the dashboard's optional gameplay settings in a
// small KEY=VALUE file next to config.yaml. The one-click image's entrypoint
// sources it at every start and writes the values into worldserver.conf /
// playerbots.conf. Only known keys with numeric values inside their range are
// ever written, which is also what makes sourcing the file safe.
package gameparams

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Param describes one setting.
type Param struct {
	Env   string  `json:"env"`
	Label string  `json:"label"`
	Hint  string  `json:"hint"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Int   bool    `json:"int"`
}

// Params is the whitelist, in display order. Env names match the entrypoint's.
var Params = []Param{
	{"WOW_RANDOM_BOTS", "随机 bot 数量", "默认 60(playerbots 原版 500)。越多越吃 CPU 和内存", 0, 500, true},
	{"WOW_RATE_XP", "经验倍率", "击杀/任务/探索经验,默认 1", 0.1, 50, false},
	{"WOW_RATE_MONEY", "金币掉落倍率", "默认 1", 0, 50, false},
	{"WOW_RATE_REP", "声望倍率", "默认 1", 0, 50, false},
	{"WOW_RATE_HONOR", "荣誉倍率", "默认 1", 0, 50, false},
	{"WOW_BOT_XP_RATE", "bot 额外经验倍率", "在服务器经验倍率基础上再乘,默认 1", 0, 10, false},
	{"WOW_BOT_INVITE_PLAYER", "bot 邀请真人", "1 = bot 会邀请你组队/进公会,默认 0", 0, 1, true},
	{"WOW_BOT_GUILDS", "bot 公会数", "bot 自己建的公会数量,默认 20", 0, 100, true},
	{"WOW_BOT_AUTO_BG", "bot 自动排战场", "1 = 开启,默认 0", 0, 1, true},
	{"WOW_BOT_ACTIVE_ALONE", "bot 活跃比例(%)", "附近没有真人时保持活跃的 bot 百分比,默认 10;调高更热闹但更耗 CPU", 0, 100, true},
	{"WOW_MAP_THREADS", "地图线程数", "playerbots 官方建议 4–6(约 CPU 核数减 2),默认 1", 1, 16, true},
	{"WOW_WARDEN", "Warden 反作弊", "0 = 关闭(局域网自用没必要),默认 1", 0, 1, true},
}

func find(env string) (Param, bool) {
	for _, p := range Params {
		if p.Env == env {
			return p, true
		}
	}
	return Param{}, false
}

// Validate checks one value ("" is allowed: it means "unset, use the default").
func Validate(env, value string) error {
	p, ok := find(env)
	if !ok {
		return fmt.Errorf("unknown setting %q", env)
	}
	if value == "" {
		return nil
	}
	f, err := strconv.ParseFloat(value, 64)
	if err != nil || strings.ContainsAny(value, "eE+-xX_ ") {
		return fmt.Errorf("%s: %q is not a plain number", p.Label, value)
	}
	if f < p.Min || f > p.Max {
		return fmt.Errorf("%s: must be between %g and %g", p.Label, p.Min, p.Max)
	}
	if p.Int && f != float64(int64(f)) {
		return fmt.Errorf("%s: must be a whole number", p.Label)
	}
	return nil
}

// Load reads the file (missing file = no overrides). Unknown or invalid lines are skipped.
func Load(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if ok && Validate(k, v) == nil && v != "" {
			out[k] = v
		}
	}
	return out
}

// Save validates every value and rewrites the file with the non-empty ones.
func Save(path string, values map[string]string) error {
	keys := make([]string, 0, len(values))
	for k, v := range values {
		if err := Validate(k, v); err != nil {
			return err
		}
		if v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&sb, "%s=%s\n", k, values[k])
	}
	return os.WriteFile(path, []byte(sb.String()), 0o644)
}
