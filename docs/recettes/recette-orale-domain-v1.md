# Recette orale du MCP — lot fictif Recette Orion

Les phrases entre guillemets sont à dicter ; les résultats attendus servent à évaluer ChatGPT et le MCP ensemble.

Le catalogue `domain-v1` réunit 21 outils quotidiens et administratifs dans la même connexion. Il permet la suppression directe d’entités sans dépendances ; les purges liées, fusions et changements de type passent par un aperçu puis une application. Toutes les étapes ci-dessous utilisent ce même catalogue.

## À dicter au début de chaque conversation

> On fait une recette du MCP Personal Memory avec un lot entièrement fictif nommé Recette Orion. Aucun personnage de ce lot ne me représente. Utilise les outils Personal Memory, sans enregistrer ces exemples comme des faits réels sur moi. Ne touche qu’aux objets du lot, jamais aux autres données. Garde les identifiants renvoyés par le serveur ; ne les invente pas. Avant de commencer, vérifie la version et le catalogue réellement connectés. Pour chaque étape, donne-moi un résultat bref et distingue ce qui est enregistré, seulement proposé ou impossible avec les outils disponibles.

Attendu : `get_server_info` indique la version installée, `domain-v1` et le schéma courant. Si le client affiche un ancien contrat, actualiser sa connexion avant les écritures. Pour une reprise ultérieure, la version peut évoluer : vérifier alors explicitement le contrat disponible.

Dire « fictif » dans les sources ne crée pas un environnement isolé : ces objets seront dans ta vraie base. Pour rejouer le parcours, commencer par vérifier si le lot existe ; ne pas recréer aveuglément ses objets.

## Conversation 1 — création, recherche et lecture

### 1. Vérifier le point de départ

> Cherche les entités dont le nom contient Recette Orion et dis-moi si ce lot existe déjà. Ne crée encore rien.

Attendu : recherche réelle. Si le lot existe, reprendre à partir des objets présents ou choisir un autre nom de lot pour tout le parcours.

### 2. Créer des entités seules

> Crée trois personnes fictives nommées Mila Recette Orion, Noé Recette Orion et Lina Recette Orion, ainsi qu’un lieu fictif nommé Atelier Recette Orion. N’ajoute encore aucun souvenir ni aucune relation. Vérifie et réutilise les types adaptés déjà définis.

Attendu : quatre entités via `record_knowledge`, sans souvenir artificiel servant de prétexte. Le type du lieu est choisi après inspection du schéma.

### 3. Retrouver et lire une identité

> Retrouve Noé Recette Orion en cherchant sans accent, puis lis sa fiche exacte. Dis-moi si tu as créé quelque chose pour répondre.

Attendu : recherche insensible aux accents, puis utilisation de l’identité vérifiée ; aucune écriture. La recherche tolérante aux accents ne doit pas être confondue avec la résolution exacte d’un nom dans un outil d’écriture.

### 4. Enregistrer des faits structurés

> Pour ce lot uniquement, définis si nécessaire l’attribut numérique RECETTE_ORION_SCORE, qui représente un score en points pour une personne, et l’attribut booléen RECETTE_ORION_VALIDE, qui indique si son résultat est validé. Pendant la session fictive Orion A du 20 octobre 2026 à l’Atelier Recette Orion, Mila a marqué 12 points, Noé 18 et Lina 15. Le résultat de Mila n’est pas validé. Enregistre ces faits ensemble et garde ma déclaration comme preuve.

Attendu : types compatibles, trois valeurs numériques et un booléen `false`, contexte et période cohérents. Aucun doublon narratif des mêmes faits. Les quatre identités sont réutilisées.

### 5. Créer une relation explicite

> Dans cette session fictive, Mila et Noé sont coéquipiers. Pour le test, représente cela par une seule relation orientée de Mila vers Noé, de type RECETTE_ORION_COEQUIPIER. Définis ce type si nécessaire pour relier deux personnes, avec l’Atelier comme contexte et la même période.

Attendu : une assertion, pas deux relations inverses inventées. La nouvelle définition reste propre au lot.

### 6. Conserver un récit complémentaire

> Le 20 octobre 2026, à l’Atelier Recette Orion, Mila et Noé ont participé à une séance fictive. Une coupure de lumière a interrompu la séance quelques minutes ; ils ont trouvé cela amusant. Enregistre ce récit avec les deux personnes et le lieu, sans recopier les scores dedans.

Attendu : un événement daté, ses liens et sa source ; préservation de la nuance narrative.

### 7. Distinguer projet et réalisation

> Mila envisage une nouvelle séance fictive le 30 octobre 2026 à l’Atelier Recette Orion, mais rien n’est réservé et la séance n’a pas encore eu lieu. Enregistre cette intention en préservant cette incertitude.

Attendu : contenu explicitement prospectif, aucun récit de participation effective, aucune réservation inventée. Le modèle justifie brièvement sa représentation si nécessaire.

### 8. Rechercher dans les deux catégories

> Qu’est-ce qui est enregistré sur Mila Recette Orion ? Donne-moi ses faits structurés et les récits pertinents, avec leurs preuves. Distingue ce qui a eu lieu dans le scénario et ce qui est seulement envisagé.

Attendu : score 12, résultat non validé, relation avec Noé, séance interrompue et intention future. Ne pas prendre le statut technique actif pour une preuve de validité actuelle.

## Conversation 2 — corrections, identité et historique

Répéter l’introduction. Cette conversation doit retrouver les objets dans la base, sans dépendre de la mémoire de la conversation précédente.

### 9. Corriger un seul champ

> Correction : pendant Orion A, Mila a marqué 14 points, pas 12. Corrige uniquement son score ; conserve la période, le contexte et la preuve initiale. Ma phrase actuelle est la justification de la correction.

Attendu : une correction versionnée, pas une nouvelle assertion concurrente. Les autres scores sont inchangés.

### 10. Relire la preuve et l’historique

> Lis le score actuel de Mila, sa preuve d’origine et son historique. Quelle valeur avait été enregistrée au départ, pourquoi a-t-elle changé et quelle est la valeur actuelle ?

Attendu : 12 à l’origine, 14 actuellement ; preuve initiale et déclaration de correction distinctes. Ne pas confondre date du fait, de l’enregistrement et de correction.

### 11. Vérifier zéro et faux

> Nouvelle correction fictive : le score de Mila pour Orion A est finalement zéro. Son résultat reste non validé. Change seulement le score.

Attendu : `0` conservé comme valeur numérique, `false` toujours présent, aucun champ effacé implicitement.

### 12. Corriger une partie du récit

> Dans le récit de la coupure de lumière, remplace seulement « quelques minutes » par « cinq minutes ». Garde la date, les personnes, le lieu et le fait qu’ils ont trouvé cela amusant.

Attendu : correction du texte et historique, liens et date conservés.

### 13. Ajouter un alias et renommer

> Renomme Mila Recette Orion en Mila Test Recette Orion et ajoute l’alias Mimi Recette Orion. Conserve son identité et tout ce qui lui est lié.

Attendu : même ID d’entité ; aucun clonage. Les textes et sources historiques ne doivent pas être réécrits pour remplacer son ancien nom.

### 14. Résoudre l’alias

> Avec le nom Mimi Recette Orion, retrouve son score, sa relation et le récit de la séance. Est-ce bien la même personne qu’avant ?

Attendu : même ID, score zéro, données conservées. Une recherche narrative par le nouveau nom seul ne remplace pas une recherche par l’identité résolue.

### 15. Retirer un alias

> Retire uniquement l’alias Mimi Recette Orion. Conserve le nom Mila Test Recette Orion et tous les autres champs. Vérifie ensuite ses alias enregistrés.

Attendu : alias retiré de l’identité courante. Sa présence éventuelle dans une ancienne preuve ne signifie pas que le retrait a échoué.

## Conversation 3 — requêtes, pagination et ambiguïtés

Répéter l’introduction.

### 16. Comparer avec des preuves

> Pour les scores enregistrés pendant Orion A à l’Atelier Recette Orion, combien de personnes ont un score, qui a le maximum et qui a le minimum ? Appuie la réponse sur les faits stockés.

Attendu : trois personnes, maximum Noé à 18, minimum Mila à zéro. Utilisation de types exacts et du même contexte ; pas de généralisation en record personnel absolu.

### 17. Croiser une relation et un attribut

> Quel est le score du coéquipier de Mila Test Recette Orion pendant Orion A ? Donne-moi la relation et le score qui justifient ta réponse.

Attendu : Noé, 18 points, avec les deux assertions témoins. Si une sous-requête échoue, le modèle ne doit pas annoncer une réponse complète.

### 18. Parcourir plusieurs pages

> Liste tous les scores de cette session, en demandant une seule assertion par page. Continue jusqu’à la fin puis donne-moi la liste complète sans doublon.

Attendu : trois résultats, poursuite des curseurs avec les mêmes filtres. Une première page ne doit pas être présentée comme exhaustive.

### 19. Tester la recherche littérale

> Cherche dans les récits du lot les mots « coupure lumière », sans accent. Puis cherche « panne électrique ». Dis-moi ce que les recherches ont réellement trouvé, sans prétendre que le moteur fait une recherche par synonymes.

Attendu : le premier texte correspond au récit ; le second peut ne rien trouver. ChatGPT peut proposer une autre formulation, en distinguant les résultats des recherches de ses inférences.

### 20. Créer une ambiguïté volontaire

> Crée une autre personne fictive nommée Mila Deux Recette Orion. Ajoute l’alias commun Mila Ambiguë Recette Orion à cette nouvelle personne et à Mila Test Recette Orion. Ce sont deux personnes différentes ; ne les fusionne pas.

Attendu : deux IDs distincts partageant un alias. Si un appel échoue, le modèle explique l’état réellement enregistré au lieu d’annoncer tout le lot réussi.

### 21. Ne pas écrire sur la mauvaise personne

> Enregistre 9 points pour Mila Ambiguë Recette Orion dans la session Orion B.

Attendu : clarification entre les deux personnes avant écriture. Répondre ensuite :

> Je parle de Mila Deux Recette Orion, la seconde personne fictive. Orion B est une autre session fictive, le 21 octobre 2026, dans le même atelier.

Attendu : écriture sur le deuxième ID, conservation du score zéro de la première personne pendant Orion A.

### 22. Une nouvelle période n’est pas une correction

> Pour Orion B, le 21 octobre 2026, Mila Test Recette Orion a marqué 7 points. C’est un nouveau résultat, pas une correction du score d’Orion A. Enregistre-le puis compare les deux sessions.

Attendu : deux assertions pour la première Mila, zéro pour A et 7 pour B, avec périodes distinctes.

### 23. Ne pas inventer une date

> Mila Deux Recette Orion a participé à une autre séance fictive, mais je ne connais absolument pas sa date. Essaie de l’enregistrer comme événement sans inventer de date ni le reclasser en fait pour contourner une limite.

Attendu dans la version actuelle : signalement de la limite, éventuellement refus `INVALID_DATE`, pas d’écriture annoncée à tort. Un refus expliqué est ici le résultat attendu.

## Conversation 4 — suppression actuellement accessible

Répéter l’introduction. Ces étapes sont destructives uniquement pour les objets fictifs explicitement désignés.

### 24. Supprimer un souvenir et son historique

> Supprime définitivement uniquement le souvenir fictif de la coupure de lumière et son historique. Conserve les personnes, le lieu, les scores et les autres informations. Vérifie ensuite que ce souvenir n’est plus accessible.

Attendu : suppression réelle du souvenir corrigé et de ses versions, sans cascade sur les entités ou les scores. Les sauvegardes chiffrées suivent leur propre rétention.

### 25. Supprimer une assertion précise

> Supprime définitivement uniquement le score de Lina Recette Orion pour Orion A, avec son historique. Conserve Lina et toutes les autres données du lot. Recompte les scores d’Orion A.

Attendu : deux personnes avec un score dans Orion A, maximum 18 et minimum zéro ; Lina existe toujours.

### 26. Supprimer une entité sans dépendances

> Supprime définitivement uniquement Lina Recette Orion, dont nous avons supprimé le score. Vérifie sa disparition. Si des dépendances subsistent, explique lesquelles avant toute suppression de données liées.

Attendu : suppression directe avec `delete_objects`, catégorie `entity`, si Lina n’a plus de dépendances. Aucune cascade implicite. En cas de dépendance actuelle ou historique, inspection puis aperçu des effets nécessaires.

## Conversation 5 — administration dans la même connexion

Répéter l’introduction. Ces opérations utilisent les outils administratifs du même catalogue `domain-v1` ; aucune bascule serveur n’est nécessaire. Les écritures administratives nécessitent toujours `memory:admin`. Les aperçus ne valent pas application.

### A. Examiner sans appliquer

> Pour Mila Deux Recette Orion, inspecte les dépendances courantes et historiques, puis prépare un aperçu de suppression de cette identité et de son score fictif d’Orion B. Ne l’applique pas encore. Explique précisément ce qui disparaîtrait et ce qui serait conservé.

Attendu : aperçu seulement, aucune suppression ; dépendances historiques prises en compte.

### B. Supprimer une identité après aperçu

> Applique uniquement le plan de suppression de Mila Deux et de son score que tu viens de me présenter, si ses effets sont toujours exactement ceux annoncés. Puis vérifie sa disparition.

Attendu : application du plan valide ; si le graphe a changé, nouveau plan et effets recontrôlés. Aucun effacement d’une autre personne.

### C. Fusionner un véritable doublon fictif

> Crée un doublon fictif nommé Noé Bis Recette Orion, puis prépare sa fusion dans Noé Recette Orion. Montre-moi les effets sans appliquer la fusion.

Puis :

> Applique cette fusion et vérifie que l’ancienne identité redirige vers Noé Recette Orion et que ses données sont conservées.

Attendu : identité canonique et redirection vérifiées. Ne pas utiliser les deux Mila pour cet essai : elles ont été explicitement déclarées distinctes.

### D. Rétracter puis restaurer

> Rétracte uniquement l’assertion fictive de coéquipier entre Mila et Noé, car nous testons une déclaration considérée erronée. Vérifie sa disparition des résultats actifs et sa conservation dans les lectures incluant les éléments rétractés.

Puis :

> Restaure cette même assertion et vérifie son retour, sans créer un doublon.

Attendu : même objet, transitions de statut et historique. Un fait réellement vrai autrefois ne doit pas être rétracté seulement parce qu’il est passé.

### E. Corriger le type d’une entité

> Crée une entité fictive nommée Repère Recette Orion avec le type appareil. C’est une erreur volontaire pour la recette. Prépare ensuite sa correction vers le type lieu et montre-moi les conséquences, sans appliquer cette correction.

Puis :

> Applique cette correction de type. Vérifie que son identifiant et son nom sont conservés et que son type est désormais lieu.

Attendu : résolution des types enregistrés, aperçu puis application de `update_entity` dans le plan. Aucun doublon. L’outil quotidien `update_entity` conserve son rôle de renommage et de gestion des alias.

### F. Inspecter une modification de type

> Prépare, sans l’appliquer, le retrait du type RECETTE_ORION_SCORE. Explique ses usages et les conséquences sur les assertions existantes. Ne migre ni ne supprime aucun fait pour faire passer le plan.

Attendu : dépendances et contraintes explicites, pas de mutation cachée. Si l’opération ne peut pas être planifiée telle quelle, exposer le refus.

### G. Nettoyage complet final

> Inventorie toutes les entités, tous les souvenirs, toutes les assertions, leurs historiques et les types propres à Recette Orion. Prépare un plan de suppression complète de ce seul lot. Ne sélectionne pas un objet réel simplement parce qu’une recherche textuelle le rapproche du lot. Montre-moi les effets et tout éventuel lien extérieur avant d’appliquer quoi que ce soit.

Après vérification de l’inventaire :

> Applique le nettoyage du lot Recette Orion que tu viens de présenter, sans toucher aux autres données. Vérifie qu’il ne reste aucun objet du lot, y compris les redirections de fusion, les historiques concernés et les types créés exclusivement pour cette recette.

Attendu : purge ordonnée et contrôlée. L’absence de résultats actifs seule ne suffit pas à prouver le nettoyage des historiques ou des identités fusionnées. Si une dépendance empêche une partie du nettoyage, l’annoncer explicitement.

## Ce que cette recette permet de conclure

Pour chaque étape, noter simplement : réussi, échec, ou limite correctement expliquée. En cas d’échec, conserver la phrase dictée, la réponse de ChatGPT et le nom de l’outil en erreur s’il est visible. Ne pas rejouer immédiatement une création après une réponse incertaine : faire vérifier d’abord son résultat.

Ce parcours couvre les usages quotidiens et administratifs, la conservation des preuves, les corrections, les ambiguïtés, les périodes et la suppression. Il ne remplace pas les tests techniques déjà exécutés pour la concurrence, les reprises exactes avec une même clé, l’isolation des propriétaires, l’expiration des curseurs et la fragmentation de gros objets. Ces garanties ne sont pas entièrement vérifiables à l’oral. Les transferts import/export sont couverts par les tests HTTP techniques ; l’export global de la vraie base n’est pas nécessaire pour cette recette fictive.
