# Vues du graphe par URL — contrat v1

L’exploration est décrite par les paramètres de `/graph/`. L’interface lit le lien à l’ouverture, y compris après la connexion, et actualise l’adresse pendant la navigation sans rechargement. « Copier le lien » partage l’état courant sans vue enregistrée ni stockage local préalable. Le destinataire utilise son accès habituel au graphe.

Le lien relit les données actuelles : il ne constitue pas une photographie des faits. Il conserve les choix de consultation, les branches et les connexions sélectionnées. Le cadrage est recalculé pour l’appareil. Zoom, déplacement du canevas, positions manuelles, épingles de disposition, panneaux ouverts et défilement restent hors du contrat.

## Partage privé de Cadeaux et d’Arbre

Dans la vue configurée, ouvrez **Partager** dans l’en-tête de la vue (menu **Liens** sur mobile). **Aperçu invité** permet de contrôler ce que verra le destinataire avant la création du lien. **Créer le lien privé** génère un lien qui donne directement accès à la vue en lecture seule. Sous **Liens actifs**, chaque partage propose **Copier le lien**, **Aperçu** et **Révoquer**.

- Cadeaux conserve les donateurs sélectionnés (personnes ou foyers), l’occasion, l’année, les destinataires choisis ou exclus et les champs cochés. Les champs choisis s’appliquent aux cartes et à leurs détails. Les parts des donateurs ont leur propre réglage.
- Pour Arbre, le partage inclut d’office la personne source et ses conjoints et partenaires actuels. Pour chacune de ces personnes, le destinataire peut déplier les ascendants, les descendants et les branches de leurs fratries. Les conjoints et partenaires actuels de la fratrie de la personne source sont aussi visibles. Seuls les conjoints et partenaires de la personne source ouvrent leur propre lignée. La fenêtre affiche le résumé du périmètre. Le destinataire peut cliquer sur un nom pour suivre les relations incluses, ouvrir la branche d’un partenaire dans l’arbre et revenir à la source. Les champs des cartes s’appliquent aussi aux fiches partagées.

Les nouveaux liens d’arbre enregistrent une version de la règle de partage, la personne source et les champs d’affichage. Les liens existants conservent leurs réglages. À chaque ouverture, le serveur les applique au graphe actuel. Un nouvel ascendant ou un nouveau lien de fratrie apparaît s’il correspond aux règles du partage. Une relation supprimée ou qui sort du périmètre disparaît. Cela s’applique aussi aux liens existants qui avaient conservé la liste des relations d’origine.

Le serveur conserve les réglages dans SQLite et les réapplique à chaque ouverture. L’aperçu propriétaire et le lien invité rendent le même résultat filtré dans les composants de l’application. Un partage créé reste actif jusqu’à sa révocation. La création requiert une session propriétaire avec les droits d’écriture. Le propriétaire connecté peut révoquer un lien même si les écritures du graphe sont désactivées.

Chaque lien porte un jeton dans le fragment de l’URL. Le serveur le calcule par HMAC-SHA-256 à partir de `MEMORY_WEB_CLIENT_SECRET` et de l’identifiant du partage. Le navigateur le transmet uniquement à l’API de la vue et SQLite conserve son empreinte : la base seule ne permet pas de reconstituer les liens. La session propriétaire peut recopier l’adresse d’un lien actif. Les liens créés avec un jeton aléatoire, ou avant un changement du secret, restent valides mais leur adresse n’est plus récupérable. La révocation bloque les prochaines lectures. Un destinataire peut conserver une copie des informations déjà affichées.

Le test Go `TestGraphPrivateShares` vérifie les projections avec SQLite. Avec Playwright et Chromium installés, `GRAPH_SHARE_BROWSER=1` active aussi `TestGraphPrivateSharesBrowser`. Cette recette compare les pixels de l’aperçu et du lien invité à taille égale, modifie la base fictive, rouvre les mêmes liens puis vérifie la révocation.

## Paramètres

Encoder les paramètres avec `URLSearchParams` ou un équivalent. Les noms de types et de propriétés sont ceux du schéma, sans traduction. Les UUID doivent avoir été résolus par les outils de lecture.

| Paramètre | Sens |
| --- | --- |
| `v=1` | Version du contrat ; 1 par défaut. |
| `root=UUID` | Identité de départ. Ses connexions directes sont développées par défaut. |
| `selected=UUID` | Identité sélectionnée, si différente de la racine. |
| `detail=1` | Ouvre la fiche de l’identité sélectionnée au chargement, notamment depuis un lien du Journal. |
| `view=graph\|list\|tree` | Mode ; `graph` par défaut. |
| `layout=auto\|categories\|kind:TYPE\|all` | Ouverture automatique des graphes denses, vue par catégories, catégorie ouverte ou graphe détaillé. Sans ce paramètre, les liens existants ouvrent le graphe détaillé. |
| `expand=UUID` répété | Liste complète des identités développées. `expand=none` replie tout, y compris la racine. |
| `links=JSON` | Sélections précises par développement, décrites ci-dessous. |
| `hide=UUID` répété | Identités masquées. |
| `kind=TYPE`, `relation=TYPE` répétés | Listes d’inclusion des types d’identités et de relations. Absence : tous les types. Plusieurs valeurs d’une liste se combinent avec OU. |
| `exclude-kind=TYPE`, `exclude-relation=TYPE` répétés | Types exclus, même s’ils sont inclus par ailleurs. |
| `direction=both\|out\|in` | Sens relativement aux identités développées ; `both` par défaut. |
| `shared=0\|1` | Souvenirs partagés masqués/affichés ; 1 par défaut. |
| `p.RELATION.PROPRIETE.OP=VALEUR` | Comparaison typée sur les propriétés d’une relation. |
| `shown.RELATION=prop1,prop2` | Propriétés présentées sur les liens de ce type. Valeur vide : aucune. |
| `from=DATE`, `to=DATE`, `unknown=0\|1` | Filtre temporel existant : chevauchement, fin incluse, précision conservée. `to` facultatif ; périodes inconnues incluses par défaut. |
| `tree-root=UUID` | Personne de départ de l’arbre. Sinon, la personne sélectionnée est utilisée si possible. |
| `family=ancestors\|partners\|siblings\|children` répété | Catégories familiales ; ascendants seuls par défaut. `family=none` conserve la personne de départ seule. |
| `tree-expand=UUID`, `tree-collapse=UUID` répétés | Branches familiales développées/repliées. |
| `tree-fold=children`, `tree-fold=siblings` | Groupes d’enfants directs ou de frères et sœurs repliés sur la personne de départ. |
| `tree-open=children:UUID`, `tree-open=siblings:UUID` répétés | Branches d’enfants directs ou de frères et sœurs ouvertes sur les autres personnes. |
| `tree-all=1` | Déploiement de tous les ascendants, dans les limites de lecture. |
| `colors=0` | Désactive les couleurs de l’arbre. |

`/graph/?view=tree` ouvre la vue Arbre sans personne de départ. Avec une racine, les URL de généalogie utilisent toujours `view=tree` et les paramètres familiaux ci-dessus. Les filtres généraux du graphe ne s’appliquent pas à l’arbre. Les anciens liens contenant `reading=1` et les vues enregistrées en lecture verticale s’ouvrent dans l’arbre avec leurs réglages.

### Propriétés

Les opérateurs sont `eq`, `ne`, `lt`, `lte`, `gt`, `gte`. Les comparaisons ordonnées exigent une propriété numérique. Au plus quatre comparaisons par type, combinées avec ET. Un filtre associé à un type contraint seulement les relations de ce type ; pour n’afficher que ce type, ajouter `relation=TYPE`.

Les valeurs restent des chaînes dans l’URL puis sont converties côté serveur d’après la définition enregistrée : chaînes et dates intactes, booléens `true`/`false`, nombres sans séparateur de milliers. Les propriétés absentes ne correspondent jamais, y compris avec `ne`. Le filtre `p.POSSEDE.statut.eq=terminee` sélectionne les possessions terminées, y compris celles dont la date de fin est inconnue.

Les limites numériques des recherches existantes s’appliquent : une comparaison au-delà de ±(2^53−1) est refusée explicitement, sans arrondi. Les propriétés de l’URL ne sont jamais converties en nombres par JavaScript.

L’API privée de lecture `GET /graph/api/exploration?id=UUID&filter=JSON&cursor=...` applique les types de relations, exclusions, sens et propriétés avant pagination. Le paramètre facultatif `at` sélectionne les assertions dont la validité chevauche la date ou l’instant demandé. Elle utilise un cache d’exploration distinct des fiches complètes. Le curseur est lié au propriétaire, à l’identité, aux filtres et à la taille de page. Aucune migration de base ni modification des faits n’est nécessaire.

### Connexions choisies

Un développement ordinaire est représenté par `expand=UUID` et relit toutes ses connexions directes. Une sélection précise ajoute un tableau `links`, par exemple :

```json
[
  ["00000000-0000-4000-8000-000000000001", ["a:00000000-0000-4000-8000-000000000101"]]
]
```

Chaque ligne contient l’identité développée et ses clés de connexion : `a:UUID_ASSERTION`, ou `m:UUID_1:UUID_2` pour des souvenirs partagés, avec les deux UUID triés. Une ligne vide conserve un développement sans connexion. Les développements absents de `links` chargent toutes leurs connexions. Cette provenance préserve les liens appartenant à une autre branche lorsqu’un développement est replié. Les anciennes vues locales, qui stockent déjà ces clés, restent compatibles.

## Exemple de Noël

Exemple illustratif : vérifier les propriétés réelles avec `get_schema` avant de construire le lien.

```text
/graph/?v=1&root=UUID_DU_FOYER&view=list&relation=A_PRIS_CADEAU_POUR&direction=out&shared=0&p.A_PRIS_CADEAU_POUR.occasion.eq=No%C3%ABl&p.A_PRIS_CADEAU_POUR.year.eq=2026
```

`year=2026` dans une propriété décrit l’année enregistrée sur le cadeau ; `from=2026` est un filtre distinct sur les dates de validité.

Quand l’interface web est configurée, les instructions MCP `domain-v1` annoncent ce contrat et l’adresse de base au client. ChatGPT peut résoudre les identités, lire le schéma, puis produire le lien sans écrire de donnée ni créer de vue locale.

### Vue Cadeaux

`/graph/?section=gifts` ouvre la vue avec le choix des donateurs et des destinataires, personnes ou foyers. Pour ouvrir directement un schéma, ajouter un paramètre `root=UUID_DU_DONATEUR` par donateur choisi, un paramètre `recipient=UUID_DU_DESTINATAIRE` par destinataire choisi, `occasion=No%C3%ABl` et `year=2026`. Il faut au moins un donateur ou un destinataire. Une sélection de destinataires seule affiche leurs cadeaux, quel que soit le donateur. Un paramètre `exclude=UUID_DU_DESTINATAIRE` masque un destinataire même s’il est sélectionné. Sans ces deux paramètres, la vue ouvre Noël de l’année en cours. Une valeur vide (`occasion=` ou `year=`) correspond à « Toutes », et `occasion=~none` à « Sans occasion ». Les listes proposent les occasions et les années des cadeaux des personnes choisies. « Copier le lien » inclut toujours les valeurs utilisées. Un partage privé exige une occasion et une année précises. Utilisez « Appliquer » avant de copier le lien. Les choix du menu « Champs affichés » sont mémorisés dans le navigateur.

La vue lit les attributions `A_PRIS_CADEAU_POUR` des personnes choisies, puis garde celles de l’occasion et de l’année demandées. L’occasion et l’année d’un cadeau sont facultatives. Chaque cadeau direct a sa ligne. Les attributions qui ont une fiche `cadeau_commun` en contexte sont regroupées par fiche. Les relations `CONTRIBUE_AU_CADEAU` valides au moment de la consultation indiquent les autres donateurs et leurs parts connues. Le destinataire vient de l’attribution. Les filtres sont appliqués à la lecture et les données reflètent l’état du graphe à l’ouverture.

## Navigation et erreurs

Les changements de racine, sélection, mode, disposition du graphe, développements et identités masquées créent des étapes dans l’historique du navigateur. Les ajustements de filtres remplacent l’étape courante. « Point de départ » resélectionne la racine en conservant l’exploration actuelle. Un formulaire d’édition ouvert protège la navigation comme les autres commandes de l’explorateur.

Une URL sans paramètres ouvre l’explorateur habituel. Paramètres inconnus : ignorés. Mode inconnu : retour au graphe. Identité secondaire indisponible : les autres restent consultables ; racine indisponible : recherche et explication. Un filtre mal formé bloque les résultats concernés avec une explication persistante et une commande pour effacer les filtres ; il n’est jamais retiré silencieusement. Une erreur serveur conserve les pages déjà reçues et permet de réessayer.

Les limites de lecture et d’affichage existantes restent signalées. Les URL sont limitées à 65 536 caractères ; une exploration trop grande produit un message et désactive la copie, sans tronquer la sélection. Les sources et textes des souvenirs ne sont jamais sérialisés. Le retour OAuth n’accepte que le chemin local exact `/graph/` avec ses paramètres.

## Vérification

Données fictives uniquement ([tests de l’interface](web-tests.md)) :

```sh
npm run test:web:unit   # web-tests/unit/graph-url.test.cjs : lecture, écriture stable, validation et blocage
npm run test:web:e2e    # web-tests/e2e/explore.spec.cjs : filtres, période et propriétés retrouvés par l’URL
CGO_ENABLED=1 go test -tags sqlite_fts5 ./cmd/... ./internal/...
```

