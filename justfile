export CGO_ENABLED := "0"

binary := "tarmac"

default:
    @just --list

web:
    cd web && pnpm install --frozen-lockfile && pnpm run build

web-build:
    cd web && pnpm run build

build-go:
    go build -trimpath -ldflags="-s -w" -o {{binary}} ./cmd/tarmac

build: web build-go

# Build web UI, install binary via go install, and restart the local server daemon
install: web
    go install ./cmd/tarmac

dev-restart: install
    tarmac service restart server

test:
    go test -count=1 ./...

check: test web-build

clean:
    rm -f {{binary}}
    rm -rf web/dist
