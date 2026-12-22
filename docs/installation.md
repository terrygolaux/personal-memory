# Installation

Compter quatre étapes : Auth0, le serveur, le reverse proxy HTTPS, puis le client MCP. Dans la suite, remplace `memory.example.org` par ton domaine.

## Prérequis

- Une machine avec Docker et Docker Compose. Le projet est utilisé sur Raspberry Pi (ARM64) ; les autres architectures n’ont pas été essayées.
- Un nom de domaine pointant vers un reverse proxy HTTPS (Nginx Proxy Manager, Caddy, Traefik…).
- Un compte [Auth0](https://auth0.com/) ; l’offre gratuite suffit pour un utilisateur.
- [age](https://github.com/FiloSottile/age) pour les sauvegardes chiffrées.

## 1. Auth0

Les noms de menus peuvent évoluer ; les fichiers de `deploy/` donnent les valeurs attendues.

1. **Créer le tenant** et désactiver les inscriptions (*Disable Sign Ups*) sur la connexion utilisée.
2. **Créer ton utilisateur** (*User Management → Users*) et noter son `user_id` : c’est le `sub`, à mettre dans `MEMORY_ALLOWED_SUBJECT`.
3. **Créer l’API** (*Applications → APIs*) selon [auth0-api.json](../deploy/auth0-api.json) : identifiant `https://memory.example.org/mcp`, signature RS256, les quatre permissions `memory:read`, `memory:write`, `memory:delete`, `memory:admin`, *Allow Offline Access*, *Enable RBAC* et *Add Permissions in the Access Token*.
4. **Attribuer les quatre permissions** à ton utilisateur (*Permissions → Assign Permissions*). `memory:admin` est nécessaire pour enregistrer des connaissances.
5. **Créer l’application du client MCP**, de type *Regular Web Application*, selon [auth0-client.example.json](../deploy/auth0-client.example.json), et l’autoriser à accéder à l’API. L’URL de rappel dépend du client :
   - ChatGPT : `https://chatgpt.com/connector_platform_oauth_redirect`
   - Claude : `https://claude.ai/api/mcp/auth_callback`
6. **Facultatif, pour l’interface web** : créer une seconde application selon [auth0-graph-client.example.json](../deploy/auth0-graph-client.example.json), avec le rappel `https://memory.example.org/graph/auth/callback`.

Si le client reçoit un jeton que le serveur refuse, vérifier que le jeton est bien destiné à l’API : activer *Resource Parameter Compatibility Profile* dans les réglages du tenant, ou y définir l’API comme *Default Audience*.

L’issuer est `https://TON-TENANT.eu.auth0.com/`, avec le `/` final (la région peut différer).

## 2. Serveur

```bash
docker build -t personal-memory:local .
docker network create proxy
sudo mkdir -p /opt/personal-memory/ops && sudo chown -R "$USER" /opt/personal-memory
cp deploy/compose.yaml /opt/personal-memory/compose.yaml
cp deploy/.env.example /opt/personal-memory/.env
cp ops/update.sh /opt/personal-memory/ops/update.sh
cp ops/backup.sh /opt/personal-memory/backup.sh
chmod 600 /opt/personal-memory/.env
```

La construction exécute les tests. Renseigner ensuite `/opt/personal-memory/.env`, puis démarrer :

```bash
cd /opt/personal-memory
docker compose config --quiet
docker compose up -d --wait
```

Le service n’ouvre aucun port sur l’hôte : il rejoint le réseau Docker `proxy`, sous le nom `personal-memory-mcp`, port 3000. La base vit dans le volume `personal-memory-sqlite-data`.

## 3. HTTPS

Connecter ton reverse proxy au réseau `proxy` et faire suivre le domaine vers `http://personal-memory-mcp:3000`, en conservant l’en-tête `Host`. Les réglages pour Nginx Proxy Manager sont dans [npm-proxy-host.json](../deploy/npm-proxy-host.json).

Vérifier :

```bash
curl https://memory.example.org/health/ready
```

```bash
curl https://memory.example.org/.well-known/oauth-protected-resource/mcp
```

Une requête sur `/mcp` sans jeton doit répondre 401.

## 4. Client MCP

Ajouter un connecteur personnalisé avec l’URL `https://memory.example.org/mcp` et l’identifiant et le secret de l’application créée à l’étape 1. Demander ensuite « quelle est la version du serveur de mémoire ? » pour valider la connexion.

L’interface web est sur `https://memory.example.org/graph/`. L’édition s’active avec `MEMORY_WEB_WRITE_ENABLED=true`.

## Premiers types

Une base neuve ne connaît que cinq types d’entités : `person`, `place`, `organization`, `project` et `device`. L’assistant crée les autres au besoin. L’arbre familial et la vue des cadeaux lisent des **noms exacts** : pour les utiliser, demander au départ à l’assistant de définir les types suivants.

> Définis dans ma mémoire personnelle les types suivants, avec exactement ces identifiants.
> Relations entre personnes : EST_PARENT_DE, EST_FRERE_OU_SOEUR_DE, EST_MARIE_AVEC, EST_EN_COUPLE_AVEC, EST_DIVORCE_DE, A_CONCLU_PACS_AVEC.
> Relations d’une personne vers un lieu : EST_NE_DANS_COMMUNE, EST_DECEDE_DANS_COMMUNE.
> Attributs d’une personne : birth_date et death_date (date), sex et birth_name (texte).
> Types d’entités : cadeau_commun et foyer.
> Relation A_PRIS_CADEAU_POUR, d’une personne ou d’un foyer vers une personne, avec les propriétés cadeau (texte), statut (texte), occasion (texte), annee (nombre), prix_eur (nombre), details (texte) et url (texte).
> Relation CONTRIBUE_AU_CADEAU, d’une personne ou d’un foyer vers un cadeau_commun, avec la propriété part_eur (nombre).

## Sauvegardes

Créer une paire de clés age sur **une autre machine**, garder la clé privée hors du serveur, puis :

```bash
cd /opt/personal-memory
AGE_RECIPIENT='age1…' ./backup.sh
```

Le script écrit une copie chiffrée dans `backups/`, sans arrêter le serveur. La planification (cron, systemd) et la copie hors de la machine restent à mettre en place.

Pour restaurer : déchiffrer la copie, contrôler `PRAGMA integrity_check`, la placer sous le nom `memory.sqlite`, propriété `1000:1000`, dans un volume **neuf**, puis désigner ce volume avec `MEMORY_SQLITE_VOLUME` dans `.env`. Garder l’ancien volume jusqu’à validation.

## Mise à jour

Sauvegarder, reconstruire avec un nouveau tag, puis activer. Le script revient à l’image précédente si la nouvelle n’est pas saine.

```bash
docker build -t personal-memory:v2 .
```

```bash
cd /opt/personal-memory && ./ops/update.sh personal-memory:v2
```

`ops/update.sh` demande Linux et une image ARM64. Ailleurs, modifier `MEMORY_IMAGE` dans `.env` puis relancer `docker compose up -d --wait`.
