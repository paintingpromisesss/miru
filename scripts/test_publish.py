#!/usr/bin/env python3
"""Local checks for the release publication gate. Never contacts GitHub."""

import contextlib
import importlib.util
import io
import json
from pathlib import Path
import shutil
import sys
import tempfile

ROOT = Path(__file__).resolve().parent.parent
SCRIPTS = ROOT / 'scripts'
ARCHES = ('amd64', 'arm64', 'arm', 'mips', 'mipsle')
COMMIT = '0123456789abcdef0123456789abcdef01234567'
OTHER_COMMIT = 'fedcba9876543210fedcba9876543210fedcba98'
STABLE = 'v1.2.3'
PRERELEASE = 'v1.2.4-rc.1'


def load_module():
    sys.path.insert(0, str(SCRIPTS))
    spec = importlib.util.spec_from_file_location(
        'publish_release', SCRIPTS / 'publish_release.py')
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


module = load_module()
BUNDLE = module.assemble_bundle


def make_binaries(directory):
    directory.mkdir(parents=True)
    for arch in ARCHES:
        (directory / f'miru-linux-{arch}').write_bytes(f'standard {arch}\n'.encode())


def test_scripts(root):
    scripts = root / 'scripts'
    scripts.mkdir(parents=True)
    for name in ('install.sh', 'miru.init', 'miru.service'):
        shutil.copy(SCRIPTS / name, scripts / name)
    return scripts


def assemble_candidate(root, tag):
    scripts = test_scripts(root)
    bin_dir = root / 'bin'
    make_binaries(bin_dir)
    bundle = root / 'bundle'
    BUNDLE.SCRIPTS = scripts
    try:
        BUNDLE.assemble(bin_dir, bundle, tag, COMMIT)
    finally:
        BUNDLE.SCRIPTS = SCRIPTS
    manifest_digest = module.sha256_file(bundle / 'SHA256SUMS')
    evidence = {
        'tag': tag,
        'commit': COMMIT,
        'manifest_sha256': manifest_digest,
        'approved': True,
        'approval': 'disposable local test approval',
        'fixture': False,
        'platforms': {
            'systemd': {'status': 'passed', 'image': 'test image'},
            'openwrt': {'status': 'passed', 'kind': 'booted-image',
                        'image': 'test image', 'architecture': 'amd64'},
        },
    }
    evidence_path = root / 'evidence.json'
    evidence_path.write_text(json.dumps(evidence))
    return {
        'bundle': bundle,
        'tag': tag,
        'evidence': evidence_path,
        'evidence_data': evidence,
        'digests': {name: module.sha256_file(bundle / name)
                    for name in BUNDLE_NAMES(bundle)},
    }


def BUNDLE_NAMES(bundle):
    return [row.split('  ', 1)[1] for row in
            (bundle / 'SHA256SUMS').read_text().splitlines()]


def expect_error(func, message):
    try:
        func()
    except module.PublishError as error:
        assert message in str(error), (message, error)
    else:
        raise AssertionError(f'publication unexpectedly passed: {message}')


def no_mutation(publisher):
    forbidden = {'delete', 'force', 'clobber', 'overwrite'}
    assert all(call[0] not in forbidden for call in publisher.calls), publisher.calls
    assert not any(call[0] == 'publish' for call in publisher.calls), publisher.calls


def draft_publisher(candidate, assets):
    return module.FakePublisher(
        tags={candidate['tag']: COMMIT},
        releases={candidate['tag']: {'draft': True, 'prerelease': False,
                                     'latest': False, 'commit': COMMIT,
                                     'assets': assets}})


def verified(candidate, tag=None):
    return module.verify_candidate(
        candidate['bundle'], tag or candidate['tag'], COMMIT, candidate['evidence'])


def verification_test(root, candidate):
    root.mkdir(parents=True)
    expect_error(lambda: module.verify_candidate(
        candidate['bundle'], candidate['tag'], COMMIT, root / 'missing.json'),
        'evidence is missing')
    expect_error(lambda: module.verify_candidate(
        candidate['bundle'], 'v9.9.9', COMMIT, candidate['evidence']),
        'does not match the release tag')

    for field, value, message in (
            ('commit', OTHER_COMMIT, 'different commit'),
            ('tag', PRERELEASE, 'different tag'),
            ('manifest_sha256', '0' * 64, 'different manifest'),
            ('approved', False, 'no recorded approval'),
            ('fixture', True, 'fixture evidence')):
        broken = dict(candidate['evidence_data'], **{field: value})
        path = root / f'evidence-{field}.json'
        path.write_text(json.dumps(broken))
        expect_error(lambda p=path: module.verify_candidate(
            candidate['bundle'], candidate['tag'], COMMIT, p), message)

    for platforms, message in (
            ({'systemd': {'status': 'passed'}}, 'openwrt platform evidence is missing'),
            ({'systemd': {'status': 'passed'},
              'openwrt': {'status': 'passed', 'kind': 'fixture',
                          'image': 'x', 'architecture': 'amd64'}},
             'device or booted image'),
            ({'systemd': {'status': 'passed'},
              'openwrt': {'status': 'passed', 'kind': 'device',
                          'image': '', 'architecture': 'amd64'}},
             'missing its image')):
        broken = dict(candidate['evidence_data'], platforms=platforms)
        path = root / f'evidence-{len(list(root.glob("evidence-*.json")))}.json'
        path.write_text(json.dumps(broken))
        expect_error(lambda p=path: module.verify_candidate(
            candidate['bundle'], candidate['tag'], COMMIT, p), message)
    print('publish gate: missing evidence and candidate binding mismatches are blocked')


def publication_test(root, candidate):
    tag = candidate['tag']
    verified_candidate = verified(candidate)

    publisher = module.FakePublisher()
    assert module.publish(verified_candidate, publisher) == 'published'
    assert publisher.tags[tag] == COMMIT
    assert publisher.releases[tag]['draft'] is False
    assert publisher.releases[tag]['prerelease'] is False
    assert publisher.releases[tag]['latest'] is True
    assert publisher.latest == tag
    assert set(publisher.releases[tag]['assets']) == set(candidate['digests'])
    assert all(call[0] in {'create_tag', 'create_draft', 'upload', 'publish'}
               for call in publisher.calls)

    calls = list(publisher.calls)
    assert module.publish(verified_candidate, publisher) == 'unchanged'
    assert publisher.calls == calls, 'identical public rerun mutated the release'

    publisher.releases[tag]['prerelease'] = True
    before = list(publisher.calls)
    expect_error(lambda: module.publish(verified_candidate, publisher),
                 'classification differs')
    assert publisher.calls == before, 'classification conflict mutated the release'

    publisher.releases[tag]['prerelease'] = False
    name = sorted(candidate['digests'])[0]
    publisher.releases[tag]['assets'][name] = '0' * 64
    before = list(publisher.calls)
    expect_error(lambda: module.publish(verified_candidate, publisher),
                 'asset differs')
    assert publisher.calls == before, 'asset conflict mutated the release'

    stale = module.FakePublisher(
        tags={tag: COMMIT},
        releases={tag: {'draft': False, 'prerelease': False, 'latest': False,
                        'commit': COMMIT,
                        'assets': dict(candidate['digests'])}},
        latest='v9.9.9')
    assert module.publish(verified_candidate, stale) == 'unchanged'
    assert stale.calls == [], 'rerun promoted an older stable release'
    print('publish gate: public rerun is identical, conflicts block and old stable is not promoted')

    conflict = module.FakePublisher(tags={tag: OTHER_COMMIT})
    expect_error(lambda: module.publish(verified_candidate, conflict),
                 'different commit')
    no_mutation(conflict)
    print('publish gate: tag conflict is blocked without mutation')

    names = sorted(candidate['digests'])
    half = names[:len(names) // 2]
    retry = draft_publisher(candidate, {name: candidate['digests'][name] for name in half})
    assert module.publish(verified_candidate, retry) == 'published'
    uploads = [call[2] for call in retry.calls if call[0] == 'upload']
    assert sorted(uploads) == sorted(set(names) - set(half)), uploads
    assert retry.releases[tag]['draft'] is False
    print('publish gate: partial draft retry fills only missing accepted assets')

    conflicting = draft_publisher(candidate, {half[0]: '0' * 64})
    expect_error(lambda: module.publish(verified_candidate, conflicting),
                 'draft asset conflicts')
    no_mutation(conflicting)
    assert conflicting.releases[tag]['draft'] is True

    extra = draft_publisher(candidate, {**{n: candidate['digests'][n] for n in half},
                                        'extra': '0' * 64})
    expect_error(lambda: module.publish(verified_candidate, extra),
                 'unexpected assets')
    no_mutation(extra)
    assert extra.releases[tag]['draft'] is True
    print('publish gate: draft asset conflicts block publication and leave the draft unpublished')


def main():
    with tempfile.TemporaryDirectory(prefix='miru-publish-') as temp:
        root = Path(temp)
        candidate = assemble_candidate(root / 'stable', STABLE)
        candidate['tag'] = STABLE
        verification_test(root / 'verification', candidate)

        publication_test(root / 'publication', candidate)

        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            result = module.main([
                '--bundle', str(candidate['bundle']), '--tag', candidate['tag'],
                '--commit', COMMIT, '--evidence', str(candidate['evidence']),
                '--dry-run'])
        assert result == 0
        assert 'publish not attempted' in output.getvalue()
        print('publish gate: checksum manifest, evidence binding and CLI dry run passed')


if __name__ == '__main__':
    main()
