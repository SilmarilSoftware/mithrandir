// Package config reads Mithrandir's bootstrap settings from environment
// variables and validates them before anything starts.
//
// Mithrandir is configured in the app: these variables are only
// what is needed before the database opens, or platform plumbing, and none
// is required. There is no config file. An empty variable leaves the setting
// alone.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// FileRemoved is what the binary prints when it is given the removed
// --config flag.
const FileRemoved = "mithrandir: --config was removed; there is no config file. " +
	"Set things up in the app, and see the README for the few environment variables that remain."

// removedVariables lists every variable Mithrandir no longer reads, each with
// what replaced it. A removed variable that is still set does not stop
// startup; Warnings names its replacement.
var removedVariables = []struct{ name, replacement string }{
	{"MITHRANDIR_SYNC_INTERVAL", "choose the sync schedule in Settings > Libraries"},
	{"MITHRANDIR_METRICS_ENABLED", "turn /metrics on in Settings > Monitoring"},
	{"MITHRANDIR_METRICS_TOKEN", "make the /metrics token in Settings > Monitoring"},
	{"MITHRANDIR_OTEL_EXPORTER_OTLP_ENDPOINT", "set OTEL_EXPORTER_OTLP_ENDPOINT instead"},
}

// Config is the validated configuration.
type Config struct {
	Server   Server
	Database Database
	Models   Models
	OTel     OTel
	// DeploymentKey seals secrets at rest. It is base64 of 32 bytes. Empty
	// means the key file beside the database (see the app package).
	DeploymentKey Secret
	// Demo runs the app against the bundled fakes. It needs no public URL
	// or deployment key.
	Demo bool
	// PublicDemo runs the demo for anyone on the internet: visitors land
	// signed in, changes the demo cannot show safely are refused, and it
	// starts afresh every hour. It turns Demo on.
	PublicDemo bool
	// Testing holds settings honored only when MITHRANDIR_TEST_MODE=1.
	Testing Testing

	testMode bool
	// warnings name each removed variable that is set and its replacement.
	warnings []string
}

// Testing holds test-only settings.
type Testing struct {
	// AllowLoopbackPlex lets Plex endpoints resolve to loopback, for tests
	// that run fakeplex locally.
	AllowLoopbackPlex bool
	// PlexTVURL points Plex sign-in at a fake plex.tv, such as fakeplex,
	// for browser tests outside demo mode.
	PlexTVURL string
}

// TestPlexTVURL returns the fake plex.tv URL to sign in with, or "" unless
// MITHRANDIR_TEST_MODE=1 is set.
func (c Config) TestPlexTVURL() string {
	if !c.testMode {
		return ""
	}
	return c.Testing.PlexTVURL
}

// LoopbackPlexAllowed reports whether Plex endpoints on loopback are
// accepted: always in demo mode, otherwise only when the test setting is on
// and MITHRANDIR_TEST_MODE=1 is set.
func (c Config) LoopbackPlexAllowed() bool {
	return c.Demo || (c.testMode && c.Testing.AllowLoopbackPlex)
}

// Server holds the HTTP listener settings.
type Server struct {
	Address string
	// PublicURL, when set, is the only address Mithrandir is reached at,
	// overriding the addresses stored in Settings > Network.
	PublicURL string
	// TrustedProxies are IPs or CIDRs of reverse proxies whose forwarding
	// headers are believed. Set, they override Settings > Network.
	TrustedProxies []string
}

// Database holds the SQLite settings.
type Database struct {
	Path           string
	MigrateOnStart bool
}

// Models says where bundled model files live.
type Models struct {
	// BuiltinDir holds the builtin embedding model's files.
	// The image ships them; elsewhere `make model` fetches them here.
	BuiltinDir string
}

// OTel holds the OpenTelemetry export settings.
type OTel struct {
	// ExporterOTLPEndpoint is the OTLP/HTTP base URL traces, metrics and
	// logs are sent to, from the standard OTEL_EXPORTER_OTLP_ENDPOINT
	// variable. Empty turns export off.
	ExporterOTLPEndpoint string
}

// Warnings are messages for removed variables that are still set, one per
// variable, each naming what replaced it. Startup logs them.
func (c Config) Warnings() []string { return slices.Clone(c.warnings) }

// Defaults returns the configuration before the environment applies.
func Defaults() Config {
	return Config{
		Server:   Server{Address: ":8080", TrustedProxies: []string{}},
		Database: Database{Path: "data/mithrandir.db", MigrateOnStart: true},
		Models:   Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
	}
}

// Load applies the environment through lookupEnv (os.LookupEnv in
// production) to the defaults and validates the result. No file is read.
func Load(lookupEnv func(string) (string, bool)) (Config, error) {
	cfg := Defaults()
	if err := applyEnv(&cfg, lookupEnv); err != nil {
		return Config{}, err
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func applyEnv(cfg *Config, lookupEnv func(string) (string, bool)) error {
	get := func(name string) (string, bool) {
		v, ok := lookupEnv(name)
		return v, ok && v != ""
	}
	str := func(dst *string, name string) {
		if v, ok := get(name); ok {
			*dst = v
		}
	}
	var errs []error
	boolean := func(dst *bool, name string) {
		v, ok := get(name)
		if !ok {
			return
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not true or false", name, v))
			return
		}
		*dst = b
	}

	// PORT is what hosting platforms such as Railway set.
	// MITHRANDIR_SERVER_ADDRESS overrides it.
	if v, ok := get("PORT"); ok {
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 65535 {
			errs = append(errs, fmt.Errorf("PORT: %q is not a port number", v))
		} else {
			cfg.Server.Address = ":" + strconv.Itoa(n)
		}
	}
	str(&cfg.Server.Address, "MITHRANDIR_SERVER_ADDRESS")
	str(&cfg.Server.PublicURL, "MITHRANDIR_SERVER_PUBLIC_URL")
	if v, ok := get("MITHRANDIR_SERVER_TRUSTED_PROXIES"); ok {
		parts := strings.Split(v, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		cfg.Server.TrustedProxies = parts
	}
	str(&cfg.Database.Path, "MITHRANDIR_DATABASE_PATH")
	boolean(&cfg.Database.MigrateOnStart, "MITHRANDIR_DATABASE_MIGRATE_ON_START")
	str(&cfg.Models.BuiltinDir, "MITHRANDIR_MODELS_BUILTIN_DIR")
	str(&cfg.OTel.ExporterOTLPEndpoint, "OTEL_EXPORTER_OTLP_ENDPOINT")
	if v, ok := get("MITHRANDIR_DEPLOYMENT_KEY"); ok {
		cfg.DeploymentKey = Secret(v)
	}
	boolean(&cfg.Demo, "MITHRANDIR_DEMO")
	boolean(&cfg.PublicDemo, "MITHRANDIR_PUBLIC_DEMO")
	cfg.Demo = cfg.Demo || cfg.PublicDemo
	boolean(&cfg.Testing.AllowLoopbackPlex, "MITHRANDIR_TESTING_ALLOW_LOOPBACK_PLEX")
	str(&cfg.Testing.PlexTVURL, "MITHRANDIR_TESTING_PLEX_TV_URL")
	if v, ok := get("MITHRANDIR_TEST_MODE"); ok {
		cfg.testMode = v == "1"
	}
	for _, r := range removedVariables {
		if _, ok := get(r.name); ok {
			cfg.warnings = append(cfg.warnings, r.name+" is no longer read; "+r.replacement)
		}
	}
	return errors.Join(errs...)
}

func (c Config) validate() error {
	var errs []error
	if strings.TrimSpace(c.Server.Address) == "" {
		errs = append(errs, errors.New("MITHRANDIR_SERVER_ADDRESS must not be blank"))
	}
	// An unset public URL is fine: Mithrandir then learns its address when
	// the first admin claims it.
	if strings.TrimSpace(c.Server.PublicURL) != "" {
		if err := ValidateAddress(c.Server.PublicURL); err != nil {
			errs = append(errs, fmt.Errorf("MITHRANDIR_SERVER_PUBLIC_URL: %w", err))
		}
	}
	for _, p := range c.Server.TrustedProxies {
		if net.ParseIP(p) != nil {
			continue
		}
		if _, _, err := net.ParseCIDR(p); err != nil {
			errs = append(errs, fmt.Errorf("MITHRANDIR_SERVER_TRUSTED_PROXIES: %q is not an IP address or CIDR", p))
		}
	}
	if strings.TrimSpace(c.Database.Path) == "" {
		errs = append(errs, errors.New("MITHRANDIR_DATABASE_PATH must not be blank"))
	}
	if e := c.OTel.ExporterOTLPEndpoint; e != "" {
		if u, err := url.Parse(e); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			// Never include the value: it may carry credentials.
			errs = append(errs, errors.New("OTEL_EXPORTER_OTLP_ENDPOINT must be an http or https URL such as http://collector:4318"))
		}
	}
	// An unset deployment key is fine: the app then reads deployment.key
	// beside the database, or generates it on first start.
	if c.DeploymentKey != "" && !validKey(c.DeploymentKey) {
		// Never include the value: this text reaches logs and the terminal.
		errs = append(errs, errors.New("MITHRANDIR_DEPLOYMENT_KEY must be standard base64 of exactly 32 bytes"))
	}
	return errors.Join(errs...)
}

// ValidateAddress checks an address Mithrandir is reached at: the public
// URL, or one an admin adds in Settings > Network. It must be an origin
// only, over HTTPS except plain HTTP on a host PlainHTTPHost allows.
func ValidateAddress(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" || u.Opaque != "" {
		return errors.New("must be an absolute origin such as https://mithrandir.example.com")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("must be an origin only, with no credentials, path, query or fragment")
	}
	scheme := strings.ToLower(u.Scheme)
	if allowed := scheme == "https" || (scheme == "http" && PlainHTTPHost(u.Hostname())); !allowed {
		return errors.New("must use HTTPS, except plain HTTP on a home network address (a private IP, a single-label name, or a name ending in .local, .lan, .home.arpa or .internal)")
	}
	return nil
}

// lanSuffixes are the name endings that only resolve inside a home network.
var lanSuffixes = []string{".local", ".lan", ".home.arpa", ".internal"}

// PlainHTTPHost reports whether an address on host may use plain HTTP:
// loopback, a private or link-local IP, a single-label name, or a name
// ending in .local, .lan, .home.arpa or .internal. Browsers send cookies to
// such a host only without the Secure flag, so those addresses get plain
// cookies and no HSTS.
func PlainHTTPHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	if host == "localhost" || !strings.Contains(host, ".") {
		return true
	}
	for _, s := range lanSuffixes {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

func validKey(s Secret) bool {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s.Reveal()))
	return err == nil && len(b) == 32
}
