#!/bin/sh
# Single offline entry point for installer and init-asset checks.
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"

BUSYBOX=${BUSYBOX:-busybox}
PYTHON=${PYTHON:-python3}
POSIX_SH=${POSIX_SH:-sh}
BUSYBOX_PIN=1.36.1
SYSTEMD_PIN=255
PYTHON_PIN=3.12

die() { printf 'test-offline: %s\n' "$*" >&2; exit 1; }

# Re-exec once with no network except loopback. Refuse to run if isolation is unavailable.
if [ "${MIRU_TEST_NETNS:-0}" != 1 ]; then
    command -v unshare >/dev/null 2>&1 || die "unshare is required to deny network egress"
    command -v ip >/dev/null 2>&1 || die "ip is required to bring up loopback in the test namespace"
    exec unshare -Urn sh -c '
        ip link set lo up
        exec env MIRU_TEST_NETNS=1 "$@"
    ' sh "$0" "$@"
fi

extra=$(ip -o link show | awk -F': ' '$2 != "lo" { print $2 }')
[ -z "$extra" ] || die "network egress is not isolated; found interfaces: $extra"
[ ! -s /proc/net/route ] || die "network egress is not isolated; found IPv4 routes"

command -v "$BUSYBOX" >/dev/null 2>&1 ||
    die "BusyBox $BUSYBOX_PIN is required; provision it and set BUSYBOX=/path/to/busybox"
busybox_version=$("$BUSYBOX" 2>&1 | sed -n '1s/.*BusyBox v\([0-9][0-9.]*\).*/\1/p')
[ "$busybox_version" = "$BUSYBOX_PIN" ] ||
    die "found BusyBox '${busybox_version:-unknown}'; pinned BusyBox $BUSYBOX_PIN is required"
for applet in ash awk cat cp id mktemp rm sed sha256sum timeout uname wget; do
    "$BUSYBOX" --list | awk -v applet="$applet" '$0 == applet { found = 1 } END { exit !found }' ||
        die "BusyBox applet missing: $applet"
done

command -v "$PYTHON" >/dev/null 2>&1 || die "Python $PYTHON_PIN is required"
"$PYTHON" - "$PYTHON_PIN" <<'PY' || die "Python $PYTHON_PIN or newer is required"
import sys
want = tuple(map(int, sys.argv[1].split('.')))
raise SystemExit(0 if sys.version_info[:2] >= want else 1)
PY

command -v systemd-analyze >/dev/null 2>&1 || die "systemd-analyze $SYSTEMD_PIN or newer is required"
systemd_version=$(systemd-analyze --version | sed -n '1s/^systemd \([0-9][0-9]*\).*/\1/p')
[ -n "$systemd_version" ] && [ "$systemd_version" -ge "$SYSTEMD_PIN" ] ||
    die "systemd-analyze $SYSTEMD_PIN or newer is required"

stage=$(mktemp -d "${TMPDIR:-/tmp}/miru-offline.XXXXXX")
trap 'rm -rf "$stage"' EXIT HUP INT TERM
cp scripts/install.sh scripts/miru.init scripts/miru.service "$stage/"

for file in install.sh miru.init; do
    "$POSIX_SH" -n "$stage/$file"
    "$BUSYBOX" ash -n "$stage/$file"
done

mkdir -p "$stage/unit/usr/bin" "$stage/unit/etc/miru"
printf '#!/bin/sh\nexit 0\n' > "$stage/unit/usr/bin/miru"
chmod 755 "$stage/unit/usr/bin/miru"
: > "$stage/unit/etc/miru/miru.env"
chmod 600 "$stage/unit/etc/miru/miru.env"
sed -e "s#/usr/bin/miru#$stage/unit/usr/bin/miru#g" \
    -e "s#/etc/miru/miru.env#$stage/unit/etc/miru/miru.env#g" \
    "$stage/miru.service" > "$stage/unit/miru.service"
systemd-analyze verify "$stage/unit/miru.service"
grep -Fq "ExecStart=/bin/sh -c" "$stage/unit/miru.service" ||
    die "staged unit lost its ExecStart shell wrapper"
grep -Fq "$stage/unit/usr/bin/miru" "$stage/unit/miru.service" ||
    die "staged unit does not reference the staged binary"

printf 'test-offline: %s (POSIX) + BusyBox %s ash syntax and systemd %s unit passed\n' \
    "$POSIX_SH" "$BUSYBOX_PIN" "$systemd_version"
"$PYTHON" scripts/test_bundle.py
"$PYTHON" scripts/test_publish.py
"$PYTHON" scripts/test_installer.py "$BUSYBOX"
printf 'test-offline: all offline checks passed (network namespace with loopback only)\n'
