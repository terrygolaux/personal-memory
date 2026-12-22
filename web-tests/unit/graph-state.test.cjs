'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { createState, invalidateAfterWrite } = require('./assets.cjs')('graph-state.js');
const { familyFilters } = require('./assets.cjs')('family-model.js');

const memory = (id, text = 'Texte fictif') => ({ id, text, version: 1 });
function populated() {
  const store = createState(familyFilters);
  const { state, family, v2, urlView } = store;
  state.profiles.set('alice', { memories: { items: [memory('m1'), memory('m2')] } });
  state.profiles.set('bob', { memories: [memory('m2')] });
  state.profiles.set('carla', { memories: { items: [] } });
  state.assertionIds.add('a1'); state.memoryIds.add('m1'); state.memoryIds.add('m2');
  state.root = 'alice'; state.selected = 'bob'; state.expanded.add('alice');
  family.profiles.set('alice', { memories: { items: [memory('m1')] } });
  urlView.profiles.set('alice', {}); urlView.ids.add('alice');
  v2.history.push({}); v2.neighborhoods.set('alice', {});
  return store;
}

test('chaque appel crée des états indépendants', () => {
  const a = createState(familyFilters), b = createState(familyFilters);
  a.state.profiles.set('x', {});
  assert.equal(b.state.profiles.size, 0);
  assert.notEqual(a.family.filters, b.family.filters);
});

test('une écriture du graphe vide tous les caches mais garde l’exploration', () => {
  const store = populated();
  const controller = new AbortController();
  store.searchFlow.controller = controller;
  const generation = store.state.generation;
  const result = invalidateAfterWrite(store);
  assert.equal(result.generation, generation + 1);
  assert.equal(store.state.profiles.size, 0);
  assert.equal(store.state.assertionIds.size, 0);
  assert.equal(store.family.profiles.size, 0);
  assert.equal(store.urlView.profiles.size, 0);
  assert.equal(store.v2.history.length, 0);
  assert.equal(store.v2.neighborhoods.size, 0);
  assert.equal(controller.signal.aborted, true, 'la recherche en cours est relancée');
  assert.equal(store.state.root, 'alice');
  assert.equal(store.state.selected, 'bob');
  assert.deepEqual([...store.state.expanded], ['alice']);
});

test('une correction de texte met à jour les copies sans vider les profils', () => {
  const store = populated();
  const controller = new AbortController();
  store.searchFlow.controller = controller;
  invalidateAfterWrite(store, { kind: 'memory-revised', record: { id: 'm1', text: 'Nouveau texte', version: 2, tags: ['famille'] } });
  assert.equal(store.state.profiles.size, 3);
  assert.equal(store.state.profiles.get('alice').memories.items[0].text, 'Nouveau texte');
  assert.deepEqual(store.state.profiles.get('alice').memories.items[0].tags, ['famille']);
  assert.equal(store.family.profiles.get('alice').memories.items[0].version, 2);
  assert.equal(store.urlView.profiles.size, 1);
  assert.equal(controller.signal.aborted, false, 'la recherche d’identités continue');
});

test('retirer tous les tags supprime le champ', () => {
  const store = populated();
  store.state.profiles.get('alice').memories.items[0].tags = ['ancien'];
  invalidateAfterWrite(store, { kind: 'memory-revised', record: { id: 'm1', text: 'x', version: 2, tags: [] } });
  assert.equal('tags' in store.state.profiles.get('alice').memories.items[0], false);
});

test('une création évince seulement les profils des identités liées', () => {
  const store = populated();
  const { affected } = invalidateAfterWrite(store, { kind: 'memory-created', record: { id: 'm9', entities: [{ id: 'carla' }] } });
  assert.deepEqual(affected, ['carla']);
  assert.deepEqual([...store.state.profiles.keys()].sort(), ['alice', 'bob']);
  assert.equal(store.state.assertionIds.size, 1);
});

test('une suppression évince les profils qui contenaient le souvenir', () => {
  const store = populated();
  const { affected } = invalidateAfterWrite(store, { kind: 'memory-deleted', record: { id: 'm2', entities: [] } });
  assert.deepEqual(affected.sort(), ['alice', 'bob']);
  assert.deepEqual([...store.state.profiles.keys()], ['carla']);
  assert.equal(store.state.memoryIds.has('m2'), false);
  assert.equal(store.state.memoryIds.has('m1'), true);
});

test('une écriture interrompt le chargement de l’arbre et change d’époque', () => {
  const store = populated();
  const controller = new AbortController();
  store.family.controller = controller; store.family.loading = true;
  const familyEpoch = store.family.epoch, urlEpoch = store.urlView.epoch;
  invalidateAfterWrite(store, { kind: 'memory-revised', record: { id: 'm1', text: 'x', version: 2 } });
  assert.equal(controller.signal.aborted, true);
  assert.equal(store.family.loading, false);
  assert.equal(store.family.epoch, familyEpoch + 1);
  assert.equal(store.urlView.epoch, urlEpoch + 1);
});
