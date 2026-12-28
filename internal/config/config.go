// Package config reads the configuration from the environment (docs/deployment.md, examples/phonehome.env).
package config

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the time zones, for a system without them

	"golang.org/x/crypto/bcrypt"

	"github.com/hobbyquaker/phonehome/internal/store"
)

// Config is the validated configuration.
type Config struct {
	Version string // set by the program

	Listen  string
	DataDir string
	BaseURL string // public address without a trailing slash

	// Dev switches the sign-in off. Only on a loopback address.
	Dev bool

	// LoginUser and LoginHash: the one account with a password, instead of OpenID Connect. The hash is bcrypt.
	LoginUser string
	LoginHash string

	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	OIDCCAFile       string
	// Allowed accounts: "sub:<subject>" or "user:<preferred_username>".
	Allowed []string

	// FeedToken is what the feeder on the router proves itself with.
	FeedToken string
	// ReadToken opens the sums per destination, without devices, to a dashboard. Empty: nobody may.
	ReadToken string
	// ReadDevices are the devices a dashboard may also see one by one: MAC → the word it is called there.
	ReadDevices map[string]string
	// ReadAll gives the dashboard name, address of the network card and amount of every device with traffic, but no destinations of phones and computers.
	ReadAll bool

	OperatorsFile string // whose networks are whose; may be missing
	ServicesFile  string // own rules, read before the built-in ones
	VendorsDir    string // lists of the IEEE: oui.csv, mam.csv, oui36.csv
	MDNS          bool   // ask the devices for their model
	LocalDNS      bool   // ask the DNS of the house for their names

	// NetBox can also be set on the page; what is here wins.
	NetboxURL    string
	NetboxToken  string
	NetboxCAFile string
	NetKinds     map[string]string // network → kind of its devices
	RoleKinds    map[string]string // NetBox role in lower case → kind

	LearningDays int
	HostDays     int
	MaxBytes     int64

	Zone *time.Location // for days

	PushoverURL   string
	PushoverToken string
	PushoverUser  string
	SMTPAddr      string // host:port
	SMTPTLS       string // starttls, tls, none
	SMTPUser      string
	SMTPPassword  string
	SMTPCAFile    string
	MailFrom      string
	MailTo        string
}

// Load reads and checks the environment.
func Load() (*Config, error) { return load(os.Getenv) }

func load(getenv func(string) string) (*Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	secret := func(key string) string {
		path := get(key, "")
		if path == "" {
			return ""
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			fail("%s: %w", key, err)
			return ""
		}
		v := strings.TrimSpace(string(raw))
		if v == "" {
			fail("%s: the file is empty", key)
		}
		return v
	}

	c := &Config{
		Listen:        get("PH_LISTEN", "127.0.0.1:8096"),
		DataDir:       get("PH_DATA_DIR", "./data"),
		BaseURL:       strings.TrimRight(get("PH_BASE_URL", ""), "/"),
		Dev:           get("PH_DEV", "") == "true",
		OIDCIssuer:    get("PH_OIDC_ISSUER", ""),
		OIDCClientID:  get("PH_OIDC_CLIENT_ID", ""),
		OIDCCAFile:    get("PH_OIDC_CA_FILE", ""),
		NetboxURL:     strings.TrimRight(get("PH_NETBOX_URL", ""), "/"),
		NetboxCAFile:  get("PH_NETBOX_CA_FILE", ""),
		OperatorsFile: get("PH_OPERATORS_FILE", ""),
		ServicesFile:  get("PH_SERVICES_FILE", ""),
		VendorsDir:    get("PH_VENDORS_DIR", ""),
		MDNS:          get("PH_MDNS", "") == "true",
		LocalDNS:      get("PH_LOCAL_DNS", "") == "true",
		PushoverURL:   get("PH_PUSHOVER_URL", "https://api.pushover.net/1/messages.json"),
		SMTPAddr:      get("PH_SMTP_ADDR", ""),
		SMTPTLS:       get("PH_SMTP_TLS", "starttls"),
		SMTPUser:      get("PH_SMTP_USER", ""),
		SMTPCAFile:    get("PH_SMTP_CA_FILE", ""),
		MailFrom:      get("PH_MAIL_FROM", ""),
		MailTo:        get("PH_MAIL_TO", ""),
	}
	c.loadMessages(get, secret, fail)
	for _, key := range []string{"PH_MDNS", "PH_LOCAL_DNS"} {
		if v := getenv(key); v != "" && v != "true" && v != "false" {
			fail("%s: must be true or false", key)
		}
	}
	if v := getenv("PH_DEV"); v != "" && v != "true" && v != "false" {
		fail("PH_DEV: must be true or false")
	}
	number := func(key string, def, low, high int) int {
		n, err := strconv.Atoi(get(key, strconv.Itoa(def)))
		if err != nil || n < low || n > high {
			fail("%s: a number from %d to %d", key, low, high)
		}
		return n
	}
	c.LearningDays, c.HostDays = number("PH_LEARNING_DAYS", 28, 0, 365), number("PH_HOSTS_DAYS", 30, 1, 365)
	c.MaxBytes = int64(number("PH_MAX_DB_MB", 200, 20, 10000)) << 20
	kinds := func(key string) map[string]string {
		out := map[string]string{}
		for _, kv := range strings.Split(get(key, ""), ",") {
			if kv = strings.TrimSpace(kv); kv == "" {
				continue
			}
			k, v, ok := strings.Cut(kv, "=")
			if !ok || k == "" || !store.KnownKind(v) {
				fail("%s: %q must look like name=kind; the kinds are in docs/deployment.md", key, kv)
			}
			out[strings.ToLower(strings.TrimSpace(k))] = v
		}
		return out
	}
	c.NetKinds, c.RoleKinds = kinds("PH_NETWORK_KINDS"), kinds("PH_ROLE_KINDS")
	if c.FeedToken = secret("PH_FEED_TOKEN_FILE"); len(c.FeedToken) < 32 {
		fail("PH_FEED_TOKEN_FILE: a token of at least 32 characters is needed, the same one as on the router")
	}

	if get("PH_READ_TOKEN_FILE", "") != "" {
		if c.ReadToken = secret("PH_READ_TOKEN_FILE"); len(c.ReadToken) < 32 || c.ReadToken == c.FeedToken {
			fail("PH_READ_TOKEN_FILE: a token of at least 32 characters is needed, another one than for the router")
		}
	}

	switch v := get("PH_READ_ALL", "no"); v {
	case "yes":
		c.ReadAll = true
	case "no":
	default:
		fail("PH_READ_ALL: %q must be yes or no", v)
	}

	c.ReadDevices = map[string]string{}
	for _, kv := range strings.Split(get("PH_READ_DEVICES", ""), ",") {
		if kv = strings.TrimSpace(kv); kv == "" {
			continue
		}
		mac, name, _ := strings.Cut(kv, "=")
		hw, err := net.ParseMAC(strings.TrimSpace(mac))
		if name = strings.TrimSpace(name); err != nil || len(hw) != 6 || name == "" || len(name) > 40 {
			fail("PH_READ_DEVICES: %q must look like 00:00:5e:00:53:01=tv", kv)
			continue
		}
		c.ReadDevices[hw.String()] = name
	}

	host, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		fail("PH_LISTEN: %w", err)
	} else if !loopback(host) {
		fail("PH_LISTEN: %q is not a loopback address; put a reverse proxy with TLS in front (docs/deployment.md)", host)
	}
	if c.Dev && c.BaseURL == "" {
		c.BaseURL = "http://" + net.JoinHostPort(host, port)
	}
	u, err := url.Parse(c.BaseURL)
	switch {
	case err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.Path != "":
		fail("PH_BASE_URL: must be the public address, like https://phonehome.example.org")
	case c.Dev && !loopback(u.Hostname()):
		fail("PH_DEV has no sign-in and therefore works only with a localhost address in PH_BASE_URL")
	case !c.Dev && u.Scheme != "https":
		fail("PH_BASE_URL: must be https")
	}

	any := func(keys ...string) bool {
		return slices.ContainsFunc(keys, func(k string) bool { return get(k, "") != "" })
	}
	password := any("PH_LOGIN_USER", "PH_LOGIN_PASSWORD_FILE")
	oidc := any("PH_OIDC_ISSUER", "PH_OIDC_CLIENT_ID", "PH_OIDC_CLIENT_SECRET_FILE", "PH_ALLOWED_ACCOUNTS")
	switch {
	case c.Dev:
		c.OIDCIssuer = ""
	case password && oidc:
		fail("two ways to sign in are set, and only one may be: either PH_LOGIN_USER and PH_LOGIN_PASSWORD_FILE, or PH_OIDC_… and PH_ALLOWED_ACCOUNTS. Take the others out")
	case !password && !oidc:
		fail("no start without a sign-in: set PH_LOGIN_USER and PH_LOGIN_PASSWORD_FILE for one account with a password, or PH_OIDC_ISSUER, PH_OIDC_CLIENT_ID, PH_OIDC_CLIENT_SECRET_FILE and PH_ALLOWED_ACCOUNTS for OpenID Connect")
	case password:
		c.LoginUser = get("PH_LOGIN_USER", "")
		if c.LoginUser == "" || get("PH_LOGIN_PASSWORD_FILE", "") == "" {
			fail("PH_LOGIN_USER and PH_LOGIN_PASSWORD_FILE: both are needed")
		} else if c.LoginHash = secret("PH_LOGIN_PASSWORD_FILE"); c.LoginHash != "" {
			if n, err := bcrypt.Cost([]byte(c.LoginHash)); err != nil || n < 10 || n > 15 || len(c.LoginHash) != 60 {
				fail("PH_LOGIN_PASSWORD_FILE: this is not what `phonehome hash-password` prints. The file holds the hash, not the password")
			}
		}
	default:
		c.OIDCClientSecret = secret("PH_OIDC_CLIENT_SECRET_FILE")
		if c.OIDCIssuer == "" || c.OIDCClientID == "" || get("PH_OIDC_CLIENT_SECRET_FILE", "") == "" {
			fail("no start without a sign-in: set PH_OIDC_ISSUER, PH_OIDC_CLIENT_ID and PH_OIDC_CLIENT_SECRET_FILE")
		}
		for _, a := range strings.Split(get("PH_ALLOWED_ACCOUNTS", ""), ",") {
			if a = strings.TrimSpace(a); a == "" {
				continue
			}
			kind, v, _ := strings.Cut(a, ":")
			if (kind != "sub" && kind != "user") || v == "" {
				fail("PH_ALLOWED_ACCOUNTS: %q must look like sub:<subject> or user:<username>", a)
				continue
			}
			c.Allowed = append(c.Allowed, a)
		}
		if len(c.Allowed) == 0 {
			fail("PH_ALLOWED_ACCOUNTS: at least one account, otherwise nobody can sign in")
		}
	}

	for key, path := range map[string]*string{"PH_SERVICES_FILE": &c.ServicesFile,
		"PH_OIDC_CA_FILE": &c.OIDCCAFile, "PH_NETBOX_CA_FILE": &c.NetboxCAFile, "PH_SMTP_CA_FILE": &c.SMTPCAFile} {
		if *path == "" {
			continue
		}
		if _, err := os.Stat(*path); err != nil {
			fail("%s: %w", key, err)
		}
		*path, _ = filepath.Abs(*path)
	}
	if c.NetboxURL != "" {
		if u, err := url.Parse(c.NetboxURL); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			fail("PH_NETBOX_URL: must be an http(s) address")
		}
		if c.NetboxToken = secret("PH_NETBOX_TOKEN_FILE"); c.NetboxToken == "" && get("PH_NETBOX_TOKEN_FILE", "") == "" {
			fail("PH_NETBOX_TOKEN_FILE: missing")
		}
	}
	c.DataDir, _ = filepath.Abs(c.DataDir)
	return c, errors.Join(errs...)
}

// loadMessages reads the settings of time zone and messages.
func (c *Config) loadMessages(get func(key, def string) string, secret func(string) string, fail func(string, ...any)) {
	var err error
	if c.Zone, err = time.LoadLocation(get("PH_TIMEZONE", "Europe/Berlin")); err != nil {
		fail("PH_TIMEZONE: %w", err)
	}
	c.PushoverToken, c.PushoverUser = secret("PH_PUSHOVER_TOKEN_FILE"), secret("PH_PUSHOVER_USER_FILE")
	if (get("PH_PUSHOVER_TOKEN_FILE", "") == "") != (get("PH_PUSHOVER_USER_FILE", "") == "") {
		fail("PH_PUSHOVER_TOKEN_FILE and PH_PUSHOVER_USER_FILE: both or none")
	}
	if u, err := url.Parse(c.PushoverURL); err != nil || u.Host == "" || (u.Scheme != "https" && !loopback(u.Hostname())) {
		fail("PH_PUSHOVER_URL: must be an https address")
	}
	if c.SMTPAddr == "" {
		return
	}
	host, _, err := net.SplitHostPort(c.SMTPAddr)
	if err != nil {
		fail("PH_SMTP_ADDR: %w", err)
	}
	if c.SMTPTLS != "starttls" && c.SMTPTLS != "tls" && c.SMTPTLS != "none" {
		fail("PH_SMTP_TLS: must be starttls, tls or none")
	}
	c.SMTPPassword = secret("PH_SMTP_PASSWORD_FILE")
	if (c.SMTPUser == "") != (get("PH_SMTP_PASSWORD_FILE", "") == "") {
		fail("PH_SMTP_USER and PH_SMTP_PASSWORD_FILE: both or none")
	}
	if c.SMTPUser != "" && c.SMTPTLS == "none" && !loopback(host) {
		fail("PH_SMTP_TLS: a password is never sent without encryption")
	}
	for key, v := range map[string]string{"PH_MAIL_FROM": c.MailFrom, "PH_MAIL_TO": c.MailTo} {
		if a, err := mail.ParseAddress(v); err != nil || a.Address != v {
			fail("%s: must be a plain mail address", key)
		}
	}
}

// SecureCookies reports whether the public address is https.
func (c *Config) SecureCookies() bool { return strings.HasPrefix(c.BaseURL, "https://") }

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
