#!/usr/bin/env python3
"""Exercise release failures with fake external commands; never contact Docker/SSH."""
import json
import fcntl
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
IMAGE = "personal-memory:test-release"
PUBLISHED_IMAGE = "ghcr.io/example-owner/personal-memory:test-release"
IMAGE_ID = "sha256:" + "1" * 64
OLD_ID = "sha256:" + "2" * 64
REGISTRY_DIGEST = "sha256:" + "3" * 64
PINNED_IMAGE = "ghcr.io/example-owner/personal-memory@" + REGISTRY_DIGEST
OLD_CONTAINER = '4' * 64
FAKE = r'''#!/usr/bin/env python3
import json,os,sys,tarfile
from pathlib import Path
name=Path(sys.argv[0]).name
a=sys.argv[1:]
if name=='git':
 if 'status' in a:print(' M tracked.go' if os.environ.get('FAKE_DIRTY')=='1' else '')
 elif 'show' in a:print((Path(a[a.index('-C')+1])/'internal/buildinfo/buildinfo.go').read_text())
 elif 'archive' in a:
  with tarfile.open(fileobj=sys.stdout.buffer,mode='w|') as archive:
   for path in ('scripts/check-release-image.py','scripts/deploy-from-pi.py','internal/buildinfo/buildinfo.go',
                'internal/memory/sqlite.go','internal/server/web/index.html','internal/server/web/assets/app.css',
                'deploy/compose.yaml','ops/update.sh','ops/backup.sh'):
    archive.add(Path(a[a.index('-C')+1])/path, arcname=path)
 else:print('a'*40)
 sys.exit()
with open(os.environ['CALL_LOG'],'a') as f:
 f.write(json.dumps({'command':name,'args':a,'override':os.environ.get('MEMORY_IMAGE'),'catalog_override':os.environ.get('MEMORY_MCP_CATALOG')})+'\n')
if name=='uname':print(os.environ.get('FAKE_OS','Darwin'));sys.exit()
if name=='scp':sys.exit()
if name=='gitleaks':sys.exit(os.environ.get('FAKE_SECURITY_FAIL')=='gitleaks')
if name=='npm':sys.exit(os.environ.get('FAKE_SECURITY_FAIL')=='web-tests' and a[:2]==['run','test:web'])
if name=='trivy':
 fail=os.environ.get('FAKE_SECURITY_FAIL')
 if fail=='trivy': sys.exit(1)
 print(json.dumps({'Metadata':{'ImageID':a[-1]},'Results':[
  {'Type':'gobinary','Packages':[] if fail=='inventory' else [
   {'Name':'stdlib'},{'Name':'github.com/mattn/go-sqlite3'}],
   'Vulnerabilities':[{'Severity':'HIGH','VulnerabilityID':'TEST-ONLY',
                       'PkgName':'test-only','InstalledVersion':'1'}] if fail=='vulnerability' else []}]}))
 sys.exit()
if name=='ssh':
 cmd=a[-1]
 if '--ghcr-image' in cmd:
  with tarfile.open(fileobj=sys.stdin.buffer,mode='r|*') as archive:
   manifest=None
   files=[]
   for entry in archive:
    files.append(entry.name)
    if entry.name=='release.json':manifest=json.load(archive.extractfile(entry))
   assert sorted(files)==['deploy-from-pi.py','release.json'] and manifest['revision']=='a'*40
   assert manifest['version']==os.environ['TEST_APP_VERSION'] and '/graph/assets/app.css' in manifest['assets']
  sys.exit(os.environ.get('FAKE_HANDOFF_FAIL')=='1')
 elif 'timeout 10 docker inspect' in cmd:
  if os.environ.get('FAKE_PREFLIGHT_FAIL')=='1':sys.exit(1)
  print(os.environ['TEST_OLD_CONTAINER'])
 elif 'mktemp -d' in cmd:print('/opt/personal-memory/.release-test')
 elif 'docker pull' in cmd:
  if os.environ.get('FAKE_PULL_FAIL')=='1' or os.environ.get('FAKE_PLATFORM','linux/arm64')!='linux/arm64':sys.exit(1)
 sys.exit()
if a[:1]==['--context']:a=a[2:]
if a[:2]==['context','show']:print('desktop-linux')
elif a[:2]==['context','inspect']:print(os.environ.get('FAKE_ENDPOINT','unix:///mac/docker.sock'))
elif a[:2]==['buildx','build']:
 if os.environ.get('FAKE_SECURITY_FAIL')=='govulncheck':sys.exit(1)
elif a[:2]==['image','push']:
 if os.environ.get('FAKE_PUSH_FAIL')=='1':sys.exit(1)
 print('test-release: digest: '+os.environ['TEST_REGISTRY_DIGEST']+' size: 714')
elif a[:3]==['buildx','imagetools','inspect']:
 print(json.dumps({'config':{'digest':os.environ.get('FAKE_PUBLISHED_ID',os.environ['TEST_IMAGE_ID'])}}))
elif a[:1]==['pull']:
 if os.environ.get('FAKE_PULL_FAIL')=='1':sys.exit(1)
elif a[:2]==['image','inspect']:
 if a[-1]=='{{.Id}} {{.Os}}/{{.Architecture}}':
  print(os.environ['TEST_IMAGE_ID']+' '+os.environ.get('FAKE_PLATFORM','linux/arm64'))
 elif 'json .Config' in a[-1]:print('same-config-and-layers linux/arm64')
 else:print(os.environ.get('FAKE_PLATFORM','linux/arm64') if 'Architecture' in a[-1] else os.environ['TEST_IMAGE_ID'])
elif a[:1]==['inspect']:
 if 'MEMORY_STORE=sqlite' in a[-1]:print(os.environ.get('FAKE_BACKEND','sqlite'))
 elif 'Running' in a[-1]:print('false' if os.environ.get('FAKE_RUNNING')=='0' else 'true')
 elif 'Health' in a[-1]:print(os.environ.get('FAKE_DB_HEALTH','healthy'))
 elif '.Image' in a[-1]:print(os.environ['TEST_OLD_ID'])
elif a[:1]==['compose']:
 if 'ps' in a:print('' if os.environ.get('FAKE_STOPPED')=='1' else a[-1]+'-id')
 elif 'config' in a and os.environ.get('FAKE_BAD_CONFIG')=='1':sys.exit(1)
 elif 'up' in a and os.environ.get('FAKE_FAIL_UPDATE')=='1' and '--env-file' in a:sys.exit(1)
'''

# macOS has no flock(1). This stand-in takes the same kernel lock on the
# inherited descriptor, so the updater's locking is still exercised for real.
FLOCK = r'''#!/usr/bin/env python3
import fcntl,sys
assert len(sys.argv)==3 and sys.argv[1]=='-n', sys.argv
try:fcntl.flock(int(sys.argv[2]),fcntl.LOCK_EX|fcntl.LOCK_NB)
except BlockingIOError:sys.exit(1)
'''


class Releases(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.folder = Path(self.temp.name)
        self.bin = self.folder / 'bin'
        self.bin.mkdir()
        for name in ['docker', 'ssh', 'scp', 'uname', 'git', 'gitleaks', 'trivy', 'npm', 'go']:
            p = self.bin / name
            p.write_text(FAKE)
            p.chmod(0o755)
        if shutil.which('flock') is None:
            (self.bin / 'flock').write_text(FLOCK)
            (self.bin / 'flock').chmod(0o755)
        self.log = self.folder / 'calls.jsonl'
        version_text = (ROOT / 'internal/buildinfo/buildinfo.go').read_text()
        self.version = next(line.split('"')[1] for line in version_text.splitlines() if line.startswith('const Version = '))
        self.env = dict(os.environ, PATH=str(self.bin) + os.pathsep + os.environ['PATH'],
                        CALL_LOG=str(self.log), TEST_IMAGE_ID=IMAGE_ID,
                        TEST_REGISTRY_DIGEST=REGISTRY_DIGEST,
                        TEST_OLD_ID=OLD_ID, TEST_OLD_CONTAINER=OLD_CONTAINER, TEST_APP_VERSION=self.version, IMAGE_TAG=PUBLISHED_IMAGE,
                        AGE_RECIPIENT='age1testrecipient')
        self.env.pop('RELEASE_SQLITE_VOLUME', None)
        self.env.pop('MEMORY_SQLITE_VOLUME', None)
        self.env.pop('RELEASE_MCP_CATALOG', None)
        self.env.pop('MEMORY_MCP_CATALOG', None)
        for key in ['DOCKER_HOST', 'DOCKER_CONTEXT', 'REMOTE_HOST', 'REMOTE_DIR', 'MEMORY_IMAGE', 'RELEASE_UPDATE_LOCK_FD']:
            self.env.pop(key, None)
        self.original = 'MEMORY_OAUTH_ISSUER=https://test.invalid/\nMEMORY_ALLOWED_SUBJECT=synthetic\nSECRET=do-not-print\nMEMORY_IMAGE=personal-memory:old\n'
        (self.folder / '.env').write_text(self.original)
        (self.folder / 'compose.yaml').write_text('services: {}\n')

    def run_script(self, script, *args, **overrides):
        return subprocess.run(['bash', str(ROOT / script), *args], cwd=self.folder,
                              env={**self.env, 'IMAGE_REPOSITORY': 'ghcr.io/example-owner/personal-memory', **overrides}, capture_output=True, text=True)

    def calls(self):
        return [json.loads(x) for x in self.log.read_text().splitlines()] if self.log.exists() else []

    def assertRefused(self, result, message):
        # The reason matters: any other failure would hide a missing check.
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(message, result.stderr)

    def test_dry_run_has_no_external_calls(self):
        r = self.run_script('scripts/deploy-from-mac.sh', '--dry-run', IMAGE_TAG='')
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.calls(), [])
        self.assertIn(f'personal-memory:{self.version}-', r.stdout)

    @unittest.skipUnless(Path('/proc/self/fd').is_dir(), 'ops/update.sh reads inherited descriptors from /proc (Linux)')
    def test_update_accepts_valid_inherited_lock_without_releasing_parent(self):
        with (self.folder / '.update.lock').open('a') as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            r = subprocess.run(['bash', str(ROOT / 'ops/update.sh'), IMAGE, IMAGE_ID],
                               cwd=self.folder, env={**self.env, 'RELEASE_UPDATE_LOCK_FD': str(lock.fileno())},
                               pass_fds=(lock.fileno(),), capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, r.stderr)
            with (self.folder / '.update.lock').open('a') as other:
                with self.assertRaises(BlockingIOError):
                    fcntl.flock(other, fcntl.LOCK_EX | fcntl.LOCK_NB)

    def test_update_rejects_descriptor_for_different_file_before_docker(self):
        with (self.folder / 'wrong.lock').open('a') as lock:
            r = subprocess.run(['bash', str(ROOT / 'ops/update.sh'), IMAGE, IMAGE_ID],
                               cwd=self.folder, env={**self.env, 'RELEASE_UPDATE_LOCK_FD': str(lock.fileno())},
                               pass_fds=(lock.fileno(),), capture_output=True, text=True)
        self.assertRefused(r, 'Verrou de livraison hérité invalide.')
        self.assertEqual(self.calls(), [])
        self.assertEqual((self.folder / '.env').read_text(), self.original)

    def test_update_rejects_closed_inherited_descriptor_before_docker(self):
        r = self.run_script('ops/update.sh', IMAGE, RELEASE_UPDATE_LOCK_FD='98765')
        self.assertRefused(r, 'Verrou de livraison hérité invalide.')
        self.assertEqual(self.calls(), [])

    def test_pi_cannot_build(self):
        r = self.run_script('scripts/deploy-from-mac.sh', FAKE_OS='Linux')
        self.assertRefused(r, 'Construire depuis le Mac')
        self.assertFalse(any(c['command'] == 'docker' for c in self.calls()))

    def test_update_requires_public_recipient_before_any_build(self):
        for value in ['', 'AGE-SECRET-KEY-TEST']:
            with self.subTest(value=value):
                r = self.run_script('scripts/deploy-from-mac.sh', AGE_RECIPIENT=value)
                self.assertNotEqual(r.returncode, 0)
                self.assertIn('AGE_RECIPIENT', r.stderr)
                self.assertFalse(any(c['command'] in ('docker', 'ssh') for c in self.calls()))

    def test_remote_context_cannot_build(self):
        r = self.run_script('scripts/deploy-from-mac.sh', FAKE_ENDPOINT='ssh://raspberrypi')
        self.assertRefused(r, 'Le contexte Docker doit utiliser le moteur local du Mac.')
        self.assertFalse(any('build' in c['args'] for c in self.calls()))

    def test_prepare_publishes_then_pulls_without_updating(self):
        r = self.run_script('scripts/deploy-from-mac.sh', '--prepare-only')
        self.assertEqual(r.returncode, 0, r.stderr)
        calls = self.calls()
        self.assertTrue(any('--platform' in c['args'] and 'linux/arm64' in c['args'] for c in calls))
        build_index = next(i for i, c in enumerate(calls) if c['args'][2:4] == ['buildx', 'build'])
        build = calls[build_index]['args']
        self.assertIn('--load', build)
        self.assertIn('RELEASE_SECURITY=true', build)
        self.assertIn('VCS_REF=' + 'a' * 40, build)
        self.assertIn('VCS_MODIFIED=false', build)
        stamp = next(a.removeprefix('BUILD_DATE=') for a in build if a.startswith('BUILD_DATE='))
        self.assertRegex(stamp, r'^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$')
        self.assertIn('org.opencontainers.image.created=' + stamp, build)
        secrets_index = next(i for i, c in enumerate(calls) if c['command'] == 'gitleaks')
        self.assertLess(secrets_index, build_index)
        npm = [(i, c['args']) for i, c in enumerate(calls) if c['command'] == 'npm']
        self.assertEqual([args[:2] for _, args in npm], [['ci', '--ignore-scripts'], ['run', 'test:web:browsers'], ['run', 'test:web']])
        self.assertLess(secrets_index, npm[0][0])
        self.assertLess(npm[-1][0], build_index)
        self.assertEqual(calls[secrets_index]['args'][-1], build[-1])
        scan = next(i for i,c in enumerate(calls) if c['command'] == 'trivy' and c['args'][-1] == IMAGE_ID)
        push = next(i for i,c in enumerate(calls) if c['args'][2:4] == ['image', 'push'])
        self.assertLess(scan, push)
        self.assertTrue(any(c['command'] == 'ssh' and 'docker pull' in c['args'][-1] and PINNED_IMAGE in c['args'][-1] for c in calls))
        self.assertFalse(any('save' in c['args'] or 'docker image load' in c['args'][-1] for c in calls))
        self.assertTrue(any(c['command'] == 'scp' and any(a.endswith('/ops/backup.sh') for a in c['args']) for c in calls))
        self.assertFalse(any(c['command'] == 'ssh' and './ops/update.sh' in c['args'][-1] for c in calls))

    def test_dirty_checkout_cannot_build_or_publish(self):
        r = self.run_script('scripts/deploy-from-mac.sh', '--publish-only', FAKE_DIRTY='1')
        self.assertRefused(r, 'Utiliser un checkout propre du commit à livrer.')
        self.assertFalse(any(c['command'] in {'docker', 'ssh', 'scp', 'gitleaks', 'trivy'} for c in self.calls()))

    def test_security_failure_blocks_publication_and_transfer(self):
        for failure in ('gitleaks', 'web-tests', 'govulncheck', 'trivy', 'inventory', 'vulnerability'):
            with self.subTest(failure=failure):
                self.log.unlink(missing_ok=True)
                r = self.run_script('scripts/deploy-from-mac.sh', '--prepare-only', FAKE_SECURITY_FAIL=failure)
                self.assertNotEqual(r.returncode, 0)
                self.assertFalse(any('push' in c['args'] or c['command'] == 'scp' for c in self.calls()))

    def test_published_image_must_match_scanned_image(self):
        r = self.run_script('scripts/deploy-from-mac.sh', FAKE_PUBLISHED_ID=OLD_ID)
        self.assertRefused(r, 'L’image GHCR ne correspond pas à l’image scannée.')
        self.assertFalse(any(c['command'] == 'ssh' and '--ghcr-image' in c['args'][-1] for c in self.calls()))

    def test_wrong_architecture_stops_before_transfer(self):
        r = self.run_script('scripts/deploy-from-mac.sh', FAKE_PLATFORM='linux/amd64')
        self.assertRefused(r, 'Image candidate non ARM64.')
        self.assertFalse(any(c['command'] == 'scp' for c in self.calls()))

    def test_publish_only_never_contacts_pi(self):
        r = self.run_script('scripts/deploy-from-mac.sh', '--publish-only')
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn(PINNED_IMAGE, r.stdout)
        self.assertFalse(any(c['command'] in ['ssh','scp'] for c in self.calls()))

    def test_invalid_registry_digest_cannot_change_pi(self):
        r = self.run_script('scripts/deploy-from-mac.sh', TEST_REGISTRY_DIGEST='invalid; command')
        self.assertRefused(r, 'Empreinte GHCR absente ou invalide')
        self.assertFalse(any(c['command'] == 'scp' for c in self.calls()))
        self.assertFalse(any(c['command'] == 'ssh' and '--ghcr-image' in c['args'][-1] for c in self.calls()))

    def test_update_pins_published_digest(self):
        r = self.run_script('scripts/deploy-from-mac.sh')
        self.assertEqual(r.returncode, 0, r.stderr)
        calls = self.calls()
        handoff = [i for i, c in enumerate(calls) if c['command'] == 'ssh' and '--ghcr-image' in c['args'][-1]]
        self.assertEqual(len(handoff), 1)
        manifest = next(i for i, c in enumerate(calls) if 'imagetools' in c['args'])
        self.assertLess(manifest, handoff[0])
        for expected in [PINNED_IMAGE, IMAGE_ID, OLD_CONTAINER]:
            self.assertIn(expected, calls[handoff[0]]['args'][-1])
        self.assertFalse(any(c['command'] == 'scp' for c in calls))

    def test_failed_handoff_is_reported_as_release_failure(self):
        r = self.run_script('scripts/deploy-from-mac.sh', FAKE_HANDOFF_FAIL='1')
        self.assertNotEqual(r.returncode, 0)
        self.assertIn(PINNED_IMAGE, r.stdout)
        self.assertTrue(any(c['command'] == 'ssh' and '--ghcr-image' in c['args'][-1] for c in self.calls()))
        self.assertFalse(any(c['command'] == 'scp' for c in self.calls()))

    def test_failed_pi_preflight_blocks_publication(self):
        r = self.run_script('scripts/deploy-from-mac.sh', FAKE_PREFLIGHT_FAIL='1')
        self.assertNotEqual(r.returncode, 0)
        self.assertFalse(any('push' in c['args'] for c in self.calls()))

    def test_failed_push_cannot_change_pi_runtime_files(self):
        r = self.run_script('scripts/deploy-from-mac.sh', FAKE_PUSH_FAIL='1')
        self.assertNotEqual(r.returncode, 0)
        self.assertTrue(any('push' in c['args'] for c in self.calls()))
        self.assertFalse(any(c['command'] == 'scp' for c in self.calls()))
        self.assertFalse(any(c['command'] == 'ssh' and '--ghcr-image' in c['args'][-1] for c in self.calls()))

    def test_registry_update_pulls_before_restart_and_persists_digest(self):
        r = self.run_script('ops/update.sh', PINNED_IMAGE)
        self.assertEqual(r.returncode, 0, r.stderr)
        calls=self.calls()
        pull=next(i for i,c in enumerate(calls) if c['args'][:1]==['pull'])
        up=next(i for i,c in enumerate(calls) if 'up' in c['args'])
        self.assertLess(pull,up)
        self.assertIn(PINNED_IMAGE,(self.folder/'.env').read_text())

    def test_registry_pull_failure_preserves_running_service_and_env(self):
        r = self.run_script('ops/update.sh', PINNED_IMAGE, FAKE_PULL_FAIL='1')
        self.assertNotEqual(r.returncode, 0)
        self.assertTrue(any(c['args'][:1] == ['pull'] for c in self.calls()))
        self.assertFalse(any('up' in c['args'] for c in self.calls()))
        self.assertEqual((self.folder/'.env').read_text(),self.original)

    def test_mutable_registry_tag_rejected_before_external_calls(self):
        r = self.run_script('ops/update.sh', PUBLISHED_IMAGE)
        self.assertRefused(r, 'Référence invalide : utiliser le digest GHCR immuable.')
        self.assertEqual(self.calls(),[])

    def test_concurrent_update_rejected(self):
        with (self.folder / '.update.lock').open('w') as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID)
        self.assertRefused(r, 'Une mise à jour est déjà en cours.')
        self.assertEqual(self.calls(), [])

    def test_stopped_stack_remains_stopped(self):
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, FAKE_STOPPED='1')
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertFalse(any('up' in c['args'] for c in self.calls()))
        self.assertEqual((self.folder / '.env').read_text(), self.original)

    def test_wrong_image_id_rejected(self):
        r = self.run_script('ops/update.sh', IMAGE, OLD_ID)
        self.assertRefused(r, 'Image locale différente de l’image attendue')
        self.assertFalse(any('up' in c['args'] for c in self.calls()))

    def test_sqlite_update_has_no_neo4j_dependency(self):
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, FAKE_DB_HEALTH='unhealthy')
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertFalse(any('neo4j' in c['args'] for c in self.calls()))

    def test_legacy_backend_cannot_switch_without_migration(self):
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, FAKE_BACKEND='neo4j')
        self.assertRefused(r, 'Changement de moteur détecté')
        self.assertFalse(any('up' in c['args'] for c in self.calls()))
        self.assertEqual((self.folder / '.env').read_text(), self.original)

    def test_success_persists_image_and_preserves_secrets(self):
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID)
        self.assertEqual(r.returncode, 0, r.stderr)
        saved = (self.folder / '.env').read_text()
        self.assertIn('SECRET=do-not-print\n', saved)
        self.assertEqual(saved.count('MEMORY_IMAGE='), 1)
        self.assertIn('MEMORY_IMAGE=' + IMAGE, saved)
        self.assertEqual((self.folder / '.env').stat().st_mode & 0o777, 0o600)
        self.assertNotIn('do-not-print', r.stdout + r.stderr)
        up = [c['args'] for c in self.calls() if 'up' in c['args']]
        self.assertEqual(len(up), 1)
        self.assertIn('--no-deps', up[0])
        self.assertIn('--no-build', up[0])
        self.assertEqual(up[0][-1], 'mcp')
        self.assertEqual(up[0][up[0].index('--pull')+1], 'never')

    def test_failed_health_rolls_back_without_changing_env(self):
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, FAKE_FAIL_UPDATE='1')
        self.assertRefused(r, 'Image précédente rétablie')
        up = [c for c in self.calls() if 'up' in c['args']]
        self.assertEqual(len(up), 2)
        self.assertEqual(up[-1]['override'], OLD_ID)
        self.assertEqual((self.folder / '.env').read_text(), self.original)
        self.assertEqual(list(self.folder.glob('.env.release-*')), [])

    def test_schema_upgrade_persists_only_the_verified_clone(self):
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, RELEASE_SQLITE_VOLUME='personal-memory-sqlite-v3-test')
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn('MEMORY_SQLITE_VOLUME=personal-memory-sqlite-v3-test', (self.folder/'.env').read_text())
        self.assertTrue(any(c['args'][:2] == ['volume','inspect'] for c in self.calls()))

    def test_failed_schema_upgrade_keeps_original_volume_configuration(self):
        original = self.original + 'MEMORY_SQLITE_VOLUME=original-volume\n'
        (self.folder/'.env').write_text(original)
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, RELEASE_SQLITE_VOLUME='candidate-volume', FAKE_FAIL_UPDATE='1')
        self.assertRefused(r, 'Image précédente rétablie')
        self.assertEqual((self.folder/'.env').read_text(), original)
        up = [c for c in self.calls() if 'up' in c['args']]
        self.assertEqual(up[-1]['override'], OLD_ID)
        self.assertNotIn('--env-file', up[-1]['args'])

    def test_frozen_service_can_activate_verified_clone(self):
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, RELEASE_SQLITE_VOLUME='candidate-volume', FAKE_RUNNING='0')
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertTrue(any('up' in c['args'] for c in self.calls()))

    def test_invalid_clone_volume_cannot_touch_service(self):
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, RELEASE_SQLITE_VOLUME='bad;volume')
        self.assertRefused(r, 'Nom de volume SQLite invalide')
        self.assertEqual(self.calls(), [])

    def test_invalid_config_cannot_restart_service(self):
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, FAKE_BAD_CONFIG='1')
        self.assertNotEqual(r.returncode, 0)
        self.assertTrue(any('config' in c['args'] for c in self.calls()))
        self.assertFalse(any('up' in c['args'] for c in self.calls()))

    def test_catalog_release_persists_with_image(self):
        (self.folder/'.env').write_text(self.original + 'MEMORY_MCP_CATALOG=legacy\n')
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, RELEASE_MCP_CATALOG='domain-v1', MEMORY_MCP_CATALOG='admin-v1')
        self.assertEqual(r.returncode, 0, r.stderr)
        saved = (self.folder/'.env').read_text()
        self.assertEqual(saved.count('MEMORY_MCP_CATALOG='), 1)
        self.assertIn('MEMORY_MCP_CATALOG=domain-v1\n', saved)
        self.assertTrue(all(c['catalog_override'] is None for c in self.calls() if c['args'][:1] == ['compose']))

    def test_failed_catalog_release_restores_old_configuration(self):
        original = self.original + 'MEMORY_MCP_CATALOG=legacy\n'
        (self.folder/'.env').write_text(original)
        r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, RELEASE_MCP_CATALOG='domain-v1', MEMORY_MCP_CATALOG='domain-v1', FAKE_FAIL_UPDATE='1')
        self.assertRefused(r, 'Image précédente rétablie')
        self.assertEqual((self.folder/'.env').read_text(), original)
        rollback = [c for c in self.calls() if 'up' in c['args']][-1]
        self.assertEqual(rollback['override'], OLD_ID)
        self.assertIsNone(rollback['catalog_override'])
        self.assertNotIn('--env-file', rollback['args'])

    def test_invalid_catalog_rejected_before_external_calls(self):
        for catalog in ('invalid', 'legacy', 'admin-v1'):
            r = self.run_script('ops/update.sh', IMAGE, IMAGE_ID, RELEASE_MCP_CATALOG=catalog)
            self.assertRefused(r, 'Catalogue MCP invalide')
            self.assertEqual(self.calls(), [], catalog)


if __name__ == '__main__':
    unittest.main(verbosity=2)
