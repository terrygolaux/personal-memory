#!/usr/bin/env python3
"""Exercise icloud-pull.sh with fake SSH commands; never contact the Pi or iCloud."""
from datetime import datetime, timedelta, timezone
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
SNAPSHOT = '20260102T030405Z'
CONTENT = b'fictional encrypted snapshot'
# The fake NAS is a local folder; both commands record the host they were given.
FAKE = r'''#!/usr/bin/env python3
import os,shutil,sys
from pathlib import Path
name,a=Path(sys.argv[0]).name,sys.argv[1:]
with open(os.environ['CALL_LOG'],'a') as f:f.write(name+' '+' '.join(a)+'\n')
if os.environ.get('FAKE_UNREACHABLE')=='1':sys.exit(255)
nas=Path(os.environ['NAS_DIR'])
if name=='ssh':
 assert a[-1]=="ls -1 '%s'"%nas,a
 print('\n'.join(sorted(p.name for p in nas.iterdir())))
else:
 host,path=a[-2].split(':',1)
 assert host=='test-pi' and Path(path).is_relative_to(nas),a
 if not Path(path).is_file():sys.exit(1)
 shutil.copy(path,a[-1])
'''


@unittest.skipUnless(sys.platform == 'darwin', 'icloud-pull.sh only runs on macOS')
class ICloudPull(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.folder = Path(temp.name)
        self.nas, self.target, self.work = (self.folder / name for name in ('nas', 'icloud', 'work'))
        self.bin = self.folder / 'bin'
        for folder in (self.nas, self.target, self.work, self.bin):
            folder.mkdir()
        for name in ('ssh', 'scp'):
            (self.bin / name).write_text(FAKE)
            (self.bin / name).chmod(0o755)
        self.log = self.folder / 'calls.log'

    def snapshot(self, name=SNAPSHOT, content=CONTENT, digest=None):
        folder = self.nas / name
        folder.mkdir()
        (folder / 'memory.sqlite.age').write_bytes(content)
        (folder / 'manifest.json').write_text(json.dumps({'encrypted_sha256': digest or hashlib.sha256(content).hexdigest()}))

    def pull(self, *args, **overrides):
        env = dict(os.environ, PATH=str(self.bin) + os.pathsep + os.environ['PATH'], CALL_LOG=str(self.log),
                   REMOTE_HOST='test-pi', NAS_DIR=str(self.nas), ICLOUD_DIR=str(self.target), TMPDIR=str(self.work))
        env.pop('MAX_AGE_HOURS', None)
        result = subprocess.run(['bash', str(ROOT / 'scripts/icloud-pull.sh'), *args], env={**env, **overrides},
                                capture_output=True, text=True)
        self.assertEqual(list(self.work.iterdir()), [], 'temporary files left behind')
        self.assertEqual(list(self.target.glob('.*')), [], 'partial copy left behind')
        return result

    def refused(self, message, *args, **overrides):
        result = self.pull(*args, **overrides)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(message, result.stderr)

    def copy(self, name=SNAPSHOT):
        return self.target / f'memory-{name}.sqlite.age'

    def test_latest_snapshot_is_copied_privately_and_verified(self):
        recent = (datetime.now(timezone.utc) - timedelta(minutes=5)).strftime('%Y%m%dT%H%M%SZ')
        self.snapshot(content=b'older')
        self.snapshot(recent)
        for other in ('releases', '99999999T999999Z.partial'):
            (self.nas / other).mkdir()
        result = self.pull()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn('ATTENTION', result.stderr)
        self.assertEqual([p.name for p in self.target.iterdir()], [self.copy(recent).name])
        self.assertEqual(self.copy(recent).read_bytes(), CONTENT)
        self.assertEqual(self.copy(recent).stat().st_mode & 0o777, 0o600)

    def test_stale_backups_are_reported_but_still_copied(self):
        self.snapshot()
        result = self.pull()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn('ATTENTION', result.stderr)
        self.assertEqual(self.copy().read_bytes(), CONTENT)

    def test_repeating_a_copy_downloads_nothing(self):
        self.snapshot()
        self.assertEqual(self.pull(SNAPSHOT).returncode, 0)
        self.log.unlink()
        result = self.pull(SNAPSHOT)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn('déjà présent et conforme', result.stdout)
        self.assertNotIn('memory.sqlite.age', self.log.read_text())

    def test_different_existing_copy_is_never_overwritten(self):
        self.snapshot()
        self.copy().write_bytes(b'something else')
        self.refused('fichier laissé tel quel', SNAPSHOT)
        self.assertEqual(self.copy().read_bytes(), b'something else')

    def test_corrupt_download_is_discarded(self):
        self.snapshot(digest='0' * 64)
        self.refused('somme SHA-256 différente du manifeste', SNAPSHOT)
        self.assertFalse(self.copy().exists())

    def test_incomplete_snapshot_is_refused(self):
        self.snapshot()
        (self.nas / SNAPSHOT / 'memory.sqlite.age').unlink()
        self.refused(f'copie du snapshot {SNAPSHOT} impossible', SNAPSHOT)
        (self.nas / SNAPSHOT / 'manifest.json').unlink()
        self.refused(f'manifeste du snapshot {SNAPSHOT} introuvable', SNAPSHOT)

    def test_unavailable_source_or_destination(self):
        self.refused('aucun snapshot dans')
        self.refused('Pi ou NAS injoignable', FAKE_UNREACHABLE='1')
        self.refused('dossier de destination absent', ICLOUD_DIR=str(self.folder / 'missing'))

    def test_invalid_snapshot_name_is_refused_before_any_connection(self):
        for name in ('latest', '../20260102T030405Z', SNAPSHOT + "';ls"):
            self.refused('nom de snapshot invalide', name)
        self.assertFalse(self.log.exists())


if __name__ == '__main__':
    unittest.main(verbosity=2)
