'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { validChoice, nextChoice, resolveTheme } = require('./assets.cjs')('theme.js');

test('le bouton parcourt automatique, clair puis sombre', () => {
  assert.deepEqual(['auto', 'light', 'dark'].map(nextChoice), ['light', 'dark', 'auto']);
});

test('seul le mode automatique suit le système', () => {
  assert.equal(resolveTheme('auto', true), 'dark');
  assert.equal(resolveTheme('auto', false), 'light');
  assert.equal(resolveTheme('light', true), 'light');
  assert.equal(resolveTheme('dark', false), 'dark');
});

test('un choix enregistré inconnu revient au mode automatique', () => {
  for (const value of [null, '', 'sepia']) assert.equal(validChoice(value), 'auto');
});
