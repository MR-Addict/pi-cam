SHELL := /bin/sh
OUT := out
UPX ?= upx
UPX_FLAGS ?= --best --lzma

.PHONY: build web-build build-local build-linux test vet verify clean

build: web-build build-local build-linux

web-build:
	cd web && pnpm install --frozen-lockfile && pnpm build

build-local: web-build
	mkdir -p $(OUT)
	rm -f $(OUT)/pi-cam
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(OUT)/pi-cam ./cmd/pi-cam

build-linux: web-build
	mkdir -p $(OUT)
	rm -f $(OUT)/pi-cam-linux-arm64
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o $(OUT)/pi-cam-linux-arm64 ./cmd/pi-cam
	@command -v $(UPX) >/dev/null 2>&1 || { echo "upx not found; install it first (e.g. brew install upx)" >&2; exit 1; }
	$(UPX) $(UPX_FLAGS) -q $(OUT)/pi-cam-linux-arm64

test: web-build
	go test ./...

vet:
	go vet ./...

verify: test vet build

clean:
	rm -f $(OUT)/pi-cam $(OUT)/pi-cam-linux-arm64
	rm -rf internal/webui/dist
