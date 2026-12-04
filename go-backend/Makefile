GO ?= go
PNPM ?= pnpm
THEME_DIST := internal/statustheme/builtin/dist

.PHONY: test build run

test:
	$(GO) test ./...

build:
	$(GO) build ./cmd/paneld

run:
	SERVER_ADDR=:6365 $(GO) run ./cmd/paneld

# Builds the built-in status page theme from vite-frontend and puts it where
# the binary embeds it (ignored by git, like every dist/). Without it, /status/ answers that it is not built.