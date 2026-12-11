#!/usr/bin/env python3
"""Focused checks for deterministic release bundle assembly."""

import hashlib
import importlib.util
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent.parent
SCRIPT = ROOT / 'scripts' / 'assemble_bundle.py'
ARCHES = ('amd64', 'arm64', 'arm', 'mips', 'mipsle')
BASE = ('VERSION', 'RELEASE-COMMIT', 'install.sh', 'miru.init', 'miru.service')
COMMIT = '0123456789abcdef0123456789abcdef01234567'
VERSION = 'v1.2.3-rc.1'


def run(argv, *, env=None, ok=True):
    result = subprocess.run(argv, env=env, stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, text=True, check=False)
    if ok and result.returncode != 0:
        raise AssertionError(result.stdout + result.stderr)
    if not ok and result.returncode == 0:
        raise AssertionError(f'command unexpectedly passed: {argv}')
    return result


def make_binaries(directory):
    directory.mkdir(parents=True)
    for arch in ARCHES:
        (directory / f'miru-linux-{arch}').write_bytes(f'standard {arch}\n'.encode())


def assemble(bin_dir, out, version_file, *extra, env=None):
    return run([sys.executable, str(SCRIPT), '--bin-dir', str(bin_dir),
                '--out', str(out), '--version', str(version_file),
                '--commit', COMMIT, *extra], env=env)


def manifest(out):
    entries = {}
    rows = (out / 'SHA256SUMS').read_text().splitlines()
    for row in rows:
        digest, name = re.fullmatch(r'([0-9a-f]{64})  ([A-Za-z0-9._-]+)', row).groups()
        assert name not in entries, f'duplicate manifest row: {name}'
        entries[name] = digest
    assert [row.split('  ', 1)[1] for row in rows] == sorted(entries), 'manifest is not sorted'
    return entries


def check_bundle(out, expected):
    entries = manifest(out)
    assert set(entries) == expected, sorted(set(entries) ^ expected)
    assert {path.name for path in out.iterdir()} == expected | {'SHA256SUMS'}
    for name, digest in entries.items():
        assert hashlib.sha256((out / name).read_bytes()).hexdigest() == digest, name
    assert (out / 'VERSION').read_text() == VERSION + '\n'
    assert (out / 'RELEASE-COMMIT').read_text() == COMMIT + '\n'
    for name in ('install.sh', 'miru.init', 'miru.service'):
        assert (out / name).read_bytes() == (ROOT / 'scripts' / name).read_bytes(), name


def find_tool(env_name, name):
    return os.environ.get(env_name) or shutil.which(name)


def deterministic_test(root):
    bin_dir = root / 'bin'
    make_binaries(bin_dir)
    version_file = root / 'VERSION'
    version_file.write_text(VERSION + '\n')
    first, second = root / 'first', root / 'second'
    result = assemble(bin_dir, first, version_file, '--no-upx')
    assemble(bin_dir, second, version_file, '--no-upx')
    expected = set(BASE) | {f'miru-linux-{arch}' for arch in ARCHES}
    check_bundle(first, expected)
    check_bundle(second, expected)
    assert not any(name.endswith('-upx') for name in expected)
    assert (first / 'SHA256SUMS').read_bytes() == (second / 'SHA256SUMS').read_bytes()
    for name in expected:
        assert (first / name).read_bytes() == (second / name).read_bytes(), name
    assert 'without -upx variants' in result.stdout

    protected = root / 'protected'
    protected.mkdir()
    (protected / 'keep').write_text('do not delete\n')
    failed = run([sys.executable, str(SCRIPT), '--bin-dir', str(bin_dir),
                  '--out', str(protected), '--version', str(version_file),
                  '--commit', COMMIT, '--no-upx'], ok=False)
    assert 'must be absent or empty' in failed.stderr
    assert (protected / 'keep').read_text() == 'do not delete\n'
    print('bundle assembly: deterministic membership, manifest and clean output passed')


def verification_test(root):
    bin_dir = root / 'bin'
    make_binaries(bin_dir)
    version_file = root / 'VERSION'
    version_file.write_text(VERSION + '\n')
    valid = root / 'valid'
    assemble(bin_dir, valid, version_file, '--no-upx')
    expected = set(BASE) | {f'miru-linux-{arch}' for arch in ARCHES}

    spec = importlib.util.spec_from_file_location('assemble_bundle', SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)

    def expect_error(case, message):
        try:
            module.verify_manifest(case, expected)
        except module.BundleError as error:
            assert message in str(error), (case, error)
        else:
            raise AssertionError(f'verification unexpectedly passed: {case}')

    module.verify_manifest(valid, expected)

    case = root / 'changed-binary'
    shutil.copytree(valid, case)
    (case / 'miru-linux-amd64').write_bytes(b'changed\n')
    expect_error(case, 'digest mismatch')

    case = root / 'extra-file'
    shutil.copytree(valid, case)
    (case / 'extra').write_text('not in manifest\n')
    expect_error(case, 'membership mismatch')

    case = root / 'missing-row'
    shutil.copytree(valid, case)
    rows = (case / 'SHA256SUMS').read_text().splitlines()
    (case / 'SHA256SUMS').write_text('\n'.join(rows[:-1]) + '\n')
    expect_error(case, 'missing manifest entries')

    case = root / 'duplicate-row'
    shutil.copytree(valid, case)
    rows = (case / 'SHA256SUMS').read_text().splitlines()
    (case / 'SHA256SUMS').write_text('\n'.join(rows + rows[:1]) + '\n')
    expect_error(case, 'duplicate manifest entry')

    case = root / 'malformed-row'
    shutil.copytree(valid, case)
    rows = (case / 'SHA256SUMS').read_text().splitlines()
    (case / 'SHA256SUMS').write_text('not a checksum row\n' + '\n'.join(rows[1:]) + '\n')
    expect_error(case, 'malformed manifest row')
    print('bundle verification: changed, extra, duplicate, missing and malformed entries rejected')


def fake_upx(root):
    path = root / 'fake-upx'
    path.write_text('''#!/bin/sh
set -eu
mode=${FAKE_UPX_MODE:?}
target=
for arg do target=$arg; done
if [ "$1" = "-t" ]; then
    case "$mode:$target" in test:*arm64-upx) echo "testing $target failed" >&2; exit 1;; esac
    echo "testing $target [OK]"
    exit 0
fi
case "$mode:$target" in compress:*mips-upx) echo "compression failed" >&2; exit 1;; esac
printf 'fake-upx' >> "$target"
''')
    path.chmod(0o755)
    return path


def upx_failure_test(root):
    bin_dir = root / 'bin'
    make_binaries(bin_dir)
    version_file = root / 'VERSION'
    version_file.write_text(VERSION + '\n')
    upx = fake_upx(root)
    expected = set(BASE) | {f'miru-linux-{arch}' for arch in ARCHES}

    out = root / 'compress-failure'
    result = assemble(bin_dir, out, version_file, '--upx', str(upx),
                      env=os.environ | {'FAKE_UPX_MODE': 'compress'})
    assert 'omitted: miru-linux-mips-upx (compression failed)' in result.stderr
    assert not (out / 'miru-linux-mips-upx').exists()
    check_bundle(out, expected | {f'miru-linux-{arch}-upx' for arch in ARCHES if arch != 'mips'})

    out = root / 'test-failure'
    result = assemble(bin_dir, out, version_file, '--upx', str(upx),
                      env=os.environ | {'FAKE_UPX_MODE': 'test'})
    assert 'omitted: miru-linux-arm64-upx (upx -t failed)' in result.stderr
    assert not (out / 'miru-linux-arm64-upx').exists()
    check_bundle(out, expected | {f'miru-linux-{arch}-upx' for arch in ARCHES if arch != 'arm64'})
    print('bundle assembly: UPX compression and -t failures are omitted and reported')


def build_fixtures(root, go):
    root.mkdir(parents=True)
    source = root / 'main.go'
    source.write_text('package main\nfunc main() {}\n')
    bin_dir = root / 'bin'
    bin_dir.mkdir()
    for arch in ARCHES:
        env = os.environ | {'CGO_ENABLED': '0', 'GOOS': 'linux', 'GOARCH': arch,
                            'GOARM': '7', 'GOMIPS': 'softfloat', 'GO111MODULE': 'off'}
        run([go, 'build', '-trimpath', '-ldflags=-s -w -buildid=',
             '-o', str(bin_dir / f'miru-linux-{arch}'), str(source)], env=env)
    return bin_dir


def real_upx_test(root):
    upx = find_tool('MIRU_TEST_UPX', 'upx')
    go = find_tool('MIRU_TEST_GO', 'go')
    if go is None and Path('/usr/local/go/bin/go').exists():
        go = '/usr/local/go/bin/go'
    if upx is None or go is None:
        print('SKIP real upx: provision UPX and Go to test compressed release variants')
        return
    bin_dir = build_fixtures(root, go)
    version_file = root / 'VERSION'
    version_file.write_text(VERSION + '\n')
    out = root / 'bundle'
    result = assemble(bin_dir, out, version_file, '--upx', upx)
    expected = set(BASE) | {f'miru-linux-{arch}{suffix}' for arch in ARCHES
                            for suffix in ('', '-upx')}
    check_bundle(out, expected)
    for arch in ARCHES:
        name = f'miru-linux-{arch}-upx'
        run([upx, '-t', str(out / name)])
        assert (out / name).stat().st_size < (out / f'miru-linux-{arch}').stat().st_size
    assert 'with -upx variants' in result.stdout
    print(f'bundle assembly: real upx -t passed for {len(ARCHES)} retained variants ({upx})')


if __name__ == '__main__':
    with tempfile.TemporaryDirectory(prefix='miru-bundle-') as temp:
        root = Path(temp)
        deterministic_test(root / 'deterministic')
        verification_test(root / 'verification')
        upx_failure_test(root / 'upx')
        real_upx_test(root / 'real-upx')
