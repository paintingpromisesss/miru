import errno
import hashlib
from http.server import BaseHTTPRequestHandler, HTTPServer
import os
from pathlib import Path
import pty
import select
import shlex
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time


SOURCE = Path(__file__).with_name('install.sh').read_text()
TAG = 'v1.0.1'


def run_pty(argv, env, answers):
    pid, fd = pty.fork()
    if pid == 0:
        os.execve(argv[0], argv, env)
    output = bytearray()
    try:
        os.write(fd, answers.encode())
        deadline = time.monotonic() + 5
        while select.select([fd], [], [], max(0, deadline - time.monotonic()))[0]:
            try:
                data = os.read(fd, 4096)
            except OSError as exc:
                if exc.errno != errno.EIO:
                    raise
                break
            if not data:
                break
            output.extend(data)
        else:
            os.kill(pid, 9)
            raise AssertionError(f'PTY timed out:\n{output.decode(errors="replace")}')
    finally:
        os.close(fd)
        _, status = os.waitpid(pid, 0)
    return os.waitstatus_to_exitcode(status), output.decode().replace('\r', '')


def run_suite(root, shell, busybox):
    root.mkdir()
    etc, assets, bin_dir = (root / name for name in ('etc', 'assets', 'bin'))
    for path in (etc / 'miru', etc / 'init.d', etc / 'nikki', etc / 'mihomo', assets, bin_dir, root / 'usr/bin'):
        path.mkdir(parents=True)
    (etc / 'openwrt_release').touch()
    nikki = etc / 'init.d/nikki'
    nikki.touch(mode=0o700)
    yaml = [etc / 'nikki/mixin.yaml', etc / 'mihomo/config.yaml']
    for path in yaml:
        path.write_bytes(b'rules: []\n')
    for name in ('awk', 'cat', 'cp', 'mktemp', 'rm', 'sed', 'sha256sum', 'wc'):
        (bin_dir / name).symlink_to(busybox or shutil.which(name))
    for name, code in {
        'id': 'printf "0\\n"',
        'uname': 'printf "%s\\n" "$MACHINE"',
        'uci': 'case "$3" in network.lan.ipaddr) echo 192.168.1.1/24;; *) echo 1;; esac',
        'curl': 'printf "%s\\n" "$6" >> "$URLS"; cp "$BUNDLE/${6##*/}" "$8"',
    }.items():
        path = bin_dir / name
        path.write_text('#!/bin/sh\nset -eu\n' + code + '\n')
        path.chmod(0o700)

    source = (SOURCE.replace('/etc/', f'{etc}/').replace('BIN=/usr/bin/miru', f'BIN={root}/usr/bin/miru')
              .replace('$(id -u)', f'$({bin_dir}/id -u)').replace('$(uname -m)', f'$({bin_dir}/uname -m)'))
    setup, remaining = source.split('section "2 / 4  Download and verify"\n', 1)
    prepare = remaining.split('chmod 755 "$STAGE/$NAME"', 1)[0]
    serialize = remaining[remaining.index('write_var() {'):].split('service_cmd() {', 1)[0]
    body = setup + prepare + serialize + 'cp "$STAGE/miru.env" "$RESULT"\n'
    fixture = root / 'installer-prefix.sh'
    fixture.write_text(body)
    locator, result, urls = assets / 'VERSION', root / 'result', root / 'urls'
    names = ['VERSION', 'miru.init', 'miru.service'] + [
        f'miru-linux-{arch}{suffix}' for arch in ('amd64', 'arm64', 'arm', 'mips', 'mipsle')
        for suffix in ('', '-upx')]
    manifest = assets / 'SHA256SUMS'
    for name in names:
        (assets / name).write_text('inert asset: ' + name)
    locator.write_text(TAG + '\n')

    def write_manifest(exclude=None):
        manifest.write_text(''.join(f'{hashlib.sha256((assets / name).read_bytes()).hexdigest()}  {name}\n'
                                    for name in names if name != exclude))

    def set_version(value):
        locator.write_text(value + '\n')
        write_manifest()

    def save(**settings):
        (etc / 'miru/miru.env').write_text(''.join(f'MIRU_{key}={shlex.quote(value)}\n' for key, value in settings.items()))

    env = dict(PATH=str(bin_dir), LC_ALL='C', MACHINE='x86_64', BUNDLE=str(assets),
               RESULT=str(result), URLS=str(urls), MIRU_ASSET_DIR=str(assets),
               MIRU_PASSWORD='fixture')

    def run(expected=None, *, tty=None, args=(), script=None, cancel=False, **overrides):
        result.unlink(missing_ok=True)
        urls.unlink(missing_ok=True)
        argv = shell + [str(script or fixture), *args]
        local_env = env | overrides
        if tty is None:
            proc = subprocess.run(argv, env=local_env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                  stderr=subprocess.STDOUT, text=True, start_new_session=True, timeout=5)
            rc, out = proc.returncode, proc.stdout
        else:
            rc, out = run_pty(argv, local_env, tty)
        if cancel:
            assert rc == 0 and not result.exists(), out
            return out
        if expected is not None:
            assert rc != 0 and expected in out and not result.exists(), out
            return out
        assert rc == 0 and result.exists(), out
        values = dict(shlex.split(line)[0].split('=', 1) for line in result.read_text().splitlines())
        return out, values

    write_manifest()
    config_env = etc / 'miru/miru.env'
    config_env.write_text("GOMEMLIMIT='48MiB'\n")
    assert run()[1].get('GOMEMLIMIT') == '48MiB'
    assert run(GOMEMLIMIT='64MiB')[1].get('GOMEMLIMIT') == '64MiB'
    assert 'GOMEMLIMIT' not in run(GOMEMLIMIT='')[1]
    config_env.unlink()
    for machine, arch in dict(x86_64='amd64', amd64='amd64', aarch64='arm64', arm64='arm64', armv7l='arm',
                              armv8l='arm', mips='mips', mipsel='mipsle', mipsle='mipsle').items():
        for upx, suffix in [('0', ''), ('1', '-upx')]:
            out, _ = run(MACHINE=machine, MIRU_UPX=upx)
            assert f'Fetching miru-linux-{arch}{suffix} ...' in out, (machine, upx, out)
    run('Unsupported architecture', MACHINE='riscv64')
    write_manifest('miru-linux-arm-upx')
    run('Release asset unavailable: miru-linux-arm-upx', MACHINE='armv8l', MIRU_UPX='1')
    write_manifest()
    for version in (TAG, 'v1.0.1-rc.2', 'v1.0.1-01rc.2'):
        set_version(version)
        run(MIRU_VERSION=version, MIRU_ASSET_DIR='')
        assert all(f'/download/{version}/' in url for url in urls.read_text().splitlines())
    set_version(TAG)
    for version in ('', 'v01.0.1', '1.0.1', 'v1.0.1-rc.02', 'v1.0.1-', 'v1.0.1-rc..2',
                    'v1.0.1+local', 'v1.0.1/other', 'v1.0.1\nv1.0.2', 'v1.0.1-' + 'a' * 250):
        run('Invalid release version', MIRU_VERSION=version, MIRU_ASSET_DIR='')
        assert not urls.exists()
    for data in (b'v1.0.1-rc.1\n', b'v1.0.1\n\n', b'v1.0.1\x00\n'):
        locator.write_bytes(data)
        run('Invalid stable release version from latest', MIRU_ASSET_DIR='')
        assert len(urls.read_text().splitlines()) == 1
    set_version(TAG)
    run(MIRU_ASSET_DIR='')
    requested = urls.read_text().splitlines()
    assert requested[0].endswith('/latest/download/VERSION') and all(f'/download/{TAG}/' in url for url in requested[1:])

    # Legacy Nikki path migration retains the port and authenticated LAN settings.
    save(CONFIG=str(etc / 'obsolete.yaml'), RULES_DIR='/obsolete', GITHUB_PROXY='auto', PORT='9342',
         BIND='192.168.1.1', NO_AUTH='0', PASSWORD='legacy', ALLOW_INSECURE_HTTP='1',
         MIHOMO_SECRET='old', GITHUB_TOKEN='retained')
    saved = (etc / 'miru/miru.env').read_bytes()
    out, actual = run()
    assert 'Migrating legacy settings to Nikki' in out and 'Choice [' not in out
    assert actual['MIRU_PORT'] == '9342' and actual['MIRU_MODE'] == 'nikki'
    assert actual['MIRU_NO_AUTH'] == 'false' and actual['MIRU_BIND'] == '192.168.1.1'
    assert actual['MIRU_PASSWORD'] == 'fixture' and actual['MIRU_ALLOW_INSECURE_HTTP'] == 'true'
    assert actual['MIRU_CONFIG'] == str(yaml[0]) and actual['MIRU_RULES_DIR'] == str(etc / 'nikki/run/ruleset')
    assert actual['MIRU_GITHUB_PROXY'] == 'none' and not actual['MIRU_MIHOMO_SECRET']
    assert actual['MIRU_GITHUB_TOKEN'] == 'retained'
    out, actual = run(tty='\n' * 8, MIRU_UPX='true')
    assert 'Web UI port [9342]' in out and 'Proceed with installation?' in out
    assert 'Binary variant\n' not in out and '\n  Authentication\n' not in out
    assert actual['MIRU_PORT'] == '9342' and actual['MIRU_UPX'] == '1' and actual['MIRU_NO_AUTH'] == 'false'
    assert actual['MIRU_ALLOW_INSECURE_HTTP'] == 'true'
    _, actual = run(MIRU_PORT='9343')
    assert actual['MIRU_PORT'] == '9343' and actual['MIRU_MODE'] == 'nikki'
    assert (etc / 'miru/miru.env').read_bytes() == saved

    # Explicit passwordless LAN access remains supported and is preserved on upgrade.
    save(MODE='standalone', CONFIG=str(yaml[1]), PORT='9342', BIND='192.168.1.77', NO_AUTH='1', PASSWORD='')
    out, actual = run(MIRU_PASSWORD='')
    assert 'Authentication: disabled (explicit opt-in' in out, out
    assert actual['MIRU_PORT'] == '9342' and actual['MIRU_BIND'] == '192.168.1.77'
    assert actual['MIRU_NO_AUTH'] == 'true' and not actual['MIRU_PASSWORD']
    out, actual = run(tty='1\n1\n', MIRU_PASSWORD='', MIRU_UPX='0')
    assert 'Access migration' not in out and 'Proceed with installation?' in out, out
    assert actual['MIRU_NO_AUTH'] == 'true' and actual['MIRU_BIND'] == '192.168.1.77'

    # Legacy authenticated LAN settings remain compatible without a new opt-in.
    save(MODE='standalone', CONFIG=str(yaml[1]), PORT='9342', BIND='192.168.1.78',
         NO_AUTH='0', PASSWORD='legacy')
    out, actual = run()
    assert actual['MIRU_BIND'] == '192.168.1.78' and actual['MIRU_PASSWORD'] == 'fixture'
    assert actual['MIRU_NO_AUTH'] == 'false' and actual['MIRU_ALLOW_INSECURE_HTTP'] == 'false'

    # Explicit choices can still migrate to passworded loopback.
    out, actual = run(MIRU_BIND='127.0.0.1', MIRU_ALLOW_INSECURE_HTTP='false')
    assert actual['MIRU_BIND'] == '127.0.0.1' and actual['MIRU_PASSWORD'] == 'fixture'
    assert actual['MIRU_NO_AUTH'] == 'false' and actual['MIRU_ALLOW_INSECURE_HTTP'] == 'false'

    # Incomplete legacy loopback settings require an interactive access choice.
    save(MODE='standalone', CONFIG=str(yaml[1]), PORT='9342', BIND='127.0.0.1',
         NO_AUTH='0', PASSWORD='legacy', ALLOW_INSECURE_HTTP='1')
    incompat = (etc / 'miru/miru.env').read_bytes()
    out = run('Invalid admin access settings', MIRU_ALLOW_INSECURE_HTTP='true')
    assert (etc / 'miru/miru.env').read_bytes() == incompat
    out = run(tty='1\n0\n', cancel=True, MIRU_UPX='0', MIRU_ALLOW_INSECURE_HTTP='true')
    assert 'Access migration' in out and (etc / 'miru/miru.env').read_bytes() == incompat, out
    out, actual = run(tty='1\n1\n1\n1\n', MIRU_UPX='0', MIRU_ALLOW_INSECURE_HTTP='true')
    assert 'Access migration' in out and actual['MIRU_BIND'] == '127.0.0.1' and actual['MIRU_PORT'] == '9342'
    assert actual['MIRU_NO_AUTH'] == 'false' and actual['MIRU_ALLOW_INSECURE_HTTP'] == 'false'
    assert actual['MIRU_PASSWORD'] == 'fixture'

    save(MODE='standalone', CONFIG=str(yaml[1]), PORT='9342', BIND='127.0.0.1', PASSWORD='old',
         GITHUB_TOKEN='old', MIHOMO_SECRET='old', UPX='1')
    explicit = dict(MIRU_MODE='nikki', MIRU_PORT='9343', MIRU_BIND='::1', MIRU_PASSWORD='newpass',
                    MIRU_NO_AUTH='false', MIRU_ALLOW_INSECURE_HTTP='false', MIRU_ADMIN_ORIGIN='',
                    MIRU_CONFIG=str(yaml[0]), MIRU_GITHUB_TOKEN='', MIRU_MIHOMO_SECRET="literal '$HOME' $(no)",
                    MIRU_MIHOMO_API='https://localhost:9090', MIRU_RULES_DIR='/custom rules', MIRU_GITHUB_PROXY='direct', MIRU_UPX='0')
    out, actual = run(tty='\n' * 2, args=('--configure',), **explicit)
    assert 'Proceed with installation?' in out and 'Operating mode' not in out and 'Web UI port' not in out
    assert actual == explicit, actual
    out, actual = run(tty='', args=('--yes', '--configure'), **explicit)
    assert 'Proceed with installation?' not in out and actual == explicit
    unpinned = {k: v for k, v in explicit.items() if k not in ('MIRU_PORT', 'MIRU_MODE')}
    out, actual = run(tty='1\n9344\n\n', args=('--configure',), **unpinned)
    assert 'Operating mode' in out and 'Web UI port [9342]' in out
    assert actual == explicit | {'MIRU_PORT': '9344'}
    run('Invalid port', MIRU_PORT='')
    run('Invalid MIRU_MODE', MIRU_MODE='')
    run('Invalid MIRU_ALLOW_INSECURE_HTTP', MIRU_ALLOW_INSECURE_HTTP='yes')
    _, actual = run(MIRU_BIND='192.168.1.1')
    assert actual['MIRU_BIND'] == '192.168.1.1' and actual['MIRU_PASSWORD'] == 'fixture'
    run('Invalid admin access settings', MIRU_BIND='127.0.0.1', MIRU_ALLOW_INSECURE_HTTP='true')
    run('Invalid admin access settings', MIRU_PASSWORD='')
    assert all(path.read_bytes() == b'rules: []\n' for path in yaml)

    # Verification failures must stop before the fixture serializes or runs a candidate.
    manifest.unlink()
    run('Local asset unavailable: SHA256SUMS')
    write_manifest()
    original_manifest = manifest.read_text()
    manifest.write_text('not a manifest row\n' + original_manifest)
    run('Release manifest is malformed')
    rows = original_manifest.splitlines()
    manifest.write_text('\n'.join(rows + rows[:1]) + '\n')
    run('Release manifest is malformed')
    manifest.write_text(''.join(f'{hashlib.sha256((assets / name).read_bytes()).hexdigest()}  ../{name}\n'
                                for name in names))
    run('Release manifest is malformed')
    write_manifest(exclude='miru.init')
    run('Release asset unavailable: miru.init')
    write_manifest()
    binary = assets / 'miru-linux-amd64'
    original_binary = binary.read_bytes()
    binary.write_bytes(original_binary + b'x')
    run('Checksum mismatch: miru-linux-amd64', MIRU_UPX='0')
    binary.write_bytes(original_binary)
    init = assets / 'miru.init'
    original_init = init.read_bytes()
    init.write_bytes(original_init + b'x')
    run('Checksum mismatch: miru.init')
    init.write_bytes(original_init)
    locator.write_text('v9.9.9\n')
    run('Checksum mismatch: VERSION')
    set_version('v1.0.2')
    run('Release VERSION does not match selected tag', MIRU_VERSION=TAG)
    set_version(TAG)
    run('Local asset directory not found', MIRU_ASSET_DIR=str(root / 'missing'))

    helper = SOURCE.split('wget_with_deadline() {', 1)[1].split('\ndownload() {', 1)[0]
    wget = busybox or shutil.which('wget')
    (bin_dir / 'wget').symlink_to(wget)
    argv = shell + ['-c', 'fail() { echo "$1"; exit 1; }; wget_with_deadline() {' + helper + '\nwget_with_deadline 1 -O "$1" "$2"',
                    'fixture', str(root / 'partial'), 'http://127.0.0.1:1/']
    if not busybox:
        proc = subprocess.run(argv, env=env, text=True, capture_output=True, timeout=3)
        assert proc.returncode != 0 and 'wget with timeout' in proc.stdout
    (bin_dir / 'timeout').symlink_to(busybox or shutil.which('timeout'))
    with socket.create_server(('127.0.0.1', 0)) as listener:
        accepted, release = threading.Event(), threading.Event()

        def stall():
            with listener.accept()[0] as connection:
                if connection.recv(1024):
                    accepted.set()
                    release.wait(5)

        thread = threading.Thread(target=stall, daemon=True)
        thread.start()
        argv[-1] = f'http://127.0.0.1:{listener.getsockname()[1]}/'
        start = time.monotonic()
        try:
            proc = subprocess.run(argv, env=env, capture_output=True, timeout=4)
            elapsed = time.monotonic() - start
            assert accepted.is_set() and proc.returncode != 0 and 0.8 <= elapsed < 3, (proc, elapsed)
        finally:
            release.set()
            thread.join(timeout=1)
    print(f'{" ".join(shell)}: installer selection, PTY/settings and loopback stall passed ({elapsed:.2f}s)')


def test_activation(root, shell, init):
    root.mkdir()
    etc, usr, assets, tools = (root / name for name in ('etc', 'usr/bin', 'assets', 'tools'))
    service = etc / ('init.d/miru' if init == 'procd' else 'systemd/system/miru.service')
    settings = etc / 'miru/miru.env'
    installed = usr / 'miru'
    yaml = etc / 'mihomo/config.yaml'
    for path in (usr, assets, tools, yaml.parent, service.parent, root / 'run/systemd/system'):
        path.mkdir(parents=True)
    yaml.write_text('rules: []\n')
    if init == 'procd':
        (etc / 'openwrt_release').touch()

    def executable(path, body):
        path.write_text('#!/bin/sh\nset -eu\n' + body + '\n')
        path.chmod(0o755)

    executable(assets / 'miru-linux-amd64', '''
case "$0" in "$EXEC_DIR"/.miru-install.*/miru-linux-amd64) ;; *) exit 91;; esac
[ "$(stat -c '%a:%d' "${0%/*}")" = "700:$(stat -c '%d' "$EXEC_DIR")" ] || exit 92
printf '%s\\n' "$1" >> "$STATE/preflight"
case "$1" in
    -version) if [ "$FAULT" = version ]; then echo v0.0.1; else echo "$TAG"; fi;;
    -check-config) [ ! -e "$MIRU_RULES_DIR" ] && [ "$FAULT" != config ]; done_check=$?; exit "$done_check";;
esac
'''.replace(' && [ "$FAULT" != config ]; done_check=$?; exit "$done_check"', ' && [ "$FAULT" != config ]'))
    commands = tools / 'service'
    executable(commands, '''
verb=$1
printf '%s\\n' "$verb" >> "$STATE/commands"
case "$verb" in
    is-enabled) cat "$STATE/enabled";;
    enabled) [ "$(cat "$STATE/enabled")" = enabled ];;
    is-active|running) [ -f "$STATE/active" ];;
    daemon-reload) :;;
    stop) rm -f "$STATE/active"; [ "$FAULT" != stop-failed ];;
    start) touch "$STATE/active"; if [ "$FAULT" = start ] && grep -q 'EXEC_DIR' "$INSTALLED"; then exit 1; fi;;
    enable)
        if [ "${2:-}" = --runtime ]; then echo enabled-runtime; else echo enabled; fi > "$STATE/enabled"
        [ "$FAULT" != enable ] || [ "${2:-}" = --runtime ];;
    disable) echo disabled > "$STATE/enabled";;
    *) exit 90;;
esac
''')
    (tools / 'systemctl').symlink_to(commands)
    executable(tools / 'id', 'printf "0\\n"')
    executable(tools / 'mv', '''
if [ "$FAULT" = restore ] && [ "$3" = "$INSTALLED" ] && grep -q '^old binary$' "$2"; then exit 94; fi
exec /bin/mv "$@"
''')
    asset = assets / ('miru.init' if init == 'procd' else 'miru.service')
    executable(asset, 'exec "$HOOK" "$@"')
    (assets / 'VERSION').write_text(TAG + '\n')
    manifest = assets / 'SHA256SUMS'
    manifest.write_text(''.join(
        f'{hashlib.sha256(p.read_bytes()).hexdigest()}  {p.name}\n'
        for p in (assets / 'VERSION', asset, assets / 'miru-linux-amd64')))

    source = (SOURCE.replace('/etc/', f'{etc}/').replace('/run/systemd/system', f'{root}/run/systemd/system')
              .replace('BIN=/usr/bin/miru', f'BIN={installed}').replace('mv -f ', f'{tools}/mv -f ')
              .replace('$(id -u)', f'$({tools}/id -u)').replace('    sleep 1\n', '    :\n'))
    fixture = root / 'installer.sh'
    fixture.write_text(source)
    current = {}

    class Health(BaseHTTPRequestHandler):
        def do_GET(self):
            fault, state = current['fault'], current['state']
            assert self.path == '/healthz'
            status = {'health': 503, 'redirect': 302}.get(fault, 200) if (state / 'active').exists() else 503
            self.send_response(status)
            self.end_headers()
            self.wfile.write(b'miru v0.0.1\n' if fault in ('wrong-health', 'restore') else f'miru {TAG}\n'.encode())

        def log_message(self, *args):
            pass

    def snapshot(paths):
        return {p: (p.read_bytes(), p.stat().st_mode) for p in paths if p.exists()}

    with HTTPServer(('127.0.0.1', 0), Health) as http:
        worker = threading.Thread(target=http.serve_forever, daemon=True)
        worker.start()
        try:
            cases = [('fresh', False, 'disabled'), ('upgrade', True, 'enabled'), ('version', True, 'enabled'),
                     ('config', True, 'enabled'), ('start', True, 'disabled'),
                     ('start', False, 'fresh'),
                     ('health', True, 'enabled'), ('wrong-health', False, 'enabled'), ('redirect', False, 'disabled'),
                     ('enable', False, 'fresh'), ('enable', True, 'disabled'), ('restore', True, 'enabled'),
                     ('stop-failed', True, 'enabled'), ('legacy', True, 'enabled')]
            if init == 'systemd':
                cases.append(('enable', False, 'enabled-runtime'))
            for index, (fault, active, enabled) in enumerate(cases):
                state = root / f'case-{index}'
                state.mkdir()
                current.update(fault=fault, state=state)
                for path in (installed, settings, service):
                    path.unlink(missing_ok=True)
                fresh = fault == 'fresh' or enabled == 'fresh'
                if fresh:
                    if settings.parent.exists():
                        settings.parent.rmdir()
                else:
                    settings.parent.mkdir(exist_ok=True, mode=0o700)
                    installed.write_text('old binary\n')
                    installed.chmod(0o711)
                    settings.write_text('MIRU_MODE=standalone\nMIRU_PORT=8031\n')
                    if fault == 'legacy':
                        settings.write_text('MIRU_MODE=standalone\nMIRU_PORT=8031\n'
                                            'MIRU_BIND=127.0.0.1\nMIRU_NO_AUTH=1\n')
                    settings.chmod(0o640)
                    executable(service, 'exec "$HOOK" "$@" # old')
                    service.chmod(0o750)
                (state / 'enabled').write_text((enabled if enabled != 'fresh' else 'disabled') + '\n')
                if active:
                    (state / 'active').touch()
                before = snapshot((installed, settings, service, yaml))
                rules = state / 'rules'
                env = dict(PATH=f'{tools}:/usr/bin:/bin', MIRU_ASSET_DIR=str(assets), MIRU_VERSION=TAG,
                           MIRU_PORT=str(http.server_port), MIRU_RULES_DIR=str(rules), STATE=str(state),
                           FAULT=fault, INSTALLED=str(installed), EXEC_DIR=str(usr), TAG=TAG, HOOK=str(commands),
                           MIRU_PASSWORD='' if fault == 'legacy' else 'fixture')
                proc = subprocess.run(shell + [str(fixture), '--yes'], env=env, start_new_session=True,
                                      capture_output=True, text=True, timeout=8)
                out = proc.stdout + proc.stderr
                assert not rules.exists() and snapshot((yaml,)) == {yaml: before[yaml]}, (fault, out)
                stages = list(usr.glob('.miru-install.*'))
                assert not list(root.rglob('.miru-replace.*')), (fault, out)
                if fault in ('fresh', 'upgrade', 'legacy'):
                    assert proc.returncode == 0 and not stages and 'Health check passed' in out, out
                    assert (state / 'active').exists() and (state / 'enabled').read_text() == 'enabled\n'
                    assert installed.read_bytes() == (assets / 'miru-linux-amd64').read_bytes()
                    saved_settings = settings.read_text()
                    assert f"MIRU_PORT='{env['MIRU_PORT']}'" in saved_settings, out
                    assert "MIRU_ALLOW_INSECURE_HTTP='false'" in saved_settings, out
                    if fault == 'legacy':
                        assert "MIRU_NO_AUTH='true'" in saved_settings, out
                        assert "MIRU_BIND='127.0.0.1'" in saved_settings, out
                        assert 'WARNING: authentication disabled on loopback' in out, out
                elif fault == 'restore':
                    assert proc.returncode and len(stages) == 1 and 'Rollback failed: binary restore' in out, out
                    assert (stages[0] / 'old-binary').read_bytes() == before[installed][0]
                    assert (stages[0] / 'old-config').read_bytes() == before[settings][0]
                    assert stages[0].stat().st_mode & 0o777 == 0o700 and not (state / 'active').exists()
                    shutil.rmtree(stages[0])
                else:
                    assert proc.returncode and not stages and 'Rollback failed' not in out, (fault, out)
                    assert snapshot((installed, settings, service, yaml)) == before, (fault, out)
                    assert (state / 'active').exists() == active, (fault, out)
                    assert (state / 'enabled').read_text().strip() == ('disabled' if fresh else enabled), (fault, out)
                    assert not fresh or not settings.parent.exists(), (fault, out)
                    if fault in ('version', 'config'):
                        assert not (state / 'commands').exists() and 'section 3' not in out, out
                steps = ['-version'] if fault == 'version' else ['-version', '-check-config']
                assert (state / 'preflight').read_text().splitlines() == steps, (fault, out)
        finally:
            http.shutdown()
            worker.join()
    print(f'{" ".join(shell)}: {init} activation and rollback fixtures passed ({len(cases)} cases)')


if __name__ == '__main__':
    busybox = shutil.which(sys.argv[1] if len(sys.argv) > 1 else 'busybox')
    if not busybox:
        sys.exit('Usage: python3 scripts/test_installer.py [path-to-busybox]')
    with tempfile.TemporaryDirectory(prefix='miru-installer-') as temp:
        run_suite(Path(temp) / 'posix', ['/bin/sh'], None)
        run_suite(Path(temp) / 'busybox', [busybox, 'ash'], busybox)
        for name, shell in [('posix', ['/bin/sh']), ('busybox', [busybox, 'ash'])]:
            for init in ('systemd', 'procd'):
                test_activation(Path(temp) / f'{name}-{init}', shell, init)
