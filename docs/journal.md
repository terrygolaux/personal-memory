# Journal des souvenirs

## Consultation

L’entrée « Journal » ouvre tous les souvenirs datés, du plus récent au plus ancien, sans sélectionner d’identité dans le graphe. Seuls les souvenirs textuels `fact`, `event` et `decision` sont inclus ; aucune assertion n’est projetée dans le fil. Les souvenirs sans date ont un accès séparé avec leur nombre.

Le calendrier commence le lundi. Ses points et les nombres par mois décrivent l’ensemble des souvenirs correspondant aux filtres, indépendamment des pages déjà affichées. Le choix d’un mois ouvre ce mois. Le choix d’un jour positionne la lecture à cette journée ; les boutons vers les pages plus récentes et plus anciennes permettent toujours de lire les jours voisins. Un jour vide est signalé explicitement. Les souvenirs connus seulement au mois suivent les jours précis ; sous la grille, « Jour non précisé » donne leur nombre pour le mois affiché, selon les filtres, et positionne la lecture sur eux (le bouton est absent s’il n’y en a aucun) ; les souvenirs connus seulement à l’année disposent d’un accès « Mois non précisé » sous cette année.

La recherche textuelle combine les mots par ET et ignore la casse et les accents. Le filtre par personne propose une recherche paginée des personnes, sans limiter la sélection aux identités du graphe chargé. Nature et période se combinent avec ces filtres. Une période sélectionne les souvenirs dont l’intervalle de précision de la date de survenue chevauche la période ; les souvenirs sans date n’en font pas partie. Une date de début seule laisse la fin ouverte. La recherche texte reste visible au-dessus du fil. « Filtres » regroupe Personnes, Tags, Nature et Période, et les valeurs actives apparaissent sous les commandes.

Les identités associées à une entrée ouvrent leur fiche dans l’explorateur. Utilisez ⌘-clic, Ctrl-clic ou le clic milieu pour l’ouvrir dans un autre onglet et garder le Journal dans le premier. L’adresse `/graph/?section=journal` ouvre le Journal dans sa vue par défaut. Revenir au Journal dans le même onglet conserve sa sélection. Les sources et versions précédentes se consultent à la demande dans le fil. Sur mobile, « Calendrier » ouvre le calendrier et reste accessible pendant la lecture. Le Journal respecte les couleurs système de l’application.

## Tags des souvenirs

Dans un formulaire de création ou de correction, « Tags » permet de choisir un tag déjà utilisé ou de saisir un nouveau libellé. Un souvenir peut avoir jusqu’à douze tags de soixante caractères chacun. Les suggestions proviennent des souvenirs actifs du compte. Le serveur ignore la casse et les doublons et conserve les accents.

Le filtre « Tous les tags » sélectionne un tag à la fois et se combine avec le texte, la personne, la nature et la période. Il s’applique au fil, au calendrier et au compteur « Sans date ». Un tag affiché ouvre le Journal filtré. Sur une fiche de personne, le lien sélectionne également cette personne. L’URL privée `/graph/?section=journal&tag=Humour&entity_id=UUID` se rouvre après connexion.

`GET /graph/api/journal` accepte `tag` pour une correspondance exacte. `GET /graph/api/journal/tags?q=...` renvoie jusqu’à vingt libellés par préfixe, avec la session habituelle. Les routes d’écriture acceptent `tags` à la création et à la correction. À la correction, omettre le champ conserve la liste et `[]` la vide. Les versions précédentes, exports et imports conservent les tags. Le schéma SQLite v8 enregistre une sauvegarde v7 avant migration et conserve les anciens souvenirs tels quels.

## Vécu et documentaire

Le tag `documentaire` désigne un souvenir conservé pour mémoire (généalogie, administratif, technique) plutôt que raconté. Le souvenir reste dans le graphe, les fiches et la recherche MCP, mais il sort du fil, du calendrier et des compteurs du Journal par défaut. Le tri dépend uniquement de ce tag : aucun autre tag (`administratif`, `informatique`, `généalogie`…) ne masque un souvenir, car ils servent aussi à des moments vécus.

Quand la sélection en masque, le Journal l’indique avec « Afficher N documentaires masqués », recherche comprise. Le filtre « Contenu » propose Vécu (par défaut), Documentaire, ou les deux. Choisir le tag `documentaire` les affiche directement.

`GET /graph/api/journal` accepte `content=lived` ou `content=documentary` ; sans ce paramètre, tous les souvenirs sont renvoyés. `hidden_count` donne le nombre de souvenirs documentaires écartés de la sélection `lived`.

## Suppression définitive

La corbeille à côté du bouton « Modifier » ouvre une confirmation avec un extrait du souvenir. La suppression efface le souvenir, ses associations et son historique de la base active. Les identités associées restent disponibles. Les sauvegardes expirent selon leur propre calendrier.

La session web doit disposer des droits `memory:write` et `memory:delete`, avec l’édition web activée. Le serveur vérifie la version affichée. Si le souvenir a changé entre-temps, le Journal recharge sa version courante pour permettre une nouvelle confirmation.

## Recherche par préfixe

Le Journal utilise les [requêtes par préfixe natives de SQLite FTS5](https://sqlite.org/fts5.html#fts5_prefix_queries) sur l’index existant : chaque terme saisi est échappé comme un littéral, puis suivi de l’opérateur `*`, placé hors des guillemets. `vac mont` retrouve ainsi « vacances à la montagne » ; tous les termes restent requis, dans n’importe quel ordre. La tokenisation Unicode, les accents et la casse restent gérés par FTS5. La saisie de caractères de syntaxe ne permet pas d’injecter des opérateurs de recherche.

Les résultats, les compteurs et la pagination utilisent la même sélection, avec les filtres de nature, personne et date existants. Les préfixes concernent également « Sans date ». Aucun moteur supplémentaire, changement de schéma ou réindexation n’est nécessaire ; les autres API de recherche conservent leur correspondance sur les mots complets. La recherche porte sur le texte actuel des souvenirs, sans consulter les sources ni les anciennes versions.

Validation : tests sur la vraie base SQLite pour préfixes multiples, accents, casse, ponctuation, nombres, filtres, pagination, compteurs, séparation des propriétaires, suppression et requêtes littérales. Recette navigateur sur les mots incomplets à 1440, 900, 375 et 320 px.

## Édition du texte

L’action de correction apparaît sous la forme d’un crayon discret en haut à droite de chaque souvenir, toujours visible avec une cible de 44 px, le nom accessible et l’info-bulle « Modifier ». Les dates structurent la lecture avec des séparateurs fins ; le récit garde la place principale. Les notifications utilisent une surface neutre, un symbole de succès, d’information, d’avertissement ou d’erreur, et une fermeture accessible. Les messages temporaires restent affichés pendant le survol ou le focus clavier ; les avertissements persistants attendent une fermeture explicite. Le rendu s’adapte au thème choisi (automatique, clair ou sombre) et à la largeur mobile.

Une session disposant des droits d’écriture propose le crayon « Modifier » dans chaque entrée. Le texte se modifie sur place dans une zone agrandissable, avec Enregistrer et Annuler. Une seule entrée peut être modifiée à la fois ; les filtres et la navigation restent bloqués jusqu’à la fin de cette correction, et quitter la page déclenche l’avertissement habituel du navigateur. Échap annule une modification dont l’enregistrement n’est pas en cours ou incertain.

Sur mobile, ce même formulaire utilise l’espace visible au-dessus du clavier. Sa position et sa hauteur suivent les événements `resize` et `scroll` de l’[API VisualViewport](https://developer.mozilla.org/en-US/docs/Web/API/VisualViewport), y compris lorsque Safari conserve la taille de mise en page. Le bandeau du Journal et les notifications ne recouvrent plus le texte ou les actions. La navigation couverte devient inerte ; Enregistrer et Annuler restent accessibles, même avec un texte long ou un message d’erreur. Le fil et la position de lecture sont restaurés en fin de correction. Sur grand écran, l’édition reste dans le fil.

`scripts/test-journal-keyboard-browser.cjs` vérifie les dimensions et les éléments réellement présents au centre du champ et des boutons, avec une zone visible réduite à 320 puis 260 px et déplacée verticalement, sans redimensionner la fenêtre. La recette passe dans Chromium et WebKit à 320, 375, 390 et 844 px, avec annulation, reprise réseau, enregistrement, rotation et expiration de session. Le clavier iOS est simulé ; cette recette sur le moteur WebKit de bureau ne remplace pas une vérification sur iPhone physique.

La correction permet de modifier le texte et les identités associées (ajout, retrait ou suppression de tous les liens). Le sélecteur « Éléments associés » affiche les liens actuels et conserve leurs rôles ; jusqu’à vingt identités existantes peuvent être associées, sans doublon. La correction conserve la nature, la date du souvenir, sa validité et sa source d’origine. La version remplacée est effacée. La déclaration exacte du nouveau texte est enregistrée séparément comme source de la correction. Les textes vides ou dépassant la limite de stockage sont refusés.

La version attendue empêche d’écraser une correction concurrente. En cas de conflit, le brouillon reste affiché et copiable ; Annuler relit la version actuelle. Après une réponse réseau perdue, le texte est figé et la reprise utilise exactement la même requête et la même clé, sans dupliquer l’historique. Une session expirée efface le brouillon et une réponse tardive ne peut le réafficher.

L’enregistrement conserve la page consultée, réapplique les filtres et rafraîchit les copies déjà chargées dans l’explorateur. Si une recherche textuelle ne correspond plus au texte corrigé, le souvenir disparaît normalement de cette sélection.

`POST /graph/api/write/memory/revise` accepte `request_key`, `id`, `expected_version`, `text` et facultativement `entities` (liste de remplacement complète ; absente, elle conserve les liens ; vide, elle les retire tous). Cette route réutilise les droits d’écriture, l’opt-in, la protection d’origine et les corrections atomiques existants. Elle n’accepte aucun champ de date, de statut ou de source fourni par le navigateur. Les identifiants des liens sont obligatoires et leur propriétaire, nom et type sont vérifiés dans la transaction de correction. Aucun changement de schéma ou de catalogue MCP n’est nécessaire.

Validation : tests Go de droits, origine, propriétaire, champs interdits, conservation des informations, historique, conflits et reprises identiques ; recette de la vraie API sur base fictive à 1440, 375 et 320 px, avec correction en place, annulation, source/historique, retour au graphe, conflit, réponse perdue, filtre textuel, fait sans date et expiration de session. Le script `scripts/test-journal-edit-browser.cjs` utilise les mêmes paramètres de recette que le script de consultation. Les serveurs de recette sont arrêtés après validation.

## Ajout depuis le Journal

Une session autorisée à écrire dispose de « Ajouter un souvenir ». Le calendrier s’ouvre sur le mois courant avec aujourd’hui sélectionné, selon le jour civil en Europe/Paris. Le fil conserve tous les souvenirs datés. Choisir explicitement un autre jour, même vide, puis ouvrir le formulaire préremplit la date avec ce jour. Sinon le formulaire propose aujourd’hui, même si le dernier ajout était antidaté. Une recherche textuelle ne perd pas le jour choisi. La valeur par défaut est recalculée à l’ouverture du formulaire, notamment après minuit.

Le champ « Date du souvenir » utilise le sélecteur natif `date`. « Date imprécise » propose un mois (`month`, ou saisie ISO si le navigateur ne le prend pas en charge) ou une année entière. Passer à une précision plus fine laisse le complément à choisir : aucun premier jour du mois n’est inventé. Les faits et décisions disposent de « Sans date », qui désactive le champ ; décocher cette option restaure la valeur précédente. Un événement demande toujours une date, éventuellement partielle. Le texte et la nature restent modifiables et les anciennes données ne sont pas redatées.

Les personnes, lieux et autres identités sont facultatifs. Des sélecteurs réutilisent la recherche d’identités existante et permettent jusqu’à vingt associations, uniquement avec des identifiants vérifiés. Une recherche saisie mais non sélectionnée doit être choisie ou effacée ; les doublons sont refusés. Les filtres du Journal ne créent pas implicitement de lien avec une personne. La période de validité et une source distincte sont disponibles à la demande ; sans source distincte, le texte exact saisi, avant nettoyage du récit, sert de source.

Enregistrer ouvre la date réellement enregistrée (ou « Sans date »), actualise les compteurs et les fiches déjà chargées dans le graphe. Les filtres de recherche sont effacés pour afficher cette date. Lorsque des filtres sont actifs, le formulaire l’annonce avant l’ajout et la confirmation le rappelle. Annuler conserve la sélection de lecture et demande confirmation si du texte a été saisi. Sur mobile, le texte occupe l’espace entre la date en haut et les actions en bas. Toucher la date ouvre son champ. « Détails » affiche aussi la nature, les personnes, les tags et les autres champs. « Texte » revient au brouillon.

Dans les formulaires de création et de modification, une recherche unique permet d’associer jusqu’à 20 identités. Chaque sélection possède une seule commande de retrait et les identités déjà choisies sont exclues des suggestions. Une recherche encore saisie doit être sélectionnée ou effacée avant l’enregistrement. Sur mobile, les suggestions défilent et le formulaire rend le premier résultat visible dans la zone disponible au-dessus du clavier.

Les flèches haut/bas parcourent les résultats en gardant le focus dans la recherche ; Entrée ajoute le résultat actif sans enregistrer le formulaire. Échap efface la recherche et ferme les suggestions, et Tab conserve la navigation normale du formulaire. La recette `scripts/test-journal-picker-browser.cjs` couvre ces interactions, l’effacement de la validation après sélection et l’espacement des boutons dans les deux formulaires.

Les champs métier sont partagés avec l’ajout depuis une fiche et les réponses d’écriture avec la correction du Journal. L’API existante `POST /graph/api/write/memory` accepte désormais zéro identité, tout en conservant la limite de vingt associations, les identifiants vérifiés, la propriété des objets, les droits d’écriture, l’opt-in et la protection d’origine. Aucun nouvel endpoint, schéma ou outil MCP n’est ajouté. Une réponse perdue fige la tentative et conserve la même clé jusqu’à confirmation, sans doublon. Annuler et naviguer restent bloqués pendant un résultat incertain ; une expiration de session efface le brouillon et annule les recherches en cours.

Validation : tests Go sur les trois natures sans identité, permissions et origine, reprise identique, source, date, propriétaire et refus d’une identité inventée ou étrangère ; mois du calendrier indépendant du corpus, mois vide, curseurs et validation du paramètre. Recette `scripts/test-journal-create-browser.cjs` dans Chromium et WebKit à 1440, 375 et 320 px : aujourd’hui en heure de Paris près de minuit et avec un navigateur dans un autre fuseau, calendrier courant sans souvenir, jour choisi, datepicker natif, journée vide, annulation, date manquante/refusée, texte source exact, associations multiples, validité indépendante, cache du graphe, filtres, réponse perdue, dates partielles et sans date, session expirée et lecture seule. Le clavier iOS est simulé ; aucun iPhone physique n’est utilisé.

## Modèle de dates

Le champ existant `occurred_at` devient la **date du souvenir** pour les trois natures. Il reste obligatoire pour un événement et devient facultatif pour un fait ou une décision, indépendamment de `valid_from` et `valid_to`.

- `YYYY-MM-DD` : jour exact ; `YYYY-MM` et `YYYY` restent des précisions partielles.
- RFC3339 avec fuseau : regroupement au jour civil en Europe/Paris, y compris aux changements d’heure.
- Date absente : entrée sans date, même si une période de validité existe.
- Aucun rattachement depuis la création, la dernière correction, le début de validité ou une extraction automatique du texte.
- Le début connu d’un récit sur plusieurs jours est enregistré une fois ; sa durée complète reste dans le récit, comme auparavant.

L’ajout depuis la fiche propose cette date pour toutes les natures. Les créations et corrections MCP/batch, les sources, l’historique et les transferts réutilisent le même champ et la validation commune. Les intervalles techniques de validité des faits/décisions restent inchangés.

Le schéma physique reste **7** : le champ appartient déjà aux payloads JSON. Aucun backfill ni modification des données existantes n’est nécessaire. Une ancienne version du serveur ne sait pas réviser un fait ou une décision ayant désormais `occurred_at` : conserver cette limitation en tête pour un éventuel retour arrière après de nouvelles écritures.

## API et coûts

`GET /graph/api/journal` nécessite la session web habituelle et prend `q`, `entity_id`, `tag`, `kind`, `content`, `from`, `to`, `period`, `focus`, `calendar_month`, `cursor`, `limit` (1–50, défaut 30). `period` vaut un mois `YYYY-MM`, une année `YYYY` pour les souvenirs de précision annuelle, `undated`, ou reste absent pour tous les souvenirs datés. `focus` vaut un jour du mois sélectionné, ou ce mois lui-même pour rejoindre ses souvenirs sans jour précis, et déplace le début de page sans filtrer les jours voisins. Le paramètre facultatif `calendar_month` (`YYYY-MM`) choisit uniquement les marqueurs du calendrier, sans restreindre les résultats : il permet de présenter le mois courant même si les souvenirs les plus récents sont plus anciens ou futurs. Sans ce paramètre, le comportement de sélection du calendrier reste celui de 0.26.1. Les curseurs restent liés à cette sélection de calendrier.

Une transaction de lecture isole le propriétaire, filtre les candidats par personne/nature/texte, puis lit seulement leurs identifiants et dates pour calculer les résumés. Cette passe est proportionnelle au corpus correspondant aux filtres ; elle n’est pas limitée silencieusement aux premières pages. Le service garde son délai de cinq secondes. Seule la page affichée est ensuite hydratée, avec les noms canoniques actuels et un budget de 64 Ko pour les souvenirs. Les marqueurs retournés se limitent au mois du calendrier. Les curseurs sont liés au propriétaire, aux filtres, au positionnement et à la taille de page, avec des clés stables plutôt que des offsets.

Les recherches en cours sont annulées au changement de filtre, à la sortie et à la déconnexion. Une réponse tardive ne peut réafficher les résultats précédents. La déconnexion vide également les données privées du Journal. Aucun stockage local du contenu des souvenirs n’est ajouté.

## Recette

Les tests Go couvrent les dates et précisions, le passage de minuit à Paris et l’heure d’été/hiver, la séparation occurrence/validité, les corrections avec historique, les noms canoniques, les filtres combinés, l’isolation des comptes, la pagination et les sauts de jour, les requêtes invalides et l’authentification de l’API.

`web-tests/e2e/journal.spec.cjs` exerce la vraie API locale sur une base entièrement fictive : regroupement par date selon la précision, recherche par débuts de mots sans accents, pagination sans doublon, tags partagés par l’URL, filtres de nature, souvenirs sans date, calendrier, puis création avec identité liée, correction et suppression. Voir [tests de l’interface](web-tests.md) pour son lancement (`npm run test:web:e2e`).

