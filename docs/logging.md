# Logs applicatifs et métriques d'usage

Les événements JSON sur stdout décrivent les opérations et leur coût sans enregistrer les valeurs personnelles recherchées ou retournées. Leur format est versionné par `event_schema: 1`. Ils permettent de calculer fréquences, médianes, p95, taux de refus/erreur, volumes et recours à la pagination.

## Populations et corrélation

- `mcp_request` : un événement par méthode MCP reçue, autour de la validation du SDK et de l'exécution. Pour compter les usages des outils, filtrer **`msg=mcp_request` et `rpc_method=tools/call`**, puis grouper par `operation` et `profile`.
- `http_request` : un événement par requête HTTP, incluant authentification, admission, API web et OAuth. Pour l'usage web, filtrer les routes `/graph/api/…`. Les événements HTTP `/mcp` décrivent le transport : ne pas les additionner aux opérations MCP.

Les sondes de santé et les chargements d'assets réussis restent silencieux ; leurs erreurs sont journalisées. Un refus ou une erreur de parsing avant le middleware MCP peut n'avoir qu'un bilan HTTP.

Un `request_id` aléatoire est généré par le serveur pour chaque requête HTTP, transmis aux opérations MCP et renvoyé dans `X-Request-ID`. Une valeur fournie par le client est ignorée. Un appel MCP sans contexte HTTP reçoit son propre identifiant. Aucun identifiant métier ou de session ne sert à corréler les logs.

## Champs et unités

| Champ | Sens |
| --- | --- |
| `version`, `revision` | Version et révision de construction ; `unknown` reste explicite. Une construction locale modifiée n'est pas une référence de version. |
| `operation`, `rpc_method`, `access` | Outil du catalogue, méthode normalisée, lecture/écriture/protocole. Noms inconnus remplacés par `unknown` ou `other`. |
| `route`, `method`, `status` | Route HTTP normalisée, méthode bornée et statut. Les identifiants/noms d'assets sont remplacés par des placeholders ; un chemin inconnu devient `unknown`. |
| `duration_ms` | Durée serveur en millisecondes décimales, hors écriture de sa propre ligne de log. MCP : validation, exécution et mesure de sérialisation du résultat. HTTP : jusqu'au retour du handler. Ce n'est ni la durée réseau complète ni le délai total dans ChatGPT. |
| `storage_duration_ms` | Somme des durées des transactions/probes : attente de connexion, callback, commit et nettoyage inclus. Ce n'est pas le seul temps moteur SQL. Des opérations parallèles peuvent produire une somme supérieure au temps écoulé. |
| `storage_calls`, `storage_writes` | Transactions/probes terminées et transactions d'écriture tentées, erreurs/rollbacks inclus. Ni un compteur de requêtes SQL, ni une preuve de commit. |
| `result_bytes` | Taille JSON du résultat MCP, représentations structurée et texte incluses ; hors enveloppe JSON-RPC et en-têtes HTTP. Absent sans résultat sérialisable. |
| `response_bytes` | Octets de corps acceptés par le writer HTTP, écritures partielles incluses ; hors en-têtes et encodage de transport. Ce n'est pas une preuve de réception par le client. |
| `response.result_count` | Éléments retournés pour les pages/objets reconnus. Pour une fiche : identité + souvenirs + assertions ; labels liés et anciennes versions ne sont pas additionnés. Pour le voisinage : groupes retournés, avec `neighbor_count` séparé. Absent quand la mesure ne s'applique pas. |
| `response.has_more` | Continuation disponible, sans curseur. Pour les fiches, compteurs et continuations souvenirs/assertions sont aussi séparés. |
| `result`, `code`, `cause` | Succès, refus ou erreur, code borné et cause technique filtrée lorsqu'elle est connue. Jamais de message brut d'erreur. |

Les bilans HTTP de transport MCP ne présentent pas de faux temps de stockage à zéro : les mesures sont dans les opérations MCP. SQLite instrumente ses frontières de transaction, les probes et la lecture de version du schéma.

## Profils sans valeurs personnelles

`profile.filters` contient seulement les noms d'une liste fixe de filtres non vides : `name`, `text`, `graph_type`, `at`, etc. Les valeurs ne sont jamais écrites, y compris les noms de types ou catégories personnalisés.

Les autres dimensions sont :

- `sections` : sélection canonique identité/souvenirs/assertions ; identité toujours incluse. Omission = profil complet du backend. Les valeurs inconnues sont exclues et signalées par `invalid_sections`.
- `page`, `graph_page` : présence d'une continuation ; inclut la pagination historique.
- `limit`, `graph_limit`, `depth` : valeurs demandées entre 0 et 50, sinon `invalid`. Limite absente ou zéro = défaut de l'opération dans cette version, jamais une taille effective nulle.
- `include_retracted`, `include_retired` : booléens demandés, omission = faux ; valeur invalide = `invalid`.
- `changes_count`, `entries_count`, `queries_count`, `entities_count` : tailles des tableaux demandés, bornées à 50 dans le profil de log, sans actions ni contenus. Les nouveaux contrats imposent en plus leurs limites fonctionnelles (10 sous-requêtes et 20 identités).
- `sort` pour la recherche web : `name`, `created-desc`, `created-asc`, `activity-desc`, `relevance` ou `invalid`.

Les profils décrivent les arguments demandés, y compris ceux finalement refusés. Pour comparer leurs fréquences, ramener les champs omis aux défauts documentés de la version concernée. Exclure les refus pour analyser uniquement les usages exécutés.

`query_knowledge` agrège les éléments retournés et expose `query_count` et `query_error_count`. Un appel réussi peut contenir des sous-requêtes refusées, dont seul le nombre apparaît dans ces logs. `has_more` signale des curseurs effectivement retournés ; une erreur sans curseur ne constitue pas une sélection exhaustive. Aucun nom de sous-requête, type, variable, opérande, source ou valeur de résolution n’est exporté. `record_knowledge` compte les objets de son reçu ; la transaction et ses durées restent mesurées à la même frontière que les autres écritures.

## Erreurs et confidentialité

Refus d'accès, validation, conflits et réponses trop volumineuses : `WARN` / `rejected`. Indisponibilités, erreurs internes, écritures HTTP échouées et statuts HTTP 5xx : `ERROR` / `error`. Un HTTP 200 peut contenir un échec MCP : utiliser le bilan MCP pour les erreurs métier.

Les causes distinguent annulation, dépassement de délai, réseau et catégories SQLite (busy, locked, contrainte, corruption, I/O, disque plein, lecture seule). Les messages, chemins, SQL et détails d'erreur sont exclus. Une panic MCP est convertie en erreur générique ; une panic HTTP avant écriture renvoie un 500 générique, et une réponse déjà commencée est interrompue. Aucune valeur de panic n'est journalisée. Les loggers bruts du SDK restent désactivés : sa couverture passe par le middleware filtré.

Sont exclus : corps de requête/réponse, textes, sources, noms, dates de filtre, identifiants métier, clés d'idempotence, curseurs, URL complète, query string, cookies, jetons, en-têtes, nom/version fournis par le client et types personnalisés. Aucun hachage de valeurs personnelles n'est ajouté. `graph_audit` et les historiques SQLite restent distincts de ces événements opérationnels et ne sont pas exportés dans stdout.

## Collecte et analyse ultérieure

La rotation Docker reste **3 fichiers de 5 Mo par conteneur**, sans durée de conservation garantie. La suppression d'un ancien conteneur supprime ses logs. Aucun collecteur central, export périodique ou nouvelle rétention n'est activé.

Depuis le dossier de déploiement, une extraction en lecture seule peut se faire avec :

```sh
docker compose logs --no-color --no-log-prefix --since 24h mcp > memory-logs.jsonl
```

Conserver les lignes JSON `event_schema=1`, choisir la population MCP ou web, grouper par opération/route et profil, puis calculer nombre d'appels, médiane/p95, taux de refus/erreur, volumes et `has_more`. Comparer des périodes et versions explicites. Une fréquence élevée n'est pas nécessairement un coût élevé : examiner aussi les cumuls de durée de stockage et de volume.

Les tests emploient des graphes fictifs et des sentinelles privées pour vérifier confidentialité, corrélation, pagination, refus du SDK et des permissions, erreurs techniques/de sortie, réponses trop grosses, panic, écritures web/partielles, probes silencieuses et concurrence.

