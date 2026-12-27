export CGO_ENABLED := "0"

binary := "tarmac"
# Only the release workflow produces plain vX.Y.Z binaries.
tag := `git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' 2>/dev/null || echo v0.0.0`
revision := `git describe --always --dirty --exclude '*' --abbrev=7 2>/dev/null || echo unknown`
version := tag + "-dev+" + revision
ldflags := "-s -w -X github.com/ZiyuZ/Tarmac/internal/cli.Version=" + version

default:
    @just --list

web:
    cd web && pnpm install --frozen-lockfile && pnpm run build

web-build:
    cd web && pnpm run build

build-go:
    go build -trimpath -ldflags="{{ldflags}}" -o {{binary}} ./cmd/tarmac

build: web build-go

# Install a source build into GOBIN.
install: web
    go install -trimpath -ldflags="{{ldflags}}" ./cmd/tarmac

# Install and restart a controller that runs the binary in GOBIN.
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
