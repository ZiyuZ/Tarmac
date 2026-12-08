binary := "tarmac"

default:
    @just --list

web:
    cd web && pnpm install --frozen-lockfile && pnpm run build

build: web
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o {{binary}} ./cmd/tarmac

test:
    CGO_ENABLED=0 go test -count=1 ./...

clean:
    rm -f {{binary}}
    rm -rf web/dist
