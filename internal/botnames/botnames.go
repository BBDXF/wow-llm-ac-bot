// Package botnames holds the Chinese random-bot name pool that the one-click
// image ships (the same list is baked into the base image's playerbots_names
// table; this copy lets the dashboard reapply it to an existing database).
// The class prefix ("战士" + name) is added by the playerbots patch.
package botnames

import (
	_ "embed"
	"strings"
)

//go:embed names_cn.txt
var raw string

// Pool returns the names, one per entry.
func Pool() []string {
	var out []string
	for _, l := range strings.Split(raw, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
