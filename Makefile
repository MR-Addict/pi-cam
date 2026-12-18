SHELL := /bin/sh
OUT := out
UPX ?= upx
UPX_FLAGS ?= --best --lzma
MOD := $(OUT)/pi-cam.mod

.PHONY: build web-build build-local build-linux vet clean

build: web-build build-local build-linux

web-build:
	cd web && pnpm install --frozen-lockfile && pnpm build

# Patch a build-local copy only. Never modify the shared Go module cache.
$(MOD): go.mod go.sum deploy/dnssd-v1.2.14.patch Makefile
	go mod download github.com/brutella/dnssd
	mkdir -p $(OUT)
	rm -rf $(OUT)/dnssd
	cp -R "$$(go list -m -f '{{.Dir}}' github.com/brutella/dnssd)" $(OUT)/dnssd
	chmod -R u+w $(OUT)/dnssd
	git apply --unidiff-zero --directory=$(OUT)/dnssd deploy/dnssd-v1.2.14.patch
	cp go.sum $(OUT)/pi-cam.sum
	cp go.mod $(MOD)
	go mod edit -modfile=$(MOD) -replace github.com/brutella/dnssd=./$(OUT)/dnssd

build-local: web-build $(MOD)
	rm -f $(OUT)/pi-cam
	CGO_ENABLED=0 go build -modfile=$(MOD) -trimpath -ldflags="-s -w" -o $(OUT)/pi-cam ./cmd/pi-cam

build-linux: web-build $(MOD)
	rm -f $(OUT)/pi-cam-linux-arm64
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -modfile=$(MOD) -trimpath -ldflags="-s -w" -o $(OUT)/pi-cam-linux-arm64 ./cmd/pi-cam
	@command -v $(UPX) >/dev/null 2>&1 || { echo "upx not found; install it first (e.g. brew install upx)" >&2; exit 1; }
	$(UPX) $(UPX_FLAGS) -q $(OUT)/pi-cam-linux-arm64

vet: $(MOD)
	go vet -modfile=$(MOD) ./...

clean:
	rm -f $(OUT)/pi-cam $(OUT)/pi-cam-linux-arm64
	rm -rf $(OUT)/dnssd $(MOD) $(OUT)/pi-cam.sum
	rm -rf internal/webui/dist
