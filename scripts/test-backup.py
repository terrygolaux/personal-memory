#!/usr/bin/env python3
"""Check online backup orchestration without Docker or personal data."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / 'ops/backup.sh'

class Backups(unittest.TestCase):
    def invoke(self, failure='', recipient=True):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        root = Path(self.temp.name)
        bin_dir = root / 'bin'
        bin_dir.mkdir()
        fake = '''#!/usr/bin/env python3
import json, os, pathlib, sys
name=pathlib.Path(sys.argv[0]).name
with open(os.environ['CALL_LOG'],'a') as f: f.write(json.dumps([name,*sys.argv[1:]])+'\\n')
if os.environ.get('FAIL_COMMAND') == name:
 if name == 'age': pathlib.Path(sys.argv[sys.argv.index('-o')+1]).write_bytes(b'incomplete archive')
 sys.exit(1)
if name == 'docker':
 args=sys.argv[1:]
 assert args[:2] == ['compose','run'], args
 assert '--no-deps' in args and args[args.index('--pull')+1] == 'never', args
 mount=args[args.index('-v')+1]
 destination=pathlib.Path(mount.rsplit(':',1)[0])/'memory.sqlite'
 destination.write_bytes(b'coherent fictitious snapshot')
else:
 args=sys.argv[1:]; source=pathlib.Path(args[-1])
 assert source.read_bytes() == b'coherent fictitious snapshot'
 pathlib.Path(args[args.index('-o')+1]).write_bytes(b'encrypted fictitious archive')
'''
        for name in ['docker','age']:
            path = bin_dir / name
            path.write_text(fake)
            path.chmod(0o755)
        env = dict(os.environ, PATH=str(bin_dir)+os.pathsep+os.environ['PATH'], CALL_LOG=str(root/'calls'), FAIL_COMMAND=failure)
        env.pop('AGE_RECIPIENT',None)
        if recipient:
            env['AGE_RECIPIENT']='public-test-recipient'
        result = subprocess.run(['/bin/sh',str(SCRIPT)],cwd=root,env=env,capture_output=True,text=True)
        calls = [json.loads(x) for x in (root/'calls').read_text().splitlines()] if (root/'calls').exists() else []
        return root,result,calls

    def test_online_success_is_encrypted_and_temp_removed(self):
        root,result,calls=self.invoke()
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertEqual([x[0] for x in calls],['docker','age'])
        self.assertEqual(len(list((root/'backups').glob('*.sqlite.age'))),1)
        self.assertEqual(list((root/'backups').glob('.snapshot-*')),[])
        self.assertEqual((root/'backups').stat().st_mode & 0o777,0o700)
        self.assertNotIn('down',calls[0]);self.assertNotIn('stop',calls[0]);self.assertNotIn('neo4j',calls[0])

    def test_snapshot_failure_never_encrypts_partial_data(self):
        root,result,calls=self.invoke('docker')
        self.assertNotEqual(result.returncode,0)
        self.assertEqual([x[0] for x in calls],['docker'])
        self.assertEqual(list((root/'backups').iterdir()),[])

    def test_encryption_failure_removes_plaintext(self):
        root,result,calls=self.invoke('age')
        self.assertNotEqual(result.returncode,0)
        self.assertEqual([x[0] for x in calls],['docker','age'])
        self.assertEqual(list((root/'backups').iterdir()),[])

    def test_missing_recipient_cannot_start_docker(self):
        root,result,calls=self.invoke(recipient=False)
        self.assertNotEqual(result.returncode,0)
        self.assertEqual(calls,[])

if __name__ == '__main__':
    unittest.main(verbosity=2)
