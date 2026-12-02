// Package config loads Mithrandir's settings from a YAML file with
// environment overrides and validates them before anything starts.
//
// Every setting has an environment variable named after its YAML path:
// MITHRANDIR_ followed by the path in upper case with dots as underscores,
// so server.public_url becomes MITHRANDIR_SERVER_PUBLIC_URL. An empty
// variable leaves the setting alone.
package config

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Config is the validated configuration.
type Config struct {
	Server   Server   `yaml:"server"`
	Database Database `yaml:"database"`
	Models   Models   `yaml:"models"`
	OTel     OTel     `yaml:"otel"`
	// Metrics is the removed metrics section (MITHRANDIR_METRICS_ENABLED
	// and MITHRANDIR_METRICS_TOKEN): /metrics is turned on and its token
	// made in Settings > Monitoring now (ADR 0022).
	Metrics removedSetting `yaml:"metrics"`
	// Sync is the removed sync section (MITHRANDIR_SYNC_INTERVAL): the
	// schedule is chosen in Settings > Libraries now (ADR 0022).
	Sync removedSetting `yaml:"sync"`
	// DeploymentKey seals secrets at rest. It is base64 of 32 bytes. Empty
	// means the key file beside the database (see the app package).
	DeploymentKey Secret `yaml:"deployment_key"`
	// Demo runs the app against the bundled fakes. It needs no public URL
	// or deployment key.
	Demo bool `yaml:"demo"`
	// Testing holds settings honored only when MITHRANDIR_TEST_MODE=1.
	Testing Testing `yaml:"testing"`

	testMode bool
}

// Testing holds test-only settings.
type Testing struct {
	// AllowLoopbackPlex lets Plex endpoints resolve to loopback, for tests
	// that run fakeplex locally.
	AllowLoopbackPlex bool `yaml:"allow_loopback_plex"`
	// PlexTVURL points Plex sign-in at a fake plex.tv, such as fakeplex,
	// for browser tests outside demo mode.
	PlexTVURL string `yaml:"plex_tv_url"`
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
	Address string `yaml:"address"`
	// PublicURL is the browser-visible origin, used for Plex callbacks.
	PublicURL string `yaml:"public_url"`
	// TrustedProxies are IPs or CIDRs of reverse proxies whose forwarding
	// headers are believed.
	TrustedProxies []string `yaml:"trusted_proxies"`
}

// Database holds the SQLite settings.
type Database struct {
	Path           string `yaml:"path"`
	MigrateOnStart bool   `yaml:"migrate_on_start"`
}

// Models says where bundled model files live.
type Models struct {
	// BuiltinDir holds the builtin embedding model's files (docs/adr/0015).
	// The image ships them; elsewhere `make model` fetches them here.
	BuiltinDir string `yaml:"builtin_dir"`
}

// OTel holds the OpenTelemetry export settings.
type OTel struct {
	// ExporterOTLPEndpoint is the OTLP/HTTP base URL traces, metrics and
	// logs are sent to. Empty turns export off. The standard
	// OTEL_EXPORTER_OTLP_ENDPOINT variable sets it too.
	ExporterOTLPEndpoint string `yaml:"exporter_otlp_endpoint"`
}

// removedSetting is a setting Mithrandir no longer reads. A file or
// environment that still sets it loads, and Warnings names where the setting
// moved.
type removedSetting bool

// UnmarshalYAML notes that the file sets the removed setting.
func (r *removedSetting) UnmarshalYAML(*yaml.Node) error {
	*r = true
	return nil
}

// Warnings are messages for settings that are set but no longer read, each
// naming the Settings page that replaced it. Startup logs them.
func (c Config) Warnings() []string {
	var w []string
	if c.Sync {
		w = append(w, "MITHRANDIR_SYNC_INTERVAL (sync.interval) is no longer read; choose the sync schedule in Settings > Libraries")
	}
	if c.Metrics {
		w = append(w, "MITHRANDIR_METRICS_ENABLED and MITHRANDIR_METRICS_TOKEN (metrics.enabled, metrics.token) are no longer read; turn /metrics on and make its token in Settings > Monitoring")
	}
	return w
}

// Defaults returns the configuration before the file and environment apply.
func Defaults() Config {
	return Config{
		Server:   Server{Address: ":8080", TrustedProxies: []string{}},
		Database: Database{Path: "data/mithrandir.db", MigrateOnStart: true},
		Models:   Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
	}
}

// Load reads the YAML file at path, applies environment overrides through
// lookupEnv (os.LookupEnv in production), and validates the result. An empty
// path or a missing file means defaults plus environment only.
func Load(path string, lookupEnv func(string) (string, bool)) (Config, error) {
	cfg := Defaults()
	if err := readFile(path, &cfg); err != nil {
		return Config{}, err
	}
	if err := applyEnv(&cfg, lookupEnv); err != nil {
		return Config{}, err
	}
	if cfg.Server.TrustedProxies == nil {
		cfg.Server.TrustedProxies = []string{}
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func readFile(path string, cfg *Config) error {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	return nil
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

	// PORT is what hosting platforms such as Railway set. It overrides the
	// YAML address, and MITHRANDIR_SERVER_ADDRESS overrides it.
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
	for _, k := range []string{"MITHRANDIR_METRICS_ENABLED", "MITHRANDIR_METRICS_TOKEN"} {
		if _, ok := get(k); ok {
			cfg.Metrics = true
		}
	}
	str(&cfg.OTel.ExporterOTLPEndpoint, "OTEL_EXPORTER_OTLP_ENDPOINT")
	str(&cfg.OTel.ExporterOTLPEndpoint, "MITHRANDIR_OTEL_EXPORTER_OTLP_ENDPOINT")
	if _, ok := get("MITHRANDIR_SYNC_INTERVAL"); ok {
		cfg.Sync = true
	}
	if v, ok := get("MITHRANDIR_DEPLOYMENT_KEY"); ok {
		cfg.DeploymentKey = Secret(v)
	}
	boolean(&cfg.Demo, "MITHRANDIR_DEMO")
	boolean(&cfg.Testing.AllowLoopbackPlex, "MITHRANDIR_TESTING_ALLOW_LOOPBACK_PLEX")
	str(&cfg.Testing.PlexTVURL, "MITHRANDIR_TESTING_PLEX_TV_URL")
	if v, ok := get("MITHRANDIR_TEST_MODE"); ok {
		cfg.testMode = v == "1"
	}
	return errors.Join(errs...)
}

func (c Config) validate() error {
	var errs []error
	if strings.TrimSpace(c.Server.Address) == "" {
		errs = append(errs, errors.New("server.address (MITHRANDIR_SERVER_ADDRESS) must not be empty"))
	}
	// An unset public URL is fine: Mithrandir then learns its address when
	// the first admin claims it (ADR 0022).
	if strings.TrimSpace(c.Server.PublicURL) != "" {
		if err := ValidateAddress(c.Server.PublicURL); err != nil {
			errs = append(errs, fmt.Errorf("server.public_url: %w", err))
		}
	}
	for _, p := range c.Server.TrustedProxies {
		if net.ParseIP(p) != nil {
			continue
		}
		if _, _, err := net.ParseCIDR(p); err != nil {
			errs = append(errs, fmt.Errorf("server.trusted_proxies: %q is not an IP address or CIDR", p))
		}
	}
	if strings.TrimSpace(c.Database.Path) == "" {
		errs = append(errs, errors.New("database.path (MITHRANDIR_DATABASE_PATH) must not be empty"))
	}
	if e := c.OTel.ExporterOTLPEndpoint; e != "" {
		if u, err := url.Parse(e); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			// Never include the value: it may carry credentials.
			errs = append(errs, errors.New("otel.exporter_otlp_endpoint (MITHRANDIR_OTEL_EXPORTER_OTLP_ENDPOINT) must be an http or https URL such as http://collector:4318"))
		}
	}
	// An unset deployment key is fine: the app then reads deployment.key
	// beside the database, or generates it on first start.
	if c.DeploymentKey != "" && !validKey(c.DeploymentKey) {
		// Never include the value: this text reaches logs and the terminal.
		errs = append(errs, errors.New("deployment_key (MITHRANDIR_DEPLOYMENT_KEY) must be standard base64 of exactly 32 bytes"))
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
