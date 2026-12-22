#!/usr/bin/env python3
"""Verify the vulnerability report for the exact local release image."""
import json
import re
import subprocess
import sys


def main(endpoint, image_id):
    if not endpoint.startswith('unix://') or not re.fullmatch(r'sha256:[a-f0-9]{64}', image_id):
        sys.exit('Le scan exige un moteur Docker local et un ID d’image SHA-256.')
    report = json.loads(subprocess.check_output([
        'trivy', 'image', '--image-src', 'docker', '--docker-host', endpoint,
        '--platform', 'linux/arm64', '--scanners', 'vuln', '--severity', 'HIGH,CRITICAL',
        '--format', 'json', '--list-all-pkgs', image_id,
    ]))
    results = report.get('Results') or []
    go_packages = {package['Name'] for result in results if result.get('Type') == 'gobinary'
                   for package in result.get('Packages') or []}
    if (report.get('Metadata', {}).get('ImageID') != image_id
            or not {'stdlib', 'github.com/mattn/go-sqlite3'} <= go_packages):
        sys.exit('Rapport Trivy incomplet : ID d’image ou inventaire Go du binaire absent.')
    for result in results:
        for finding in result.get('Vulnerabilities') or []:
            print(f"{finding['Severity']} {finding['VulnerabilityID']} "
                  f"{finding['PkgName']} {finding['InstalledVersion']}", file=sys.stderr)
    if any(result.get('Vulnerabilities') for result in results):
        sys.exit('Vulnérabilités HIGH ou CRITICAL détectées dans l’image candidate.')
    print(f'Trivy OK : {image_id}, {len(go_packages)} composants Go identifiés.')


if __name__ == '__main__':
    main(*sys.argv[1:])
