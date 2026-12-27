# Breeze build targets. `make` builds the daemon and the web UI.

GO      ?= go
NPM     ?= npm
EXE     := $(shell $(GO) env GOEXE)

.PHONY: desktop desktop-ui packages install-service all breezed ui test vet check dev clean

all: breezed ui

VERSION ?= development
desktop-ui: ui/node_modules
	$(NPM) --prefix ui run build -- --outDir desktop-dist

desktop: desktop-ui
	$(GO) build -tags desktop -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/Breeze$(EXE) ./cmd/breezed

packages: desktop-ui
	node packaging/build.mjs "$(VERSION)"


breezed:
	$(GO) build -o bin/breezed$(EXE) ./cmd/breezed

ui/node_modules: ui/package-lock.json
	$(NPM) --prefix ui ci
	@touch $@

ui: ui/node_modules
	$(NPM) --prefix ui run build

# Opt-in per-user service. Installing files does not start a second daemon.
install-service: breezed ui
	install -d -m 700 "$(HOME)/.local/share/breeze"
	install -m 755 bin/breezed "$(HOME)/.local/share/breeze/breezed"
	rm -rf "$(HOME)/.local/share/breeze/ui"
	cp -r ui/dist "$(HOME)/.local/share/breeze/ui"
	install -D -m 644 packaging/breezed.service "$(HOME)/.config/systemd/user/breezed.service"
	@# A service starts without the shell's PATH, which is where agents are found.
	install -d "$(HOME)/.config/systemd/user/breezed.service.d"
	printf '[Service]\nEnvironment="PATH=%s"\n' "$$PATH" > "$(HOME)/.config/systemd/user/breezed.service.d/path.conf"
	@echo "Stop any other copy of breezed, then run systemctl --user daemon-reload, systemctl --user enable breezed.service and systemctl --user restart breezed.service"

vet:
	gofmt -l cmd internal | (! grep .) || (echo "gofmt needed on the files above" && exit 1)
	$(GO) vet ./...

test: vet
	$(GO) test -race ./...

check: test ui

# Daemon serving the built UI. Open the printed link (it carries the token).
dev: breezed ui
	./bin/breezed -static ui/dist

clean:
	rm -rf bin ui/dist ui/desktop-dist
