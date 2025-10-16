package op

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Client kapselt den Zugriff auf 1Password.
type Client interface {
	FetchItem(ctx context.Context, req FetchItemRequest) (*Item, error)
}

// CLIClientConfig beschreibt die Optionen für den CLI-Zugriff.
type CLIClientConfig struct {
	Binary  string
	Timeout time.Duration
	Account string
}

// FetchItemRequest beschreibt, welches Item geladen werden soll.
type FetchItemRequest struct {
	Item  string
	Vault string
}

// NewCLIClient erzeugt einen Client, der das offizielle 1Password CLI nutzt.
func NewCLIClient(cfg CLIClientConfig) Client {
	return &cliClient{cfg: cfg}
}

type cliClient struct {
	cfg CLIClientConfig
}

func (c *cliClient) FetchItem(ctx context.Context, req FetchItemRequest) (*Item, error) {
	if req.Item == "" {
		return nil, errors.New("kein 1Password-Item angegeben")
	}

	args := []string{"item", "get", req.Item, "--format", "json"}
	if req.Vault != "" {
		args = append(args, "--vault", req.Vault)
	}
	if c.cfg.Account != "" {
		args = append(args, "--account", c.cfg.Account)
	}

	binary := c.cfg.Binary
	if binary == "" {
		binary = defaultCLIBinary()
	}

	if c.cfg.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.cfg.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, binary, args...)

	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("op CLI fehlgeschlagen: %s", strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("op CLI fehlgeschlagen: %w", err)
	}

	var item Item
	if err := json.Unmarshal(output, &item); err != nil {
		return nil, fmt.Errorf("op CLI lieferte ungültiges JSON: %w", err)
	}

	return &item, nil
}

func defaultCLIBinary() string {
	if runtime.GOOS == "windows" {
		return "op.exe"
	}
	return "op"
}

// Item repräsentiert die relevanten Teile eines 1Password-Items.
type Item struct {
	Fields []ItemField `json:"fields"`
}

// FieldValue findet den Wert für das angeforderte Feld.
func (i *Item) FieldValue(name string) string {
	normalized := strings.ToLower(strings.TrimSpace(name))
	for _, field := range i.Fields {
		if strings.ToLower(field.ID) == normalized || strings.ToLower(field.Label) == normalized {
			return field.Value
		}
	}
	return ""
}

// ItemField repräsentiert ein einzelnes Feld.
type ItemField struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Value string `json:"value"`
}
