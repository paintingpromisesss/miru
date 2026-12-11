#!/usr/bin/env python3
"""Verify a release candidate and publish it without rewriting history.

Publication is the only operation that mutates a release. It is split from
candidate verification so tests can drive the plan against a local
FakePublisher and never contact GitHub.
"""

import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parent))
import assemble_bundle

ARCHES = assemble_bundle.ARCHES
REQUIRED = {'VERSION', 'RELEASE-COMMIT', 'install.sh', 'miru.init', 'miru.service'} | {
    f'miru-linux-{arch}' for arch in ARCHES}
ALLOWED = REQUIRED | {f'miru-linux-{arch}-upx' for arch in ARCHES}
MANIFEST_RE = re.compile(r'([0-9a-f]{64})  ([A-Za-z0-9._-]+)')


class PublishError(Exception):
    pass


def sha256_file(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def validate_tag(tag):
    match = assemble_bundle.VERSION_RE.fullmatch(tag or '')
    if not match or (match.group(4) and any(
            re.fullmatch(r'0[0-9]+', part) for part in match.group(4).split('.'))):
        raise PublishError('release tag must be a v-prefixed SemVer tag without build metadata')
    return tag


def manifest_names(manifest):
    names = set()
    for line in manifest.read_text().splitlines():
        match = MANIFEST_RE.fullmatch(line)
        if match is None:
            raise PublishError(f'malformed manifest row: {line!r}')
        name = match.group(2)
        if name in names:
            raise PublishError(f'duplicate manifest entry: {name}')
        if name not in ALLOWED:
            raise PublishError(f'unexpected manifest entry: {name}')
        names.add(name)
    missing = sorted(REQUIRED - names)
    if missing:
        raise PublishError(f'missing manifest entries: {", ".join(missing)}')
    return names


def validate_evidence(evidence, tag, commit, manifest_digest):
    if not isinstance(evidence, dict):
        raise PublishError('release evidence is missing')
    if evidence.get('tag') != tag:
        raise PublishError('release evidence is bound to a different tag')
    if evidence.get('commit') != commit:
        raise PublishError('release evidence is bound to a different commit')
    if evidence.get('manifest_sha256') != manifest_digest:
        raise PublishError('release evidence is bound to a different manifest')
    if evidence.get('approved') is not True or not isinstance(evidence.get('approval'), str) \
            or not evidence['approval'].strip():
        raise PublishError('release evidence has no recorded approval')
    if evidence.get('fixture') is True:
        raise PublishError('fixture evidence cannot authorize publication')
    platforms = evidence.get('platforms')
    if not isinstance(platforms, dict):
        raise PublishError('platform evidence is missing')
    for name in ('systemd', 'openwrt'):
        state = platforms.get(name)
        if not isinstance(state, dict) or state.get('status') != 'passed':
            raise PublishError(f'{name} platform evidence is missing')
    openwrt = platforms['openwrt']
    if openwrt.get('kind') not in ('device', 'booted-image'):
        raise PublishError('OpenWrt evidence must come from a device or booted image')
    for field in ('image', 'architecture'):
        if not isinstance(openwrt.get(field), str) or not openwrt[field].strip():
            raise PublishError(f'OpenWrt evidence is missing its {field}')


class Candidate:
    def __init__(self, tag, commit, bundle, digests):
        self.tag = tag
        self.commit = commit
        self.bundle = bundle
        self.digests = digests
        self.paths = {name: bundle / name for name in digests}


def verify_candidate(bundle, tag, commit, evidence_path):
    if not bundle.is_dir():
        raise PublishError(f'bundle directory not found: {bundle}')
    validate_tag(tag)
    commit = assemble_bundle.read_commit(commit)
    version_path = bundle / 'VERSION'
    if not version_path.is_file():
        raise PublishError('bundle VERSION is missing')
    if assemble_bundle.read_version(version_path) != tag:
        raise PublishError('bundle VERSION does not match the release tag')
    commit_path = bundle / 'RELEASE-COMMIT'
    if not commit_path.is_file():
        raise PublishError('bundle RELEASE-COMMIT is missing')
    if assemble_bundle.read_commit(commit_path.read_text()) != commit:
        raise PublishError('bundle RELEASE-COMMIT does not match the release commit')
    manifest = bundle / 'SHA256SUMS'
    if not manifest.is_file():
        raise PublishError('bundle SHA256SUMS is missing')
    names = manifest_names(manifest)
    try:
        assemble_bundle.verify_manifest(bundle, names)
    except assemble_bundle.BundleError as error:
        raise PublishError(str(error)) from error
    manifest_digest = sha256_file(manifest)
    try:
        evidence = json.loads(evidence_path.read_text())
    except (OSError, ValueError) as error:
        raise PublishError('release evidence is missing or unreadable') from error
    validate_evidence(evidence, tag, commit, manifest_digest)
    digests = {name: sha256_file(bundle / name) for name in names}
    return Candidate(tag, commit, bundle, digests)


def classify(tag):
    return 'prerelease' if '-' in tag else 'stable'


def check_public(state, candidate, prerelease, latest_tag):
    if set(state['assets']) != set(candidate.digests):
        raise PublishError('public release assets differ from the accepted bundle')
    for name, digest in candidate.digests.items():
        if state['assets'][name] != digest:
            raise PublishError(f'public release asset differs from the accepted bundle: {name}')
    if bool(state.get('prerelease')) != prerelease:
        raise PublishError('public release classification differs from the accepted tag')
    if not prerelease and latest_tag == candidate.tag and not state.get('latest'):
        raise PublishError('public release is not marked latest')


def publish(candidate, publisher):
    tag, commit = candidate.tag, candidate.commit
    prerelease = classify(tag) == 'prerelease'
    existing = publisher.tag_commit(tag)
    if existing is None:
        publisher.create_tag(tag, commit)
    elif existing != commit:
        raise PublishError(f'tag {tag} already points at a different commit')
    state = publisher.release_state(tag)
    if state is None:
        publisher.create_draft(tag, commit)
        state = publisher.release_state(tag)
    if not state['draft']:
        check_public(state, candidate, prerelease, publisher.latest_tag())
        return 'unchanged'
    extra = set(state['assets']) - set(candidate.digests)
    if extra:
        raise PublishError(f'draft release has unexpected assets: {", ".join(sorted(extra))}')
    for name, digest in candidate.digests.items():
        if name in state['assets'] and state['assets'][name] != digest:
            raise PublishError(f'draft asset conflicts with the accepted bundle: {name}')
    for name in sorted(candidate.digests):
        if name not in state['assets']:
            publisher.upload(tag, candidate.paths[name])
    state = publisher.release_state(tag)
    if set(state['assets']) != set(candidate.digests):
        raise PublishError('stored draft assets differ from the accepted bundle')
    for name, digest in candidate.digests.items():
        if state['assets'][name] != digest:
            raise PublishError(f'stored draft asset differs from the accepted bundle: {name}')
    publisher.publish(tag, prerelease=prerelease, latest=not prerelease)
    return 'published'


class FakePublisher:
    """Local publisher for tests. It never contacts GitHub and cannot delete."""

    def __init__(self, tags=None, releases=None, latest=None):
        self.tags = dict(tags or {})
        self.releases = {tag: dict(state, assets=dict(state.get('assets', {})))
                         for tag, state in (releases or {}).items()}
        self.latest = latest
        self.calls = []

    def tag_commit(self, tag):
        return self.tags.get(tag)

    def create_tag(self, tag, commit):
        if tag in self.tags:
            raise AssertionError(f'tag already exists: {tag}')
        self.calls.append(('create_tag', tag, commit))
        self.tags[tag] = commit

    def release_state(self, tag):
        state = self.releases.get(tag)
        if state is None:
            return None
        return dict(state, assets=dict(state['assets']))

    def create_draft(self, tag, commit):
        if tag in self.releases:
            raise AssertionError(f'release already exists: {tag}')
        self.calls.append(('create_draft', tag, commit))
        self.releases[tag] = {'draft': True, 'prerelease': False, 'latest': False,
                              'commit': commit, 'assets': {}}

    def upload(self, tag, path):
        name = Path(path).name
        assets = self.releases[tag]['assets']
        if name in assets:
            raise AssertionError(f'upload would overwrite: {name}')
        self.calls.append(('upload', tag, name))
        assets[name] = sha256_file(Path(path))

    def publish(self, tag, *, prerelease, latest):
        self.calls.append(('publish', tag, prerelease, latest))
        state = self.releases[tag]
        state['draft'] = False
        state['prerelease'] = prerelease
        state['latest'] = latest
        if latest:
            self.latest = tag

    def latest_tag(self):
        return self.latest


class GitHubPublisher:
    """Thin gh adapter. Only the protected workflow job invokes this class."""

    def __init__(self, repo):
        self.repo = repo

    def _gh(self, *args):
        return subprocess.run(['gh', *args], stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE, text=True, check=True).stdout

    def tag_commit(self, tag):
        result = subprocess.run(
            ['git', 'ls-remote', '--exit-code', '--tags', 'origin', f'refs/tags/{tag}'],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, check=False)
        if result.returncode != 0:
            return None
        return result.stdout.split()[0]

    def create_tag(self, tag, commit):
        subprocess.run(['git', 'push', 'origin', f'{commit}:refs/tags/{tag}'], check=True)

    def release_state(self, tag):
        result = subprocess.run(
            ['gh', 'release', 'view', tag, '--repo', self.repo, '--json',
             'isDraft,isPrerelease,isLatest,targetCommitish,assets'],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, check=False)
        if result.returncode != 0:
            return None
        data = json.loads(result.stdout)
        assets = {}
        for asset in data.get('assets', []):
            digest = asset.get('digest') or ''
            if digest.startswith('sha256:'):
                assets[asset['name']] = digest.split(':', 1)[1]
                continue
            with tempfile.TemporaryDirectory(prefix='miru-stored-') as directory:
                self._gh('release', 'download', tag, '--repo', self.repo,
                         '--pattern', asset['name'], '--dir', directory)
                assets[asset['name']] = sha256_file(Path(directory) / asset['name'])
        return {'draft': data['isDraft'], 'prerelease': data['isPrerelease'],
                'latest': data['isLatest'], 'commit': data['targetCommitish'],
                'assets': assets}

    def create_draft(self, tag, commit):
        self._gh('release', 'create', tag, '--repo', self.repo, '--draft',
                 '--verify-tag', '--target', commit, '--title', f'Miru {tag}',
                 '--notes', f'Miru {tag} release.')

    def upload(self, tag, path):
        self._gh('release', 'upload', tag, str(path), '--repo', self.repo)

    def publish(self, tag, *, prerelease, latest):
        self._gh('release', 'edit', tag, '--repo', self.repo, '--draft=false',
                 f'--prerelease={str(prerelease).lower()}',
                 f'--latest={str(latest).lower()}')

    def latest_tag(self):
        output = self._gh('release', 'list', '--repo', self.repo, '--limit', '1',
                          '--json', 'tagName,isLatest',
                          '--jq', '.[] | select(.isLatest) | .tagName')
        return output.strip() or None


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--bundle', required=True, type=Path)
    parser.add_argument('--tag', required=True)
    parser.add_argument('--commit', required=True)
    parser.add_argument('--evidence', required=True, type=Path)
    parser.add_argument('--repo', default='paintingpromisesss/miru')
    parser.add_argument('--dry-run', action='store_true',
                        help='verify the candidate and print the plan without publishing')
    args = parser.parse_args(argv)
    try:
        candidate = verify_candidate(args.bundle, args.tag, args.commit, args.evidence)
    except (PublishError, assemble_bundle.BundleError, OSError) as error:
        print(f'publish-release: {error}', file=sys.stderr)
        return 1
    if args.dry_run:
        print(f'publish-release: {candidate.tag} ({candidate.commit}) verified; '
              f'{len(candidate.digests)} assets; publish not attempted')
        return 0
    publisher = GitHubPublisher(args.repo)
    try:
        outcome = publish(candidate, publisher)
    except (PublishError, OSError, subprocess.CalledProcessError) as error:
        print(f'publish-release: {error}', file=sys.stderr)
        return 1
    print(f'publish-release: {candidate.tag} {outcome}')
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
