# Contrat MCP domain-v1

`domain-v1` est le contrat des outils MCP exposés par le serveur.

## Activation et compatibilité

`domain-v1` est le seul catalogue servi. Le catalogue historique `legacy` (33 outils) et le profil dédié `admin-v1` (19 outils) ont été retirés : toutes leurs capacités d’administration sont déjà présentes dans `domain-v1`, et leurs outils de lecture sont remplacés par `search_knowledge`, `read_objects` et `get_schema`.

`MEMORY_MCP_CATALOG` reste accepté pour compatibilité avec les fichiers `.env` existants, mais seule la valeur `domain-v1` (défaut) est valide ; `legacy` ou `admin-v1` empêchent le démarrage.

`get_server_info.catalog` identifie le catalogue chargé.

Les fusions, la gestion des types, les aperçus et les transferts sont disponibles dans le même catalogue `domain-v1`. Aucun changement de profil ni redémarrage n’est nécessaire pour passer de l’usage quotidien à l’administration. Les écritures quotidiennes gardent leur contrat direct, sans réintroduire leurs anciennes variantes concurrentes.

Les règles de validation actuelles sont réutilisées. **Un événement sans date reste lisible, mais sa création ou sa correction sans date est refusée.** Son reclassement ou l’invention d’une date ne sont pas des replis autorisés.

## Outils et permissions

| Outil | Fonction | Scope nécessaire |
| --- | --- | --- |
| `search_entities` | Noms/alias partiels, correspondances exactes d’abord | `memory:read` ou `memory:admin` |
| `search_knowledge` | Récits et assertions dans une même recherche | lecture |
| `read_objects` | Objets exacts, preuves, historique et fragments | lecture |
| `get_schema` | Types et contraintes existants | lecture |
| `query_knowledge` | Croisements, comparaisons, min/max et comptages avec preuves | lecture |
| `get_server_info` | Build, schéma et catalogue actif | lecture |
| `record_knowledge` | Créations liées dans une transaction | `memory:admin` |
| `correct_knowledge` | Corrections partielles dans une transaction | `memory:admin` |
| `update_entity` | Nom et ajouts/retraits d’alias | `memory:write` ou `memory:admin` |
| `delete_objects` | Purge atomique de souvenirs/assertions et d’entités sans dépendances | `memory:delete` ou `memory:admin` |

L’administration intégrée ajoute onze outils :

| Outils | Fonction | Scope |
| --- | --- | --- |
| `get_graph_overview`, `get_graph_dependencies`, `get_graph_history` | Compteurs, références actuelles/historiques et historique des types/objets | lecture ou admin |
| `plan_graph_changes`, `get_graph_plan`, `apply_graph_changes` | Aperçu des effets, pagination du plan puis application atomique | `memory:admin` |
| `export_graph` | Export cohérent, versionné et paginé | `memory:admin` |
| `begin_graph_import`, `stage_graph_import`, `commit_graph_import`, `cancel_graph_transfer` | Préparation, transfert, publication atomique ou annulation | `memory:admin` |

Le CRUD des entités passe par `record_knowledge`, `search_entities`/`read_objects`, `update_entity` et `delete_objects`. Un changement de type, une fusion ou une suppression avec dépendances utilise les plans administratifs dans cette même connexion. Les champs `cascade` et `detach_memories` ne sont pas acceptés par la suppression directe.

Les deux lots conservent l’exigence administrative du service atomique actuel, même pour un seul objet. Un jeton limité à `memory:write` ne peut donc pas créer/corriger un souvenir avec `domain-v1`. Les permissions Auth0 ne sont pas modifiées ; aucun scope n’est accordé automatiquement. `memory:admin` couvre déjà les créations de types. Les contrôles portent sur les scopes du jeton, pas sur un champ d’arguments ni une liste de permissions déclarative.

Les schémas complets proviennent de `tools/list` via les tests HTTP :

- [Catalogue unifié, descriptions et schémas JSON](contracts/domain-v1/domain-v1-tools.json)
- [Exemple fictif d’enregistrement exécuté par le test HTTP](contracts/domain-v1/record-example.json)

Les schémas du catalogue quotidien ont une racine objet. Les entrées sont fermées et les patches ont des variantes distinctes pour souvenirs et assertions. La validation SDK et le décodage strict du serveur s’appliquent avant les services métier. Les valeurs numériques opaques conservent leur représentation exacte dans les réponses structurées et textuelles MCP.

## Créations et corrections

`record_knowledge` accepte des tableaux dédiés `entities`, `definitions`, `memories` et `assertions`. Il ne reçoit pas les actions d’administration. Les identités existantes sont sélectionnées par UUID ou nom/alias exact unique ; une identité nouvelle nécessite `create`. Les références `$nom` ne pointent que vers des identités déclarées dans cet appel.

Lorsqu’une source établit qu’une personne est distincte d’un homonyme, `create.allow_homonym: true` crée sa fiche avec un nouvel UUID et conserve son nom exact. Sélectionner la fiche existante par UUID, puis utiliser les références des deux personnes pour enregistrer leur filiation sourcée dans le même lot. Sans cette option, la création est refusée si le nom proposé correspond à un nom ou alias existant du même type. La recherche par nom continue de signaler les homonymes.

Le serveur place les définitions de genres avant les autres définitions, puis crée les identités et leur contenu. L’ordre fourni par le modèle ne doit pas résoudre ces dépendances. Les références d’objets créés sont distinctes et permettent d’associer les IDs du reçu aux entrées.

La source commune soutient les créations d’identités/types et sert de source par défaut aux souvenirs/assertions. Ces derniers peuvent fournir une source spécifique. Une création ne corrige jamais implicitement un objet existant.

`correct_knowledge` exige `changes` et `change_source`. Chaque changement fournit `category`, `id`, `expected_version` et `patch`. Les catégories sont `memory` et `assertion` :

| Catégorie | Champs modifiables |
| --- | --- |
| Souvenir | `text`, `entities`, `tags`, `occurred_at`, `valid_from`, `valid_to` |
| Assertion | `subject_id`, `object_id`, `value`, `context_id`, `period_label`, `valid_from`, `valid_to` |

Le type, le genre, le statut et la source factuelle ne sont pas modifiables par patch. Un champ absent est conservé. `null` efface uniquement une date optionnelle, le contexte ou le libellé de période ; effacer la date obligatoire d’un événement reste invalide. `0` et `false` restent des valeurs. Une liste `entities` fournie remplace tous les liens ; l’omettre les conserve.

`record_knowledge` accepte une liste facultative `tags` dans chaque entrée de `memories`. Avec `correct_knowledge`, `patch.tags` remplace la liste et `[]` la vide. Pour ajouter ou retirer un seul libellé, lire d’abord la liste actuelle avec `read_objects`. Les vues `full`, `content` et `history` retournent les tags lorsqu’ils sont présents.

L’état courant, les versions et les patches sont traités dans la même transaction d’écriture. Un seul conflit ou objet invalide annule le lot entier. La preuve initiale reste disponible et la déclaration de correction devient `change_source`. La version remplacée est effacée. Pour supprimer un fait erroné et tout son historique, utiliser `delete_objects`.

`update_entity` utilise `name`, `add_aliases`, `remove_aliases`, une version attendue et une source. Il rejette l’ajout et le retrait simultanés du même alias. Le moteur existant actualise les libellés structurés liés ; les textes et les sources historiques ne sont pas réécrits.

`delete_objects` accepte aussi la catégorie `entity`. Les dépendances actuelles, historiques et redirections de fusion bloquent la suppression directe avec `ENTITY_REFERENCED`. Le serveur oriente alors vers `get_graph_dependencies` et un plan explicite ; aucun lien n’est détaché implicitement. Une erreur annule l’ensemble du lot, y compris les suppressions précédentes.

Les aperçus de purge restent détaillés ; les reçus après application d’une opération permanente ne conservent que les compteurs et la révision, sans résumés ni identifiants des objets supprimés. Cette protection s’applique aux nouvelles opérations ; aucun nettoyage des anciens reçus n’est effectué lors du déploiement.

Chaque mutation possède une clé de requête. Le reçu est consulté avant la résolution ou l’hydratation des patches, dans la transaction. Rejouer les mêmes arguments retrouve le même reçu ; changer les arguments avec la même clé est refusé. Les reçus restent compacts et ne recopient pas les preuves. Une purge invalide les reçus antérieurs concernés et empêche une ancienne création/correction de ressusciter l’objet.

## Recherche et pagination

`search_entities` cherche des sous-chaînes littérales, sans distinction de casse ou d’accents, dans les noms et alias. Les correspondances complètes passent avant les correspondances partielles ; les UUID stabilisent l’ordre. Cette recherche ne choisit pas une identité.

La résolution des identités reste exacte et insensible à la casse, selon le registre actuel de noms/alias. Elle n’est pas approximative et ne neutralise pas automatiquement les accents. Un homonyme renvoie des candidats ; une identité fusionnée signale sa redirection.

`search_knowledge` recherche des mots complets combinés avec ET, sans distinction de casse ou d’accents. Les récits sont cherchés dans leur texte. Les assertions sont cherchées dans le type et sa description, la valeur textuelle, la période nommée et les noms/alias des entités liées. Les sources et l’historique ne sont pas inclus dans la recherche textuelle. Aucune traduction ni recherche sémantique n’est ajoutée.

`corpus` vaut `all` par défaut. `kind` et les filtres spécifiques exigent le corpus approprié :

- `assertions` : `type`, `role` (sujet/objet/contexte de `entity`), `context_id`, `at`, `period_label` ;
- `memories` : `kind`, `from`, `to`, `tag` (libellé exact, sans distinction de casse, accents conservés).

Les combinaisons incompatibles sont refusées. Les bornes temporelles réutilisent les intervalles de précision semi-ouverts du moteur. Une borne inconnue reste ouverte ; un résultat à une date ne prouve pas à lui seul que le fait est actuellement vrai.

Les deux corpus sont ordonnés ensemble par création décroissante puis UUID et catégorie. Le filtrage textuel examine au plus 500 candidats par appel ; s’il reste des candidats, la page est incomplète avec un curseur, même si elle ne contient aucun résultat. La recherche d’entités parcourt les noms/alias du propriétaire pour ordonner les candidats. Ces choix évitent une migration d’index ; leur coût sur de gros corpus reste à mesurer.

Les curseurs lient propriétaire, filtres, taille de page et révision du graphe. Un changement entre pages renvoie `STALE_PLAN` : recommencer la lecture. `complete` concerne les données stockées dans le périmètre annoncé, jamais l’exhaustivité de la réalité.

## Objets volumineux et limites

| Limite | Valeur |
| --- | --- |
| Entrée métier d’une mutation | 24 000 octets sérialisés |
| Objets effectivement créés/modifiés/supprimés | 1–50 par transaction |
| Identités déclarées dans une création | 20 maximum |
| Références d’une lecture exacte | 1–20 |
| Taille de page | 1–50 éléments, 10 par défaut |
| Budget de construction d’une page | 42 000 octets, avec marge pour le curseur et l’enveloppe |
| Objet complet retourné directement | Jusqu’à 20 000 octets d’enveloppe |
| Fragment de JSON | Jusqu’à 4 000 octets UTF-8 avant son échappement dans la réponse |

Une recherche renvoie directement les petits objets avec preuves et libellés canoniques. Un objet plus gros devient un résumé explicitement marqué `omitted:["full"]`, récupérable par `read_objects`.

`read_objects` propose `full`, `content`, `evidence` ou `history`. `content` exclut les sources ; `evidence` retourne `source`/`change_source` ; `history` parcourt les versions précédentes, de la plus récente à la plus ancienne. Chaque entrée historique contient `payload` (l’objet à cette version), `correction_source` (la déclaration ayant conduit à la version suivante) et `changed_at` lorsque la date est connue. La preuve vient prioritairement de la version suivante, puis du journal d’audit pour les anciennes corrections. Un import ne devient pas la date de la correction originale.

Une section trop grosse est sérialisée en fragments `json-text`. Chaque fragment porte l’objet, la version, la vue, son décalage en octets, le total d’octets et un indicateur de fin de section. Concaténer les textes dans l’ordre des décalages puis parser le JSON complet. Un fragment n’est pas une preuve complète ni nécessairement du JSON valide isolément. L’indicateur de fin de page reste distinct de la fin d’un fragment/objet.

La recette inclut un souvenir créé par le service historique avec deux chaînes valides de moins de 4 097 octets, dont l’échappement JSON produit un objet dépassant 48 000 octets. La lecture complète, la correction sans recopier sa preuve et la restitution historique sont vérifiées sans relever la limite HTTP.

## Validation et mesure locale

Les tests couvrent les outils quotidiens et administratifs via HTTP MCP dans la même connexion, notamment fusion, changement de type, refus de plans périmés, suppression d’identité et import/export. Ils vérifient aussi les scopes, le catalogue exclusif, l’aperçu/application administrative, les sources, les nombres exacts, les homonymes, les références locales, la résolution des types avant usages, les dates et leurs bornes, les conflits, les corrections partielles, les reprises concurrentes, la purge, les curseurs, les gros objets et la confidentialité des logs.

Lors de l’introduction du contrat, le corps JSON-RPC compact de `tools/list` mesurait 93 897 octets pour 21 outils, contre 162 066 octets pour les 33 outils historiques, soit environ 42 % de réduction. Ce n’est pas une mesure du nombre de tokens, des échanges d’une conversation ou de la latence du modèle.

Commandes de validation avec Go 1.26.7, CGO et FTS5 :

```sh
go test -p 2 -race -count=1 -tags 'sqlite_fts5 sqlite_omit_load_extension netgo osusergo' ./...
go vet -tags 'sqlite_fts5 sqlite_omit_load_extension netgo osusergo' ./...
python3 scripts/test-deployment.py
```

La suite Go avec `-race`, `go vet` et la compilation du serveur ont réussi. Les 29 tests simulés de déploiement ont réussi sous Linux dans Docker. Sur le Mac, ces tests requièrent `flock`, absent de l’environnement utilisé ; ils ont donc été exécutés dans un conteneur sans réseau ni accès au Docker de l’hôte :

```sh
docker run --rm --network none -v "$PWD:/src:ro" -w /src \
  golang:1.26.7-trixie python3 scripts/test-deployment.py
```

Les deux configurations Compose ont également passé `docker compose config --quiet`.

Pour régénérer les schémas et la comparaison, depuis la racine du dépôt :

```sh
MEMORY_CONTRACT_ARTIFACT_DIR="$PWD/docs/contracts/domain-v1" \
  go test -count=1 -tags 'sqlite_fts5 sqlite_omit_load_extension netgo osusergo' \
  ./internal/server -run '^TestDomain(MCPHTTPContractScopesSchemasAndPrivacy|CatalogConfigurationAndAdministration)$' -v
```

Les tests ordinaires n’exportent pas de fichiers dans le dépôt. Toutes leurs écritures métier utilisent des bases fictives temporaires. Les schémas sont vérifiés avec le SDK MCP ; la recette conversationnelle avec un client réel reste distincte.

## Organisation du code

- [Contrats métier](../internal/memory/contract.go)
- [Lectures, recherche et fragments](../internal/memory/sqlite_contract_read.go)
- [Transactions de création/correction/suppression](../internal/memory/sqlite_contract_write.go)
- [Catalogues et instructions MCP](../internal/server/contract.go)
- [Schémas du catalogue quotidien](../internal/server/contract_schemas.go)

Le transport, l’authentification et les logs restent partagés. Les nouveaux services appellent le moteur transactionnel directement, sans rejouer les anciens outils MCP. Les services web conservent leur contrat existant.
