package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/lukemuz/breeze/internal/agents"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/desktop"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/server"
)

var bundledUI fs.FS
var version = "development"

func main() {
	if err := run(); err != nil {
		if bundledUI != nil {
			desktop.Alert(err.Error())
		} else {
			log.Print(err)
		}
		os.Exit(1)
	}
}

func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	defaultData := filepath.Join(home, ".breeze")
	if v := os.Getenv("BREEZE_DATA_DIR"); v != "" {
		defaultData = v
	}

	addr := flag.String("addr", envOr("BREEZE_ADDR", "127.0.0.1:8787"), "HTTP listen address")
	dataDir := flag.String("data", defaultData, "Directory for chats, memory, settings and the API token")
	filesDir := flag.String("files", os.Getenv("BREEZE_FILES_DIR"), "Directory for notes and pages as ordinary files (default: Breeze in your documents folder)")
	token := flag.String("token", os.Getenv("BREEZE_TOKEN"), "Bearer token for /api/* (default: generated and stored in <data>/token)")
	staticDir := flag.String("static", os.Getenv("BREEZE_STATIC_DIR"), "Optional directory containing the built web UI (ui/dist)")
	allowOrigins := flag.String("allow-origin", os.Getenv("BREEZE_ALLOW_ORIGINS"), "Comma-separated extra browser origins allowed to call the API (e.g. https://breeze.tailnet.ts.net)")
	providerFlag := flag.String("provider", "", "Set the provider on startup and save it (chatgpt | local | openrouter | claude | codex | agy)")
	background := flag.Bool("background", false, "Serve without opening a browser")
	flag.Parse()
	if *providerFlag != "" && !config.ProviderKind(*providerFlag).Valid() {
		return fmt.Errorf("unknown provider %q", *providerFlag)
	}
	isApp := bundledUI != nil
	if isApp {
		// GUI launchers often inherit only the system PATH.
		paths := []string{os.Getenv("PATH"), filepath.Join(home, ".local", "bin")}
		if runtime.GOOS == "darwin" {
			paths = append(paths, "/opt/homebrew/bin", "/usr/local/bin")
		}
		_ = os.Setenv("PATH", strings.Join(paths, string(os.PathListSeparator)))
		host, _, err := net.SplitHostPort(*addr)
		if err != nil || host != "127.0.0.1" {
			return fmt.Errorf("Use the local address 127.0.0.1 for Breeze Desktop")
		}
		// The macOS application is a launcher. Exit it once the host starts
		// so a second click on the Dock also reopens the browser.
		if runtime.GOOS == "darwin" && os.Getenv("BREEZE_LAUNCHED") == "" && !*background {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			child := exec.Command(exe, os.Args[1:]...)
			child.Env = append(os.Environ(), "BREEZE_LAUNCHED=1")
			return child.Start()
		}
	}

	tok := strings.TrimSpace(*token)
	if tok == "" {
		var err error
		if tok, err = config.LoadOrCreateToken(*dataDir); err != nil {
			return fmt.Errorf("breezed: token: %v", err)
		}
	}

	// Reserve the port before touching saved data. A second daemon must not
	// mark running actions interrupted or dispatch scheduled checks.
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		if isApp {
			ticket, err := desktop.Reopen(*dataDir, *addr)
			if err != nil {
				return err
			}
			if *background {
				return nil
			}
			return desktop.Open(*addr, ticket)
		}
		return fmt.Errorf("breezed: listen: %w", err)
	}
	defer listener.Close()
	*addr = listener.Addr().String()

	if *filesDir == "" {
		*filesDir = filepath.Join(*dataDir, "files")
		if filepath.Clean(*dataDir) == filepath.Join(home, ".breeze") {
			*filesDir = filepath.Join(documents(home), "Breeze")
		}
	}
	eng, err := engine.Open(*dataDir, *filesDir)
	if err != nil {
		return fmt.Errorf("breezed: init engine: %v", err)
	}
	if *providerFlag != "" {
		if _, err := eng.Settings.Update(func(s *config.Settings) {
			s.Provider = config.ProviderKind(*providerFlag)
		}); err != nil {
			return fmt.Errorf("breezed: set provider: %v", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	eng.Start(ctx)

	staticFS := bundledUI
	var app *desktop.Host
	var build string
	if isApp {
		app, err = desktop.New(*dataDir, *addr, stop)
		if err != nil {
			return err
		}
		build = version
	}
	if *staticDir != "" {
		staticFS = os.DirFS(*staticDir)
	}
	var extra []string
	for _, o := range strings.Split(*allowOrigins, ",") {
		if o = strings.TrimSpace(o); o != "" {
			extra = append(extra, o)
		}
	}
	srv, err := server.New(eng, server.Options{Desktop: app, Version: build, Token: tok, StaticFS: staticFS, AllowedOrigins: extra, Addr: listener.Addr().String()})
	if err != nil {
		return fmt.Errorf("breezed: %v", err)
	}
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	settings := eng.Settings.Get()
	log.Printf("breezed listening on http://%s (provider=%s, data=%s, files=%s)", *addr, settings.Provider, *dataDir, *filesDir)
	if isApp {
		if !*background {
			ticket := app.Ticket()
			go func() {
				if err := desktop.Open(*addr, ticket); err != nil {
					desktop.Alert("Could not open your browser. Open http://" + *addr + " and sign in with the token in " + filepath.Join(*dataDir, config.TokenFile) + ".")
				}
			}()
		}
	} else if staticFS != nil {
		log.Printf("  open the web UI: http://%s/#token=%s", *addr, tok)
	} else {
		log.Printf("  API token is in %s", filepath.Join(*dataDir, config.TokenFile))
	}
	for _, a := range agents.Installed() {
		log.Printf("  found %s (on=%v)", a.Name, settings.Agents[string(a.Kind)].On)
	}

	if err := httpServer.Serve(listener); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("breezed: listen: %v", err)
	}
	eng.Wait()
	_ = eng.Chats.Close()
	return nil
}

// documents is the user's documents folder. Linux desktops can translate or
// move it, and note where it is.
func documents(home string) string {
	config := envOr("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	raw, _ := os.ReadFile(filepath.Join(config, "user-dirs.dirs"))
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "XDG_DOCUMENTS_DIR="); ok {
			dir := strings.Replace(strings.Trim(v, `"`), "$HOME", home, 1)
			if filepath.IsAbs(dir) && filepath.Clean(dir) != filepath.Clean(home) {
				return dir
			}
		}
	}
	return filepath.Join(home, "Documents")
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
