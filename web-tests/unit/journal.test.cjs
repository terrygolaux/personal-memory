'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { dateLabel, calendarDays } = require('./assets.cjs')('journal.js');

test('dateLabel respecte la précision de la date', () => {
  assert.equal(dateLabel('2026-11-14'), '14 novembre 2026');
  assert.equal(dateLabel('2026-11'), 'Novembre 2026 — jour non précisé');
  assert.equal(dateLabel('2026'), '2026 — mois non précisé');
  assert.equal(dateLabel(''), 'Sans date');
  assert.equal(dateLabel('0001-01-01'), '1 janvier 1');
});

test('calendarDays commence la semaine le lundi', () => {
  assert.deepEqual(calendarDays('2026-06'), { offset: 0, count: 30 }); // 1er juin 2026 : lundi
  assert.deepEqual(calendarDays('2026-02'), { offset: 6, count: 28 }); // dimanche
  assert.deepEqual(calendarDays('2024-02'), { offset: 3, count: 29 }); // bissextile, jeudi
});
