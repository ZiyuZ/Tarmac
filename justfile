export CGO_ENABLED := "0"

binary := "tarmac"
version := `git describe --tags --always --dirty 2>/dev/null || echo dev`

default:
    @just --list

web:
    cd web && pnpm install --frozen-lockfile && pnpm run build

web-build:
    cd web && pnpm run build

build-go:
    go build -trimpath -ldflags="-s -w -X github.com/ZiyuZ/Tarmac/internal/cli.Version={{version}}" -o {{binary}} ./cmd/tarmac

build: web build-go

# Build web UI, install binary via go install, and restart the local server daemon
install: web
    go install -ldflags="-X github.com/ZiyuZ/Tarmac/internal/cli.Version={{version}}" ./cmd/tarmac

dev-restart: install
    tarmac service restart server

test:
    go test -count=1 ./...

vet:
    go vet ./...

race:
    CGO_ENABLED=1 go test -race -count=1 ./...

sdk-test:
    if command -v uv >/dev/null; then \
        uv run --no-project --with ./python python -I -m unittest discover -s python/tests; \
    else \
        python3 -m unittest discover -s python/tests; \
    fi

web-test:
    node --test web/tests/*.test.mjs

# Build embedded assets before compiling Go packages on a clean checkout.
check: web-build web-test sdk-test vet test

clean:
    rm -f {{binary}}
    rm -rf web/dist
