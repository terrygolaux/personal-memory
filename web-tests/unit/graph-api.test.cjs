'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { createClient } = require('./assets.cjs')('graph-api.js');

function harness(respond) {
  const calls = []; let expired = 0;
  const client = createClient({
    fetch: async (url, options) => { calls.push({ url, options }); return respond(url, options); },
    expired: () => { expired++; },
    timeout: () => AbortSignal.timeout(1000),
  });
  return { client, calls, expired: () => expired };
}
const json = (status, body) => new Response(body === undefined ? '' : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

test('read construit l’URL sans paramètres vides', async () => {
  const { client, calls } = harness(() => json(200, { ok: true }));
  assert.deepEqual(await client.read('entities', { q: 'Alice', cursor: '', limit: 20, kind: null }), { ok: true });
  assert.equal(calls[0].url, '/graph/api/entities?q=Alice&limit=20');
  assert.equal(calls[0].options.cache, 'no-store');
  assert.equal(calls[0].options.credentials, 'same-origin');
});

test('read signale l’expiration de session', async () => {
  const h = harness(() => json(401, {}));
  await assert.rejects(h.client.read('entities'), /session a expiré/);
  assert.equal(h.expired(), 1);
});

test('read traduit les erreurs du Journal et de l’exploration', async () => {
  const journal = harness(() => json(400, { error: 'INVALID_CURSOR' }));
  await assert.rejects(journal.client.read('journal'), /Utilisez Actualiser/);
  const exploration = harness(() => json(400, { error: 'UNKNOWN_PROPERTY' }));
  await assert.rejects(exploration.client.read('exploration'), /propriété du filtre n’existe pas/);
});

test('read marque une identité disparue', async () => {
  const { client } = harness(() => json(404, {}));
  await assert.rejects(client.read('entities/x'), error => error.missing === true);
});

test('read signale une indisponibilité générique', async () => {
  const { client } = harness(() => json(503, {}));
  await assert.rejects(client.read('entities'), /momentanément indisponible/);
});

test('write envoie du JSON en POST et retourne la réponse', async () => {
  const { client, calls } = harness(() => json(200, { id: 'x' }));
  assert.deepEqual(await client.write('memory', { text: 'fictif' }), { id: 'x' });
  assert.equal(calls[0].url, '/graph/api/write/memory');
  assert.equal(calls[0].options.method, 'POST');
  assert.equal(calls[0].options.body, '{"text":"fictif"}');
});

test('write ignore une réponse devenue obsolète', async () => {
  const { client } = harness(() => json(200, { id: 'x' }));
  assert.equal(await client.write('memory', {}, () => false), null);
});

test('write classe les refus : définitif, conflit, droits', async () => {
  const conflict = harness(() => json(409, { error: 'VERSION_CONFLICT' }));
  await assert.rejects(conflict.client.write('memory/revise', {}), e => e.conflict && e.definitive && /a changé/.test(e.message));
  const forbidden = harness(() => json(403, {}));
  await assert.rejects(forbidden.client.write('entity', {}), e => e.forbidden && e.definitive);
  const schema = harness(() => json(403, {}));
  await assert.rejects(schema.client.write('relation/properties', {}), e => e.schemaForbidden);
});

test('une erreur serveur autorise une nouvelle tentative', async () => {
  const { client } = harness(() => json(503, {}));
  await assert.rejects(client.write('memory', {}), e => e.definitive === false);
  const busy = harness(() => json(429, {}));
  await assert.rejects(busy.client.write('memory', {}), e => e.definitive === false);
});

test('une réponse réussie illisible est signalée comme non confirmée', async () => {
  const { client } = harness(() => new Response('pas du json', { status: 200 }));
  await assert.rejects(client.write('memory', {}), /Réponse non confirmée/);
});

test('write en 401 déclenche l’expiration sans lever', async () => {
  const h = harness(() => json(401, {}));
  assert.equal(await h.client.write('memory', {}), null);
  assert.equal(h.expired(), 1);
});

test('write distingue l’interdiction de supprimer de l’interdiction d’écrire', async () => {
  const { client } = harness(() => json(403, { error: 'DELETE_FORBIDDEN' }));
  await assert.rejects(client.write('profile', {}), error => error.definitive === true && !error.forbidden && /supprimer une valeur/.test(error.message));
});
