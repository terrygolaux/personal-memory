# Modules de l’interface JavaScript

L’interface reste en JavaScript natif, sans compilation ni nouveau framework. Hormis `theme.js`, exécuté dès l’en-tête, les scripts sont différés et sont chargés dans l’ordre déclaré par `internal/server/web/index.html`. Chaque module propose les mêmes fonctions dans le navigateur et via CommonJS pour les tests Node.

| Fichier dans `internal/server/web/assets/` | Responsabilité |
| --- | --- |
| `theme.js` | Thème automatique, clair ou sombre : choix mémorisé dans le navigateur et appliqué avant le premier affichage (`data-theme` sur `<html>`). Seul script non différé. |
| `graph-layout.js` | Placement, dimensions, routage des liens, découpe des libellés et calcul du zoom. Fonctions sans état d’application ni DOM. |
| `family-model.js` | Modèle familial, filtres de parenté et biographies calculés à partir des faits explicites. Fonctions sans DOM. |
| `graph-state.js` | Création des états indépendants et politique d’invalidation après écriture confirmée. |
| `graph-api.js` | Lectures et écritures réseau, expiration de session, erreurs définitives ou résultat incertain. |
| `graph-editor.js` | Formulaires, aperçu, navigation protégée et nouvelle tentative avec le même contenu et la même clé. Le formulaire d’une fiche réunit identité et attributs ; ses champs viennent du schéma. |
| `family-view.js` | Chargement paginé, rendu, interactions, plein écran et export PDF de l’arbre. |
| `quality-view.js` | Page « Qualité du graphe » et résumé affiché sur l’accueil. |
| `app.js` | Assemblage des modules, recherche, navigation, présentation du graphe et raccordement au Journal. |

`graph-url.js`, `family-pdf.js` et `journal.js` conservent leurs responsabilités existantes. Les scripts servis sont énumérés explicitement dans `internal/server/web.go` ; tout nouveau module doit être ajouté à cette liste et au test des ressources web.

## Instances et dépendances

`createApplication(effects)` construit une instance avec ses propres états ; `effects` permet de remplacer explicitement certains effets de rendu ou la sélection distante. Les tests de calcul importent directement les modules de modèles et de placement.

`createEditor(context, platform)` et `createFamilyView(context, platform)` reçoivent leurs états et actions partagées par le contexte ; `platform` fournit les API du navigateur. Les callbacks ne capturent pas une copie des champs mutables du magasin. `createClient` reçoit le transport, le traitement d’expiration et le délai d’écriture.

## Après une écriture

Le client réseau ne modifie pas les caches. L’éditeur et les callbacks de création/correction du Journal passent par `invalidateAfterWrite` dans `app.js`, qui délègue la politique de données à `graph-state.js` et actualise les contrôles de l’interface.

Toutes les écritures confirmées invalident les lectures de profils en vol et les instantanés de navigation/annulation. Les générations et époques empêchent une réponse ancienne de repeupler les caches. La sélection, les branches développées et les filtres sont conservés.

- Une écriture de l’éditeur vide les profils et budgets de faits, puis relit les profils concernés. Elle invalide aussi le Journal et la recherche d’identités, que l’éditeur relance.
- Une correction de texte depuis le Journal actualise les copies du souvenir déjà chargées et conserve les profils.
- Une création depuis le Journal évince les profils chargés des identités liées, puis les relit pour actualiser les connexions de souvenirs partagés.

Les écritures du Journal préservent la recherche d’identités en cours et son délai de saisie : elles ne changent pas les identités et ne déclenchent pas une nouvelle recherche. Les requêtes d’écriture conservent leur clé d’idempotence lors d’une nouvelle tentative. Une réponse devenue obsolète pendant le transport ou la lecture du JSON ne peut pas déclencher une expiration de la nouvelle session.

## Validation

Voir [Tests de l’interface web](web-tests.md). Les modules purs sont testés par `npm run test:web:unit`, en particulier les trois politiques d’invalidation de `graph-state.js` et les contrats d’erreur de `graph-api.js`. Les parcours navigateur (`npm run test:web:e2e`) chargent les vrais scripts depuis le serveur Go. Les tests Go des ressources vérifient que les scripts sont servis avec le type et les en-têtes de sécurité attendus.
