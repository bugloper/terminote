VERSION ?= dev

.PHONY: build run test race bench check fmt-check vet generate cross release

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/terminote ./cmd/terminote

run: build
	./bin/terminote

test:
	go test ./...

race:
	go test -race ./...

bench:
	go test -run '^$$' -bench . ./internal/app ./internal/tui/...

# Formatting, vet and tests. `make -j check` runs them side by side.
check: fmt-check vet test

fmt-check:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }

vet:
	go vet ./...

# Regenerate type-safe queries after editing queries/ or migrations/.
generate:
	sqlc generate

PLATFORMS = linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

# Prove that every supported platform compiles.
cross: $(PLATFORMS:%=cross/%)

cross/%:
	CGO_ENABLED=0 GOOS=$(*D) GOARCH=$(*F) go build -o /dev/null ./cmd/terminote

# Binaries for every platform and their checksums, in dist/$(VERSION):
#   make release VERSION=1.0.0
release: $(PLATFORMS:%=release/%)
	cd dist/$(VERSION) && shasum -a 256 terminote_* > SHA256SUMS

release/%:
	CGO_ENABLED=0 GOOS=$(*D) GOARCH=$(*F) go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" \
		-o dist/$(VERSION)/terminote_$(*D)_$(*F)$(if $(filter windows,$(*D)),.exe) ./cmd/terminote
