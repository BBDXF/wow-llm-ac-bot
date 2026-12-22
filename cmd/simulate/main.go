// Command simulate plays the role of AzerothCore's mod-llm-bridge against a
// running gateway: it connects to the bridge WebSocket, answers
// bot.query.profile, sends a scripted party-chat / whisper scenario, and
// prints every bot.say the gateway sends back. A dev tool for exercising the
// real LLM end-to-end without a game server; not used in production.
//
//	go run ./cmd/simulate -url ws://127.0.0.1:8787/ale-bridge
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var profiles = map[int]map[string]any{
	101: {"name": "Thrall", "class": 1, "race": 2, "gender": 0, "level": 80, "isTank": true},
	102: {"name": "Lyra", "class": 5, "race": 1, "gender": 1, "level": 80, "isHealer": true},
	103: {"name": "Zed", "class": 4, "race": 5, "gender": 0, "level": 80, "isDps": true},
}

// states are canned bot.query.state answers: Lyra carries water, nobody else does.
var states = map[int]map[string]any{
	101: {"level": 80, "health": 32000, "maxHealth": 32000, "gold": 420,
		"equipped": []any{map[string]any{"name": "Gorehowl", "quality": 4}},
		"bags":     []any{map[string]any{"name": "Healing Potion", "count": 4, "quality": 1}},
		"members":  members},
	102: {"level": 80, "health": 18000, "maxHealth": 18000, "gold": 80,
		"equipped": []any{map[string]any{"name": "Staff of Purity", "quality": 4}},
		"bags":     []any{map[string]any{"name": "Conjured Mana Water", "count": 20, "quality": 1}, map[string]any{"name": "Linen Bandage", "count": 12, "quality": 1}},
		"members":  members},
	103: {"level": 80, "health": 22000, "maxHealth": 22000, "gold": 5,
		"equipped": []any{map[string]any{"name": "Shadowmourne Dagger", "quality": 4}},
		"bags":     []any{map[string]any{"name": "Instant Poison", "count": 20, "quality": 1}},
		"members":  members},
}

var members = []any{
	map[string]any{"name": "Andy", "class": 8, "level": 80, "role": "dps"},
	map[string]any{"name": "Thrall", "class": 1, "level": 80, "role": "tank"},
	map[string]any{"name": "Lyra", "class": 5, "level": 80, "role": "healer"},
	map[string]any{"name": "Zed", "class": 4, "level": 80, "role": "dps"},
}

func main() {
	url := flag.String("url", "ws://127.0.0.1:8787/ale-bridge", "gateway bridge URL")
	wait := flag.Duration("wait", 12*time.Second, "how long to wait for replies after each step")
	flag.Parse()

	ws, _, err := websocket.DefaultDialer.Dial(*url, nil)
	if err != nil {
		log.Fatalf("dial: %v", err)
	}
	defer ws.Close()

	var wmu sync.Mutex
	send := func(v any) {
		b, _ := json.Marshal(v)
		wmu.Lock()
		defer wmu.Unlock()
		_ = ws.WriteMessage(websocket.TextMessage, b)
	}
	notify := func(method string, params any) {
		send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}

	go func() {
		for {
			_, data, err := ws.ReadMessage()
			if err != nil {
				return
			}
			var m map[string]any
			_ = json.Unmarshal(data, &m)
			switch m["method"] {
			case "bot.query.profile":
				p, _ := m["params"].(map[string]any)
				guid := int(p["botGuid"].(float64))
				send(map[string]any{"jsonrpc": "2.0", "id": m["id"], "result": profiles[guid]})
			case "bot.query.state":
				p, _ := m["params"].(map[string]any)
				guid := int(p["botGuid"].(float64))
				send(map[string]any{"jsonrpc": "2.0", "id": m["id"], "result": states[guid]})
			case "bot.say":
				p, _ := m["params"].(map[string]any)
				name := profiles[int(p["botGuid"].(float64))]["name"]
				fmt.Printf("    <- %-7v [%v] %v\n", name, p["channel"], p["text"])
			}
		}
	}()

	party := func(from, text string) {
		fmt.Printf("\n[party] %s: %s\n", from, text)
		for guid, p := range profiles {
			notify("bot.event.party", map[string]any{
				"botGuid": guid, "from": from, "text": text, "groupId": "g1",
				"addressed": contains(text, p["name"].(string)),
			})
		}
		time.Sleep(*wait)
	}
	whisper := func(guid int, from, text string) {
		fmt.Printf("\n[whisper -> %v] %s: %s\n", profiles[guid]["name"], from, text)
		notify("bot.event.chat", map[string]any{"botGuid": guid, "from": from, "text": text})
		time.Sleep(*wait)
	}

	for guid := range profiles {
		notify("bot.event.session_reset", map[string]any{"botGuid": guid})
	}
	time.Sleep(300 * time.Millisecond)

	fmt.Println("=== whispers ===")
	whisper(102, "Andy", "你好呀，你是治疗吗？")
	whisper(103, "Andy", "follow")

	fmt.Println("\n=== party chat ===")
	party("Andy", "大家好，今天我们去打副本")
	party("Andy", "Thrall 你来拉怪")
	party("Andy", "+tank")
	party("Andy", "有人带水了吗？我快渴死了")
	party("Andy", "哈哈哈")
}

func contains(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && indexFold(s, sub) >= 0
}

func indexFold(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if eqFold(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

func eqFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x >= 'A' && x <= 'Z' {
			x += 32
		}
		if y >= 'A' && y <= 'Z' {
			y += 32
		}
		if x != y {
			return false
		}
	}
	return true
}
