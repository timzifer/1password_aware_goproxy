package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	cfgpkg "github.com/example/1password_aware_goproxy/internal/config"
	"github.com/example/1password_aware_goproxy/internal/op"
)

// Manager vermittelt zwischen Git/Go-Prozessen und 1Password.
type Manager struct {
	cfg    *cfgpkg.Config
	client op.Client
	logger *slog.Logger
	cache  map[string]cachedCredential
	mu     sync.RWMutex
	hostRE *regexp.Regexp
}

type cachedCredential struct {
	credential Credential
	expires    time.Time
}

// Credential repräsentiert die gelieferten Zugangsdaten.
type Credential struct {
	Username string
	Password string
}

// ManagerConfig konfiguriert den Manager.
type ManagerConfig struct {
	Config   *cfgpkg.Config
	OPClient op.Client
	Logger   *slog.Logger
}

func NewManager(cfg ManagerConfig) *Manager {
	re := regexp.MustCompile(`https?://([^/'"@]+)`)
	m := &Manager{
		cfg:    cfg.Config,
		client: cfg.OPClient,
		logger: cfg.Logger,
		cache:  map[string]cachedCredential{},
		hostRE: re,
	}
	if m.logger == nil {
		m.logger = slog.Default().WithGroup("auth")
	}
	return m
}

// WithContext kann genutzt werden, um Kontextwerte pro Anfrage abzulegen.
func (m *Manager) WithContext(ctx context.Context) context.Context {
	return ctx
}

// ResolvePrompt verarbeitet einen von Git gelieferten Prompt.
func (m *Manager) ResolvePrompt(ctx context.Context, prompt string) (string, error) {
	host := m.extractHost(prompt)
	if host == "" {
		return "", fmt.Errorf("konnte Host aus Prompt nicht extrahieren: %q", prompt)
	}

	repoCfg := m.cfg.MatchForHost(host)
	if repoCfg == nil {
		return "", fmt.Errorf("kein Repository-Eintrag für Host %q gefunden", host)
	}

	cred, err := m.credentialFor(ctx, repoCfg)
	if err != nil {
		return "", err
	}

	if strings.Contains(strings.ToLower(prompt), "username") {
		if cred.Username == "" {
			return "", errors.New("kein Benutzername für Prompt vorhanden")
		}
		return cred.Username, nil
	}

	if cred.Password == "" {
		return "", errors.New("kein Passwort/Token für Prompt vorhanden")
	}
	return cred.Password, nil
}

// CredentialForModule liefert Zugangsdaten für einen Modulpfad (noch nicht genutzt, aber vorbereitet).
func (m *Manager) CredentialForModule(ctx context.Context, modulePath string) (*Credential, error) {
	repoCfg := m.cfg.MatchForModule(modulePath)
	if repoCfg == nil {
		return nil, fmt.Errorf("kein Repository-Eintrag für Modulpfad %q gefunden", modulePath)
	}
	cred, err := m.credentialFor(ctx, repoCfg)
	if err != nil {
		return nil, err
	}
	return &cred, nil
}

func (m *Manager) credentialFor(ctx context.Context, repoCfg *cfgpkg.RepositoryConfig) (Credential, error) {
	cacheKey := repoCfg.CredentialKey()
	if cacheKey != "" {
		m.mu.RLock()
		cached, ok := m.cache[cacheKey]
		m.mu.RUnlock()
		if ok && (cached.expires.IsZero() || time.Now().Before(cached.expires)) {
			return cached.credential, nil
		}
	}

	item, err := m.client.FetchItem(ctx, op.FetchItemRequest{
		Item:  repoCfg.Item,
		Vault: repoCfg.Vault,
	})
	if err != nil {
		return Credential{}, fmt.Errorf("1password: %w", err)
	}

	username := repoCfg.StaticUsername
	if username == "" && repoCfg.UsernameField != "" {
		username = item.FieldValue(repoCfg.UsernameField)
	}
	password := ""
	if repoCfg.PasswordField != "" {
		password = item.FieldValue(repoCfg.PasswordField)
	}
	if password == "" && repoCfg.TokenField != "" {
		password = item.FieldValue(repoCfg.TokenField)
	}

	credential := Credential{
		Username: username,
		Password: password,
	}

	if cacheKey != "" {
		m.mu.Lock()
		m.cache[cacheKey] = cachedCredential{credential: credential}
		m.mu.Unlock()
	}

	return credential, nil
}

func (m *Manager) extractHost(prompt string) string {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return ""
	}
	matches := m.hostRE.FindStringSubmatch(prompt)
	if len(matches) > 1 {
		if host := matches[1]; host != "" {
			if parsed, err := url.Parse("https://" + host); err == nil {
				return strings.ToLower(parsed.Host)
			}
			return strings.ToLower(host)
		}
	}
	return ""
}
