#!/usr/bin/env python3
"""ARM64 releases with online backup, offline rehearsal and rollback."""
import argparse
import contextlib
import datetime as dt
import fcntl
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import signal
import sqlite3
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit
import uuid

SOURCE = Path(__file__).resolve().parents[1]
# Any GHCR account: the owner is chosen by the installer, not by the sources.
REGISTRY_PATTERN = r'ghcr\.io/[a-z0-9][a-z0-9._-]*/personal-memory'
RUNTIME_FILES = {'compose.yaml': 'deploy/compose.yaml', 'ops/update.sh': 'ops/update.sh', 'backup.sh': 'ops/backup.sh'}
TAGS = 'sqlite_fts5 sqlite_omit_load_extension netgo osusergo'
RUNTIME_KEYS = ('Env', 'User', 'Entrypoint', 'Healthcheck', 'WorkingDir', 'ExposedPorts')
LIMITS = ['--network', 'none', '--read-only', '--user', '1000:1000',
          '--memory', '128m', '--memory-swap', '128m', '--cpus', '0.5',
          '--pids-limit', '32', '--cap-drop', 'ALL', '--security-opt', 'no-new-privileges']
class ReleaseError(RuntimeError):
    pass


def require(condition, message):
    if not condition:
        raise ReleaseError(message)


def digest(path):
    with Path(path).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def write_json(path, value):
    path.write_text(json.dumps(value, indent=2, ensure_ascii=False) + '\n')


def database_state(path):
    """Compare logical contents and schema; VACUUM need not preserve file bytes."""
    with contextlib.closing(sqlite3.connect(path.resolve().as_uri() + '?mode=ro', uri=True)) as db:
        require(db.execute('PRAGMA integrity_check').fetchall() == [('ok',)], 'Intégrité SQLite invalide.')
        require(not db.execute('PRAGMA foreign_key_check').fetchall(), 'Clés étrangères SQLite invalides.')
        schema = db.execute('SELECT type,name,tbl_name,sql FROM sqlite_master ORDER BY type,name').fetchall()
        tables = {}
        for (name,) in db.execute("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name").fetchall():
            quoted = '"' + name.replace('"', '""') + '"'
            columns = [row[1] for row in db.execute('PRAGMA table_info(' + quoted + ')')]
            order = ','.join('"' + col.replace('"', '""') + '" COLLATE BINARY' for col in columns)
            checksum, count = hashlib.sha256(), 0
            for row in db.execute('SELECT * FROM ' + quoted + ' ORDER BY ' + order):
                payload = repr(row).encode()
                checksum.update(len(payload).to_bytes(8, 'big'))
                checksum.update(payload)
                count += 1
            tables[name] = {'count': count, 'sha256': checksum.hexdigest()}
        version = db.execute('SELECT max(version) FROM graph_migrations').fetchone()[0]
        return {'schema_version': version, 'schema_sha256': hashlib.sha256(repr(schema).encode()).hexdigest(), 'tables': tables}


def runtime_assets(source):
    base = source / 'internal/server/web'
    assets = {'/graph/': digest(base / 'index.html')}
    for path in sorted((base / 'assets').rglob('*')):
        if path.is_file() and path.suffix in ('.js', '.css', '.png', '.ttf', '.woff2', '.svg'):
            assets['/graph/' + path.relative_to(base).as_posix()] = digest(path)
    return assets


def application_version(source):
    match = re.search(r'const Version = "([0-9]+\.[0-9]+\.[0-9]+)"', (source / 'internal/buildinfo/buildinfo.go').read_text())
    require(match is not None, 'Version applicative introuvable.')
    return match[1]


def registry_manifest(source, revision):
    require(re.fullmatch(r'[a-f0-9]{40,64}', revision), 'Révision Git invalide.')
    schema = re.search(r'^const GraphStorageSchemaVersion = (\d+)$', (source / 'internal/memory/sqlite.go').read_text(), re.M)
    require(schema is not None, 'Version du schéma SQLite introuvable.')
    return {'revision': revision, 'version': application_version(source), 'schema_version': int(schema[1]),
            'files': {target: digest(source / path) for target, path in RUNTIME_FILES.items()},
            'assets': runtime_assets(source)}


class Release:
    def __init__(self, args, source=SOURCE):
        self.args, self.source = args, source.resolve()
        self.root = args.deploy_dir.resolve()
        self.env = {k: v for k, v in os.environ.items() if not k.startswith(('MEMORY_', 'RELEASE_'))}
        self.lock_fd = None
        self.saved = None

    def run(self, args, *, cwd=None, capture=False, env=None, pass_fds=(), timeout=3600):
        result = subprocess.run([str(a) for a in args], cwd=cwd or self.source,
                                env=env or self.env, check=True, text=True,
                                stdout=subprocess.PIPE if capture else None,
                                timeout=timeout, pass_fds=pass_fds)
        return result.stdout.strip() if capture else ''

    def log(self, message):
        print(f'{dt.datetime.now(dt.timezone.utc).isoformat()} {message}', flush=True)

    def git(self, *args):
        return self.run(['git', *args], capture=True)

    def inspect(self, name):
        return json.loads(self.run(['docker', 'inspect', name], capture=True))[0]

    def image(self, name):
        return json.loads(self.run(['docker', 'image', 'inspect', name], capture=True))[0]

    def current(self):
        cid = self.run(['docker', 'compose', 'ps', '-a', '-q', 'mcp'], cwd=self.root, capture=True)
        require(bool(cid) and '\n' not in cid, 'Un seul service MCP existant est requis.')
        state = self.inspect(cid)
        require(state['State']['Running'] and state['State'].get('Health', {}).get('Status') == 'healthy',
                'Le MCP doit déjà être actif et healthy ; première activation séparée.')
        values = dict(value.split('=', 1) for value in state['Config']['Env'])
        require(values.get('MEMORY_STORE') == 'sqlite', 'Cette procédure exige SQLite.')
        require(state['Config'].get('User') == '1000:1000', 'Le runtime doit utiliser UID/GID 1000.')
        mounts = [m for m in state['Mounts'] if m['Destination'] == '/data']
        require(len(mounts) == 1 and mounts[0]['Type'] == 'volume', 'Un volume Docker SQLite nommé est requis.')
        require(values.get('MEMORY_DB_PATH') == '/data/memory.sqlite', 'Chemin SQLite non pris en charge.')
        resource = urlsplit(values.get('MEMORY_MCP_RESOURCE_URL', ''))
        require(resource.scheme == 'https' and resource.netloc and resource.path == '/mcp'
                and not resource.username and not resource.query and not resource.fragment, 'Origine HTTPS MCP invalide.')
        self.origin = f'https://{resource.netloc}'
        self.web = bool(values.get('MEMORY_WEB_CLIENT_ID') and values.get('MEMORY_WEB_CLIENT_SECRET'))
        return state

    def plan(self):
        self.version = application_version(self.source)
        self.revision = self.git('rev-parse', 'HEAD')
        require(re.fullmatch(r'[a-f0-9]{40,64}', self.revision), 'Révision Git invalide.')
        self.log(f'Version {self.version} · commit {self.revision} · déploiement {self.root}')
        if self.args.dry_run:
            mode = 'activation du dossier préparé ' + str(self.args.activate) if self.args.activate else 'scans, tests, compilation native et image locale'
            self.log(f'Simulation : {mode} ; sauvegarde chiffrée, copie isolée, comparaison complète et archive NAS {self.args.nas_dir}.')
            self.log('Préparation seule, sans redémarrage.' if self.args.prepare_only else 'Puis activation via ops/update.sh, contrôles HTTPS et retour arrière automatique.')
            return False
        return True

    def source_clean(self):
        require(not self.git('status', '--porcelain', '--untracked-files=normal'),
                'Commiter les sources avant livraison ; un build modifié est refusé.')
        require(self.git('rev-parse', 'HEAD') == self.revision, 'Le commit a changé pendant la livraison.')

    def check_host(self, tools):
        require(platform.system() == 'Linux' and platform.machine() in ('aarch64', 'arm64'), 'Exécuter sur un hôte Linux ARM64.')
        require(os.geteuid() == 1000, 'Exécuter sous UID 1000 pour que les auxiliaires SQLite accèdent aux dossiers privés.')
        for tool in tools:
            require(shutil.which(tool), f'Outil requis : {tool}')
        require(self.root.is_dir() and (self.root / '.env').is_file(), 'Dossier de déploiement ou .env absent.')

    def check_docker(self):
        require(self.env.get('DOCKER_HOST', 'unix://').startswith('unix://'), 'DOCKER_HOST distant refusé.')
        context = self.run(['docker', 'context', 'show'], capture=True)
        self.docker_endpoint = self.run(['docker', 'context', 'inspect', context, '--format', '{{.Endpoints.docker.Host}}'], capture=True)
        require(self.docker_endpoint.startswith('unix://'), 'Le moteur Docker doit être local.')

    def preflight(self):
        tools = ('git', 'go', 'gcc', 'readelf', 'docker', 'nice', 'curl', 'age', 'findmnt', 'bash', 'tar', 'trivy')
        if not self.args.activate:
            tools += ('gitleaks', 'govulncheck')
        self.check_host(tools)
        self.source_clean()
        require((self.root / 'compose.yaml').read_bytes() == (self.source / 'deploy/compose.yaml').read_bytes(),
                'Compose diffère des sources : traiter le changement de configuration séparément.')
        self.check_docker()
        required = re.search(r'^go ([0-9.]+)$', (self.source / 'go.mod').read_text(), re.M)[1]
        require(self.run(['go', 'version'], capture=True).startswith('go version go' + required + ' '), 'Version Go différente de go.mod.')
        recipient = self.args.age_recipient_file or self.root / 'ops/age-recipient.txt'
        self.recipient = recipient.read_text().strip()
        require(bool(self.recipient) and '\n' not in self.recipient, 'Destinataire age invalide.')
        self.check_nas()

    def check_configuration(self, old):
        # Resolve .env without printing it: even an unchanged Compose file can
        # select a different volume or credentials through its interpolation.
        config = json.loads(self.run(['docker', 'compose', 'config', '--format', 'json'], cwd=self.root, capture=True))
        service = config['services']['mcp']
        values = dict(value.split('=', 1) for value in old['Config']['Env'])
        require(all(values.get(key, '') == str(value or '') for key, value in service['environment'].items()),
                'La configuration .env diffère du conteneur actif ; appliquer ce changement séparément.')
        require(self.image(service['image'])['Id'] == old['Image'], 'L’image configurée diffère du conteneur actif.')
        data = [v for v in service['volumes'] if v['target'] == '/data']
        actual = next(m['Name'] for m in old['Mounts'] if m['Destination'] == '/data')
        require(len(data) == 1 and data[0]['type'] == 'volume'
                and config['volumes'][data[0]['source']]['name'] == actual,
                'Le volume configuré diffère du volume actif ; livraison arrêtée.')

    def check_nas(self):
        # Trigger the automount, then reject a local directory fallback or symlink escape.
        mount = self.args.nas_mount.resolve()
        mount.stat()
        actual = self.run(['findmnt', '-rn', '-t', 'cifs', '-M', mount, '-o', 'SOURCE'], capture=True, timeout=45)
        require(actual == self.args.nas_source, 'Montage CIFS NAS absent ou source inattendue.')
        require(self.args.nas_dir.resolve().is_relative_to(mount), 'Le dossier NAS doit rester dans le montage vérifié.')

    @contextlib.contextmanager
    def locked(self, name):
        with (self.root / name).open('a') as lock:
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError as error:
                raise ReleaseError(f'Opération déjà en cours : {name}') from error
            yield lock

    def packaging_runtime(self, active_id):
        # Reuse a compatible local ancestor, rather than adding every previous
        # application binary as another permanent layer on successive releases.
        base, seen = self.image(active_id), set()
        while base['Id'] not in seen:
            seen.add(base['Id'])
            reference = base['Config'].get('Labels', {}).get('org.opencontainers.image.base.name', '')
            if not re.fullmatch(r'(?:sha256:[a-f0-9]{64}|' + REGISTRY_PATTERN + r'@sha256:[a-f0-9]{64})', reference):
                break
            try:
                parent = self.image(reference)
            except subprocess.CalledProcessError:
                break
            layers = parent['RootFS']['Layers']
            if (parent['Architecture'] != 'arm64' or parent['Os'] != 'linux'
                    or base['RootFS']['Layers'][:len(layers)] != layers
                    or not all(base['Config'].get(key) == parent['Config'].get(key) for key in RUNTIME_KEYS)):
                break
            base = parent
        require(len(base['RootFS']['Layers']) <= 32, 'Trop de couches runtime ; reconstruire une base via la voie Mac/GHCR.')
        return base

    def scan_image(self, source, image_id):
        self.run([sys.executable, source / 'scripts/check-release-image.py', self.docker_endpoint, image_id], cwd=source)

    def build(self, old, source):
        base = self.packaging_runtime(old['Image'])
        self.log('Scans Gitleaks et govulncheck, tests Go et compilation ARM64 statique.')
        self.run(['gitleaks', 'dir', '--config', source / '.gitleaks.toml', '--redact=100', '--no-banner', source], cwd=source)
        env = {**self.env, 'CGO_ENABLED': '1', 'GOMAXPROCS': '1', 'GOMEMLIMIT': '256MiB'}
        prefix = ['nice', '-n', '10', 'go']
        self.run(['nice', '-n', '10', 'govulncheck', '-tags', TAGS.replace(' ', ','), './cmd/memory'], cwd=source, env=env)
        self.run([*prefix, 'test', '-p', '1', '-tags', TAGS, './...'], cwd=source, env=env)
        self.run([*prefix, 'vet', '-p', '1', '-tags', TAGS, './...'], cwd=source, env=env)
        self.source_clean()
        build_dir = self.saved / 'build'
        build_dir.mkdir(mode=0o700)
        stamp = dt.datetime.now(dt.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')
        tag = self.args.image_tag or 'personal-memory:' + self.saved.name.removeprefix('local-release-')
        require(re.fullmatch(r'personal-memory:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}', tag), 'Tag local invalide.')
        existing = self.run(['docker', 'image', 'ls', '--quiet', '--filter', 'reference=' + tag], capture=True)
        require(not existing, 'Le tag existe déjà ; choisir un nouveau tag ou --activate.')
        flags = (f'-s -w -linkmode external -extldflags -static -X personal-memory/internal/buildinfo.revision={self.revision} '
                 f'-X personal-memory/internal/buildinfo.modified=false -X personal-memory/internal/buildinfo.builtAt={stamp}')
        self.run([*prefix, 'build', '-buildvcs=false', '-p', '1', '-tags', TAGS, '-ldflags', flags,
                  '-o', build_dir / 'memory', './cmd/memory'], cwd=source, env=env)
        elf = self.run(['readelf', '-h', '-l', build_dir / 'memory'], capture=True)
        require('AArch64' in elf and 'INTERP' not in elf, 'Le binaire doit être ARM64 et statique.')
        self.source_clean()
        base_tag = 'personal-memory:runtime-' + uuid.uuid4().hex
        self.run(['docker', 'tag', base['Id'], base_tag])
        (build_dir / 'Dockerfile').write_text(f'ARG RUNTIME_IMAGE={base_tag}\nFROM ${{RUNTIME_IMAGE}}\nCOPY --chmod=0555 memory /memory\n')
        try:
            self.run(['docker', 'build', '--pull=false', '--network=none', '--build-arg', 'RUNTIME_IMAGE=' + base_tag,
                      '--label', 'org.opencontainers.image.revision=' + self.revision,
                      '--label', 'org.opencontainers.image.created=' + stamp,
                      '--label', 'org.opencontainers.image.version=' + self.version,
                      '--label', 'org.opencontainers.image.base.name=' + base['Id'], '--tag', tag, build_dir])
        finally:
            self.run(['docker', 'image', 'rm', base_tag])
        image = self.image(tag)
        require(image['Architecture'] == 'arm64' and image['Os'] == 'linux', 'Architecture image invalide.')
        require(image['RootFS']['Layers'][:-1] == base['RootFS']['Layers'], 'Couches runtime modifiées.')
        require(all(image['Config'].get(key) == base['Config'].get(key) for key in RUNTIME_KEYS), 'Configuration runtime modifiée.')
        self.scan_image(source, image['Id'])
        proof = {'format': 2, 'version': self.version, 'revision': self.revision, 'modified': False,
                 'built_at': stamp, 'image': tag, 'image_id': image['Id'], 'runtime_base_id': old['Image'],
                 'packaging_base_id': base['Id'],
                 'binary_sha256': digest(build_dir / 'memory'), 'assets': runtime_assets(source) if self.web else {}}
        self.run(['docker', 'image', 'save', '-o', self.saved / 'image.tar', tag])
        proof['image_archive_sha256'] = digest(self.saved / 'image.tar')
        write_json(self.saved / 'build.json', proof)
        return proof

    def prepared(self, source):
        self.saved = self.args.activate.resolve()
        require(self.saved.is_relative_to((self.root / 'backups').resolve()), 'Le dossier préparé doit être sous deploy-dir/backups.')
        proof = json.loads((self.saved / 'build.json').read_text())
        require(proof.get('format') == 2 and proof.get('modified') is False,
                'Préparation sans les contrôles de sécurité actuels ; préparer une nouvelle image.')
        require(proof['revision'] == self.revision and proof['version'] == self.version, 'Revenir au commit préparé avant activation.')
        require(proof['image_archive_sha256'] == digest(self.saved / 'image.tar'), 'Archive image altérée.')
        require(proof['binary_sha256'] == digest(self.saved / 'build/memory'), 'Binaire préparé altéré.')
        require(proof['assets'] == (runtime_assets(source) if self.web else {}), 'Assets préparés différents des sources.')
        image = self.image(proof['image'])
        require(image['Id'] == proof['image_id'] and image['Architecture'] == 'arm64' and image['Os'] == 'linux', 'Image préparée différente ou absente ; charger son archive vérifiée si nécessaire.')
        labels = image['Config'].get('Labels', {})
        require(labels.get('org.opencontainers.image.revision') == self.revision and labels.get('org.opencontainers.image.version') == self.version, 'Provenance image préparée invalide.')
        return proof

    def http(self, path, work):
        with tempfile.TemporaryDirectory(prefix='https-', dir=work) as temporary:
            folder = Path(temporary)
            status = int(self.run(['curl', '--disable', '--silent', '--show-error', '--proto', '=https',
                                  '--max-time', '20', '--output', folder / 'body', '--write-out', '%{http_code}',
                                  self.origin + path], capture=True, timeout=30))
            return status, (folder / 'body').read_bytes()

    def check_http(self, work, assets=None):
        expected = {'/health/ready': 200, '/mcp': 401}
        if self.web:
            expected.update({'/graph/': 200, '/graph/api/session': 401, '/graph/api/schema': 401, '/graph/api/entities': 401})
        checks = {}
        for path, status in expected.items():
            actual, _ = self.http(path, work)
            require(actual == status, f'Contrôle HTTPS {path} : {actual}, attendu {status}.')
            checks[path] = {'status': actual}
        for path, checksum in (assets or {}).items():
            status, body = self.http(path, work)
            require(status == 200 and hashlib.sha256(body).hexdigest() == checksum, f'Asset HTTPS différent : {path}')
            checks[path] = {'status': status, 'sha256': checksum}
        return checks

    def rehearsal(self, old, proof, attempt):
        name = 'personal-memory-rehearsal-' + uuid.uuid4().hex
        volume = name + '-data'
        runtime_env = attempt / 'runtime.env'
        created = volume_created = False
        try:
            require(all('\n' not in value and '\r' not in value for value in old['Config']['Env']), 'Variable runtime multiligne non prise en charge.')
            runtime_env.write_text('\n'.join(old['Config']['Env']) + '\n')
            self.run(['docker', 'volume', 'create', volume])
            volume_created = True
            self.run(['docker', 'create', '--name', name, *LIMITS, '--env-file', runtime_env,
                      '-v', volume + ':/data', proof['image_id']])
            created = True
            self.run(['docker', 'cp', '-a', attempt / 'before.sqlite', name + ':/data/memory.sqlite'])
            self.run(['docker', 'start', name])
            deadline = time.monotonic() + self.args.timeout
            while True:
                state = self.inspect(name)
                require(state['State']['Running'] and not state['State'].get('OOMKilled'), 'La copie isolée est arrêtée ou OOM.')
                try:
                    self.run(['docker', 'exec', name, '/memory', 'healthcheck'], capture=True, timeout=5)
                    break
                except subprocess.CalledProcessError:
                    require(time.monotonic() < deadline, 'Délai de santé de la copie isolée dépassé.')
                    time.sleep(1)
            logs = self.run(['docker', 'logs', name], capture=True)
            records = [json.loads(line) for line in logs.splitlines() if line.startswith('{')]
            require(any(row.get('msg') == 'server_ready' and row.get('version') == proof['version']
                        and row.get('revision') == proof['revision'] for row in records), 'Version/commit du binaire isolé incorrect.')
            self.run(['docker', 'exec', name, '/memory', 'backup', '/data/verified.sqlite'], timeout=180)
            self.run(['docker', 'cp', name + ':/data/verified.sqlite', attempt / 'verified.sqlite'])
            before, after = database_state(attempt / 'before.sqlite'), database_state(attempt / 'verified.sqlite')
            require(before == after, 'La copie a modifié le schéma ou les données ; procédure de migration dédiée requise.')
            write_json(attempt / 'verification.json', {'all_tables_unchanged': True, 'before': before, 'candidate': after})
        finally:
            # Never remove a production volume: only this UUID-owned rehearsal.
            try:
                if created:
                    self.run(['docker', 'rm', '-f', name], timeout=30)
                if volume_created:
                    self.run(['docker', 'volume', 'rm', volume], timeout=30)
            finally:
                runtime_env.unlink(missing_ok=True)

    def archive(self, attempt, proof):
        self.check_nas()
        archive = attempt / 'before.sqlite.age'
        self.run(['age', '-r', self.recipient, '-o', archive, attempt / 'before.sqlite'], timeout=180)
        metadata = {'sqlite_sha256': digest(attempt / 'before.sqlite'), 'encrypted_sha256': digest(archive)}
        files = {archive: archive.name, attempt / 'backup-proof.json': 'backup-proof.json',
                 attempt / 'verification.json': 'verification.json'}
        parent = self.args.nas_dir
        if self.saved is not None:
            parent /= self.saved.name
            metadata['image_archive_sha256'] = proof['image_archive_sha256']
            files.update({self.saved / 'image.tar': 'image.tar', self.saved / 'build.json': 'build.json'})
        else:
            files[attempt / 'candidate.json'] = 'candidate.json'
        write_json(attempt / 'backup-proof.json', metadata)
        parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        require(parent.resolve().is_relative_to(self.args.nas_mount.resolve()), 'Dossier NAS hors du montage vérifié.')
        destination = parent / attempt.name
        temporary = parent / ('.' + attempt.name + '-' + uuid.uuid4().hex + '.partial')
        temporary.mkdir(mode=0o700)
        for source, name in files.items():
            with source.open('rb') as src, (temporary / name).open('wb') as dst:
                shutil.copyfileobj(src, dst)
                dst.flush()
                os.fsync(dst.fileno())
            require(digest(temporary / name) == digest(source), f'Copie NAS invalide : {name}')
        temporary.rename(destination)
        return {**metadata, 'nas_directory': str(destination)}

    def snapshot(self, old, attempt, environment):
        (attempt / 'before.env').write_bytes(environment)
        shutil.copyfile(self.root / 'compose.yaml', attempt / 'before.compose.yaml')
        volume = next(m['Name'] for m in old['Mounts'] if m['Destination'] == '/data')
        write_json(attempt / 'previous.json', {'image': old['Config']['Image'], 'image_id': old['Image'], 'volume': volume})
        self.run(['docker', 'run', '--rm', *LIMITS, '-v', volume + ':/data', '-v', str(attempt) + ':/backups',
                  old['Image'], 'backup', '/backups/before.sqlite'], timeout=180)
        return database_state(attempt / 'before.sqlite')

    def update(self, image, image_id):
        # Inherit the same open lock description, avoiding a release/reacquire gap.
        env = {**self.env, 'RELEASE_UPDATE_LOCK_FD': str(self.lock_fd)}
        self.run(['bash', self.source / 'ops/update.sh', image, image_id], cwd=self.root,
                 env=env, pass_fds=(self.lock_fd,), timeout=max(420, self.args.timeout + 60))

    def verify_active(self, expected_id, volume):
        active = self.current()
        require(active['Image'] == expected_id and not active['State'].get('OOMKilled')
                and active['RestartCount'] == 0, 'Image active, OOM ou redémarrages inattendus.')
        require(next(m['Name'] for m in active['Mounts'] if m['Destination'] == '/data') == volume,
                'Le volume de production a changé.')
        return active

    def activate(self, old, proof, attempt, environment):
        volume = next(m['Name'] for m in old['Mounts'] if m['Destination'] == '/data')
        rollback_tag = 'personal-memory:rollback-' + uuid.uuid4().hex
        self.run(['docker', 'tag', old['Image'], rollback_tag])
        attempted = False
        try:
            require((self.root / '.env').read_bytes() == environment, 'Configuration modifiée pendant la préparation.')
            require(self.current()['Id'] == old['Id'], 'Le conteneur actif a changé pendant la préparation.')
            require(self.image(proof['image'])['Id'] == proof['image_id'], 'Le tag préparé a changé.')
            self.source_clean()
            attempted = True
            self.update(proof['image'], proof['image_id'])
            self.verify_active(proof['image_id'], volume)
            checks = self.check_http(attempt, proof['assets'])
            write_json(attempt / 'https-checks.json', checks)
            write_json(attempt / 'result.json', {'status': 'deployed', 'image_id': proof['image_id'], 'volume': volume,
                                               'activated_utc': dt.datetime.now(dt.timezone.utc).isoformat()})
        except BaseException:
            if attempted:
                self.log('Échec après activation ; retour à l’image précédente sur le même volume.')
                try:
                    # Do not require the failed candidate to be healthy before
                    # attempting recovery (current() deliberately requires health).
                    self.update(rollback_tag, old['Image'])
                    self.verify_active(old['Image'], volume)
                    # Restore the old config only if its original image reference still resolves identically.
                    try:
                        original_available = self.image(old['Config']['Image'])['Id'] == old['Image']
                    except subprocess.CalledProcessError:
                        original_available = False
                    if original_available:
                        replacement = attempt / 'rollback.env'
                        replacement.write_bytes(environment)
                        os.replace(replacement, self.root / '.env')
                    write_json(attempt / 'result.json', {'status': 'rolled_back', 'image_id': old['Image'], 'volume': volume})
                except BaseException as error:
                    write_json(attempt / 'result.json', {'status': 'rollback_failed', 'image_id': old['Image']})
                    raise ReleaseError('Retour arrière incomplet ; vérifier le MCP. Preuves : ' + str(attempt)) from error
            raise
        # Keep the pinned rollback tag: it may be needed even if the former tag changes.

    def execute(self):
        if not self.plan():
            return
        self.preflight()
        with self.locked('.update.lock') as lock, tempfile.TemporaryDirectory(prefix='personal-memory-source-') as temporary:
            self.lock_fd = lock.fileno()
            old = self.current()
            environment = (self.root / '.env').read_bytes()
            self.check_configuration(old)
            require((self.root / '.env').read_bytes() == environment, 'Configuration modifiée pendant les contrôles préalables.')
            archive = Path(temporary) / 'source.tar'
            source = Path(temporary) / 'source'
            source.mkdir()
            self.git('archive', '--output', archive, self.revision)
            self.run(['tar', '-xf', archive, '-C', source])
            if self.args.activate:
                proof = self.prepared(source)
                if old['Image'] == proof['image_id']:
                    self.check_http(self.saved, proof['assets'])
                    self.log('Image préparée déjà active et contrôlée ; aucun redémarrage.')
                    return
                require(old['Image'] == proof['runtime_base_id'], 'Le runtime a changé depuis la préparation ; préparer une nouvelle image.')
                self.scan_image(source, proof['image_id'])
            else:
                stamp = dt.datetime.now(dt.timezone.utc).strftime('%Y%m%dT%H%M%SZ')
                self.saved = self.root / 'backups' / f'local-release-{self.version}-{self.revision[:12]}-{stamp}-{uuid.uuid4().hex[:8]}'
                self.saved.mkdir(parents=True, mode=0o700)
                proof = self.build(old, source)
            attempt = self.saved / ('attempt-' + dt.datetime.now(dt.timezone.utc).strftime('%Y%m%dT%H%M%SZ') + '-' + uuid.uuid4().hex[:8])
            attempt.mkdir(mode=0o700)
            with self.locked('.backup.lock'):
                self.check_http(attempt)
                self.log('Snapshot en ligne et répétition sur copie isolée ; production toujours active.')
                self.snapshot(old, attempt, environment)
                self.rehearsal(old, proof, attempt)
                backup = self.archive(attempt, proof)
                write_json(attempt / 'backup-proof.json', backup)
                if self.args.prepare_only:
                    write_json(attempt / 'result.json', {'status': 'prepared', 'production_unchanged': True})
                    self.log(f'Préparation vérifiée ; aucun redémarrage. Activer : ./scripts/deploy-from-pi.sh --activate {self.saved}')
                    return
                self.activate(old, proof, attempt, environment)
                self.log(f'Livraison vérifiée. Preuves : {attempt}')


class RegistryRelease(Release):
    def __init__(self, args):
        super().__init__(args, args.deploy_dir)
        self.manifest = json.loads(args.ghcr_manifest.read_text())
        require(re.fullmatch(r'[a-f0-9]{40,64}', self.manifest['revision'])
                and re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+', self.manifest['version']), 'Provenance du manifeste invalide.')
        require(set(self.manifest['files']) == set(RUNTIME_FILES), 'Manifeste des fichiers d’exploitation incomplet.')

    def source_clean(self):
        for path, checksum in self.manifest['files'].items():
            require(digest(self.root / path) == checksum,
                    f'{path} diffère du commit ; appliquer la configuration séparément.')

    def check_nas(self):
        # Access the configured release directory to trigger the CIFS automount.
        self.args.nas_dir.stat()
        super().check_nas()

    def verify_active(self, expected_id, volume):
        active = super().verify_active(expected_id, volume)
        self.run(['docker', 'exec', active['Id'], '/memory', 'healthcheck'], capture=True, timeout=10)
        if expected_id == self.candidate_id:
            require(active['Config']['Image'] == self.args.ghcr_image, 'Digest GHCR actif inattendu.')
            logs = self.run(['docker', 'logs', active['Id']], capture=True, timeout=15)
            records = [json.loads(line) for line in logs.splitlines() if line.startswith('{')]
            require(any(row.get('msg') == 'server_ready' and row.get('revision') == self.manifest['revision']
                        and row.get('version') == self.manifest['version'] for row in records),
                    'Provenance du binaire actif inattendue.')
        return active

    def pull(self):
        image = self.args.ghcr_image
        self.run(['docker', 'pull', '--platform', 'linux/arm64', image], timeout=180)
        candidate = self.image(image)
        labels = candidate['Config']['Labels']
        # Docker stores can report the image config digest or the platform manifest digest as the local ID.
        require(candidate['Id'] in (self.args.scanned_config_digest, image.split('@')[1]) and image in candidate['RepoDigests']
                and candidate['Architecture'] == 'arm64' and candidate['Os'] == 'linux'
                and labels.get('org.opencontainers.image.revision') == self.manifest['revision']
                and labels.get('org.opencontainers.image.source')
                == 'https://github.com/' + image.split('@')[0].removeprefix('ghcr.io/'),
                'Digest, ID, architecture ou provenance GHCR inattendus.')
        self.candidate_id = candidate['Id']
        return {'image': image, 'image_id': self.candidate_id, 'scanned_config_digest': self.args.scanned_config_digest,
                'revision': self.manifest['revision'],
                'version': self.manifest['version'], 'assets': self.manifest['assets'] if self.web else {}}

    def execute(self):
        started = time.monotonic()
        self.check_host(('docker', 'curl', 'age', 'findmnt', 'bash'))
        self.check_docker()
        self.source_clean()
        recipient_file = self.args.age_recipient_file or self.root / 'ops/age-recipient.txt'
        self.recipient = recipient_file.read_text().strip()
        require(self.recipient == self.args.expected_age_recipient, 'Destinataire age différent de la clé de reprise.')
        self.check_nas()
        with self.locked('.update.lock') as lock, self.locked('.backup.lock'):
            self.lock_fd = lock.fileno()
            old = self.current()
            require(old['Id'] == self.args.expected_container, 'Le conteneur actif a changé depuis le début de la livraison.')
            environment = (self.root / '.env').read_bytes()
            self.check_configuration(old)
            require((self.root / '.env').read_bytes() == environment, 'Configuration modifiée pendant les contrôles préalables.')
            proof = self.pull()
            stamp = dt.datetime.now(dt.timezone.utc).strftime('%Y%m%dT%H%M%SZ')
            attempt = self.root / 'backups' / f'ghcr-release-{proof["version"]}-{proof["revision"][:12]}-{stamp}-{uuid.uuid4().hex[:8]}'
            attempt.mkdir(parents=True, mode=0o700)
            self.log(f'Preuves Pi : {attempt}')
            self.check_http(attempt)
            write_json(attempt / 'candidate.json', proof)
            try:
                before = self.snapshot(old, attempt, environment)
                require(before['schema_version'] == self.manifest['schema_version'],
                        'Schéma SQLite différent du commit ; appliquer la procédure de migration dédiée.')
                self.rehearsal(old, proof, attempt)
                backup = self.archive(attempt, proof)
                write_json(attempt / 'backup-proof.json', backup)
            finally:
                for database in ('before.sqlite', 'verified.sqlite'):
                    for suffix in ('', '-wal', '-shm', '-journal'):
                        (attempt / (database + suffix)).unlink(missing_ok=True)
            ready = time.monotonic()
            self.log(f'Sauvegarde Pi/NAS vérifiée et {len(before["tables"])} tables identiques sur la copie isolée.')
            self.activate(old, proof, attempt, environment)
            self.log(f'Production vérifiée. Préparation Pi {ready-started:.1f} s, activation et vérification {time.monotonic()-ready:.1f} s.')


def arguments(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument('--prepare-only', action='store_true', help='Tester, construire et vérifier sans redémarrer le MCP.')
    mode.add_argument('--activate', type=Path, metavar='RELEASE_DIR', help='Activer une préparation avec un snapshot et un essai frais.')
    mode.add_argument('--write-ghcr-manifest', metavar='REVISION', help='Écrire le manifeste à partir des sources archivées.')
    mode.add_argument('--ghcr-image', metavar='IMAGE', help='Vérifier et activer le digest transmis par deploy-from-mac.sh.')
    parser.add_argument('--dry-run', action='store_true', help='Afficher le plan sans Docker, compilation ni écriture.')
    parser.add_argument('--deploy-dir', type=Path, default=Path.home() / 'personal-memory')
    parser.add_argument('--nas-mount', type=Path, default=Path(os.environ.get('NAS_MOUNT', '/mnt/nas')))
    parser.add_argument('--nas-source', default=os.environ.get('NAS_SOURCE', '//nas.local/backups'))
    parser.add_argument('--nas-dir', type=Path, default=Path(os.environ.get('NAS_RELEASE_DIR', '/mnt/nas/personal-memory/releases')))
    parser.add_argument('--age-recipient-file', type=Path, help='Défaut : <deploy-dir>/ops/age-recipient.txt.')
    parser.add_argument('--image-tag', help='Tag personnel unique personal-memory:<tag> ; construction seulement.')
    parser.add_argument('--timeout', type=int, default=180, help='Délai de santé de la copie isolée en secondes.')
    parser.add_argument('--ghcr-manifest', type=Path, help=argparse.SUPPRESS)
    parser.add_argument('--scanned-config-digest', help=argparse.SUPPRESS)
    parser.add_argument('--expected-container', help=argparse.SUPPRESS)
    parser.add_argument('--expected-age-recipient', help=argparse.SUPPRESS)
    args = parser.parse_args(argv)
    if args.timeout <= 0:
        parser.error('--timeout doit être positif.')
    if args.activate and args.image_tag:
        parser.error('--image-tag ne s’applique pas à --activate.')
    if args.image_tag and not re.fullmatch(r'personal-memory:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}', args.image_tag):
        parser.error('--image-tag doit être personal-memory:<tag-local-unique>.')
    registry_arguments = (args.ghcr_manifest, args.scanned_config_digest, args.expected_container, args.expected_age_recipient)
    if args.ghcr_image:
        if (args.dry_run or args.image_tag or not all(registry_arguments)
                or not re.fullmatch(REGISTRY_PATTERN + r'@sha256:[a-f0-9]{64}', args.ghcr_image)
                or not re.fullmatch(r'sha256:[a-f0-9]{64}', args.scanned_config_digest)
                or not re.fullmatch(r'[a-f0-9]{64}', args.expected_container)
                or not re.fullmatch(r'age1[a-z0-9]+', args.expected_age_recipient)):
            parser.error('Paramètres de livraison GHCR incomplets ou invalides.')
    elif any(registry_arguments):
        parser.error('Les paramètres du transfert exigent --ghcr-image.')
    return args


def main():
    os.umask(0o077)
    def interrupted(signum, _frame):
        raise InterruptedError(f'Livraison interrompue (signal {signum}).')
    signal.signal(signal.SIGTERM, interrupted)
    try:
        args = arguments()
        if args.write_ghcr_manifest:
            print(json.dumps(registry_manifest(SOURCE, args.write_ghcr_manifest), indent=2))
        elif args.ghcr_image:
            RegistryRelease(args).execute()
        else:
            Release(args).execute()
        return 0
    except (ReleaseError, OSError, sqlite3.Error, subprocess.SubprocessError, ValueError, KeyError, KeyboardInterrupt) as error:
        print('Livraison arrêtée : ' + str(error), file=sys.stderr)
        return 1


if __name__ == '__main__':
    raise SystemExit(main())
