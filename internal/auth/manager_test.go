package auth

import (
	"context"
	"testing"

	cfgpkg "github.com/example/1password_aware_goproxy/internal/config"
	"github.com/example/1password_aware_goproxy/internal/op"
)

type fakeOPClient struct {
	items map[string]*op.Item
}

func (f *fakeOPClient) FetchItem(ctx context.Context, req op.FetchItemRequest) (*op.Item, error) {
	key := req.Item
	if req.Vault != "" {
		key = req.Vault + "/" + req.Item
	}
	if item, ok := f.items[key]; ok {
		return item, nil
	}
	return &op.Item{}, nil
}

func TestResolvePromptUsername(t *testing.T) {
	cfg := &cfgpkg.Config{}
	cfg.Repositories = []cfgpkg.RepositoryConfig{{
		Host:          "github.com",
		Item:          "item1",
		UsernameField: "username",
		PasswordField: "password",
	}}

	client := &fakeOPClient{items: map[string]*op.Item{
		"item1": {
			Fields: []op.ItemField{{ID: "username", Value: "git"}, {ID: "password", Value: "secret"}},
		},
	}}

	manager := NewManager(ManagerConfig{Config: cfg, OPClient: client})

	got, err := manager.ResolvePrompt(context.Background(), "Username for 'https://github.com':")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "git" {
		t.Fatalf("unexpected username: %q", got)
	}
}

func TestResolvePromptPassword(t *testing.T) {
	cfg := &cfgpkg.Config{}
	cfg.Repositories = []cfgpkg.RepositoryConfig{{
		Host:          "github.com",
		Item:          "item1",
		UsernameField: "username",
		PasswordField: "password",
	}}

	client := &fakeOPClient{items: map[string]*op.Item{
		"item1": {
			Fields: []op.ItemField{{ID: "username", Value: "git"}, {ID: "password", Value: "secret"}},
		},
	}}

	manager := NewManager(ManagerConfig{Config: cfg, OPClient: client})

	got, err := manager.ResolvePrompt(context.Background(), "Password for 'https://github.com':")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "secret" {
		t.Fatalf("unexpected password: %q", got)
	}
}

func TestExtractHost(t *testing.T) {
	manager := NewManager(ManagerConfig{Config: &cfgpkg.Config{}})
	prompt := "Password for 'https://example.com/some/repo':"
	if host := manager.extractHost(prompt); host != "example.com" {
		t.Fatalf("expected host example.com, got %q", host)
	}
}
