APP     := build/bin/OrbitDeck.app
APPS    ?= $(HOME)/Applications
WAILS   ?= wails

.DEFAULT_GOAL := help

help: ## show this help
	@grep -hE '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*##/\t/' | expand -t18

dev: ## run the app with hot reload (wails dev)
	$(WAILS) dev

build: ## build build/bin/OrbitDeck.app
	$(WAILS) build

install: build ## build and copy OrbitDeck.app into ~/Applications (keep it in the Dock from there)
	ditto $(APP) $(APPS)/OrbitDeck.app
	@echo "installed $(APPS)/OrbitDeck.app - quit and reopen OrbitDeck to use it"

open: ## open the installed app
	open $(APPS)/OrbitDeck.app

test: ## run the Go unit and end-to-end (godog) tests
	go test ./...

typecheck: ## type-check the frontend
	cd frontend && npx tsc --noEmit

vet: ## go vet
	go vet ./...

fmt: ## gofmt everything
	gofmt -l -w .

check: fmt vet test typecheck ## format, vet, test and type-check

deps: ## install frontend dependencies
	cd frontend && npm install

clean-sockets: ## remove tmux sockets left by the test suites (only when no tmux is running)
	@if pgrep -x tmux >/dev/null; then echo "tmux is running; not touching sockets"; else \
		find /tmp/tmux-$$(id -u) -maxdepth 1 -type s \( -name 'coord-term-test-*' -o -name 'coorddone*' \
			-o -name 'coordfork*' -o -name 'coordlc*' -o -name 'coordorch*' -o -name 'coordpr*' \
			-o -name 'coordtest*' \) -delete; echo "removed stale test sockets"; fi

clean: ## remove build output
	rm -rf build/bin

.PHONY: help dev build install open test typecheck vet fmt check deps clean-sockets clean
