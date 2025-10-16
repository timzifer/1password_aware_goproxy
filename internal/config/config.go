package config

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// Config repräsentiert die Konfiguration des 1Password-aware GoProxys.
type Config struct {
	Server struct {
		ListenAddress string `yaml:"listen_address"`
	} `yaml:"server"`

	Proxy struct {
		CacheDir      string   `yaml:"cache_dir"`
		TempDir       string   `yaml:"temp_dir"`
		ProxiedSumDBs []string `yaml:"proxied_sum_dbs"`
	} `yaml:"proxy"`

	Go struct {
		Proxy              string            `yaml:"proxy"`
		SumDB              string            `yaml:"sumdb"`
		ModCache           string            `yaml:"mod_cache"`
		Binary             string            `yaml:"binary"`
		TempDir            string            `yaml:"temp_dir"`
		MaxParallelFetches int               `yaml:"max_parallel_fetches"`
		ExtraEnv           map[string]string `yaml:"extra_env"`
	} `yaml:"go"`

	OnePassword struct {
		Binary  string        `yaml:"binary"`
		Account string        `yaml:"account"`
		Timeout time.Duration `yaml:"timeout"`
	} `yaml:"onepassword"`

	Repositories []RepositoryConfig `yaml:"repositories"`

	Logging struct {
		Level string `yaml:"level"`
	} `yaml:"logging"`

	once   sync.Once
	logger *slog.Logger
}

// RepositoryConfig beschreibt, wie Zugangsdaten für ein Downstream-Repository ermittelt werden.
type RepositoryConfig struct {
	Host           string `yaml:"host"`
	ModulePrefix   string `yaml:"module_prefix"`
	Item           string `yaml:"item"`
	Vault          string `yaml:"vault"`
	UsernameField  string `yaml:"username_field"`
	PasswordField  string `yaml:"password_field"`
	TokenField     string `yaml:"token_field"`
	StaticUsername string `yaml:"static_username"`
	AuthType       string `yaml:"auth_type"`
}

// Load lädt die Konfiguration aus einer YAML-Datei.
func Load(path string) (*Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("kann Konfigurationsdatei nicht öffnen: %w", err)
	}
	defer file.Close()

	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)

	var cfg Config
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("kann Konfiguration nicht dekodieren: %w", err)
	}

	cfg.applyDefaults(path)
	return &cfg, nil
}

func (c *Config) applyDefaults(configPath string) {
	if c.Server.ListenAddress == "" {
		c.Server.ListenAddress = ":8080"
	}
	if c.Go.Proxy == "" {
		c.Go.Proxy = "https://proxy.golang.org,direct"
	}
	if c.Logging.Level == "" {
		c.Logging.Level = "info"
	}
	for i := range c.Repositories {
		repo := &c.Repositories[i]
		if repo.AuthType == "" {
			repo.AuthType = "basic"
		}
		if repo.UsernameField == "" {
			repo.UsernameField = "username"
		}
		if repo.PasswordField == "" {
			repo.PasswordField = "password"
		}
	}

	// Verhindere relative Pfade, wenn möglich.
	if !filepath.IsAbs(configPath) {
		if abs, err := filepath.Abs(configPath); err == nil {
			configPath = abs
		}
	}
}

// Logger gibt einen konfigurierten Logger zurück.
func (c *Config) Logger() *slog.Logger {
	c.once.Do(func() {
		level := new(slog.LevelVar)
		switch strings.ToLower(c.Logging.Level) {
		case "debug":
			level.Set(slog.LevelDebug)
		case "warn":
			level.Set(slog.LevelWarn)
		case "error":
			level.Set(slog.LevelError)
		default:
			level.Set(slog.LevelInfo)
		}

		handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})
		c.logger = slog.New(handler).WithGroup("proxy")
	})
	return c.logger
}

// PrivateHostList liefert die Liste der Hosts, die als privat behandelt werden sollen.
func (c *Config) PrivateHostList() []string {
	set := map[string]struct{}{}
	for _, repo := range c.Repositories {
		host := strings.ToLower(strings.TrimSpace(repo.Host))
		if host == "" {
			continue
		}
		set[host] = struct{}{}
	}
	if len(set) == 0 {
		return nil
	}
	hosts := make([]string, 0, len(set))
	for host := range set {
		hosts = append(hosts, host)
	}
	return hosts
}

// MatchForHost findet die RepositoryConfig für einen Host.
func (c *Config) MatchForHost(host string) *RepositoryConfig {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return nil
	}
	for i := range c.Repositories {
		repo := &c.Repositories[i]
		if strings.EqualFold(repo.Host, host) {
			return repo
		}
	}
	return nil
}

// MatchForModule versucht, anhand des Modulpfades eine RepositoryConfig zu finden.
func (c *Config) MatchForModule(modulePath string) *RepositoryConfig {
	modulePath = strings.TrimSpace(modulePath)
	for i := range c.Repositories {
		repo := &c.Repositories[i]
		if repo.ModulePrefix == "" {
			continue
		}
		if strings.HasPrefix(modulePath, repo.ModulePrefix) {
			return repo
		}
	}
	return nil
}

// CredentialKey gibt einen eindeutigen Schlüssel für eine Repo-Konfiguration zurück.
func (c *RepositoryConfig) CredentialKey() string {
	if c.Host != "" {
		return strings.ToLower(c.Host)
	}
	return strings.ToLower(c.ModulePrefix)
}

// AuthModeNormalized normalisiert den Authentifizierungsmodus.
func (c *RepositoryConfig) AuthModeNormalized() string {
	switch strings.ToLower(strings.TrimSpace(c.AuthType)) {
	case "bearer":
		return "bearer"
	default:
		return "basic"
	}
}
