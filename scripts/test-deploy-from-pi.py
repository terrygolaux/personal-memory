#!/usr/bin/env python3
"""Exercise local releases with real temporary SQLite files and fake services."""
import copy
import contextlib
import fcntl
import importlib.util
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import sys
import tarfile
import tempfile
import unittest
from unittest.mock import patch

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('local_release', ROOT / 'scripts/deploy-from-pi.py')
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
OLD, NEW, REV = 'sha256:' + '1' * 64, 'sha256:' + '2' * 64, 'a' * 40
REGISTRY_IMAGE = 'ghcr.io/example-owner/personal-memory@' + NEW
SCANNED_CONFIG = 'sha256:' + '3' * 64
OLD_CONTAINER = '4' * 64


def snapshot(path):
    with contextlib.closing(sqlite3.connect(path)) as db, db:
        db.executescript('CREATE TABLE graph_migrations(version INTEGER); INSERT INTO graph_migrations VALUES(6); '
                         'CREATE TABLE evidence(id INTEGER PRIMARY KEY, name TEXT, payload BLOB);')
        db.executemany('INSERT INTO evidence VALUES(?,?,?)', [(1, 'Élodie', b'\x00\xff'), (2, 'Anaïs', b'x')])


class FakeRelease(module.Release):
    def __init__(self, args, source):
        super().__init__(args, source)
        self.calls, self.messages = [], []
        self.fail = None
        self.values = {'MEMORY_STORE': 'sqlite', 'MEMORY_DB_PATH': '/data/memory.sqlite',
                       'MEMORY_MCP_RESOURCE_URL': 'https://memory.test/mcp',
                       'MEMORY_WEB_CLIENT_ID': 'test', 'MEMORY_WEB_CLIENT_SECRET': 'do-not-print'}
        config = {'Image': 'personal-memory:old', 'User': '1000:1000', 'Env': [k + '=' + v for k,v in self.values.items()],
                  'Entrypoint': ['/memory'], 'Healthcheck': {'Test': ['CMD', '/memory', 'healthcheck']},
                  'WorkingDir': '', 'ExposedPorts': {'3000/tcp': {}}, 'Labels': {}}
        self.base = {'Id': OLD, 'Architecture': 'arm64', 'Os': 'linux', 'RootFS': {'Layers': ['base']}, 'Config': config}
        self.images = {OLD: self.base, 'personal-memory:old': self.base}
        self.active = {'Id': 'production-old', 'Image': OLD, 'State': {'Running': True, 'Health': {'Status': 'healthy'}, 'OOMKilled': False},
                       'RestartCount': 0, 'Config': copy.deepcopy(config), 'Mounts': [{'Type': 'volume', 'Name': 'production-data', 'Destination': '/data'}]}
        self.candidates, self.databases = {}, {}
        self.expected_assets = {'/graph/': b'<html>test</html>', '/graph/assets/app.js': b'const test = true;'}

    def log(self, message):
        self.messages.append(message)

    def http(self, path, work):
        if self.fail == 'https' and self.active['Image'] == NEW:
            return 503, b'Unavailable'
        if self.fail == 'preflight-http':
            return 403, b'Forbidden'
        if path.startswith('/graph/api/') or path == '/mcp':
            return 401, b'{}'
        return 200, self.expected_assets.get(path, b'{"status":"ready"}')

    def run(self, args, **kw):
        args = [str(value) for value in args]
        self.calls.append((args, kw))
        if args[0] == 'git':
            if 'archive' in args:
                with tarfile.open(args[args.index('--output') + 1], 'w') as archive:
                    archive.add(self.source, arcname='.')
            return ' M dirty' if 'status' in args and self.fail == 'dirty' else '' if 'status' in args else REV
        if args[0] == 'tar':
            subprocess.run(args, check=True)
            return ''
        if args[0] == 'gitleaks' or args[0] == sys.executable:
            if self.fail == ('gitleaks' if args[0] == 'gitleaks' else 'trivy'):
                raise subprocess.CalledProcessError(1, args)
            return ''
        if args[:2] == ['go', 'version']:
            return 'go version go1.26.7 linux/arm64'
        if args[0] == 'nice':
            if ('test' in args and self.fail == 'tests') or ('govulncheck' in args and self.fail == 'govulncheck'):
                raise subprocess.CalledProcessError(1, args)
            if 'build' in args:
                Path(args[args.index('-o') + 1]).write_bytes(b'static ARM64 binary')
            return ''
        if args[0] == 'readelf':
            return 'AArch64 INTERP' if self.fail == 'dynamic-binary' else 'AArch64'
        if args[0] == 'findmnt':
            return '//wrong/share' if self.fail == 'nas' else self.args.nas_source
        if args[0] == 'age':
            Path(args[args.index('-o') + 1]).write_bytes(b'encrypted-test')
            return ''
        if args[0] == 'bash':
            require_fd = kw['pass_fds'][0]
            assert kw['env']['RELEASE_UPDATE_LOCK_FD'] == str(require_fd)
            assert not any(key.startswith(('MEMORY_', 'RELEASE_')) and key != 'RELEASE_UPDATE_LOCK_FD' for key in kw['env'])
            # A separate open description cannot acquire the parent's lock.
            with (self.root / '.update.lock').open('a') as lock:
                try:
                    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                except BlockingIOError:
                    pass
                else:
                    raise AssertionError('Coordinator released the update lock')
            tag, image_id = args[-2:]
            self.active['Image'] = image_id
            self.active['Id'] = 'production-' + image_id
            self.active['Config']['Image'] = tag
            self.active['State']['Health']['Status'] = 'healthy'
            (self.root / '.env').write_text('SECRET=do-not-print\nMEMORY_IMAGE=' + tag + '\n')
            if image_id == NEW and self.fail == 'update':
                self.active['State']['Health']['Status'] = 'unhealthy'
                raise subprocess.CalledProcessError(1, args)
            return ''
        if args[0] != 'docker':
            raise AssertionError(args)
        if args[1:3] == ['context', 'show']:
            return 'default'
        if args[1:3] == ['context', 'inspect']:
            return 'ssh://remote' if self.fail == 'remote-docker' else 'unix:///docker.sock'
        if args[1:3] == ['compose', 'ps']:
            return self.active['Id']
        if args[1:3] == ['compose', 'config']:
            values = dict(self.values)
            if self.fail == 'compose-env':
                values['MEMORY_DB_PATH'] = '/data/another.sqlite'
            tag = next(line.split('=',1)[1] for line in (self.root/'.env').read_text().splitlines() if line.startswith('MEMORY_IMAGE='))
            return json.dumps({'services': {'mcp': {'environment': values, 'image': tag,
                               'volumes': [{'type': 'volume', 'target': '/data', 'source': 'data'}]}},
                               'volumes': {'data': {'name': 'wrong-volume' if self.fail == 'compose-volume' else 'production-data'}}})
        if args[1] == 'inspect':
            item = args[2]
            value = self.active if item == self.active['Id'] else self.candidates[item] if item in self.candidates else self.images[item]
            return json.dumps([value])
        if args[1:3] == ['image', 'inspect']:
            return json.dumps([self.images[args[3]]])
        if args[1:3] == ['image', 'ls']:
            return 'existing-image' if self.fail == 'existing-tag' else ''
        if args[1:3] == ['image', 'rm']:
            return ''
        if args[1:3] == ['image', 'save']:
            Path(args[4]).write_bytes(b'docker-image-archive')
            return ''
        if args[1] == 'tag':
            self.images[args[3]] = self.images[args[2]]
            return ''
        if args[1] == 'build':
            reference = next(value.removeprefix('RUNTIME_IMAGE=') for value in args if value.startswith('RUNTIME_IMAGE='))
            image = copy.deepcopy(self.images[reference])
            image.update(Id=NEW, RootFS={'Layers': image['RootFS']['Layers'] + ['binary']})
            labels = dict(value.split('=',1) for value in args if value.startswith('org.opencontainers.'))
            image['Config']['Labels'] = labels
            if self.fail == 'runtime-config':
                image['Config']['User'] = '0'
            self.images[args[args.index('--tag') + 1]] = image
            self.images[NEW] = image
            return ''
        if args[1] == 'run':
            bind = next(value for value in args if value.endswith(':/backups'))
            snapshot(Path(bind.removesuffix(':/backups')) / 'before.sqlite')
            return ''
        if args[1] == 'volume':
            return ''
        if args[1] == 'create':
            name = args[args.index('--name') + 1]
            self.candidates[name] = {'State': {'Running': True, 'OOMKilled': False}}
            return ''
        if args[1] == 'start':
            return ''
        if args[1] == 'cp':
            source, target = args[-2:]
            if ':/data/' in target:
                self.databases[target.split(':')[0]] = Path(source)
            else:
                shutil.copyfile(self.databases[source.split(':')[0]], target)
                if self.fail == 'schema':
                    with contextlib.closing(sqlite3.connect(target)) as db, db:
                        db.execute('UPDATE graph_migrations SET version=7')
                if self.fail == 'data':
                    with contextlib.closing(sqlite3.connect(target)) as db, db:
                        db.execute("UPDATE evidence SET name='changed' WHERE id=1")
            return ''
        if args[1] == 'exec':
            if args[-1] == 'healthcheck' and self.fail == 'candidate':
                self.candidates[args[2]]['State']['Running'] = False
                raise subprocess.CalledProcessError(1, args)
            return ''
        if args[1] == 'logs':
            return json.dumps({'msg': 'server_ready', 'version': '0.22.0', 'revision': 'b'*40 if self.fail == 'revision' else REV})
        if args[1] == 'rm':
            return ''
        raise AssertionError(args)


class FakeRegistryRelease(module.RegistryRelease, FakeRelease):
    def __init__(self, args):
        super().__init__(args)
        self.active['Id'] = OLD_CONTAINER
        candidate = copy.deepcopy(self.base)
        candidate.update(Id=NEW, RepoDigests=[REGISTRY_IMAGE])
        candidate['Config']['Labels'] = {'org.opencontainers.image.revision': REV,
                                         'org.opencontainers.image.source': 'https://github.com/example-owner/personal-memory'}
        self.images[REGISTRY_IMAGE] = candidate
        self.images[NEW] = candidate

    def run(self, args, **kw):
        if args[:2] == ['docker', 'pull']:
            self.calls.append((args, kw))
            if self.fail == 'pull':
                raise subprocess.CalledProcessError(1, args)
            return ''
        if args[0] == 'bash' and args[-1] == NEW:
            backup = next(self.args.nas_dir.rglob('before.sqlite.age'))
            assert backup.read_bytes() == b'encrypted-test'
            proof = json.loads((backup.parent / 'verification.json').read_text())
            assert proof['all_tables_unchanged']
            with (self.root / '.backup.lock').open('a') as lock:
                try:
                    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                except BlockingIOError:
                    pass
                else:
                    raise AssertionError('Coordinator released the backup lock')
        return super().run(args, **kw)


class LocalReleases(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        base = Path(temporary.name)
        source, self.deploy, nas = base/'source', base/'deploy', base/'nas'
        for folder in (source/'internal/buildinfo', source/'deploy', source/'ops', source/'internal/server/web/assets', self.deploy/'ops', nas):
            folder.mkdir(parents=True, exist_ok=True)
        (source/'internal/buildinfo/buildinfo.go').write_text('const Version = "0.22.0"\n')
        (source/'go.mod').write_text('module test\n\ngo 1.26.7\n')
        (source/'deploy/compose.yaml').write_text('services: {}\n')
        (self.deploy/'compose.yaml').write_text('services: {}\n')
        self.original = 'SECRET=do-not-print\nMEMORY_IMAGE=personal-memory:old\n'
        (self.deploy/'.env').write_text(self.original)
        (self.deploy/'ops/age-recipient.txt').write_text('age1test-recipient\n')
        (source/'internal/server/web/index.html').write_text('<html>test</html>')
        (source/'internal/server/web/assets/app.js').write_text('const test = true;')
        self.options = ['--deploy-dir', str(self.deploy), '--nas-mount', str(nas), '--nas-dir', str(nas/'releases'), '--timeout', '1']
        self.release = FakeRelease(module.arguments(self.options), source)
        for key, value in [('system', 'Linux'), ('machine', 'aarch64')]:
            mock = patch.object(module.platform, key, return_value=value)
            mock.start();self.addCleanup(mock.stop)
        mock = patch.object(module.shutil, 'which', return_value='/fake/tool')
        mock.start();self.addCleanup(mock.stop)
        mock = patch.object(module.os, 'geteuid', return_value=1000)
        mock.start();self.addCleanup(mock.stop)

    def execute(self, *options):
        self.release.args = module.arguments([*self.options, *options])
        with patch.dict(os.environ, {'RELEASE_SQLITE_VOLUME': 'must-not-leak'}):
            self.release.execute()

    def mutations(self, operation):
        return [args for args, _ in self.release.calls if args[:2] == ['docker', operation]]

    def updates(self):
        return [args for args, _ in self.release.calls if args[0] == 'bash']

    def registry_release(self, *, schema=6, container=OLD_CONTAINER):
        source = self.release.source
        (source / 'internal/memory').mkdir()
        (source / 'internal/memory/sqlite.go').write_text(f'const GraphStorageSchemaVersion = {schema}\n')
        for path in ('ops/update.sh', 'ops/backup.sh'):
            (source / path).write_text('#!/bin/sh\n')
        for target, path in module.RUNTIME_FILES.items():
            shutil.copyfile(source / path, self.deploy / target)
        manifest_path = source / 'release.json'
        module.write_json(manifest_path, module.registry_manifest(source, REV))
        (self.deploy / 'ops/age-recipient.txt').write_text('age1testrecipient\n')
        args = module.arguments([*self.options, '--ghcr-image', REGISTRY_IMAGE, '--ghcr-manifest', str(manifest_path),
                                 '--scanned-config-digest', SCANNED_CONFIG, '--expected-container', container,
                                 '--expected-age-recipient', 'age1testrecipient'])
        args.nas_dir.mkdir()
        self.release = FakeRegistryRelease(args)
        return self.release

    def test_registry_release_uses_digest_and_verifies_backup_before_switch(self):
        release = self.registry_release()
        release.execute()
        self.assertEqual(self.updates()[0][-2:], [REGISTRY_IMAGE, NEW])
        self.assertEqual(release.active['Config']['Image'], REGISTRY_IMAGE)
        self.assertEqual(release.active['Mounts'][0]['Name'], 'production-data')
        self.assertEqual(self.mutations('pull')[0][-1], REGISTRY_IMAGE)
        self.assertEqual(self.mutations('build'), [])
        self.assertEqual(self.mutations('run')[0][-3:], [OLD, 'backup', '/backups/before.sqlite'])
        self.assertEqual(self.mutations('create')[0][-1], NEW)
        self.assertIn('--network', self.mutations('create')[0])
        self.assertFalse(list(self.deploy.rglob('*.sqlite')))
        self.assertTrue(list(release.args.nas_dir.rglob('candidate.json')))
        self.assertFalse(list(release.args.nas_dir.rglob('image.tar')))

    def test_registry_classic_store_uses_the_scanned_config_digest_as_id(self):
        release = self.registry_release()
        release.images[REGISTRY_IMAGE]['Id'] = SCANNED_CONFIG
        release.web = True
        self.assertEqual(release.pull()['image_id'], SCANNED_CONFIG)

    def test_registry_release_stops_when_active_container_changed(self):
        release = self.registry_release(container='5' * 64)
        with self.assertRaisesRegex(module.ReleaseError, 'conteneur actif a changé'):
            release.execute()
        self.assertEqual(self.mutations('pull'), [])
        self.assertEqual(self.updates(), [])

    def test_registry_release_stops_on_wrong_candidate_id(self):
        release = self.registry_release()
        release.images[REGISTRY_IMAGE]['Id'] = OLD
        with self.assertRaisesRegex(module.ReleaseError, 'provenance GHCR inattendus'):
            release.execute()
        self.assertEqual(self.mutations('run'), [])
        self.assertEqual(self.updates(), [])

    def test_registry_release_stops_on_schema_migration(self):
        release = self.registry_release(schema=7)
        with self.assertRaisesRegex(module.ReleaseError, 'migration dédiée'):
            release.execute()
        self.assertEqual(self.mutations('create'), [])
        self.assertEqual(self.updates(), [])
        self.assertFalse(list(self.deploy.rglob('*.sqlite')))

    def test_registry_release_stops_when_rehearsal_changes_data(self):
        release = self.registry_release()
        release.fail = 'data'
        with self.assertRaisesRegex(module.ReleaseError, 'modifié le schéma ou les données'):
            release.execute()
        self.assertEqual(self.updates(), [])
        self.assertFalse(list(self.deploy.rglob('*.sqlite')))

    def test_registry_release_stops_when_nas_copy_fails(self):
        release = self.registry_release()
        with patch.object(module.os, 'fsync', side_effect=OSError('NAS write failed')):
            with self.assertRaisesRegex(OSError, 'NAS write failed'):
                release.execute()
        self.assertTrue(self.mutations('create'))
        self.assertEqual(self.updates(), [])
        self.assertFalse(list(self.deploy.rglob('*.sqlite')))

    def test_registry_release_rolls_back_after_https_failure(self):
        release = self.registry_release()
        release.fail = 'https'
        with self.assertRaisesRegex(module.ReleaseError, 'Contrôle HTTPS'):
            release.execute()
        self.assertEqual([update[-1] for update in self.updates()], [NEW, OLD])
        self.assertEqual((self.deploy / '.env').read_text(), self.original)

    def test_complete_release_pins_image_preserves_volume_and_archives_before_update(self):
        self.execute()
        self.assertEqual(self.release.active['Image'], NEW)
        self.assertEqual(len(self.updates()), 1)
        self.assertTrue(list(self.release.args.nas_dir.rglob('image.tar')))
        result = json.loads(next(self.release.saved.glob('attempt-*/result.json')).read_text())
        self.assertEqual(result['volume'], 'production-data')
        self.assertEqual(result['status'], 'deployed')
        self.assertFalse(list(self.release.saved.rglob('runtime.env')))
        self.assertTrue(self.mutations('rm'))
        self.assertTrue(any(args[:3] == ['docker','volume','rm'] for args,_ in self.release.calls))
        self.assertTrue(all(kw['env']['GOMAXPROCS'] == '1' and kw['env']['GOMEMLIMIT'] == '256MiB'
                            for args,kw in self.release.calls if args[0] == 'nice'))
        commands = [args for args, _ in self.release.calls]
        self.assertLess(next(i for i, args in enumerate(commands) if args[0] == 'gitleaks'),
                        next(i for i, args in enumerate(commands) if 'govulncheck' in args))
        scan = next(i for i, args in enumerate(commands) if args[0] == sys.executable and args[-1] == NEW)
        self.assertLess(scan, commands.index(self.updates()[0]))

    def test_prepare_then_activate_reuses_build_but_refreshes_snapshot_and_rehearsal(self):
        self.execute('--prepare-only')
        prepared = self.release.saved
        self.assertEqual(self.updates(), [])
        self.assertEqual((self.deploy/'.env').read_text(), self.original)
        go_calls = len([args for args,_ in self.release.calls if args[0] == 'nice'])
        self.execute('--activate', str(prepared))
        self.assertEqual(len([args for args,_ in self.release.calls if args[0] == 'nice']), go_calls)
        self.assertEqual([args[-1] for args, _ in self.release.calls if args[0] == sys.executable], [NEW, NEW])
        self.assertEqual(len(self.mutations('run')), 2)
        self.assertEqual(self.release.active['Image'], NEW)

    def test_successive_releases_reuse_compatible_ancestor_without_accumulating_binary_layers(self):
        parent = copy.deepcopy(self.release.base)
        parent['Id'] = 'sha256:' + '3'*64
        self.release.images[parent['Id']] = parent
        self.release.base['RootFS']['Layers'].append('old-binary')
        self.release.base['Config']['Labels']['org.opencontainers.image.base.name'] = parent['Id']
        self.execute()
        proof = json.loads((self.release.saved/'build.json').read_text())
        self.assertEqual(proof['packaging_base_id'], parent['Id'])
        self.assertEqual(self.release.images[NEW]['RootFS']['Layers'], ['base', 'binary'])

    def test_reactivating_current_image_is_noop(self):
        self.execute()
        saved = self.release.saved
        calls = len(self.updates())
        self.execute('--activate', str(saved))
        self.assertEqual(len(self.updates()), calls)
        self.assertIn('aucun redémarrage', self.release.messages[-1])

    def test_dry_run_has_only_readonly_git_call_and_creates_no_deployment_file(self):
        before = sorted(self.deploy.rglob('*'))
        self.execute('--dry-run')
        self.assertTrue(all(args[0] == 'git' for args,_ in self.release.calls))
        self.assertEqual(sorted(self.deploy.rglob('*')), before)

    def test_failures_before_activation_keep_production_untouched(self):
        for failure in ('dirty', 'nas', 'remote-docker', 'compose-env', 'compose-volume', 'tests', 'dynamic-binary', 'runtime-config',
                        'preflight-http', 'schema', 'data', 'candidate', 'revision', 'existing-tag',
                        'gitleaks', 'govulncheck', 'trivy'):
            with self.subTest(failure=failure):
                self.release.fail = failure
                self.release.calls.clear()
                with self.assertRaises((module.ReleaseError, subprocess.CalledProcessError)):
                    self.execute()
                self.assertEqual(self.updates(), [])
                self.assertEqual(self.release.active['Image'], OLD)
                self.assertEqual((self.deploy/'.env').read_text(), self.original)
                self.assertFalse(list((self.deploy/'backups').rglob('runtime.env')))

    def test_unhealthy_update_and_https_failure_roll_back_even_if_candidate_is_not_healthy(self):
        for failure in ('update', 'https'):
            with self.subTest(failure=failure):
                self.release.fail = failure
                self.release.calls.clear()
                with self.assertRaises((module.ReleaseError, subprocess.CalledProcessError)):
                    self.execute()
                self.assertEqual(len(self.updates()), 2)
                self.assertEqual(self.release.active['Image'], OLD)
                self.assertEqual((self.deploy/'.env').read_text(), self.original)
                results = list(self.release.saved.glob('attempt-*/result.json'))
                self.assertEqual(json.loads(results[-1].read_text())['status'], 'rolled_back')

    def test_corrupt_prepared_archive_cannot_activate(self):
        self.execute('--prepare-only')
        (self.release.saved/'image.tar').write_bytes(b'corrupted')
        with self.assertRaisesRegex(module.ReleaseError, 'Archive'):
            self.execute('--activate', str(self.release.saved))
        self.assertEqual(self.updates(), [])

    def test_prepared_image_requires_current_security_checks(self):
        self.execute('--prepare-only')
        saved = self.release.saved
        self.release.fail = 'trivy'
        with self.assertRaises(subprocess.CalledProcessError):
            self.execute('--activate', str(saved))
        build = saved / 'build.json'
        proof = json.loads(build.read_text())
        proof['format'] = 1
        build.write_text(json.dumps(proof))
        with self.assertRaisesRegex(module.ReleaseError, 'contrôles de sécurité'):
            self.execute('--activate', str(saved))
        self.assertEqual(self.updates(), [])

    def test_failed_nas_copy_cannot_activate_and_secrets_stay_local(self):
        original = module.shutil.copyfileobj
        def corrupted_copy(src, dst):
            if Path(dst.name).name == 'image.tar':
                dst.write(b'corrupt')
            else:
                original(src, dst)
        with patch.object(module.shutil, 'copyfileobj', side_effect=corrupted_copy):
            with self.assertRaisesRegex(module.ReleaseError, 'Copie NAS invalide'):
                self.execute()
        self.assertEqual(self.updates(), [])
        self.assertEqual((self.deploy/'.env').read_text(), self.original)
        for path in self.release.args.nas_dir.rglob('*'):
            if path.is_file():
                self.assertNotIn('do-not-print', path.read_text(errors='replace'))
                self.assertNotIn(path.name, ('before.env', 'runtime.env', 'before.sqlite', 'verified.sqlite'))

    def test_failed_rollback_is_reported_and_recorded(self):
        original = self.release.update
        def fail_recovery(image, image_id):
            if image_id == OLD:
                raise subprocess.CalledProcessError(1, ['fake-update'])
            return original(image, image_id)
        self.release.fail = 'https'
        with patch.object(self.release, 'update', side_effect=fail_recovery):
            with self.assertRaisesRegex(module.ReleaseError, 'Retour arrière incomplet'):
                self.execute()
        result = json.loads(next(self.release.saved.glob('attempt-*/result.json')).read_text())
        self.assertEqual(result['status'], 'rollback_failed')

    def test_runtime_change_after_preparation_requires_new_build(self):
        self.execute('--prepare-only')
        image_id = 'sha256:' + '3'*64
        other = copy.deepcopy(self.release.base)
        other['Id'] = image_id
        self.release.images['personal-memory:other'] = other
        self.release.active['Image'] = image_id
        self.release.active['Config']['Image'] = 'personal-memory:other'
        (self.deploy/'.env').write_text('SECRET=do-not-print\nMEMORY_IMAGE=personal-memory:other\n')
        with self.assertRaisesRegex(module.ReleaseError, 'runtime a changé'):
            self.execute('--activate', str(self.release.saved))
        self.assertEqual(self.updates(), [])

    def test_existing_update_lock_blocks_all_mutations(self):
        with (self.deploy/'.update.lock').open('a') as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            with self.assertRaisesRegex(module.ReleaseError, 'déjà en cours'):
                self.execute()
        self.assertEqual(self.mutations('build'), [])

    def test_compose_change_requires_separate_procedure(self):
        (self.deploy/'compose.yaml').write_text('different')
        with self.assertRaisesRegex(module.ReleaseError, 'Compose diffère'):
            self.execute()
        self.assertEqual(self.mutations('build'), [])

    def test_nas_directory_cannot_escape_verified_mount(self):
        self.release.args.nas_dir = self.deploy
        with self.assertRaisesRegex(module.ReleaseError, 'montage vérifié'):
            self.release.check_nas()

    def test_database_comparison_catches_content_and_schema_changes(self):
        left, right = self.deploy/'left.sqlite', self.deploy/'right.sqlite'
        snapshot(left);shutil.copyfile(left,right)
        self.assertEqual(module.database_state(left),module.database_state(right))
        with contextlib.closing(sqlite3.connect(right)) as db, db:
            db.execute('CREATE INDEX evidence_name ON evidence(name)')
        self.assertNotEqual(module.database_state(left),module.database_state(right))

    def test_parameter_validation(self):
        with contextlib_redirect_stderr():
            for args in (['--timeout','0'], ['--image-tag','ghcr.io/example:tag'], ['--activate','x','--prepare-only']):
                with self.assertRaises(SystemExit):
                    module.arguments(args)


def contextlib_redirect_stderr():
    import contextlib, io
    return contextlib.redirect_stderr(io.StringIO())


if __name__ == '__main__':
    unittest.main(verbosity=2)
