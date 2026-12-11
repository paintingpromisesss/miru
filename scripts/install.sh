#!/bin/sh
# Install/update Miru. Never edits Nikki/Mihomo configuration.
set -eu
umask 077
REPO=paintingpromisesss/miru
BIN=/usr/bin/miru
CONF=/etc/miru/miru.env
ASSETS="${MIRU_ASSET_DIR:-}"
VERSION="${MIRU_VERSION-latest}"
SETTINGS='MIRU_MODE MIRU_CONFIG MIRU_RULES_DIR MIRU_GITHUB_PROXY MIRU_PORT MIRU_BIND MIRU_MIHOMO_API MIRU_MIHOMO_SECRET MIRU_GITHUB_TOKEN MIRU_PASSWORD MIRU_NO_AUTH MIRU_ALLOW_INSECURE_HTTP MIRU_ADMIN_ORIGIN MIRU_UPX GOMEMLIMIT'
# Keep output readable when redirected or used by an automation.
if [ -t 1 ] && [ "${TERM:-dumb}" != dumb ]; then
    C=$(printf '\033'); B="$C[1m"; G="$C[32m"; Y="$C[33m"; R="$C[31m"; N="$C[0m"
else B= G= Y= R= N=; fi
section() { printf '\n%b%s%b\n%s\n' "$B" "$*" "$N" '--------------------------------------------'; }
info() { printf '  %s\n' "$*"; }
ok() { printf '  %b[OK]%b %s\n' "$G" "$N" "$*"; }
warn() { printf '  %b[!]%b %s\n' "$Y" "$N" "$*" >&2; }
fail() { printf '  %b[ERROR]%b %s\n' "$R" "$N" "$*" >&2; exit 1; }
YES=false
CONFIGURE=false
while [ "$#" -gt 0 ]; do
    case "$1" in
        --yes|-y) YES=true;;
        --configure) CONFIGURE=true;;
        --help|-h)
            printf '%s\n' 'Usage: sh install.sh [--yes] [--configure]' '  --yes        Non-interactive installation (environment/defaults)' '  --configure  Prompt again for settings, even on upgrades' '  MIRU_VERSION, MIRU_UPX, MIRU_ASSET_DIR and MIRU_* settings are supported.'
            exit 0;;
        *) fail "Unknown option: $1";;
    esac
    shift
done
INTERACTIVE=false
if [ "$YES" = false ] && ( : </dev/tty ) 2>/dev/null; then INTERACTIVE=true; fi
prompt() {
    printf '  %s [%s]: ' "$1" "$2" >/dev/tty
    IFS= read -r ANSWER </dev/tty || fail "Input interrupted"
    ANSWER=${ANSWER:-$2}
}
choose() {
    question=$1; default=$2; shift 2
    printf '\n  %s\n' "$question" >/dev/tty
    for choice in "$@"; do printf '    %s\n' "$choice" >/dev/tty; done
    while :; do
        prompt "Choice" "$default"
        for choice in "$@"; do
            if [ "$ANSWER" = "${choice%%.*}" ]; then return 0; fi
        done
        warn "Choose one of the numbers shown."
    done
}
valid_port() {
    case "$1" in ''|*[!0-9]*|??????*) return 1;; esac
    [ "$1" -ge 1 ] && [ "$1" -le 65535 ]
}
valid_bind() {
    # Accept a literal IPv4/IPv6 address or local hostname; reject URL syntax.
    case "$1" in ''|*[!a-zA-Z0-9_.:-]*) return 1;; esac
}
is_loopback_bind() {
    case "$1" in 127.*|::1) return 0;; *) return 1;; esac
}
# Match cmd/miru's admin access contract before downloading or replacing files.
# Origins and exact address forms are still validated by the candidate binary.
access_compatible() {
    if [ "$MIRU_NO_AUTH" = true ]; then
        [ -z "$MIRU_PASSWORD" ] || return 1
        case "$MIRU_ADMIN_ORIGIN" in https://*) return 1;; esac
        if is_loopback_bind "$MIRU_BIND"; then
            [ "$MIRU_ALLOW_INSECURE_HTTP" = false ] || return 1
        fi
        return 0
    fi
    [ -n "$MIRU_PASSWORD" ] || return 1
    if is_loopback_bind "$MIRU_BIND"; then
        [ "$MIRU_ALLOW_INSECURE_HTTP" = false ] || return 1
        case "$MIRU_ADMIN_ORIGIN" in ''|http://*|https://*) return 0;; *) return 1;; esac
    fi
    case "$MIRU_ADMIN_ORIGIN" in https://*) return 1;; esac
    return 0
}
prompt_password() {
    while :; do
        if command -v stty >/dev/null 2>&1 && old_stty=$(stty -g </dev/tty 2>/dev/null) && stty -echo </dev/tty; then
            trap 'stty "$old_stty" </dev/tty; exit 1' HUP INT TERM
            printf '  Password (hidden): ' >/dev/tty
            IFS= read -r ANSWER </dev/tty || ANSWER=
            stty "$old_stty" </dev/tty
            trap 'exit 1' HUP INT TERM
            printf '\n' >/dev/tty
        elif ( printf 'probe\n' | (IFS= read -r -s probe) ) 2>/dev/null; then
            printf '  Password (hidden): ' >/dev/tty
            IFS= read -r -s ANSWER </dev/tty || ANSWER=
            printf '\n' >/dev/tty
        else
            warn "Hidden input is unavailable."
            choose "Password entry" 2 "1. Enter visibly" "2. Return to authentication menu"
            [ "$ANSWER" = 1 ] || return 1
            printf '  Password (visible): ' >/dev/tty
            IFS= read -r ANSWER </dev/tty || ANSWER=
        fi
        [ -n "$ANSWER" ] && return 0
        warn "Password cannot be empty."
    done
}
migration_password() {
    if [ -n "$MIRU_PASSWORD" ]; then
        choose "Admin password" 1 "1. Keep existing password" "2. Set a new password"
        [ "$ANSWER" = 1 ] && return 0
        prompt_password || return 1
        MIRU_PASSWORD=$ANSWER
    else
        prompt_password || return 1
        MIRU_PASSWORD=$ANSWER
    fi
}
loopback_http() {
    MIRU_BIND=127.0.0.1
    MIRU_ALLOW_INSECURE_HTTP=false
    MIRU_ADMIN_ORIGIN=
}
migrate_access() {
    warn "The current access settings are incomplete. The running service stays unchanged until you choose."
    while ! access_compatible; do
        choose "Access migration" 0 \
            "1. Password, this device only (127.0.0.1)" \
            "2. No password, this device only (127.0.0.1)" \
            "3. Password behind an HTTPS reverse proxy (loopback backend)" \
            "4. Password over direct LAN HTTP (unencrypted; explicit opt-in)" \
            "0. Cancel"
        case "$ANSWER" in
            1) loopback_http; MIRU_NO_AUTH=false; migration_password || continue;;
            2) loopback_http; MIRU_NO_AUTH=true; MIRU_PASSWORD=;;
            3) loopback_http; MIRU_NO_AUTH=false; migration_password || continue
               while :; do
                   prompt "Public HTTPS origin (https://host[:port])" "$MIRU_ADMIN_ORIGIN"
                   case "$ANSWER" in https://?*) MIRU_ADMIN_ORIGIN=$ANSWER; break;; *) warn "Enter an https:// origin without a path.";; esac
               done;;
            4) MIRU_NO_AUTH=false
               while :; do
                   prompt "LAN listen address" "$MIRU_BIND"
                   if valid_bind "$ANSWER" && ! is_loopback_bind "$ANSWER"; then MIRU_BIND=$ANSWER; break; fi
                   warn "Enter a non-loopback address."
               done
               MIRU_ALLOW_INSECURE_HTTP=true; MIRU_ADMIN_ORIGIN=
               migration_password || continue;;
            0) exit 0;;
        esac
    done
}
section "Miru installer"

[ "$(id -u)" = 0 ] || fail "Run as root"
command -v sha256sum >/dev/null || fail "sha256sum required"
if [ -f /etc/openwrt_release ]; then
    INIT=procd; SERVICE=/etc/init.d/miru; SERVICE_ASSET=miru.init
elif command -v systemctl >/dev/null && [ -d /run/systemd/system ]; then
    INIT=systemd; SERVICE=/etc/systemd/system/miru.service; SERVICE_ASSET=miru.service
else fail "Supported init systems: procd and systemd"; fi
machine=$(uname -m)
case "$machine" in
    aarch64|arm64) ARCH=arm64;; armv7l|armv8l) ARCH=arm;;
    x86_64|amd64) ARCH=amd64;; mips) ARCH=mips;; mipsel|mipsle) ARCH=mipsle;;
    *) fail "Unsupported architecture: $machine";;
esac
if [ -n "$ASSETS" ] && [ ! -d "$ASSETS" ]; then fail "Local asset directory not found: $ASSETS"; fi
STAGE=$(mktemp -d "${BIN%/*}/.miru-install.XXXXXX") || fail "Cannot stage beside $BIN"
pending= keep_stage=false
cleanup() {
    if [ -n "$pending" ]; then rm -rf "$pending"; fi
    if [ "$keep_stage" = false ]; then rm -rf "$STAGE"; fi
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
wget_with_deadline() {
    command -v wget >/dev/null && command -v timeout >/dev/null || fail "Downloads require curl or wget with timeout"
    deadline=$1; shift
    timeout -s KILL "$deadline" wget -T 15 "$@"
}
download() {
    info "Fetching $1 ..."
    if [ -n "$ASSETS" ]; then cp "$ASSETS/$1" "$2" || fail "Local asset unavailable: $1"
    elif command -v curl >/dev/null; then curl -fLsS --connect-timeout 15 --max-time 180 "$BASE/$1" -o "$2" || fail "Download failed: $1"
    else wget_with_deadline 180 -O "$2" "$BASE/$1" || fail "Download failed: $1 (wget requires -T and a 180-second watchdog)"; fi
}
release_tag() {
    LC_ALL=C awk -v stable="$1" '
        NR != 1 || length($0) > 255 { bad = 1; next }
        $0 !~ /^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$/ { bad = 1; next }
        {
            tag = $0
            if (sub(/^[^-]*-/, "", $0)) {
                if (stable == "true") bad = 1
                count = split($0, ids, /\./)
                for (i = 1; i <= count; i++) if (ids[i] ~ /^0[0-9]+$/) bad = 1
            }
        }
        END { if (bad || !length(tag)) exit 1; print tag }
    '
}
if [ "$VERSION" = latest ]; then
    BASE=https://github.com/$REPO/releases/latest/download
    download VERSION "$STAGE/latest-version"
    VERSION=$(release_tag true < "$STAGE/latest-version") || fail "Invalid stable release version from latest"
else
    VERSION=$(printf '%s\n' "$VERSION" | release_tag false) || fail "Invalid release version"
fi
BASE=https://github.com/$REPO/releases/download/$VERSION
section "1 / 4  Setup"
info "Version: $VERSION | Architecture: $ARCH | Service: $INIT"

# Indirect assignments use only the fixed names in SETTINGS; values stay literal.
is_explicit() { eval '[ "${requested_'"$1"'+set}" = set ]'; }
apply_overrides() {
    for key do
        [ "$key" != MIRU_UPX ] || continue
        if is_explicit "$key"; then eval "$key"'=$requested_'"$key"; fi
    done
}
for key in $SETTINGS; do
    unset "requested_$key"
    if eval '[ "${'"$key"'+set}" = set ]'; then
        eval 'requested_'"$key"'=$'"$key"
        unset "$key"
    fi
done
LEGACY_MIGRATION=false
EXISTING=false
if [ -f "$CONF" ]; then
    EXISTING=true
    . "$CONF"
    info "Existing settings loaded."
fi
NIKKI=false
if [ -x /etc/init.d/nikki ] && [ -f /etc/nikki/mixin.yaml ]; then NIKKI=true; fi
saved_mode_explicit=${MIRU_MODE:-}
saved_mode=$saved_mode_explicit
if [ -z "$saved_mode" ]; then
    saved_mode=standalone
    if [ "$NIKKI" = true ] && { [ -z "${MIRU_CONFIG:-}" ] || [ "$MIRU_CONFIG" = /etc/nikki/mixin.yaml ] || [ ! -f "$MIRU_CONFIG" ]; }; then
        saved_mode=nikki
    fi
fi
MIRU_MODE=${requested_MIRU_MODE-$saved_mode}
if [ "$MIRU_MODE" = nikki ] && [ "$EXISTING" = true ] && [ -z "$saved_mode_explicit" ] && [ "${MIRU_CONFIG:-}" != /etc/nikki/mixin.yaml ]; then
    LEGACY_MIGRATION=true
    warn "Migrating legacy settings to Nikki."
fi
if [ "$LEGACY_MIGRATION" = true ] || [ "$MIRU_MODE" != "$saved_mode" ]; then
    unset MIRU_CONFIG MIRU_RULES_DIR MIRU_GITHUB_PROXY MIRU_MIHOMO_SECRET
fi
LAN=
if [ "$INIT" = procd ]; then
    LAN=$(uci -q get network.lan.ipaddr 2>/dev/null || true)
    LAN=${LAN%% *}; LAN=${LAN%%/*}
fi
EDIT=$CONFIGURE
# Automatic migration must not reconfigure existing authentication.
EDIT_AUTH=$CONFIGURE
if [ "$INTERACTIVE" = true ]; then
    if [ "$EXISTING" = true ] && [ "$LEGACY_MIGRATION" = false ] && [ "$CONFIGURE" = false ]; then
        info "Current setup: $MIRU_MODE | ${MIRU_BIND:-127.0.0.1}:${MIRU_PORT:-8787}"
        choose "Installation action" 1 "1. Update (keep settings)" "2. Reconfigure" "0. Cancel"
        case "$ANSWER" in 1) EDIT=false;; 2) EDIT=true; EDIT_AUTH=true;; 0) exit 0;; esac
    else
        EDIT=true
        [ "$EXISTING" = true ] || EDIT_AUTH=true
    fi
fi
# Retain the installed variant, unless a user explicitly selects another.
if is_explicit MIRU_UPX; then MIRU_UPX=$requested_MIRU_UPX; else : "${MIRU_UPX:=0}"; fi
case "$MIRU_UPX" in 0|false) MIRU_UPX=0;; 1|true) MIRU_UPX=1;; *) fail "Invalid MIRU_UPX";; esac
if [ "$INTERACTIVE" = true ] && ! is_explicit MIRU_UPX; then
    variant_default=1; [ "$MIRU_UPX" = 0 ] || variant_default=2
    choose "Binary variant" "$variant_default" "1. Standard (recommended; faster startup)" "2. UPX compressed (less flash storage)" "0. Cancel"
    case "$ANSWER" in 1) MIRU_UPX=0;; 2) MIRU_UPX=1;; 0) exit 0;; esac
fi
NAME=miru-linux-$ARCH
VARIANT=Standard
if [ "$MIRU_UPX" = 1 ]; then NAME=$NAME-upx; VARIANT=UPX; fi

mode_defaults() {
    case "$MIRU_MODE" in
        nikki)
            : "${MIRU_CONFIG:=/etc/nikki/mixin.yaml}"
            : "${MIRU_RULES_DIR:=/etc/nikki/run/ruleset}"
            : "${MIRU_GITHUB_PROXY:=none}";;
        standalone)
            : "${MIRU_CONFIG:=/etc/mihomo/config.yaml}"
            : "${MIRU_RULES_DIR:=/etc/mihomo/rules}"
            : "${MIRU_GITHUB_PROXY:=auto}";;
        *) fail "Invalid MIRU_MODE";;
    esac
}
mode_defaults
: "${MIRU_PORT:=8787}"
: "${MIRU_BIND:=127.0.0.1}"
: "${MIRU_MIHOMO_API:=auto}"
: "${MIRU_MIHOMO_SECRET:=}"
: "${MIRU_GITHUB_TOKEN:=}"
: "${MIRU_PASSWORD:=}"
: "${MIRU_NO_AUTH:=false}"
: "${MIRU_ALLOW_INSECURE_HTTP:=false}"
: "${MIRU_ADMIN_ORIGIN:=}"
: "${GOMEMLIMIT:=}"
apply_overrides $SETTINGS
case "$MIRU_NO_AUTH" in 1|true) MIRU_NO_AUTH=true;; 0|false) MIRU_NO_AUTH=false;; *) fail "Invalid MIRU_NO_AUTH";; esac
case "$MIRU_ALLOW_INSECURE_HTTP" in 1|true) MIRU_ALLOW_INSECURE_HTTP=true;; 0|false) MIRU_ALLOW_INSECURE_HTTP=false;; *) fail "Invalid MIRU_ALLOW_INSECURE_HTTP";; esac

if [ "$INTERACTIVE" = true ] && [ "$EDIT" = true ]; then
    while ! is_explicit MIRU_MODE; do
        mode_default=2; [ "$MIRU_MODE" != nikki ] || mode_default=1
        choose "Operating mode" "$mode_default" "1. Nikki" "2. Standalone Mihomo" "0. Cancel"
        case "$ANSWER" in
            1)
                if [ "$NIKKI" != true ]; then warn "Nikki is not installed."; continue; fi
                if [ "$(uci -q get nikki.mixin.mixin_file_content || true)" != 1 ]; then warn "Enable mixin file content in Nikki first."; continue; fi
                selected=nikki;;
            2) selected=standalone;;
            0) exit 0;;
        esac
        if [ "$selected" != "$MIRU_MODE" ]; then
            unset MIRU_CONFIG MIRU_RULES_DIR MIRU_GITHUB_PROXY MIRU_MIHOMO_SECRET
            MIRU_MIHOMO_SECRET=
            MIRU_MODE=$selected
            mode_defaults
            apply_overrides MIRU_CONFIG MIRU_RULES_DIR MIRU_GITHUB_PROXY MIRU_MIHOMO_SECRET
        fi
        break
    done
    if [ "$MIRU_MODE" = standalone ] && ! is_explicit MIRU_CONFIG; then
        while :; do
            prompt "Mihomo configuration file" "$MIRU_CONFIG"
            if [ -f "$ANSWER" ]; then MIRU_CONFIG=$ANSWER; break; fi
            warn "File not found: $ANSWER"
        done
    fi
    while ! is_explicit MIRU_PORT; do
        prompt "Web UI port" "$MIRU_PORT"
        if valid_port "$ANSWER"; then MIRU_PORT=$ANSWER; break; fi
        warn "Enter a port from 1 to 65535."
    done
    if ! is_explicit MIRU_BIND; then
        bind_default=3
        if [ "$MIRU_BIND" = 127.0.0.1 ]; then bind_default=2; fi
        if [ -n "$LAN" ]; then
            if [ "$MIRU_BIND" = "$LAN" ] || [ "$EXISTING" = false ]; then bind_default=1; fi
            choose "Web UI access" "$bind_default" "1. Local network ($LAN)" "2. This device only (127.0.0.1)" "3. Custom address"
        else
            choose "Web UI access" "$bind_default" "2. This device only (127.0.0.1)" "3. Custom address"
        fi
        case "$ANSWER" in
            1) MIRU_BIND=$LAN;;
            2) MIRU_BIND=127.0.0.1;;
            3) while :; do prompt "Listen address" "$MIRU_BIND"; if valid_bind "$ANSWER"; then MIRU_BIND=$ANSWER; break; fi; warn "Enter an address, not a URL."; done;;
        esac
    fi
    while [ "$EDIT_AUTH" = true ] && ! is_explicit MIRU_PASSWORD && ! is_explicit MIRU_NO_AUTH; do
        auth_default=1
        [ "$MIRU_NO_AUTH" != true ] || auth_default=2
        choose "Authentication" "$auth_default" "1. Password (recommended)" "2. No password (trusted network only)" "0. Cancel"
        case "$ANSWER" in
            1)
                if [ -n "$MIRU_PASSWORD" ]; then
                    choose "Password" 1 "1. Keep existing password" "2. Set a new password"
                    if [ "$ANSWER" = 2 ]; then prompt_password || continue; MIRU_PASSWORD=$ANSWER; fi
                else prompt_password || continue; MIRU_PASSWORD=$ANSWER; fi
                MIRU_NO_AUTH=false; break;;
            2)
                warn "Anyone with network access to Miru can modify routing."
                choose "Allow unauthenticated access?" 2 "1. Allow" "2. Back"
                if [ "$ANSWER" = 1 ]; then MIRU_NO_AUTH=true; MIRU_PASSWORD=; break; fi;;
            0) exit 0;;
        esac
    done
    if ! is_explicit MIRU_CONFIG || ! is_explicit MIRU_RULES_DIR || ! is_explicit MIRU_MIHOMO_API || ! is_explicit MIRU_GITHUB_PROXY; then
        choose "Configuration paths and controller" 1 "1. Use current settings (recommended)" "2. Advanced settings"
        if [ "$ANSWER" = 2 ]; then
            while ! is_explicit MIRU_CONFIG; do
                prompt "Editable YAML file" "$MIRU_CONFIG"
                if [ -f "$ANSWER" ]; then MIRU_CONFIG=$ANSWER; break; fi
                warn "File not found: $ANSWER"
            done
            if ! is_explicit MIRU_RULES_DIR; then prompt "Rules cache directory" "$MIRU_RULES_DIR"; MIRU_RULES_DIR=$ANSWER; fi
            while ! is_explicit MIRU_MIHOMO_API; do
                prompt "Mihomo controller (auto / URL)" "$MIRU_MIHOMO_API"
                case "$ANSWER" in auto|http://?*|https://?*) MIRU_MIHOMO_API=$ANSWER; break;; *) warn "Enter auto or an http:// or https:// URL.";; esac
            done
            if ! is_explicit MIRU_GITHUB_PROXY; then prompt "GitHub proxy (auto / none / URL)" "$MIRU_GITHUB_PROXY"; MIRU_GITHUB_PROXY=$ANSWER; fi
        fi
    fi
fi
if [ "$INTERACTIVE" = true ] && ! access_compatible; then
    migrate_access
fi
if ! access_compatible; then
    fail "Invalid admin access settings. Set MIRU_PASSWORD, or explicitly set MIRU_NO_AUTH=1 to allow unauthenticated access (including LAN) with a warning. MIRU_ALLOW_INSECURE_HTTP=true is optional for authenticated non-loopback HTTP and invalid on loopback. A non-loopback listener cannot use an HTTPS MIRU_ADMIN_ORIGIN. Installed files and service were not changed."
fi
if [ "$MIRU_MODE" = nikki ]; then
    [ "$NIKKI" = true ] || fail "Nikki is not installed"
    [ "$(uci -q get nikki.mixin.mixin_file_content || true)" = 1 ] || fail "Enable Nikki mixin file content first"
fi
valid_port "$MIRU_PORT" || fail "Invalid port"
valid_bind "$MIRU_BIND" || fail "Invalid listen address"
[ -f "$MIRU_CONFIG" ] || fail "Missing config: $MIRU_CONFIG (run with --configure)"
[ -n "$MIRU_RULES_DIR" ] || fail "Invalid MIRU_RULES_DIR"
[ -n "$MIRU_GITHUB_PROXY" ] || fail "Invalid MIRU_GITHUB_PROXY"
if is_explicit MIRU_MIHOMO_API; then
    case "$MIRU_MIHOMO_API" in auto|http://?*|https://?*) ;; *) fail "Invalid MIRU_MIHOMO_API";; esac
fi
printf '\n  %-19s %s\n' 'Mode' "$MIRU_MODE" 'Binary variant' "$VARIANT" 'Config' "$MIRU_CONFIG" 'Rules cache' "$MIRU_RULES_DIR" 'Listen' "$MIRU_BIND:$MIRU_PORT" 'Controller' "$MIRU_MIHOMO_API"
if [ "$MIRU_NO_AUTH" = true ]; then
    if is_loopback_bind "$MIRU_BIND"; then info "Authentication: disabled (loopback only)"; else info "Authentication: disabled (explicit opt-in; network access is unauthenticated)"; fi
elif [ "$MIRU_ALLOW_INSECURE_HTTP" = true ]; then info "Authentication: password (user miru); direct LAN HTTP is unencrypted"
elif case "$MIRU_ADMIN_ORIGIN" in https://*) true;; *) false;; esac; then info "Authentication: password (user miru); HTTPS reverse proxy expected"
elif ! is_loopback_bind "$MIRU_BIND"; then info "Authentication: password (user miru); direct LAN HTTP is unencrypted"
else info "Authentication: password (user miru)"; fi
if [ "$INTERACTIVE" = true ]; then
    choose "Proceed with installation?" 1 "1. Install" "0. Cancel"
    [ "$ANSWER" = 1 ] || exit 0
fi

section "2 / 4  Download and verify"
manifest_digest() {
    # validate_manifest has already rejected duplicate names.
    LC_ALL=C awk -v name="$1" 'substr($0, 67) == name { print substr($0, 1, 64) }' "$STAGE/SHA256SUMS"
}
validate_manifest() {
    LC_ALL=C awk '
        {
            line = $0
            if (length(line) < 67) exit 1
            digest = substr(line, 1, 64)
            if (digest !~ /^[0-9a-f]+$/ || length(digest) != 64) exit 1
            if (substr(line, 65, 2) != "  ") exit 1
            name = substr(line, 67)
            if (name !~ /^[A-Za-z0-9._-]+$/) exit 1
            if (name !~ /^(VERSION|RELEASE-COMMIT|install[.]sh|miru[.]init|miru[.]service|miru-linux-(amd64|arm64|arm|mips|mipsle)(-upx)?)$/) exit 1
            if (seen[name]++) exit 1
        }
        END { if (NR == 0) exit 1 }
    ' "$STAGE/SHA256SUMS" || fail "Release manifest is malformed, duplicated or contains an unexpected entry"
}
verify_asset() {
    digest=$(manifest_digest "$1")
    [ -n "$digest" ] || fail "Release asset unavailable: $1"
    [ -f "$STAGE/$1" ] && [ ! -L "$STAGE/$1" ] || fail "Release asset is not a regular file: $1"
    actual=$(sha256sum "$STAGE/$1") || fail "Cannot hash release asset: $1"
    [ "${actual%% *}" = "$digest" ] || fail "Checksum mismatch: $1"
}
download VERSION "$STAGE/VERSION"
download SHA256SUMS "$STAGE/SHA256SUMS"
validate_manifest
verify_asset VERSION
release_version=$(release_tag false < "$STAGE/VERSION") || fail "Release VERSION is not a canonical release tag"
[ "$release_version" = "$VERSION" ] || fail "Release VERSION does not match selected tag"
[ "$(wc -c < "$STAGE/VERSION")" -eq $(( ${#VERSION} + 1 )) ] || fail "Release VERSION is not canonical"
for file in "$NAME" "$SERVICE_ASSET"; do
    download "$file" "$STAGE/$file"
    verify_asset "$file"
done
chmod 755 "$STAGE/$NAME"
candidate_version=$("$STAGE/$NAME" -version) && [ "$candidate_version" = "$VERSION" ] || fail "Downloaded binary version mismatch or unsupported executable"
ok "Release checksum manifest, version and assets verified"
export MIRU_MODE MIRU_CONFIG MIRU_RULES_DIR MIRU_GITHUB_PROXY MIRU_PORT MIRU_BIND MIRU_MIHOMO_API MIRU_MIHOMO_SECRET MIRU_GITHUB_TOKEN MIRU_PASSWORD MIRU_NO_AUTH MIRU_ALLOW_INSECURE_HTTP MIRU_ADMIN_ORIGIN GOMEMLIMIT
"$STAGE/$NAME" -check-config || fail "Downloaded binary rejected the configuration"
section "3 / 4  Install and start service"
write_var() {
    printf "%s='" "$1"
    printf '%s' "$2" | sed "s/'/'\\\\''/g"
    printf "'\n"
}
for key in $SETTINGS; do
    # No memory limit unless explicitly configured; leave service drop-ins effective.
    [ "$key" != GOMEMLIMIT ] || [ -n "$GOMEMLIMIT" ] || continue
    eval 'value=${'"$key"'}'
    write_var "$key" "$value"
done > "$STAGE/miru.env"
service_cmd() {
    if [ "$INIT" = procd ]; then "$SERVICE" "$@"
    else systemctl "$@" miru.service; fi
}
reload() { [ "$INIT" = procd ] || systemctl daemon-reload; }
running() {
    if [ "$INIT" = procd ]; then [ -x "$SERVICE" ] && service_cmd running >/dev/null 2>&1
    else service_cmd is-active --quiet; fi
}
enabled_state() {
    if [ "$INIT" = procd ]; then
        if [ -x "$SERVICE" ] && service_cmd enabled >/dev/null 2>&1; then printf 'enabled\n'; else printf 'disabled\n'; fi
    else
        state=$(service_cmd is-enabled 2>/dev/null) || :
        case "$state" in
            enabled|enabled-runtime|disabled) printf '%s\n' "$state";;
            ''|not-found) [ ! -e "$SERVICE" ] && printf 'disabled\n';;
            *) return 1;;
        esac
    fi
}
replace_file() {
    # A private sibling directory keeps the final rename on the destination filesystem.
    pending=$(mktemp -d "${2%/*}/.miru-replace.XXXXXX") || return 1
    if cp -p "$1" "$pending/file" && mv -f "$pending/file" "$2"; then
        rmdir "$pending" || return 1
        pending=
    else
        rm -rf "$pending" && pending=
        return 1
    fi
}
restore_file() {
    if [ -f "$1" ]; then replace_file "$1" "$2"; else rm -f "$2"; fi
}
rollback_error() { keep_stage=true; warn "Rollback failed: $*"; }
restore_enablement() {
    case "$was_enabled" in
        disabled) service_cmd disable;;
        enabled) [ "$(enabled_state)" = enabled ] || service_cmd enable;;
        enabled-runtime) service_cmd disable && service_cmd enable --runtime;;
    esac
}
rollback() {
    trap '' HUP INT TERM
    warn "Installation failed; restoring previous Miru state"
    if [ -n "$pending" ]; then rm -rf "$pending" || rollback_error "temporary file cleanup"; pending=; fi
    if [ "$start_attempted" = true ]; then
        service_cmd stop || rollback_error "candidate service stop"
    fi
    # A fresh service must be unregistered before its init file is removed.
    if [ "$enable_attempted" = true ]; then restore_enablement || rollback_error "autostart restore"; fi
    for name in $changed; do
        case "$name" in binary) path=$BIN;; service) path=$SERVICE;; config) path=$CONF;; esac
        restore_file "$STAGE/old-$name" "$path" || rollback_error "$name restore"
    done
    if [ "$created_conf_dir" = true ]; then rmdir "${CONF%/*}" || rollback_error "settings directory cleanup"; fi
    if [ -n "$changed" ]; then reload || rollback_error "service manager reload"; fi
    if [ "$was_running" = true ] && [ "$keep_stage" = false ] && ! running; then
        service_cmd start && running || rollback_error "previous service restart"
    fi
    [ "$(enabled_state)" = "$was_enabled" ] || rollback_error "unexpected autostart state"
    if [ "$keep_stage" = true ]; then warn "Recovery files retained at $STAGE"; fi
    exit 1
}

chmod 755 "$STAGE/$SERVICE_ASSET"
chmod 600 "$STAGE/miru.env"
for pair in "binary:$BIN" "service:$SERVICE" "config:$CONF"; do
    name=${pair%%:*}; path=${pair#*:}
    [ ! -L "$path" ] || fail "Will not replace symbolic link: $path"
    if [ -e "$path" ]; then
        [ -f "$path" ] || fail "Not a regular file: $path"
        cp -p "$path" "$STAGE/old-$name" || fail "Cannot back up $path"
    fi
done
was_enabled=$(enabled_state) || fail "Cannot determine or restore existing Miru autostart state"
was_running=false
if running; then was_running=true; fi
changed= start_attempted=false enable_attempted=false created_conf_dir=false
trap rollback HUP INT TERM
if [ "$was_running" = true ]; then service_cmd stop || rollback; fi
if [ ! -d "${CONF%/*}" ]; then
    created_conf_dir=true
    mkdir -m 700 "${CONF%/*}" || rollback
fi
changed=binary
mv -f "$STAGE/$NAME" "$BIN" || rollback
changed='service binary'
replace_file "$STAGE/$SERVICE_ASSET" "$SERVICE" || rollback
changed='config service binary'
replace_file "$STAGE/miru.env" "$CONF" || rollback
reload || rollback
start_attempted=true
service_cmd start || rollback
ok "Miru service started"
section "4 / 4  Health check and autostart"
HOST=$MIRU_BIND
case "$HOST" in 0.0.0.0) HOST=127.0.0.1;; ::) HOST='[::1]';; *:*) HOST="[$HOST]";; esac
NL='
'
healthy=false
for i in 1 2 3 4 5 6 7 8 9 10; do
    if command -v curl >/dev/null; then
        if response=$(curl -fsS --max-time 2 -w '\n%{http_code}' "http://$HOST:$MIRU_PORT/healthz" 2>/dev/null); then
            code=${response##*"$NL"}
            case "$code" in 2[0-9][0-9]) result=${response%"$NL"*};; *) result=;; esac
            # Command substitution strips the health body's final newline in both paths.
            result=$(printf '%s' "$result")
        else result=; fi
    else result=$(wget -q -T 2 -O - "http://$HOST:$MIRU_PORT/healthz" 2>/dev/null) || result=; fi
    if [ "$result" = "miru $VERSION" ] && running; then
        healthy=true
        break
    fi
    sleep 1
done
[ "$healthy" = true ] || rollback
enable_attempted=true
service_cmd enable && [ "$(enabled_state)" = enabled ] || rollback
trap 'exit 1' HUP INT TERM
ok "Health check passed; autostart enabled"
section "Miru installed"
printf '  %-16s %s\n' 'Version' "$VERSION" 'Mode' "$MIRU_MODE" 'Variant' "$VARIANT" 'Web UI' "http://$HOST:$MIRU_PORT/" 'Settings' "$CONF" 'Binary' "$BIN"
if [ "$INIT" = procd ]; then
    printf '  %-16s %s\n' 'Restart' '/etc/init.d/miru restart' 'Logs' 'logread -e miru'
else
    printf '  %-16s %s\n' 'Restart' 'systemctl restart miru' 'Logs' 'journalctl -u miru -f'
fi
printf '\n'
if [ "$MIRU_NO_AUTH" = true ]; then
    if is_loopback_bind "$MIRU_BIND"; then echo 'WARNING: authentication disabled on loopback; do not expose this listener to a network.'
    else echo 'WARNING: authentication is disabled on a network-reachable listener; anyone who can reach it can change routing.'; fi
fi
if [ "$MIRU_ALLOW_INSECURE_HTTP" = true ]; then echo 'WARNING: direct LAN HTTP is unencrypted; use a TLS proxy or a trusted network.'; fi
