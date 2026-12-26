# Personal Memory

Une mémoire personnelle sous forme de graphe, que tu héberges toi-même. Un assistant compatible MCP (ChatGPT, Claude…) y enregistre et relit des souvenirs, des personnes, des lieux et leurs relations ; une interface web permet de les explorer et de les corriger.

- Serveur Go avec SQLite embarqué et recherche plein texte (FTS5).
- MCP en Streamable HTTP, catalogue `domain-v1`.
- Authentification OAuth avec Auth0 : un seul propriétaire, identifié par son `sub`.
- Interface web sur `/graph/` : graphe, journal, arbre familial, cadeaux, liens de partage.
- Un seul conteneur Docker, limité à 128 Mio.

Le moteur ne fait ni extraction par LLM ni recherche par embeddings : c’est l’assistant qui structure l’information. La documentation, les descriptions et l’interface sont en français ; les descriptions des outils MCP sont en anglais.

## Démarrer

Suivre le [guide d’installation](docs/installation.md). Il faut un domaine en HTTPS, un compte Auth0 et une machine avec Docker.

## Documentation

| Sujet | Page |
| --- | --- |
| Outils MCP et permissions | [Contrat domain-v1](docs/mcp-domain-v1.md) |
| Schéma SQLite et relations entre les tables | [Modèle de données](docs/data-model.md) |
| Propriétés typées des relations | [Propriétés des assertions](docs/assertion-properties.md) |
| Journal des souvenirs | [Journal](docs/journal.md) |
| Arbre généalogique | [Arbre](docs/graph-family-tree.md) |
| URL des vues du graphe | [Vues par URL](docs/graph-shareable-urls.md) |
| Dates anciennes | [Dates historiques](docs/historical-dates.md) |
| Logs | [Logs et métriques](docs/logging.md) |
| Essayer avec des données fictives | [Recette orale](docs/recettes/recette-orale-domain-v1.md) |
| Livraison automatisée (Raspberry Pi + NAS) | [Livraison avancée](docs/deploy-from-pi.md) |

## Développement

```bash
mise install go
CGO_ENABLED=1 mise exec -- go test -p 1 -tags 'sqlite_fts5 sqlite_omit_load_extension netgo osusergo' ./...
npm ci && npm run test:web:browsers
npm run test:web
python3 scripts/test-backup.py
python3 scripts/test-deploy-from-pi.py
python3 scripts/test-deployment.py
python3 scripts/test-icloud-pull.py
```

Sur Mac, `test-deployment.py` ignore un seul test, celui du verrou hérité, qui demande Linux (`/proc`). `test-icloud-pull.py` ne s’exécute que sur Mac. Voir aussi les [tests web](docs/web-tests.md) et les [modules du frontend](docs/frontend-modules.md).

## Licence

[MIT](LICENSE). Les bibliothèques embarquées dans `internal/server/web/assets/vendor/` conservent leurs propres licences.
