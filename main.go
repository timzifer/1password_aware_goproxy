package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/goproxy/goproxy"

	"github.com/example/1password_aware_goproxy/internal/auth"
	cfgpkg "github.com/example/1password_aware_goproxy/internal/config"
	"github.com/example/1password_aware_goproxy/internal/op"
)

func main() {
	if os.Getenv("GOPROXY_ASKPASS") == "1" {
		if err := runAskPass(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	var configPath string
	flag.StringVar(&configPath, "config", "config.yaml", "Pfad zur Konfigurationsdatei")
	flag.Parse()

	if err := serve(configPath); err != nil {
		fmt.Fprintf(os.Stderr, "Fehler: %v\n", err)
		os.Exit(1)
	}
}

func serve(configPath string) error {
	cfg, err := cfgpkg.Load(configPath)
	if err != nil {
		return fmt.Errorf("kann Konfiguration nicht laden: %w", err)
	}

	if cfg.OnePassword.Binary == "" {
		cfg.OnePassword.Binary = defaultOnePasswordBinary()
	}

	logger := cfg.Logger()

	opClient := op.NewCLIClient(op.CLIClientConfig{
		Binary:  cfg.OnePassword.Binary,
		Timeout: cfg.OnePassword.Timeout,
		Account: cfg.OnePassword.Account,
	})

	manager := auth.NewManager(auth.ManagerConfig{
		Config:   cfg,
		OPClient: opClient,
		Logger:   logger,
	})

	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("kann Pfad zur ausführbaren Datei nicht bestimmen: %w", err)
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return fmt.Errorf("kann Symlinks der ausführbaren Datei nicht auflösen: %w", err)
	}

	absConfigPath, err := filepath.Abs(configPath)
	if err != nil {
		return fmt.Errorf("kann absoluten Pfad der Konfiguration nicht bestimmen: %w", err)
	}

	goFetcher := &goproxy.GoFetcher{
		Env:              buildFetcherEnv(cfg, executable, absConfigPath),
		GoBin:            cfg.Go.Binary,
		MaxDirectFetches: cfg.Go.MaxParallelFetches,
		TempDir:          cfg.Go.TempDir,
	}

	proxy := &goproxy.Goproxy{
		Fetcher: goFetcher,
		TempDir: cfg.Proxy.TempDir,
		Logger:  logger,
	}

	if cfg.Proxy.CacheDir != "" {
		proxy.Cacher = goproxy.DirCacher(cfg.Proxy.CacheDir)
	}
	if len(cfg.Proxy.ProxiedSumDBs) > 0 {
		proxy.ProxiedSumDBs = append([]string(nil), cfg.Proxy.ProxiedSumDBs...)
	}

	mux := http.NewServeMux()
	mux.Handle("/", withContext(proxy, manager))

	srv := &http.Server{
		Addr:              cfg.Server.ListenAddress,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       0,
		WriteTimeout:      0,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Info("Starte 1Password-aware GoProxy", slog.String("addr", cfg.Server.ListenAddress))

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if shutdownErr := srv.Shutdown(shutdownCtx); shutdownErr != nil {
			return fmt.Errorf("fehler beim Herunterfahren: %w", shutdownErr)
		}
		logger.Info("Server heruntergefahren")
		return nil
	case err = <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("fehler beim Starten des HTTP-Servers: %w", err)
	}
}

func runAskPass() error {
	prompt := strings.Join(os.Args[1:], " ")
	if prompt == "" {
		prompt = os.Getenv("GIT_ASKPASS_PROMPT")
	}
	if prompt == "" {
		return errors.New("kein Prompt für GIT_ASKPASS erhalten")
	}

	configPath := os.Getenv("GOPROXY_CONFIG")
	if configPath == "" {
		return errors.New("GOPROXY_CONFIG ist nicht gesetzt")
	}

	cfg, err := cfgpkg.Load(configPath)
	if err != nil {
		return fmt.Errorf("Konfiguration kann nicht geladen werden: %w", err)
	}

	logger := cfg.Logger()
	logger.Debug("AskPass aufgerufen", slog.String("prompt", prompt))

	opClient := op.NewCLIClient(op.CLIClientConfig{
		Binary:  cfg.OnePassword.Binary,
		Timeout: cfg.OnePassword.Timeout,
		Account: cfg.OnePassword.Account,
	})

	manager := auth.NewManager(auth.ManagerConfig{
		Config:   cfg,
		OPClient: opClient,
		Logger:   logger,
	})

	response, err := manager.ResolvePrompt(context.Background(), prompt)
	if err != nil {
		return err
	}

	fmt.Print(response)
	return nil
}

func buildFetcherEnv(cfg *cfgpkg.Config, executable string, configPath string) []string {
	env := os.Environ()

	env = appendOrReplaceEnv(env, "GIT_ASKPASS", executable)
	env = appendOrReplaceEnv(env, "GIT_TERMINAL_PROMPT", "0")
	env = appendOrReplaceEnv(env, "GOPROXY_CONFIG", configPath)
	env = appendOrReplaceEnv(env, "GOPROXY_ASKPASS", "1")

	if cfg.Go.Proxy != "" {
		env = appendOrReplaceEnv(env, "GOPROXY", cfg.Go.Proxy)
	}
	if cfg.Go.SumDB != "" {
		env = appendOrReplaceEnv(env, "GOSUMDB", cfg.Go.SumDB)
	}
	if cfg.Go.ModCache != "" {
		env = appendOrReplaceEnv(env, "GOMODCACHE", cfg.Go.ModCache)
	}

	privateHosts := cfg.PrivateHostList()
	if len(privateHosts) > 0 {
		hosts := strings.Join(privateHosts, ",")
		env = appendOrReplaceEnv(env, "GOPRIVATE", hosts)
		env = appendOrReplaceEnv(env, "GONOPROXY", hosts)
		env = appendOrReplaceEnv(env, "GONOSUMDB", hosts)
	}

	for key, value := range cfg.Go.ExtraEnv {
		env = appendOrReplaceEnv(env, key, value)
	}

	return env
}

func appendOrReplaceEnv(env []string, key, value string) []string {
	prefix := key + "="
	for i := range env {
		if strings.HasPrefix(env[i], prefix) {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func defaultOnePasswordBinary() string {
	if exe := os.Getenv("OP_CLI_BINARY"); exe != "" {
		return exe
	}
	if path, err := os.Executable(); err == nil {
		dir := filepath.Dir(path)
		var candidates []string
		if runtime.GOOS == "windows" {
			candidates = []string{"op.exe"}
		} else {
			candidates = []string{"op"}
		}
		for _, cand := range candidates {
			full := filepath.Join(dir, cand)
			if _, statErr := os.Stat(full); statErr == nil {
				return full
			}
		}
	}
	if runtime.GOOS == "windows" {
		return "op.exe"
	}
	return "op"
}

func withContext(next http.Handler, manager *auth.Manager) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		ctx := manager.WithContext(req.Context())
		next.ServeHTTP(rw, req.WithContext(ctx))
	})
}
