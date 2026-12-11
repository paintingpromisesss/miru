#!/usr/bin/env python3
"""Assemble a deterministic Miru release bundle and SHA256SUMS."""

import argparse
import hashlib
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent.parent
SCRIPTS = ROOT / 'scripts'
ARCHES = ('amd64', 'arm64', 'arm', 'mips', 'mipsle')
VERSION_RE = re.compile(
    r'^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'
    r'(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$'
)
COMMIT_RE = re.compile(r'^[0-9a-f]{40}(?:[0-9a-f]{24})?$')


class BundleError(Exception):
    pass


def read_version(path):
    value = path.read_text().removesuffix('\n')
    match = VERSION_RE.fullmatch(value)
    if not match or (match.group(4) and any(
            re.fullmatch(r'0[0-9]+', part) for part in match.group(4).split('.'))):
        raise BundleError('VERSION must be a v-prefixed SemVer tag without build metadata')
    return value


def read_commit(value):
    commit = value.strip()
    if not COMMIT_RE.fullmatch(commit):
        raise BundleError('release commit must be 40 or 64 lowercase hexadecimal characters')
    return commit


def copy_asset(source, destination, mode):
    if source.is_symlink() or not source.is_file():
        raise BundleError(f'not a regular file: {source}')
    shutil.copyfile(source, destination)
    destination.chmod(mode)


def run_upx(argv):
    return subprocess.run(argv, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                          text=True, check=False)


def split_report(output):
    lines = output.strip().splitlines()
    return f' ({lines[-1]})' if lines else ''


def stage_upx(upx, base, target, name, report):
    shutil.copyfile(base, target)
    target.chmod(0o755)
    result = run_upx([upx, '--best', '--lzma', '-q', str(target)])
    if result.returncode != 0:
        target.unlink(missing_ok=True)
        report(f'omitted: {name} (compression failed){split_report(result.stdout)}')
        return False
    result = run_upx([upx, '-t', str(target)])
    if result.returncode != 0:
        target.unlink(missing_ok=True)
        report(f'omitted: {name} (upx -t failed){split_report(result.stdout)}')
        return False
    return True


def assemble(bin_dir, out_dir, version, commit, upx=None, report=None):
    if report is None:
        report = lambda message: print(message, file=sys.stderr)
    if not bin_dir.is_dir():
        raise BundleError(f'binary directory not found: {bin_dir}')
    if out_dir.exists() and (not out_dir.is_dir() or any(out_dir.iterdir())):
        raise BundleError(f'output directory must be absent or empty: {out_dir}')

    payloads = {}
    for arch in ARCHES:
        name = f'miru-linux-{arch}'
        source = bin_dir / name
        if source.is_symlink() or not source.is_file():
            raise BundleError(f'missing binary: {source}')
        payloads[name] = (source, 0o755)
    for name in ('install.sh', 'miru.init', 'miru.service'):
        source = SCRIPTS / name
        if source.is_symlink() or not source.is_file():
            raise BundleError(f'missing installer asset: {source}')
        payloads[name] = (source, 0o644)

    out_dir.mkdir(parents=True, exist_ok=True)
    for name, (source, mode) in payloads.items():
        copy_asset(source, out_dir / name, mode)
    (out_dir / 'VERSION').write_text(version + '\n')
    (out_dir / 'RELEASE-COMMIT').write_text(commit + '\n')
    payloads['VERSION'] = (out_dir / 'VERSION', 0o644)
    payloads['RELEASE-COMMIT'] = (out_dir / 'RELEASE-COMMIT', 0o644)

    for arch in ARCHES:
        name = f'miru-linux-{arch}-upx'
        if upx is None:
            continue
        if stage_upx(upx, out_dir / f'miru-linux-{arch}', out_dir / name, name, report):
            payloads[name] = (out_dir / name, 0o755)
    if upx is None:
        report('omitted: all -upx variants (upx unavailable or disabled)')

    entries = []
    for name in sorted(payloads):
        digest = hashlib.sha256(payloads[name][0].read_bytes()).hexdigest()
        entries.append(f'{digest}  {name}\n')
    manifest = out_dir / 'SHA256SUMS'
    with tempfile.NamedTemporaryFile('w', dir=out_dir, prefix='.SHA256SUMS.',
                                     delete=False) as handle:
        handle.write(''.join(entries))
        temporary = handle.name
    os.replace(temporary, manifest)
    verify_manifest(out_dir, set(payloads))
    return len(payloads), any(name.endswith('-upx') for name in payloads)


def verify_manifest(out_dir, expected):
    manifest = out_dir / 'SHA256SUMS'
    actual = {path.name for path in out_dir.iterdir() if path.name != 'SHA256SUMS'}
    if actual != expected:
        raise BundleError(f'bundle membership mismatch: {sorted(actual ^ expected)}')
    entries = {}
    for line in manifest.read_text().splitlines():
        match = re.fullmatch(r'([0-9a-f]{64})  ([A-Za-z0-9._-]+)', line)
        if not match:
            raise BundleError(f'malformed manifest row: {line!r}')
        digest, name = match.groups()
        if name in entries:
            raise BundleError(f'duplicate manifest entry: {name}')
        if name not in expected:
            raise BundleError(f'unexpected manifest entry: {name}')
        path = out_dir / name
        if path.is_symlink() or not path.is_file():
            raise BundleError(f'manifest entry is not a regular file: {name}')
        if hashlib.sha256(path.read_bytes()).hexdigest() != digest:
            raise BundleError(f'digest mismatch: {name}')
        entries[name] = digest
    missing = sorted(expected - entries.keys())
    if missing:
        raise BundleError(f'missing manifest entries: {", ".join(missing)}')
    if len(entries) != len(expected):
        raise BundleError('manifest membership mismatch')


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--bin-dir', required=True, type=Path,
                        help='directory containing miru-linux-<arch> binaries')
    parser.add_argument('--out', required=True, type=Path,
                        help='absent or empty output directory')
    parser.add_argument('--version', type=Path, default=ROOT / 'VERSION',
                        help='VERSION file (default: repository VERSION)')
    parser.add_argument('--commit', help='release source commit (default: git HEAD)')
    parser.add_argument('--upx', help='upx executable (default: found on PATH)')
    parser.add_argument('--no-upx', action='store_true', help='omit all -upx variants')
    args = parser.parse_args(argv)

    try:
        version = read_version(args.version)
        commit = read_commit(args.commit if args.commit is not None else
                             subprocess.check_output(['git', 'rev-parse', 'HEAD'], text=True))
        if args.no_upx:
            upx = None
        elif args.upx:
            upx = shutil.which(args.upx)
            if upx is None:
                raise BundleError(f'upx executable not found: {args.upx}')
        else:
            upx = shutil.which('upx')
        count, compressed = assemble(args.bin_dir, args.out, version, commit, upx)
    except (BundleError, OSError, subprocess.CalledProcessError) as error:
        print(f'assemble-bundle: {error}', file=sys.stderr)
        return 1
    print(f'assemble-bundle: {count} payloads in {args.out}'
          f' ({"with" if compressed else "without"} -upx variants)')
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
