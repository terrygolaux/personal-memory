'use strict';
// Fixture commune : toute erreur JavaScript de la page fait échouer le test.
const base = require('@playwright/test');

const test = base.test.extend({
  page: async ({ page }, use) => {
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    page.on('console', message => { // Les réponses HTTP en erreur sont vérifiées par les tests eux-mêmes.
      if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) errors.push(message.text()); });
    await use(page);
    base.expect(errors, 'erreurs JavaScript dans la page').toEqual([]);
  },
});

// Identifiant unique pour les données créées par un test sur la base partagée.
const unique = label => `${label} ${Date.now().toString(36)}${Math.random().toString(36).slice(2, 5)}`;

const search = (page, text) => page.getByRole('searchbox', { name: 'Nom ou alias' }).fill(text);

/** Ouvre l’explorateur sur une identité choisie depuis la recherche. */
async function explore(page, name) {
  await page.goto('/graph/?section=explorer');
  await search(page, name);
  await page.locator('#search-panel').getByRole('button', { name: new RegExp(`^. ${name} `) }).click();
  await base.expect(graphNode(page, name)).toBeVisible();
}

const graphNode = (page, name) => page.locator('#exploration .graph-node').filter({ has: page.locator('title', { hasText: new RegExp(`^${name}$`) }) });
const graphNames = page => page.locator('#exploration .graph-node title').allTextContents().then(names => names.sort());
const params = page => new URL(page.url()).searchParams;

module.exports = { test, expect: base.expect, unique, search, explore, graphNode, graphNames, params };
