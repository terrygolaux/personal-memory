# Dates historiques

À partir de la version 0.19.1, les attributs de type `date`, les dates des souvenirs et les périodes de validité acceptent les années 0001 à 2200 incluses. La précision fournie est conservée : `YYYY`, `YYYY-MM`, `YYYY-MM-DD` ou RFC3339 avec fuseau. L'année zéro, les dates impossibles, les dates relatives et les intervalles saisis comme une seule date restent refusés.

Les valeurs d'attribut restent les chaînes d'origine ; `date` ajoute une validation calendaire. Les bornes des périodes sont normalisées en UTC à partir du fuseau Europe/Paris, dont les décalages historiques peuvent inclure des secondes. Une naissance au 16 octobre 1893 reste ainsi `1893-10-16` dans `birth_date`. Aucune migration du schéma SQLite n'est nécessaire.

Le contournement `historical_birth_date` peut être remplacé par `birth_date` au moyen de `migrate_assertion_type` dans un lot `plan_graph_changes` / `apply_graph_changes`. La migration conserve l'identifiant, la valeur, le sujet, la date de création et la source de chaque assertion ; elle ajoute une version et conserve les précédentes. La définition du contournement peut ensuite être retirée des types actifs dans le même lot, sans purge de son historique. Il faut relire les dépendances et versions courantes avant de préparer le lot, puis vérifier l'absence de valeurs restantes et les sources après application.

Les régressions couvrent les bornes 0001/2200, les années bissextiles, les précisions partielles, les périodes HTTP anciennes, l'affichage dans l'arbre familial et une migration SQLite avec préservation de la preuve d'origine.
