package agent

import (
	"fmt"
	"strings"
)

// ItemInfo is one equipped or carried item in a State snapshot.
type ItemInfo struct {
	Name      string `json:"name"`
	Count     int    `json:"count"`
	Quality   int    `json:"quality"`
	ItemLevel int    `json:"itemLevel"`
}

// MemberInfo is one party member in a State snapshot.
type MemberInfo struct {
	Name  string `json:"name"`
	Class int    `json:"class"`
	Race  int    `json:"race"`
	Level int    `json:"level"`
	Role  string `json:"role"` // "tank", "healer", "dps" or ""
}

// State mirrors "bot.query.state": a snapshot of the bot's own condition,
// gear and supplies plus its party, fetched at the start of a session so the
// model speaks from facts instead of inventing them.
type State struct {
	Level     int          `json:"level"`
	Health    int          `json:"health"`
	MaxHealth int          `json:"maxHealth"`
	Gold      int          `json:"gold"` // whole gold
	ZoneID    int          `json:"zoneId"`
	Equipped  []ItemInfo   `json:"equipped"`
	Bags      []ItemInfo   `json:"bags"`
	Members   []MemberInfo `json:"members"`
}

var qualityNames = []string{"poor", "common", "uncommon", "rare", "epic", "legendary", "artifact"}

func quality(q int) string {
	if q >= 0 && q < len(qualityNames) {
		return qualityNames[q]
	}
	return ""
}

// Block renders the snapshot as the "What you know" section body.
func (s *State) Block() string {
	var b strings.Builder
	fmt.Fprintf(&b, "- Condition: level %d", s.Level)
	if s.MaxHealth > 0 {
		fmt.Fprintf(&b, ", health %d/%d (%d%%)", s.Health, s.MaxHealth, s.Health*100/s.MaxHealth)
	}
	fmt.Fprintf(&b, ", %d gold\n", s.Gold)

	if len(s.Equipped) == 0 {
		b.WriteString("- Equipped gear: (unknown)\n")
	} else {
		b.WriteString("- Equipped gear: ")
		b.WriteString(joinItems(s.Equipped, false))
		b.WriteString("\n")
	}
	if len(s.Bags) == 0 {
		b.WriteString("- Bags: nothing notable\n")
	} else {
		b.WriteString("- Bags: ")
		b.WriteString(joinItems(s.Bags, true))
		b.WriteString("\n")
	}
	if len(s.Members) == 0 {
		b.WriteString("- Party: no teammates listed\n")
	} else {
		b.WriteString("- Party members:\n")
		for _, m := range s.Members {
			class := classNames[m.Class]
			if class == "" {
				class = "adventurer"
			}
			role := ""
			if m.Role != "" {
				role = ", " + m.Role
			}
			fmt.Fprintf(&b, "    %s (level %d %s%s)\n", m.Name, m.Level, class, role)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func joinItems(items []ItemInfo, withCount bool) string {
	parts := make([]string, 0, len(items))
	for _, it := range items {
		s := it.Name
		if q := quality(it.Quality); q != "" && it.Quality >= 2 {
			s += " (" + q + ")"
		}
		if withCount && it.Count > 1 {
			s += fmt.Sprintf(" x%d", it.Count)
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}
