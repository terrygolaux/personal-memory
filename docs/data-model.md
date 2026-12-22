# Modèle de données

Personal Memory stocke le journal et le graphe dans une même base SQLite. Les deux s’appuient sur `entities`, la table des identités comme les personnes, les lieux et les organisations. Le diagramme présente les principales tables du schéma de graphe en version 10.

```mermaid
erDiagram
    memories          ||--o{ memory_entities  : "mentionne via"
    entities          ||--o{ memory_entities  : "est mentionnée via"
    memories          ||--o{ revisions        : "a pour versions"
    entities          ||--o{ entity_aliases   : "a pour alias"
    entities          ||--o{ graph_assertions : "est le sujet"
    entities          |o--o{ graph_assertions : "est la cible"
    entities          |o--o{ graph_assertions : "sert de contexte"
    graph_types       ||--o{ graph_assertions : "définit le type"
    graph_assertions  ||--o{ graph_revisions  : "a pour versions"
```

## Journal et graphe

- **Journal.** `memories` contient les événements, les faits rédigés et les décisions. Un souvenir peut mentionner plusieurs entités, et une entité peut figurer dans plusieurs souvenirs. `memory_entities` porte ces liens et le rôle de chaque entité. [Schéma du journal](../internal/memory/sqlite.go)
- **Graphe.** `graph_assertions` contient les relations et les attributs. Une relation relie un sujet à une autre entité, comme « Léa est parent de Noé ». Un attribut associe le sujet à une valeur dans le JSON de l’assertion, comme une date de naissance. Le contexte est facultatif. `graph_types` définit les types du graphe, et une assertion peut exister indépendamment d’un souvenir. [Schéma du graphe](../internal/memory/sqlite_graph.go)

Les clés étrangères du diagramme incluent `owner` pour rattacher chaque lien au bon propriétaire. L’assertion référence son type par `owner`, `kind` et `type_name`, qui correspondent à `owner`, `category` et `name` dans `graph_types`.

## Historique et partage

- `revisions` et `graph_revisions` conservent les versions des souvenirs et des assertions. `admin_revisions` conserve celles des entités et des types. [Schéma administratif](../internal/memory/sqlite_admin.go)
- `graph_audit` journalise les opérations sur les objets.
- `graph_shares` stocke les réglages des vues partagées et l’empreinte de leur jeton. [Schéma des partages](../internal/memory/sqlite_shares.go)
