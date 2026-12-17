# Breeze build targets. `make` builds the daemon and the web UI.

GO      ?= go
NPM     ?= npm
CARGO   ?= cargo
TRIPLE  := $(shell rustc -vV 2>/dev/null | sed -n 's/^host: //p')
EXE     := $(if $(findstring windows,$(TRIPLE)),.exe,)

.PHONY: install-service all breezed ui sidecar desktop test vet check dev clean

all: breezed ui

breezed:
	$(GO) build -o bin/breezed$(EXE) ./cmd/breezed

ui/node_modules: ui/package-lock.json
	$(NPM) --prefix ui ci
	@touch $@

ui: ui/node_modules
	$(NPM) --prefix ui run build

# Tauri expects the sidecar at src-tauri/binaries/breezed-<target-triple>.
sidecar: breezed
	@test -n "$(TRIPLE)" || (echo "rustc not found: install Rust to build the desktop app" && exit 1)
	mkdir -p src-tauri/binaries
	cp bin/breezed$(EXE) src-tauri/binaries/breezed-$(TRIPLE)$(EXE)

# tauri/custom-protocol bundles ui/dist; without it the app loads the Vite dev server.
# The old sidecar copy is removed first: overwriting a running binary fails ("text file busy").
desktop: sidecar ui
	rm -f src-tauri/target/release/breezed$(EXE)
	$(CARGO) build --release --features tauri/custom-protocol --manifest-path src-tauri/Cargo.toml

# Opt-in per-user service. Installing files does not start a second daemon.
install-service: breezed
	install -d -m 700 "$(HOME)/.local/share/breeze/workspace"
	install -m 755 bin/breezed "$(HOME)/.local/share/breeze/breezed"
	install -D -m 644 packaging/breezed.service "$(HOME)/.config/systemd/user/breezed.service"
	@echo "Close Breeze, then run systemctl --user daemon-reload and systemctl --user enable --now breezed.service"

vet:
	gofmt -l cmd internal | (! grep .) || (echo "gofmt needed on the files above" && exit 1)
	$(GO) vet ./...

test: vet
	$(GO) test -race ./...

check: test ui
	$(CARGO) check --manifest-path src-tauri/Cargo.toml

# Daemon serving the built UI. Open the printed link (it carries the token).
dev: breezed ui
	./bin/breezed -static ui/dist

clean:
	rm -rf bin ui/dist src-tauri/binaries
