VERSION ?= dev

.PHONY: build run test race bench check fmt-check vet generate cross

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/terminote ./cmd/terminote

run: build
	./bin/terminote

test:
	go test ./...

race:
	go test -race ./...

bench:
	go test -run '^$$' -bench . ./internal/tui/app

# Formatting, vet and tests. `make -j check` runs them side by side.
check: fmt-check vet test

fmt-check:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }

vet:
	go vet ./...

# Regenerate type-safe queries after editing queries/ or migrations/.
generate:
	sqlc generate

# Prove that every supported platform compiles.
cross:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /dev/null ./cmd/terminote
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/terminote
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o /dev/null ./cmd/terminote
