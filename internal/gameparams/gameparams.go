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

// Param describes one setting. Group is the dashboard section it is shown in.
type Param struct {
	Env   string  `json:"env"`
	Group string  `json:"group"`
	Label string  `json:"label"`
	Hint  string  `json:"hint"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Int   bool    `json:"int"`
}

// Section names, in display order.
const (
	GrowthGroup   = "经验与成长"
	DropGroup     = "掉落与金币"
	CreatureGroup = "怪物与刷新"
	DeathGroup    = "副本与死亡"
	AuctionGroup  = "拍卖行"
	BotGroup      = "bot"
	ServerGroup   = "服务器"
)

// Params is the whitelist, in display order. Env names match the entrypoint's
// "knob" lines (a test keeps the two in sync).
var Params = []Param{
	{"WOW_RATE_XP", GrowthGroup, "经验倍率", "击杀、任务、探索的经验,默认 1", 0.1, 50, false},
	{"WOW_RATE_REP", GrowthGroup, "声望倍率", "默认 1", 0, 50, false},
	{"WOW_RATE_HONOR", GrowthGroup, "荣誉倍率", "默认 1", 0, 50, false},
	{"WOW_RATE_TALENT", GrowthGroup, "天赋点倍率", "默认 1", 0, 10, false},
	{"WOW_REST_INGAME", GrowthGroup, "休息经验积累(在线)", "默认 1", 0, 20, false},
	{"WOW_REST_OFFLINE", GrowthGroup, "休息经验积累(离线)", "旅店/主城和野外都用这个值,默认 1", 0, 20, false},
	{"WOW_START_LEVEL", GrowthGroup, "新角色起始等级", "默认 1", 1, 80, true},
	{"WOW_START_MONEY", GrowthGroup, "新角色起始金币(铜币)", "10000 铜币 = 1 金,默认 0。只对新建角色生效", 0, 200000000, true},

	{"WOW_RATE_MONEY", DropGroup, "金币掉落倍率", "默认 1", 0, 50, false},
	{"WOW_RATE_REWARD_MONEY", DropGroup, "任务金币奖励倍率", "默认 1", 0, 50, false},
	{"WOW_DROP_POOR", DropGroup, "灰色物品掉率", "默认 1", 0, 20, false},
	{"WOW_DROP_NORMAL", DropGroup, "白色物品掉率", "默认 1", 0, 20, false},
	{"WOW_DROP_UNCOMMON", DropGroup, "绿色物品掉率", "默认 1", 0, 20, false},
	{"WOW_DROP_RARE", DropGroup, "蓝色物品掉率", "默认 1", 0, 20, false},
	{"WOW_DROP_EPIC", DropGroup, "紫色物品掉率", "默认 1", 0, 20, false},
	{"WOW_DROP_LEGENDARY", DropGroup, "橙色物品掉率", "默认 1", 0, 20, false},
	{"WOW_DROP_REFERENCED", DropGroup, "引用型掉落表掉率", "很多怪的装备掉落走这一项,只调品质掉率不够时调它,默认 1", 0, 20, false},
	{"WOW_DROP_REFERENCED_AMOUNT", DropGroup, "引用型掉落数量倍率", "默认 1", 1, 20, true},
	{"WOW_RATE_MINING", DropGroup, "采矿数量倍率", "默认 1", 1, 20, true},
	{"WOW_RATE_HERB", DropGroup, "采药数量倍率", "默认 1", 1, 20, true},

	{"WOW_CREATURE_HP", CreatureGroup, "怪物生命值倍率", "普通、精英、稀有、世界首领都乘这个值,默认 1", 0.1, 10, false},
	{"WOW_CREATURE_DAMAGE", CreatureGroup, "怪物物理伤害倍率", "默认 1", 0.1, 10, false},
	{"WOW_CREATURE_SPELLDMG", CreatureGroup, "怪物法术伤害倍率", "默认 1", 0.1, 10, false},
	{"WOW_CREATURE_AGGRO", CreatureGroup, "怪物仇恨范围倍率", "小于 1 更不容易被怪发现,默认 1", 0.1, 5, false},
	{"WOW_RESPAWN_CREATURE", CreatureGroup, "怪物刷新速度", "数值越小刷得越快(0.5 约等于刷新时间减半,只影响野外),默认 1。没有全局刷新时间设置,每只怪的刷新时间在数据库里", 0.05, 10, false},
	{"WOW_RESPAWN_OBJECT", CreatureGroup, "采集点刷新速度", "同上,针对矿点、草药等,默认 1", 0.05, 10, false},
	{"WOW_CORPSE_DECAY", CreatureGroup, "普通怪尸体保留(秒)", "没拾取的尸体多久消失,默认 60", 5, 3600, true},
	{"WOW_CORPSE_DECAY_LOOTED", CreatureGroup, "已拾取尸体的保留比例", "0 = 拾取后立刻消失,1 = 保留完整时间,默认 0.5", 0, 1, false},

	{"WOW_INSTANCE_IGNORE_LEVEL", DeathGroup, "进副本忽略等级限制", "1 = 开启,默认 0", 0, 1, true},
	{"WOW_INSTANCE_IGNORE_RAID", DeathGroup, "进团队副本忽略团队要求", "1 = 开启(可以单人或小队进),默认 0", 0, 1, true},
	{"WOW_INSTANCE_RESET_RATE", DeathGroup, "副本重置时间倍率", "小于 1 重置更快,默认 1", 0.1, 10, false},
	{"WOW_DEATH_DURABILITY", DeathGroup, "死亡掉耐久(%)", "默认 10,0 = 不掉", 0, 100, true},

	{"WOW_AHBOT_SELLER", AuctionGroup, "拍卖行机器人上架", "1 = 开启(默认):机器人往三个拍卖行挂物品,装满要几个小时", 0, 1, true},
	{"WOW_AHBOT_BUYER", AuctionGroup, "拍卖行机器人收购", "1 = 开启(默认):机器人会买走玩家挂的物品,玩家卖东西有人接手", 0, 1, true},
	{"WOW_AHBOT_MAX_ITEMS", AuctionGroup, "每个拍卖行的物品数", "默认 3000(插件原版 15000,越多越占数据库)", 100, 15000, true},
	{"WOW_AHBOT_ITEMS_PER_CYCLE", AuctionGroup, "每轮上架数量", "默认 150", 10, 1000, true},
	{"WOW_AHBOT_CYCLE_MINUTES", AuctionGroup, "上架间隔(分钟)", "默认 1", 1, 60, true},
	{"WOW_AHBOT_PRICE_MULT", AuctionGroup, "价格倍率(全部类别)", "在默认定价上再乘,默认 1。定价基准是物品的商店卖价", 0.1, 10, false},
	{"WOW_AHBOT_MAX_BUYOUT", AuctionGroup, "一口价上限(铜币)", "默认 1000000000(10 万金)", 10000, 2000000000, true},
	{"WOW_AHBOT_BUY_CANDIDATES", AuctionGroup, "每轮考虑收购的物品数", "默认 1", 1, 20, true},
	{"WOW_AHBOT_BUY_PRICE", AuctionGroup, "收购价格系数", "愿意付的价格 = 机器人估价 × 这个值,默认 1", 0.1, 3, false},
	{"WOW_AHBOT_BID_PLAYERS", AuctionGroup, "对玩家的物品竞价", "1 = 机器人也会竞价玩家挂的物品,默认 0", 0, 1, true},

	{"WOW_RANDOM_BOTS", BotGroup, "随机 bot 数量", "默认 60(playerbots 原版 500)。越多越吃 CPU 和内存", 0, 500, true},
	{"WOW_BOT_XP_RATE", BotGroup, "bot 额外经验倍率", "在服务器经验倍率基础上再乘,默认 1", 0, 10, false},
	{"WOW_BOT_INVITE_PLAYER", BotGroup, "bot 邀请真人", "1 = bot 会邀请你组队/进公会,默认 0", 0, 1, true},
	{"WOW_BOT_GUILDS", BotGroup, "bot 公会数", "bot 自己建的公会数量,默认 20", 0, 100, true},
	{"WOW_BOT_AUTO_BG", BotGroup, "bot 自动排战场", "1 = 开启,默认 0", 0, 1, true},
	{"WOW_BOT_ACTIVE_ALONE", BotGroup, "bot 活跃比例(%)", "附近没有真人时保持活跃的 bot 百分比,默认 10;调高更热闹但更耗 CPU", 0, 100, true},

	{"WOW_MAP_THREADS", ServerGroup, "地图线程数", "playerbots 官方建议 4–6(约 CPU 核数减 2),默认 1", 1, 16, true},
	{"WOW_WARDEN", ServerGroup, "Warden 反作弊", "0 = 关闭(局域网自用没必要),默认 1", 0, 1, true},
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
