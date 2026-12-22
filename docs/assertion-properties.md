# Propriétés typées des assertions

Les relations et les attributs peuvent porter des propriétés métier sans ajouter d’entités au graphe. Leur type enregistré déclare les noms, descriptions, types scalaires et éventuelles valeurs autorisées ; chaque assertion porte ses propres valeurs. Les champs structurels, les sources et le statut de rétractation gardent leur rôle.

## Déclarer et découvrir les propriétés

`get_schema` retourne les définitions dans `properties` sur chaque type de catégorie `relation` ou `attribute`. Les types d’entités n’acceptent pas ces définitions.

Une définition dans `record_knowledge.definitions` peut par exemple contenir :

```json
{
  "category": "relation",
  "name": "EMPLOYED_BY",
  "description": "Emploi d’une personne auprès d’une organisation",
  "subject_kinds": ["person"],
  "object_kinds": ["organization"],
  "properties": {
    "validity_status": {
      "description": "Situation explicitement rapportée par la source, à sa date",
      "value_type": "string",
      "enum": ["ongoing", "ended", "unknown"]
    },
    "contract_type": {
      "description": "Nature du contrat explicitement connue",
      "value_type": "string",
      "enum": ["CDI", "CDD"]
    },
    "workload_pct": {
      "description": "Pourcentage de temps de travail",
      "value_type": "number"
    }
  }
}
```

Ces noms sont des exemples, pas de nouveaux champs réservés ou des définitions créées automatiquement. Réutiliser les types et propriétés existants. Les propriétés sont facultatives ; une propriété absente signifie que sa valeur est inconnue. Le serveur ne déduit jamais une situation actuelle d’une date de fin absente et n’actualise pas automatiquement une déclaration ancienne.

Types acceptés : `string`, `number`, `boolean`, `date`. Les dates utilisent les précisions et validations existantes, sans dates inventées. Un `enum` facultatif contient de 1 à 32 valeurs distinctes du type déclaré. Les comparaisons d’énumérations numériques ne confondent pas de grands entiers voisins ; les nombres opaques restent exacts dans le stockage, l’historique et les réponses.

Limites : 32 définitions par type, 8 192 octets pour leur ensemble ; 32 valeurs par assertion, 8 192 octets pour leur ensemble. Les noms suivent `^[a-z][a-z0-9_]{0,63}$`. Les descriptions sont limitées à 512 caractères et les chaînes de valeurs à 1 024 caractères, selon les validations scalaires existantes. Les objets, listes, nombres non finis et valeurs nulles stockées sont refusés. Les budgets existants des requêtes et lots continuent de s’appliquer.

Pour un type existant, utiliser `plan_graph_changes` avec `revise_type`, la version attendue et la définition complète, puis `apply_graph_changes` avec le `plan_id`. Cela permet d’ajouter, modifier ou retirer des définitions via le MCP. Le serveur valide les usages actifs avant de publier : retirer une propriété ou restreindre son type/énumération échoue si des assertions actives deviennent incompatibles. Retirer ou migrer explicitement les valeurs concernées dans le même lot permet une évolution atomique, sans rétracter des faits historiques vrais. Les anciennes définitions et valeurs restent dans l’historique.

## Créer, corriger et retirer les valeurs

Le contenu d’une assertion accepte une carte `properties`, validée contre son type. Pour des identités déjà déclarées dans `record_knowledge.entities` :

```json
{
  "kind": "relation",
  "type": "EMPLOYED_BY",
  "subject_id": "$person",
  "object_id": "$company",
  "properties": {
    "validity_status": "ongoing",
    "contract_type": "CDI",
    "workload_pct": 100
  }
}
```

Les outils conservent les exigences actuelles de source exacte, de clé d’idempotence et de version attendue. Dans `correct_knowledge.changes[].patch`, les propriétés sont fusionnées par nom :

```json
{
  "properties": {
    "validity_status": "ended",
    "contract_type": null,
    "workload_pct": 0
  }
}
```

Cela remplace le statut, retire le type de contrat et conserve le zéro comme valeur. Les autres propriétés restent inchangées. `{"properties": null}` retire toutes les propriétés ; une carte vide ne change aucune clé. `false` est conservé comme booléen. Une correction portant seulement sur une date ou un autre champ préserve les propriétés.

Les remplacements complets de contenu dans les lots administratifs ou les outils historiques remplacent la carte entière, comme les autres champs de contenu : inclure toutes les valeurs à conserver. L’éditeur web des relations propose les propriétés déclarées par le type, à la création comme à la correction : choix autorisés, Oui/Non avec un état non renseigné, nombres, texte et dates partielles. Effacer une valeur la retire ; zéro et faux restent des valeurs. La prévisualisation montre les valeurs avant/après et les suppressions. Les brouillons sont conservés lors des changements de type dans le formulaire ; les anciennes propriétés non définies sur le nouveau type doivent être retirées explicitement.

Pour une correction web, seuls les changements sont envoyés dans `property_changes` au niveau de la requête : une carte fusionnée par nom, avec `null` pour retirer une valeur. Les propriétés omises sont conservées dans la même transaction que les champs structurels, sans être retransmises par JavaScript, afin de préserver notamment les grands nombres opaques. Les nouvelles valeurs numériques saisies dans cet éditeur sont limitées à ±(2^53−1) ; les valeurs existantes dépassant cette limite sont conservées exactement et peuvent être retirées ou remplacées par une valeur dans cette plage. Aucun changement du contrat MCP ni migration n’est nécessaire.

La source factuelle d’origine reste enregistrée et la déclaration de correction figure dans `change_source`. Les propriétés partagent la provenance et la version de leur assertion. Une correction efface la version remplacée. La suppression complète d’une assertion efface aussi ses autres versions et invalide ses reçus.

Le visualiseur présente `OCCUPE_POSTE` avec un **Poste cliquable** vers la fiche du rôle professionnel. Les propriétés connues sont libellées **Situation** (`ongoing` → En poste, `former` → Ancien poste, `unknown` → Situation inconnue), **Contrat** et **Temps de travail** en pourcentage. Une valeur absente reste masquée ; aucune situation n’est déduite des dates. Les fiches, anciennes versions et relations par catégorie partagent ces règles de présentation. Le formulaire et sa prévisualisation utilisent également « Poste » ; les autres relations conservent « Contexte » comme repli. Cette présentation ne modifie ni les assertions ni leur structure.

Pour `POSSEDE`, la propriété `statut` accepte `en_cours`, `terminee` et `inconnue`. Une possession terminée reste consultable avec `{"properties":{"statut":"terminee"}}` et peut garder `valid_to` vide si sa date de fin est inconnue. SQLite v9 et les imports au format v1 convertissent les valeurs `ongoing`, `former` et `unknown` de `validity_status` dans cet ordre. Les dates et les sources sont conservées.

L’interface permet aussi de choisir les propriétés visibles sur les liens par type de relation, depuis le panneau **Affichage**. Les propriétés personnalisées sont présentées dans le détail avec leurs noms lisibles ; les choix d’affichage sont mémorisés localement et dans les vues enregistrées.

## Gérer les noms et les champs depuis le graphe

Dans la fiche d’une relation, **Gérer les propriétés du type** permet de renommer les champs et d’en ajouter. Le changement concerne toutes les relations du type sélectionné. Chaque nouvelle propriété peut être un texte, un nombre, une date, un booléen ou un choix parmi des valeurs. Elle reste non renseignée sur les relations existantes ; aucune valeur n’est inventée.

Un renommage modifie le **nom affiché** (`label`, 128 caractères maximum), tout en conservant la clé technique stable : les valeurs, filtres, URL et préférences d’affichage restent valides. Les clés des nouvelles propriétés sont générées côté serveur. Les descriptions, types et choix autorisés des propriétés existantes ne sont pas remplacés. Le nom enregistré prend priorité sur les libellés prédéfinis.

La gestion demande une reconnexion explicite. La connexion habituelle conserve ses droits ; le serveur vérifie le scope `memory:admin` et ne l’accorde pas à partir de `memory:write`. Une session locale activée en écriture possède ce droit sur la copie. La page propose la reconnexion si nécessaire.

Le formulaire passe par la même vérification avant enregistrement et affiche la portée du changement. La justification est facultative. Le formulaire consigne les propriétés modifiées lorsque le champ est laissé vide. Les clés ne sont pas renommées et aucune assertion n’est réécrite. L’historique du type, la version attendue et l’idempotence sont conservés. La suppression de définitions et la conversion des types existants restent hors de cette interface.

L’API web `POST /graph/api/write/relation/properties` reçoit seulement `label_changes` et `additions`, le nom du type, sa version attendue, une clé de requête et une source. Le serveur hydrate les définitions et préserve notamment les énumérations numériques exactes. Aucun nouvel outil MCP ni changement de schéma SQLite.

## Interroger

`search_knowledge` accepte jusqu’à quatre comparaisons de propriétés combinées avec ET. Utiliser `corpus: "assertions"`, un `type` exact et `kind` si le nom du type existe dans plusieurs catégories :

```json
{
  "corpus": "assertions",
  "type": "EMPLOYED_BY",
  "properties": [
    {"name": "validity_status", "op": "eq", "value": "ongoing"},
    {"name": "workload_pct", "op": "gte", "value": 50}
  ]
}
```

`query_knowledge` accepte le même tableau dans chaque clause `match`, y compris les clauses qui fournissent les témoins d’un croisement. Tous les types sélectionnés par une clause doivent déclarer les propriétés filtrées et accepter le type de la valeur comparée. Les filtres s’appliquent avant pagination et agrégation. `search_knowledge` accepte également ces comparaisons avec `corpus` `assertions` et un type exact.

Opérateurs : `eq`, `ne`, `lt`, `lte`, `gt`, `gte`. Les comparaisons ordonnées nécessitent une propriété `number`. Une valeur absente ne correspond jamais, y compris à `ne`. Un booléen ne correspond pas à un nombre. Une propriété inconnue ou un type erroné produit une erreur explicite. Les valeurs numériques de comparaison restent limitées à ±(2^53−1), selon le contrat existant de requêtes numériques ; le stockage de nombres opaques plus grands reste possible.

Les filtres de propriétés ne créent pas de nouvelles agrégations ou de nouveaux tris : `min` et `max` portent toujours sur la valeur principale d’un attribut numérique. Les recherches littérales `search_knowledge.text` incluent les noms et valeurs des propriétés, avec les règles existantes de mots complets et d’accents ; les sources ne sont pas implicitement recherchées.

## Migration et compatibilité

La migration de SQLite v6 vers v7 crée une sauvegarde privée cohérente avant migration puis enregistre la nouvelle version. Elle ne réécrit aucune assertion, définition ni donnée personnelle. Les assertions existantes gardent leurs propriétés absentes.

Les définitions et valeurs utilisent les colonnes JSON existantes. L’incrément du schéma fait refuser la base enrichie aux serveurs limités à v6, qui pourraient autrement perdre ces champs lors d’une écriture. Pour revenir à un ancien serveur, restaurer la sauvegarde antérieure ; changer seulement l’image ne suffit pas. Une migration échouée est annulée et les redémarrages après succès ne créent pas de nouvelle sauvegarde.

L’export et l’import conservent les propriétés, définitions, anciennes versions et sources dans le format de transfert v1. Les imports historiques ne sont pas requalifiés suivant les seules définitions actuelles ; le graphe actif final est validé. Un ancien client d’import ne comprenant pas les nouveaux champs ne peut pas recevoir ces données sans mise à jour.

Actualiser le catalogue MCP du client après une mise à jour du serveur pour charger les nouveaux paramètres et leurs schémas. `get_server_info` permet de vérifier la version réellement servie.

## Validation locale

Les tests utilisent des bases SQLite temporaires et des données fictives. Ils couvrent les propriétés de relations et d’attributs, les écritures et corrections MCP réelles par HTTP, les contrôles de scope, les types et énumérations, les valeurs fausses/zéro/absentes, les filtres avec pagination et témoins de jointure, les évolutions atomiques de définitions, les grands entiers, l’isolation entre propriétaires, les historiques, les transferts et la sauvegarde/annulation de migration.

```sh
CGO_ENABLED=1 go test -p 1 -tags 'sqlite_fts5 sqlite_omit_load_extension netgo osusergo' ./...
CGO_ENABLED=1 go vet -tags 'sqlite_fts5 sqlite_omit_load_extension netgo osusergo' ./...
npm run test:web   # voir docs/web-tests.md
```

Les snapshots du catalogue dans `docs/contracts/domain-v1` sont générés par les tests HTTP avec `MEMORY_CONTRACT_ARTIFACT_DIR` explicitement renseigné. La recette d’un client MCP connecté après installation reste distincte des tests locaux.
