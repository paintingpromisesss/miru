#!/bin/sh
# Regenerate checked-in decoder and Go glue with the version pinned in go.mod.
set -eu
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM
mkdir "$work/assets"
CGO_ENABLED=0 GOOS=js GOARCH=wasm go build -mod=readonly -buildvcs=false -trimpath \
    -ldflags="-s -w -buildid=" -o "$work/decoder.wasm" ./cmd/mrs-preview
gzip -cn "$work/decoder.wasm" > "$work/assets/decoder.wasm.gz"
goroot=$(go env GOROOT)
cp "$goroot/lib/wasm/wasm_exec.js" "$work/assets/"
cp "$goroot/LICENSE" "$work/assets/go-LICENSE"
for name in decoder.wasm.gz wasm_exec.js go-LICENSE; do
    if [ "${1:-}" = --check ]; then
        cmp "$work/assets/$name" "web/mrs-assets/$name"
    else
        cp "$work/assets/$name" "web/mrs-assets/$name"
    fi
done
