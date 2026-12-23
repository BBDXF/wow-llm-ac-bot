// Read-only view of the full effective config for the dashboard
// (GET /api/config/full): the config as a nested JSON object -- top-level
// keys are the config.yaml section names -- with every secret masked. The
// editable form on the settings tab only covers internal/config's
// HotFields; everything else lives in config.yaml (or the environment) and
// is shown here for reference.
package webui

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/BBDXF/wow-llm-ac-bot/internal/config"
)

// secretKeyRe is the key-name safety net: any leaf key containing one of
// these substrings gets its value masked, so a secret that slips into the
// config some way nobody anticipated (llm.extra_body, say) still can't
// reach the dashboard.
var secretKeyRe = regexp.MustCompile(`(?i)key|token|password|secret`)

const (
	secretSet   = "已设置"
	secretUnset = "未设置"
)

// fullConfig returns the effective config cfg as a nested map (top-level
// keys are the config.yaml section names) with all secrets masked:
//
//   - llm.api_key, web_search.api_key, soap.password and webui.password
//     are resolved from their environment variables and reported as
//     已设置/未设置 -- the key material itself is never read into the view,
//     only whether it resolves to non-empty;
//   - database.dsn keeps user@host/database but replaces the password with
//     ***;
//   - any other leaf whose key matches secretKeyRe is masked the same way.
//
// Keys ending in _env are exempt from the safety net: by this project's
// convention they name an environment variable rather than carry a secret,
// and showing the name is exactly what an operator needs.
func fullConfig(cfg config.Config) (map[string]any, error) {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("config: marshaling: %w", err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("config: unmarshaling: %w", err)
	}

	maskSecretKeys(m)

	// The resolved secrets, injected next to the *_env names they come
	// from, already in masked form.
	section := func(name string) map[string]any {
		sec, _ := m[name].(map[string]any)
		if sec == nil {
			sec = map[string]any{}
			m[name] = sec
		}
		return sec
	}
	section("llm")["api_key"] = secretState(cfg.LLM.APIKey())
	section("web_search")["api_key"] = secretState(cfg.WebSearch.APIKey())
	section("soap")["password"] = secretState(cfg.SOAP.Password())
	section("webui")["password"] = secretState(cfg.WebUI.Password())
	if db, ok := m["database"].(map[string]any); ok {
		db["dsn"] = maskDSN(cfg.Database.ResolvedDSN())
	}
	return m, nil
}

// maskSecretKeys recursively masks every string leaf whose key looks like a
// secret name (see secretKeyRe). Non-string scalars under such a key are
// replaced with ***; nested maps (llm.extra_body) are walked too.
func maskSecretKeys(m map[string]any) {
	for k, v := range m {
		switch val := v.(type) {
		case map[string]any:
			maskSecretKeys(val)
		case string:
			if looksLikeSecretKey(k) {
				m[k] = secretState(val)
			}
		default:
			if looksLikeSecretKey(k) {
				m[k] = "***"
			}
		}
	}
}

// looksLikeSecretKey reports whether a key name trips the safety net. The
// "_env" exemption exists because this project keeps every secret behind a
// *password_env / api_key_env indirection: those keys carry a variable
// name, not secret material.
func looksLikeSecretKey(k string) bool {
	if strings.HasSuffix(k, "_env") {
		return false
	}
	// Counts such as context_tokens / max_tokens are not secrets.
	if strings.HasSuffix(k, "_tokens") {
		return false
	}
	return secretKeyRe.MatchString(k)
}

func secretState(v string) string {
	if v == "" {
		return secretUnset
	}
	return secretSet
}

// maskDSN replaces the password in a go-sql-driver/mysql DSN
// ("user:pass@tcp(host:3306)/db") with *** while keeping user, host and
// database visible. DSNs without a user:password part pass through
// unchanged.
func maskDSN(dsn string) string {
	at := strings.LastIndex(dsn, "@")
	if at < 0 {
		return dsn
	}
	if !strings.Contains(dsn[at:], "/") {
		return dsn
	}
	colon := strings.Index(dsn[:at], ":")
	if colon < 0 {
		return dsn
	}
	return dsn[:colon+1] + "***" + dsn[at:]
}
