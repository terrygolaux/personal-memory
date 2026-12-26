# Livraison avancée (facultative)

Ces scripts ne sont pas nécessaires pour installer ou mettre à jour le serveur : voir [l’installation](installation.md). Ils supposent un Raspberry Pi, un NAS monté en CIFS et des sauvegardes chiffrées avec age.

## Publier depuis un Mac

`scripts/deploy-from-mac.sh` construit l’image ARM64, la publie sur ton compte GitHub Container Registry puis l’active sur le Pi.

```bash
export IMAGE_REPOSITORY=ghcr.io/mon-compte/personal-memory
./scripts/deploy-from-mac.sh --dry-run
```

Autres variables : `REMOTE_HOST` (défaut `raspberrypi`), `REMOTE_DIR` (défaut `/opt/personal-memory`), `NAS_MOUNT`, `NAS_SOURCE` et `NAS_RELEASE_DIR`. Une livraison complète exige aussi `AGE_RECIPIENT`, la clé **publique** age des sauvegardes, identique à `ops/age-recipient.txt` sur le Pi ; la clé privée n’est pas nécessaire pour déployer. `scripts/restore-drill.sh` et `scripts/icloud-pull.sh` documentent leurs variables en tête de fichier.

## Construire sur le Pi

`scripts/deploy-from-pi.sh` fournit une voie locale reproductible à côté de `deploy-from-mac.sh`. Il construit une image ARM64 locale, sauvegarde la base et l’image sur le NAS, vérifie la nouvelle version sur une copie isolée, puis utilise `ops/update.sh` pour activer le service. Il ne publie pas sur GHCR.

## Commandes

Depuis un checkout propre, avec les changements committés et les sources publiées sur GitHub pour leur conservation :

```bash
# Afficher le plan : aucune compilation, commande Docker ou écriture.
./scripts/deploy-from-pi.sh --dry-run

# Tester, construire, sauvegarder, vérifier puis activer.
./scripts/deploy-from-pi.sh
```

Pour séparer préparation et activation :

```bash
./scripts/deploy-from-pi.sh --prepare-only

# Utiliser le chemin exact affiché à la fin de la préparation.
./scripts/deploy-from-pi.sh --activate /chemin/deploiement/backups/local-release-VERSION-COMMIT-DATE-ID
```

L’activation réutilise l’image déjà construite et vérifie ses empreintes. Elle prend **un nouveau snapshot**, répète les contrôles sur une copie fraîche et vérifie à nouveau les sauvegardes NAS avant la bascule. Il faut conserver le même commit propre que lors de la préparation. Si le runtime actif a changé entre-temps, préparer une nouvelle image. Réactiver une image déjà active vérifie les routes et les assets sans redémarrer le service.

## Paramètres

| Option | Défaut / rôle |
| --- | --- |
| `--deploy-dir CHEMIN` | `~/personal-memory` ; contient `.env`, `compose.yaml`, `backups/` et les verrous. |
| `--nas-mount CHEMIN` | `NAS_MOUNT`, sinon `/mnt/nas` ; montage CIFS vérifié avant utilisation. |
| `--nas-source SOURCE` | `NAS_SOURCE`, sinon `//nas.local/backups` ; partage CIFS attendu exactement. |
| `--nas-dir CHEMIN` | `NAS_RELEASE_DIR`, sinon `/mnt/nas/personal-memory/releases` ; doit rester dans le montage vérifié. |
| `--age-recipient-file FICHIER` | `<deploy-dir>/ops/age-recipient.txt` ; destinataire public age. |
| `--image-tag TAG` | Automatique : `personal-memory:<version>-<commit>-<date>-<id>` ; un tag existant est refusé. Construction seulement. |
| `--timeout SECONDES` | 180 ; attente de santé de la copie isolée. L’updater conserve ses propres délais de santé et de retour arrière. |
| `--prepare-only` | Préparer une livraison complète sans modifier `.env` ni redémarrer le MCP. |
| `--activate DOSSIER` | Activer un dossier préparé situé dans `<deploy-dir>/backups`. |
| `--dry-run` | Afficher le plan, compatible avec les modes ci-dessus ; seules des lectures Git locales sont effectuées. |

La version vient de `internal/buildinfo/buildinfo.go`, la révision de Git, le compilateur requis de `go.mod`, et l’origine HTTPS de la configuration du conteneur actif. Aucun nom de conteneur, numéro de version ou schéma SQLite n’est fixé dans le script. Toutes les variables `MEMORY_*` et `RELEASE_*` héritées du terminal sont retirées de l’environnement des commandes : la configuration déployée vient du `.env` et de Compose. Seul le descripteur de verrou créé par le coordinateur est transmis à l’updater.

## Prérequis et périmètre

- Linux ARM64, Python 3.11 ou plus récent, version Go indiquée dans `go.mod`, GCC avec édition de liens statique, `readelf`, Docker/Compose, Bash, `nice`, `curl`, `age`, `findmnt`, `tar` et `flock` pour l’updater.
- Trivy dans le `PATH`. Pour construire, ajouter Gitleaks et `govulncheck` dans le `PATH` (`go install golang.org/x/vuln/cmd/govulncheck@v1.10.0`).
- Exécution sous UID 1000, avec accès au moteur Docker **local**, aux fichiers privés de déploiement et au NAS CIFS attendu. Cet UID permet aux auxiliaires SQLite d’accéder aux snapshots privés. Aucun `sudo` ni jeton de publication GHCR n’est lancé ou demandé par le script.
- Service MCP existant, SQLite, actif et healthy, utilisateur `1000:1000`, volume Docker nommé à `/data`, base `/data/memory.sqlite`.
- Compose déployé identique au Compose des sources, et configuration effective de `.env` conforme au conteneur actif, notamment les variables, l’image et le volume. Ce script conserve les réglages runtime actuels ; les changements de configuration, première activation et migrations demandent une procédure dédiée.
- Une base inchangée au démarrage de la nouvelle version. Un changement de schéma ou de données détecté dans la copie isolée arrête la livraison avant de toucher au service actif.

Le script extrait le commit, lance Gitleaks, `govulncheck`, la suite Go complète et `go vet` avec les tags du Dockerfile. Les [tests de l’interface web](web-tests.md) ne sont pas lancés sur le Pi : exécuter `npm run test:web` sur le Mac pour la révision livrée, comme le fait automatiquement la voie Mac/GHCR. La compilation native utilise `CGO_ENABLED=1`, `GOMAXPROCS=1`, `GOMEMLIMIT=256MiB`, `-p 1` et `nice -n 10`. La limite mémoire Go est une cible souple ; elle ne constitue pas une limite cgroup pour GCC.

Trivy scanne l’ID exact de l’image avant la sauvegarde et la répétition. Lors d’une activation différée, le script relance le scan pour tenir compte des nouveaux avis. Les anciennes préparations doivent être reconstruites avec les contrôles actuels. La politique de scan et le suivi de SQLite C et jsPDF sont communs avec la publication depuis un Mac (voir plus bas).

Le binaire doit être ARM64 statique. Une couche Docker remplace `/memory` dans le runtime ; les couches héritées et la configuration d’exécution sont comparées. Si un ancêtre local compatible est identifié par les labels de provenance, il est réutilisé pour éviter d’empiler les anciens binaires à chaque livraison. Sa configuration doit être identique au runtime actif et ses couches doivent en être un préfixe. En l’absence de base compatible, le runtime actuel est conservé ; au-delà de 32 couches de base, une reconstruction via Mac/GHCR est requise.

Il s’agit d’une construction native locale, distincte de la construction Alpine du Dockerfile habituel. Le tag, l’ID d’image, la base de construction, le binaire et l’archive ont leurs empreintes conservées ; le processus est rejouable, sans garantie de binaires identiques octet pour octet entre constructions.

## Sauvegardes, isolation et retour arrière

Le coordinateur conserve `.update.lock` pendant la construction, les contrôles, l’activation et le retour arrière éventuel. L’updater du checkout hérite de ce même verrou par descripteur vérifié ; aucune fenêtre de libération/réacquisition n’est nécessaire. `.backup.lock` protège la phase de sauvegarde et de bascule. Les exécutions concurrentes échouent immédiatement.

Le snapshot en ligne est vérifié avec `integrity_check` et `foreign_key_check`. La copie isolée n’a aucun réseau et utilise les limites de production : 128 Mio sans swap, 0,5 CPU, 32 PID, racine en lecture seule, aucune capacité et `no-new-privileges`. Le script vérifie son commit et sa version dans les logs, puis compare le schéma et toutes les lignes de toutes les tables entre les deux snapshots. Le conteneur et le volume d’essai sont supprimés, et le fichier temporaire d’environnement contenant les secrets est effacé.

Avant activation, le snapshot est chiffré avec age. Le snapshot chiffré, l’archive Docker, la provenance de construction et les preuves de comparaison sont copiés et vérifiés sur le NAS. Un échec de copie ou un montage local à la place du CIFS bloque la bascule. Les fichiers `.env` et les snapshots en clair restent uniquement dans le dossier privé local.

L’activation passe au tag local avec son ID attendu. Le script vérifie ensuite la santé, le volume actif, l’absence d’OOM et de redémarrages, les routes HTTPS et les empreintes des assets web servis. Les routes privées doivent rester à 401 sans authentification. Les contrôles utilisent `curl`, sans configuration utilisateur `.curlrc`.

En cas d’échec après le début de l’activation, le coordinateur restaure l’ancienne image via un tag local de retour arrière fixé à son ID. Le même volume est conservé, avec les écritures reçues depuis la bascule. Si le retour arrière échoue, le script sort en erreur et l’enregistre explicitement dans `result.json` ; il ne déclare pas la livraison réussie. Le coordinateur utilise le `ops/update.sh` du checkout, sans installer ni remplacer les scripts déployés.

Chaque préparation conserve `build.json`, le binaire, le Dockerfile et `image.tar`. Chaque tentative conserve la configuration précédente, les snapshots, les preuves de comparaison et de sauvegarde, puis le résultat de préparation, d’activation ou de retour arrière. Aucun nettoyage automatique de ces archives privées n’est effectué.

Pour récupérer une image préparée absente du moteur, vérifier le SHA-256 de `image.tar` contre `build.json`, puis utiliser `docker image load -i <archive>` avant `--activate`.

## Validation du script

```bash
python3 scripts/test-deploy-from-pi.py
python3 scripts/test-deployment.py
bash -n scripts/deploy-from-pi.sh ops/update.sh
```

Les tests utilisent des commandes simulées et de vrais fichiers SQLite temporaires. Ils couvrent préparation/activation, répétition sans redémarrage, source modifiée, moteur distant, tag existant, échec de tests ou de copie NAS, image altérée, schéma/données modifiés, santé, HTTPS, retour arrière et conservation du verrou hérité. Ils ne compilent pas de release et ne modifient aucun service de production.
