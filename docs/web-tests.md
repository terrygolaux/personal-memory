# Tests de l’interface web

L’interface du graphe (`internal/server/web/`) est testée à deux niveaux, sans donnée personnelle.

| Niveau | Emplacement | Outil | Ce qui est vérifié |
| --- | --- | --- | --- |
| Modules | `web-tests/unit/*.test.cjs` | `node --test` | Fonctions pures chargées telles que servies au navigateur : URL partageables (`graph-url.js`), placement du graphe (`graph-layout.js`), modèle familial (`family-model.js`), invalidation des caches (`graph-state.js`), client réseau (`graph-api.js`), dates du Journal (`journal.js`), thème (`theme.js`). |
| Parcours | `web-tests/e2e/*.spec.cjs` | Playwright | Vrai serveur Go (harnais `graphdev`) sur une base SQLite fictive neuve : Explorer, Journal, Arbre et PDF, Cadeaux, Qualité du graphe, édition du graphe, attributs, liens de partage, navigation. Projet `desktop` (1440 × 900) et projet `mobile` pour les tests marqués `@mobile`. |

## Lancer les tests

Prérequis : Node 24, Go (`mise install`) et un compilateur C pour SQLite.

```bash
npm ci
npx playwright install chromium
npm run test:web:unit
npm run test:web:e2e
```

`npm run test:web` enchaîne les deux. La publication depuis un Mac (`scripts/deploy-from-mac.sh`) le lance sur le commit extrait, après Gitleaks et avant le build : un échec bloque la publication. Pour un seul fichier ou un seul test : `npx playwright test journal.spec.cjs -g "pagination"`. En cas d’échec, Playwright conserve capture, contexte d’accessibilité et trace dans `test-results/` (`npx playwright show-trace <trace.zip>`).

## Fonctionnement des parcours

`web-tests/e2e/server.sh`, lancé par Playwright, compile `internal/testsupport/webfixture` et `internal/testsupport/graphdev` dans un dossier temporaire privé, crée la base fictive, puis démarre le harnais en écriture sur `127.0.0.1:13111` (variable `WEB_E2E_PORT`). Le dossier est supprimé à l’arrêt. `global-setup.cjs` ouvre la session avec le ticket écrit dans `.e2e/server.json` et l’enregistre pour tous les tests.

La base contient une famille sur trois générations (famille Exemple), des collègues reliés par une relation à propriétés typées, des lieux et un appareil, un foyer, trois cadeaux, une personne aux informations incomplètes ou contradictoires (Nadia Voisine) et 47 souvenirs (dates au jour, au mois, à l’année, sans date, avec tags). Tout nouveau parcours s’appuie de préférence sur ces données ; compléter `webfixture` si besoin.

Les tests partagent la base et s’exécutent un par un. Un test qui écrit crée ses propres données avec un nom unique (`unique()`), ou nettoie ce qu’il modifie, sans changer les données lues par les autres tests. La fixture commune (`fixtures.cjs`) fait échouer un test si la page lève une erreur JavaScript.

Hors du périmètre : la connexion Auth0 et la déconnexion, qui relèvent du serveur réel et de ses tests Go. Le harnais ouvre une session par ticket, partagée par toute la suite ; la déconnecter interromprait les tests suivants.
