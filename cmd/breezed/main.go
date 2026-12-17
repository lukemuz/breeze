package main

import (
	"context"
	"flag"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/server"
)

func main() {
	home, _ := os.UserHomeDir()
	defaultData := filepath.Join(home, ".breeze")
	if v := os.Getenv("BREEZE_DATA_DIR"); v != "" {
		defaultData = v
	}
	cwd, _ := os.Getwd()

	addr := flag.String("addr", envOr("BREEZE_ADDR", "127.0.0.1:8787"), "HTTP listen address")
	dataDir := flag.String("data", defaultData, "Directory for sessions, memory, goals, settings and the API token")
	workspace := flag.String("workspace", envOr("BREEZE_WORKSPACE", cwd), "Workspace root for CLI workers (first run only; change it later in Settings)")
	token := flag.String("token", os.Getenv("BREEZE_TOKEN"), "Bearer token for /api/* (default: generated and stored in <data>/token)")
	staticDir := flag.String("static", os.Getenv("BREEZE_STATIC_DIR"), "Optional directory containing the built web UI (ui/dist)")
	allowOrigins := flag.String("allow-origin", os.Getenv("BREEZE_ALLOW_ORIGINS"), "Comma-separated extra browser origins allowed to call the API (e.g. https://breeze.tailnet.ts.net)")
	providerFlag := flag.String("provider", "", "Set the provider on startup and save it (chatgpt | local | openrouter | mock)")
	exitWithStdin := flag.Bool("exit-with-stdin", false, "Shut down when stdin closes. The desktop app sets this so breezed stops if the app dies.")
	flag.Parse()

	tok := strings.TrimSpace(*token)
	if tok == "" {
		var err error
		if tok, err = config.LoadOrCreateToken(*dataDir); err != nil {
			log.Fatalf("breezed: token: %v", err)
		}
	}

	// Reserve the port before touching goal state. A second daemon must not
	// mark running actions interrupted or dispatch scheduled checks.
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("breezed: listen: %v", err)
	}
	defer listener.Close()

	eng, err := engine.New(*dataDir, *workspace)
	if err != nil {
		log.Fatalf("breezed: init engine: %v", err)
	}
	if *providerFlag != "" {
		if _, err := eng.Settings.Update(func(s *config.Settings) {
			s.Provider = config.ProviderKind(*providerFlag)
		}); err != nil {
			log.Fatalf("breezed: set provider: %v", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if *exitWithStdin {
		// The parent holds the write end of our stdin. If it exits for any
		// reason, including a crash, the pipe closes and we follow it.
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			log.Printf("breezed: stdin closed, shutting down")
			stop()
		}()
	}
	eng.Start(ctx)

	var staticFS fs.FS
	if *staticDir != "" {
		staticFS = os.DirFS(*staticDir)
	}
	var extra []string
	for _, o := range strings.Split(*allowOrigins, ",") {
		if o = strings.TrimSpace(o); o != "" {
			extra = append(extra, o)
		}
	}
	srv, err := server.New(eng, server.Options{Token: tok, StaticFS: staticFS, AllowedOrigins: extra})
	if err != nil {
		log.Fatalf("breezed: %v", err)
	}
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		eng.Workers.CancelAll()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	settings := eng.Settings.Get()
	log.Printf("breezed listening on http://%s (provider=%s, data=%s, workspace=%s)", *addr, settings.Provider, *dataDir, settings.WorkspaceRoot)
	if staticFS != nil {
		log.Printf("  open the web UI: http://%s/#token=%s", *addr, tok)
	} else {
		log.Printf("  API token is in %s", filepath.Join(*dataDir, config.TokenFile))
	}
	for _, w := range eng.Workers.Detect(settings) {
		if w.Installed {
			log.Printf("  detected worker: %-6s (%s) enabled=%v mode=%s", w.ID, w.BinaryPath, w.Enabled, w.Mode)
		}
	}

	if err := httpServer.Serve(listener); err != nil && err != http.ErrServerClosed {
		log.Fatalf("breezed: listen: %v", err)
	}
	eng.Runner.Wait()
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
