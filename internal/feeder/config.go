package feeder

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hobbyquaker/phonehome/internal/wire"
)

// Config is read from the environment, see examples/phonehome-feeder.env.
type Config struct {
	Server, Token, CAFile string
	Options
}

// LoadConfig checks everything before the first round.
func LoadConfig(getenv func(string) string) (*Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	c := &Config{Server: strings.TrimRight(get("PHF_SERVER", ""), "/"), CAFile: get("PHF_CA_FILE", "")}
	c.Leases, c.Limits, c.Every, c.Buffer = get("PHF_LEASES", ""), DefaultLimits, time.Minute, 20000

	u, err := url.Parse(c.Server)
	switch {
	case c.Server == "":
		fail("PHF_SERVER: missing, like https://phonehome.example.org")
	case err != nil || u.Host == "" || u.Path != "":
		fail("PHF_SERVER: must look like https://phonehome.example.org")
	case u.Scheme != "https" && !(u.Scheme == "http" && loopback(u.Hostname())):
		fail("PHF_SERVER: must be https, the report says who sends how much where")
	}
	if path := get("PHF_TOKEN_FILE", ""); path == "" {
		fail("PHF_TOKEN_FILE: missing")
	} else if raw, err := os.ReadFile(path); err != nil {
		fail("PHF_TOKEN_FILE: %w", err)
	} else if c.Token = strings.TrimSpace(string(raw)); len(c.Token) < 32 {
		fail("PHF_TOKEN_FILE: the token must have at least 32 characters")
	}
	byName, byInterface := map[string]bool{}, map[string]bool{}
	for _, part := range strings.Split(get("PHF_INTERFACES", ""), ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		dev, rest, ok := strings.Cut(part, "=")
		name, limit, limited := strings.Cut(rest, ":")
		n := Network{Interface: dev, Name: name, Limit: wire.Services}
		if limited {
			if n.Limit, err = wire.ParseLevel(limit); err != nil {
				fail("PHF_INTERFACES: %q: %w", part, err)
			}
		}
		if !ok || dev == "" || !wire.ValidNet(name) || byName[name] || byInterface[dev] {
			fail("PHF_INTERFACES: %q must look like eth0.2=media or eth0=lan:totals, each once", part)
			continue
		}
		byName[name], byInterface[dev] = true, true
		c.Networks = append(c.Networks, n)
	}
	if len(c.Networks) == 0 {
		fail("PHF_INTERFACES: at least one, like eth0.2=media")
	}
	if len(c.Networks) > 200 {
		fail("PHF_INTERFACES: too many")
	}
	for _, dev := range strings.Split(get("PHF_DNS_INTERFACES", ""), ",") {
		if dev = strings.TrimSpace(dev); dev == "" {
			continue
		}
		if !byInterface[dev] {
			fail("PHF_DNS_INTERFACES: %q is not in PHF_INTERFACES", dev)
		}
		c.DNS = append(c.DNS, dev)
	}
	number := func(key string, dst *int, low, high int) {
		if v := get(key, ""); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < low || n > high {
				fail("%s: a number from %d to %d", key, low, high)
				return
			}
			*dst = n
		}
	}
	number("PHF_MAX_CONNECTIONS", &c.Limits.Entries, 100, 262144)
	seconds := 60
	number("PHF_INTERVAL", &seconds, 5, 600)
	c.Every = time.Duration(seconds) * time.Second
	switch get("PHF_EVENTS", "true") {
	case "true":
		c.Events = true
	case "false":
	default:
		fail("PHF_EVENTS: must be true or false")
	}
	return c, errors.Join(errs...)
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}
