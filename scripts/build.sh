#!/bin/sh
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
version_file=${MIRU_VERSION_FILE:-VERSION}
version=$(MIRU_VERSION_FILE="$version_file" node - <<'JS'
const value = require('node:fs').readFileSync(process.env.MIRU_VERSION_FILE, 'utf8').replace(/\n$/, '');
const match = /^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$/.exec(value);
if (!match || match[0] !== value || match[4]?.split('.').some(id => /^0[0-9]+$/.test(id))) {
  throw new Error('VERSION must be a v-prefixed SemVer tag without build metadata');
}
process.stdout.write(value);
JS
)

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM
cp -R cmd internal go.mod go.sum "$work/"
mkdir "$work/web"
cp web/embed.go web/mrs_assets.go web/index.html web/tailwind.css web/bundle-css.cjs web/package.json web/package-lock.json "$work/web/"
cp -R web/mrs-assets "$work/web/"
cd "$work"
npm_config_engine_strict=true npm --prefix web ci --ignore-scripts --no-audit --no-fund --include=dev
web/node_modules/.bin/tailwindcss -i web/tailwind.css -o "$work/tailwind.min.css" --content web/index.html --minify
node web/bundle-css.cjs "$work/tailwind.min.css"

for target do
    case "$target" in
        native) os=$(go env GOHOSTOS); arch=$(go env GOHOSTARCH); output=miru ;;
        amd64|arm64|arm|mips|mipsle) os=linux; arch=$target; output=miru-linux-$target ;;
        *) printf 'Unknown build target: %s\n' "$target" >&2; exit 1 ;;
    esac
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch GOAMD64=v1 GOARM64=v8.0 GOARM=7 GOMIPS=softfloat \
        go build -mod=readonly -buildvcs=false -trimpath -tags nethttpomithttp2 \
        -ldflags="-s -w -buildid= -X main.AppVersion=$version" -o "$root/$output" ./cmd/miru
done
