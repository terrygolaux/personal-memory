'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const url = require('./assets.cjs')('graph-url.js');

const id = n => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;

test('une URL vide donne une exploration par défaut sans erreur', () => {
  const view = url.read('');
  assert.equal(view.root, '');
  assert.equal(view.view, 'graph');
  assert.deepEqual(view.issues, []);
  assert.equal(view.blocked, false);
  assert.equal(url.write(view), '?section=explorer');
});

test('l’adresse de l’explorateur vide se relit sans erreur', () => {
  const view = url.read('?section=explorer');
  assert.equal(view.root, '');
  assert.deepEqual(view.issues, []);
  assert.equal(view.blocked, false);
  assert.deepEqual(view, url.read(''));
});

test('la racine sélectionne et développe la même identité par défaut', () => {
  const view = url.read(`?v=1&root=${id(1)}`);
  assert.equal(view.selected, id(1));
  assert.deepEqual(view.expanded, [id(1)]);
  assert.equal(url.write(view), `?v=1&root=${id(1)}`);
});

test('une vue complète survit à un aller-retour lecture/écriture', () => {
  const search = `?v=1&root=${id(1)}&selected=${id(2)}&view=list&detail=1&expand=${id(1)}&expand=${id(2)}`
    + `&hide=${id(3)}&kind=person&exclude-relation=UTILISE&shared=0&direction=out`
    + `&p.TRAVAILLE_AVEC.anciennete.gte=5&shown.TRAVAILLE_AVEC=anciennete,equipe&from=2020&to=2024&unknown=0`
    + `&tree-root=${id(1)}&family=ancestors&family=children&tree-generations=3&tree-density=compact`;
  const view = url.read(search);
  assert.deepEqual(view.issues, []);
  assert.equal(view.selected, id(2));
  assert.equal(view.view, 'list');
  assert.equal(view.openDetail, true);
  assert.deepEqual(view.filters.kinds, ['person']);
  assert.deepEqual(view.filters.hiddenRelations, ['UTILISE']);
  assert.equal(view.filters.shared, false);
  assert.equal(view.filters.direction, 'out');
  assert.deepEqual(view.filters.properties, [{ type: 'TRAVAILLE_AVEC', name: 'anciennete', op: 'gte', value: '5' }]);
  assert.deepEqual(view.filters.edgeProperties.TRAVAILLE_AVEC, ['anciennete', 'equipe']);
  assert.deepEqual(view.temporal, { from: '2020', to: '2024', unknown: false });
  assert.deepEqual(view.family.filters, { ancestors: true, partners: false, siblings: false, children: true });
  assert.equal(view.family.generations, 3);
  assert.deepEqual(url.read(url.write(view)), view, 'l’écriture est stable et relisible');
});

test('les paramètres sont triés : deux ordres de saisie donnent le même lien', () => {
  const a = url.read(`?v=1&root=${id(1)}&kind=place&kind=person`);
  const b = url.read(`?kind=person&root=${id(1)}&v=1&kind=place`);
  assert.equal(url.write(a), url.write(b));
});

test('une version inconnue bloque la vue', () => {
  const view = url.read('?v=2');
  assert.equal(view.blocked, true);
  assert.deepEqual(view.issues, ['Version de lien non prise en charge.']);
});

test('les valeurs invalides sont signalées et ignorées', () => {
  const view = url.read(`?v=1&root=pas-un-uuid&view=carte&layout=spirale`);
  assert.equal(view.root, '');
  assert.equal(view.view, 'graph');
  assert.equal(view.graphScope, 'all');
  assert.deepEqual(view.issues, ['Point de départ incorrect.', 'Mode d’affichage incorrect.', 'Disposition du graphe incorrecte.']);
  assert.equal(view.blocked, false, 'une erreur de présentation ne bloque pas les filtres');
});

test('un filtre invalide bloque la vue pour ne pas afficher un graphe trompeur', () => {
  for (const search of [`?v=1&root=${id(1)}&direction=haut`, `?v=1&root=${id(1)}&p.TRAVAILLE_AVEC.anciennete.like=5`, `?v=1&root=${id(1)}&shared=peut-etre`, `?v=1&root=${id(1)}&kind=person&kind=person&kind=1x`]) {
    assert.equal(url.read(search).blocked, true, search);
  }
});

test('un paramètre unique répété est refusé', () => {
  assert.match(url.read(`?v=1&root=${id(1)}&root=${id(2)}`).issues.join(), /Paramètre répété : root/);
});

test('au plus quatre comparaisons par type de relation', () => {
  const ops = ['eq', 'ne', 'lt', 'lte', 'gt'].map(op => `p.TRAVAILLE_AVEC.anciennete.${op}=1`).join('&');
  const view = url.read(`?v=1&root=${id(1)}&${ops}`);
  assert.equal(view.blocked, true);
});

test('une URL trop longue est refusée sans être analysée', () => {
  const view = url.read(`?v=1&root=${id(1)}&kind=${'a'.repeat(70000)}`);
  assert.equal(view.blocked, true);
  assert.equal(view.root, '');
});

test('la vue Arbre sans racine reste représentable', () => {
  assert.equal(url.write({ ...url.read(''), view: 'tree' }), '?view=tree');
});

test('uuid et relativeBranch valident les identifiants partagés', () => {
  assert.equal(url.uuid(id(1)), true);
  assert.equal(url.uuid('123'), false);
  assert.equal(url.relativeBranch(`children:${id(1)}`), true);
  assert.equal(url.relativeBranch(`cousins:${id(1)}`), false);
  assert.equal(url.relativeBranch(`children:${id(1)}:x`), false);
});
