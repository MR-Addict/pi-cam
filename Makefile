SHELL := /bin/sh
OUT := out

.PHONY: build web-build build-local build-linux test vet verify clean

build: web-build build-local build-linux

web-build:
	cd web && pnpm install --frozen-lockfile && pnpm build

build-local: web-build
	mkdir -p $(OUT)
	CGO_ENABLED=0 go build -trimpath -o $(OUT)/pi-cam ./cmd/pi-cam

build-linux: web-build
	mkdir -p $(OUT)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o $(OUT)/pi-cam-linux-arm64 ./cmd/pi-cam

test: web-build
	go test ./...

vet:
	go vet ./...

verify: test vet build

clean:
	rm -rf $(OUT) internal/webui/dist
