'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const family = require('./assets.cjs')('family-model.js');

// Famille fictive : Bernard + Claire → Alice (+ Gaston) ; Alice + David → Emma.
const people = new Map(['alice', 'bernard', 'claire', 'david', 'emma', 'gaston'].map(id => [id, { id, name: id[0].toUpperCase() + id.slice(1), kind: 'person' }]));
const relation = (type, subject, object, extra = {}) => ({ id: `${type}:${subject}:${object}`, kind: 'relation', type, subject_id: subject, object_id: object, status: 'active', ...extra });
const attribute = (type, subject, value) => ({ id: `${type}:${subject}`, kind: 'attribute', type, subject_id: subject, value, status: 'active' });
const assertions = [
  relation('EST_PARENT_DE', 'bernard', 'alice'), relation('EST_PARENT_DE', 'claire', 'alice'),
  relation('EST_PARENT_DE', 'alice', 'emma'), relation('EST_PARENT_DE', 'david', 'emma'),
  relation('EST_MARIE_AVEC', 'alice', 'david', { valid_from: '1985' }),
  relation('EST_FRERE_OU_SOEUR_DE', 'alice', 'gaston'),
  attribute('sex', 'alice', 'female'), attribute('birth_date', 'alice', '1960-04-12'),
  attribute('death_date', 'bernard', '2010-09'), attribute('birth_name', 'claire', 'Durand'),
];
const ids = model => model.nodes.map(node => node.id).sort();
const kinds = model => model.edges.map(edge => edge.kind).sort();

test('par défaut, l’arbre montre la racine et ses ascendants', () => {
  const model = family.familyModel('alice', people, assertions);
  assert.deepEqual(ids(model), ['alice', 'bernard', 'claire']);
  assert.deepEqual(kinds(model), ['parent', 'parent']);
  const level = id => model.nodes.find(node => node.id === id).level;
  assert.equal(level('alice'), 0);
  assert.equal(level('bernard'), -1);
});

test('le mode proches ajoute conjoint, fratrie et enfants', () => {
  const model = family.familyModel('alice', people, assertions, { mode: 'relatives' });
  assert.deepEqual(ids(model), ['alice', 'bernard', 'claire', 'david', 'emma', 'gaston']);
  assert.ok(kinds(model).includes('marriage'));
  assert.ok(kinds(model).includes('sibling'));
  assert.equal(model.nodes.find(node => node.id === 'emma').level, 1);
});

test('chaque filtre peut être choisi indépendamment', () => {
  // Les enfants restent rattachés à leur autre parent.
  const model = family.familyModel('alice', people, assertions, { filters: { children: true } });
  assert.deepEqual(ids(model), ['alice', 'david', 'emma']);
  assert.deepEqual(ids(family.familyModel('alice', people, assertions, { filters: { siblings: true } })), ['alice', 'gaston']);
  assert.equal(family.familyFilterLabel(family.familyFilters({ filters: {} })), 'Point de départ uniquement');
  assert.equal(family.familyFilterLabel(family.familyFilters({ filters: { ancestors: true, children: true } })), 'Ascendants · Enfants');
});

test('une union terminée est masquée, sauf si toutes les unions sont demandées', () => {
  const ended = assertions.map(a => a.type === 'EST_MARIE_AVEC' ? { ...a, valid_to: '1990' } : a);
  assert.equal(family.familyModel('alice', people, ended, { mode: 'relatives' }).edges.some(e => e.kind === 'marriage'), false);
  assert.equal(family.familyModel('alice', people, ended, { mode: 'relatives', allUnions: true }).edges.some(e => e.kind === 'marriage'), true);
});

test('un divorce postérieur clôt l’union', () => {
  const divorced = [...assertions, relation('EST_DIVORCE_DE', 'alice', 'david', { valid_from: '2000' })];
  assert.equal(family.familyModel('alice', people, divorced, { mode: 'relatives' }).edges.some(e => e.kind === 'marriage'), false);
});

test('les cartes ne se chevauchent pas', () => {
  const model = family.familyModel('alice', people, assertions, { mode: 'relatives' });
  for (const a of model.nodes) for (const b of model.nodes) {
    if (a === b || a.level !== b.level) continue;
    assert.ok(Math.abs(a.x - b.x) >= family.familyCardWidth, `${a.id} / ${b.id}`);
  }
});

test('le mode compact réduit la hauteur des cartes', () => {
  const standard = family.familyModel('alice', people, assertions);
  const compact = family.familyModel('alice', people, assertions, { cardFields: { density: 'compact' } });
  assert.ok(compact.height < standard.height);
});

test('les relations vers des personnes absentes sont ignorées', () => {
  const partial = new Map([...people].filter(([id]) => id !== 'claire'));
  assert.deepEqual(ids(family.familyModel('alice', partial, assertions)), ['alice', 'bernard']);
});

test('la biographie formate les dates selon leur précision', () => {
  const alice = family.familyBiography('alice', assertions, people.get('alice'));
  assert.equal(alice.sex, 'female');
  assert.equal(alice.sexLabel, 'Féminin');
  assert.deepEqual(alice.dates, [{ kind: 'birth', value: '12 avril 1960' }]);
  const bernard = family.familyBiography('bernard', assertions, people.get('bernard'));
  assert.deepEqual(bernard.dates.map(d => d.kind), ['death']);
  assert.match(bernard.dates[0].value, /septembre 2010/);
});
