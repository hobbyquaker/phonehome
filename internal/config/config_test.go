package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func files(t *testing.T) (string, map[string]string) {
	dir := t.TempDir()
	for name, text := range map[string]string{"secret": "s", "token": strings.Repeat("t", 40), "short": "abc", "empty": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, map[string]string{"PH_BASE_URL": "https://phonehome.example.org", "PH_OIDC_ISSUER": "https://auth.example.org/", "PH_OIDC_CLIENT_ID": "x",
		"PH_OIDC_CLIENT_SECRET_FILE": dir + "/secret", "PH_ALLOWED_ACCOUNTS": "user:me", "PH_FEED_TOKEN_FILE": dir + "/token"}
}

func TestConfig(t *testing.T) {
	dir, env := files(t)
	c, err := load(func(k string) string { return env[k] })
	if err != nil || c.MaxBytes != 200<<20 || c.LearningDays != 28 || c.HostDays != 30 || !c.SecureCookies() {
		t.Fatal(err, c)
	}
	env["PH_ROLE_KINDS"] = "Smart TV=tv, Camera=camera"
	if c, err = load(func(k string) string { return env[k] }); err != nil || c.RoleKinds["smart tv"] != "tv" {
		t.Error(err, c.RoleKinds)
	}
	for _, x := range [][2]string{{"PH_LISTEN", "0.0.0.0:80"}, {"PH_BASE_URL", "http://phonehome.example.org"}, {"PH_ALLOWED_ACCOUNTS", ""}, {"PH_ALLOWED_ACCOUNTS", "me"},
		{"PH_OIDC_CLIENT_SECRET_FILE", dir + "/empty"}, {"PH_FEED_TOKEN_FILE", dir + "/short"}, {"PH_FEED_TOKEN_FILE", ""}, {"PH_READ_TOKEN_FILE", dir + "/short"}, {"PH_READ_DEVICES", "tv"}, {"PH_READ_ALL", "maybe"}, {"PH_READ_DEVICES", "00:00:5e:00:53:01"}, {"PH_READ_TOKEN_FILE", dir + "/token"}, {"PH_NETBOX_URL", "netbox"}, {"PH_MAX_DB_MB", "1"},
		{"PH_NETWORK_KINDS", "iot=fridge"}, {"PH_TIMEZONE", "Moon/Crater"}, {"PH_PUSHOVER_TOKEN_FILE", dir + "/secret"}, {"PH_SMTP_ADDR", "mail"}, {"PH_SERVICES_FILE", "/nonexistent"}, {"PH_DEV", "true"}} {
		if _, err := load(func(k string) string {
			if k == x[0] {
				return x[1]
			}
			return env[k]
		}); err == nil {
			t.Errorf("%s=%q accepted", x[0], x[1])
		} else if strings.Contains(err.Error(), "abc") {
			t.Error("a secret in the message:", err)
		}
	}
}

// TestExample: the example names every setting, and only those.
func TestExample(t *testing.T) {
	code, _ := os.ReadFile("config.go")
	example, _ := os.ReadFile("../../examples/phonehome.env")
	names := func(text []byte, form string) map[string]bool {
		out := map[string]bool{}
		for _, m := range regexp.MustCompile(form).FindAllSubmatch(text, -1) {
			out[string(m[1])] = true
		}
		return out
	}
	have, want := names(example, `(?m)^#?(PH_[A-Z_]+)=`), names(code, `"(PH_[A-Z_]+)"`)
	delete(want, "PH_DEV")          // not for operation
	delete(want, "PH_PUSHOVER_URL") // only for tests
	for k := range want {
		if !have[k] {
			t.Error("missing in the example:", k)
		}
	}
	for k := range have {
		if !want[k] {
			t.Error("unknown setting in the example:", k)
		}
	}
}
