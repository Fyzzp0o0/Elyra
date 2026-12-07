GO ?= go

.PHONY: test build run

test:
	$(GO) test ./...

build:
	$(GO) build ./cmd/Elyra-Panel ./cmd/Elyra-Guardd

# HTTPS-only:需要证书($PANEL_DEPLOY_DIR/tls/cert.pem + private.key 或
# SERVER_CERT_FILE/SERVER_KEY_FILE)。无证书时启动会报错退出。
run:
	$(GO) run ./cmd/Elyra-Panel
