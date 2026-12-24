# Build steps adapted from Hadron's Makefile.
export PATH := $(HOME)/.gvm/pkgsets/go1.26.5/global/bin:$(HOME)/.gvm/gos/go1.26.5/bin:$(HOME)/.nvm/versions/node/v24.16.0/bin:$(PATH)
.PHONY: build demo frontend test test-go test-fe e2e release

APP := build/bin/Tentacles.app
FRONTEND := app/frontend
PARTS := build/bin/parts
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
MACOS := GOARCH=arm64 CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=14.0 CGO_CFLAGS=-mmacosx-version-min=14.0

# make build VERSION=v0.0.1-test bakes that version in. No wails CLI is needed.
build: frontend
	$(MACOS) CGO_LDFLAGS=-mmacosx-version-min=14.0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(PARTS)/tentacles .
	$(MACOS) CGO_LDFLAGS="-framework UniformTypeIdentifiers -mmacosx-version-min=14.0" go build -tags desktop,production -trimpath -ldflags "$(LDFLAGS)" -o $(PARTS)/app ./app
	bash scripts/bundle.sh $(PARTS)/tentacles $(PARTS)/app "$(VERSION)" $(APP)
	bash scripts/sign-bundle.sh $(APP)
	bash scripts/check-bundle.sh $(APP)

# make demo builds "Tentacles Demo.app": fake Macs, a temporary home and its own identity.
demo: frontend
	bash scripts/demo.sh

# npm ci only when the lock file is newer than what is installed. The build
# empties dist, which the app embeds, so its placeholder is put back.
frontend:
	[ $(FRONTEND)/node_modules/.package-lock.json -nt $(FRONTEND)/package-lock.json ] || npm --prefix $(FRONTEND) ci
	npm --prefix $(FRONTEND) run build
	touch $(FRONTEND)/dist/.gitkeep

test-go:
	TENTACLES_HOME=$$(mktemp -d) go vet ./...
	TENTACLES_HOME=$$(mktemp -d) go test -race -p 2 ./...

test-fe: frontend
	npm --prefix $(FRONTEND) run typecheck
	TENTACLES_HOME=$$(mktemp -d) npm --prefix $(FRONTEND) test

test: test-go test-fe

# make e2e clicks through the screens in Chrome, with the real service and fake Macs.
e2e: frontend
	TENTACLES_HOME=$$(mktemp -d) npm --prefix $(FRONTEND) run e2e

# make release tests, builds, tags and publishes a GitHub release (see scripts/release.sh).
# make release V=v0.5.0 picks the version; without V it is the next patch after the newest tag.
release:
	bash scripts/release.sh $(V)
