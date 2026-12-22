'use strict';
const { test, expect, search, explore, graphNode, graphNames, params } = require('./fixtures.cjs');

const aliceNeighbourhood = ['Alice Exemple', 'Bernard Exemple', 'Brest fictive', 'Claire Exemple', 'David Fictif', 'Emma Exemple', 'Félix Exemple', 'Gaston Exemple', 'Inès Imaginaire', 'Jules Collègue', 'Karim Collègue', 'Nantes fictive', 'Ordinateur fictif'];

test('les points de départ listent les identités et la recherche les filtre', async ({ page }) => {
  await page.goto('/graph/?section=explorer');
  const results = page.locator('#search-panel');
  await expect(results).toContainText('Points de départ');
  await expect(results).toContainText('Foyer Exemple fictif');
  await search(page, 'Ali');
  await expect(results.getByRole('button', { name: /Alice Exemple/ })).toBeVisible();
  await expect(results).not.toContainText('Bernard Exemple');
  await search(page, 'Alice E.');
  await expect(results).toContainText('Alias : Alice E.');
});

test('la recherche tolère une faute de frappe', async ({ page }) => {
  await page.goto('/graph/?section=explorer');
  await search(page, 'Benrard');
  await expect(page.locator('#search-panel').getByRole('button', { name: /Bernard Exemple/ })).toBeVisible();
});

test('choisir une identité affiche son voisinage, sa fiche et met à jour l’URL', async ({ page }) => {
  await explore(page, 'Alice Exemple');
  expect(await graphNames(page)).toEqual(aliceNeighbourhood);
  await expect(page.locator('#exploration')).toContainText('13 identités');
  await expect.poll(() => params(page).get('root')).toMatch(/^[0-9a-f-]{36}$/);
  const detail = page.locator('#detail');
  await expect(detail.getByRole('heading', { name: 'Alice Exemple' })).toBeVisible();
  await expect(detail).toContainText('Aussi nommé·e : Alice E.');
  await expect(detail).toContainText('Date de naissance');
  await expect(detail).toContainText('1960-04-12');
  await expect(detail).toContainText('Bernard Exemple → Alice Exemple');
});

test('sélectionner un nœud ouvre sa fiche sans perdre le point de départ', async ({ page }) => {
  await explore(page, 'Alice Exemple');
  // The URL is written after the starting point loads, not when the node appears.
  await expect.poll(() => params(page).get('root')).toMatch(/^[0-9a-f-]{36}$/);
  const root = params(page).get('root');
  await graphNode(page, 'Bernard Exemple').click();
  await expect(page.locator('#detail').getByRole('heading', { name: 'Bernard Exemple' })).toBeVisible();
  await expect(page.locator('#detail')).toContainText('2010-09');
  await expect.poll(() => params(page).get('root')).toBe(root);
  await expect.poll(() => params(page).get('selected')).toMatch(/^[0-9a-f-]{36}$/);
  expect(params(page).get('selected')).not.toBe(root);
});

test('la vue Liste présente les mêmes identités', async ({ page }) => {
  await explore(page, 'Alice Exemple');
  await page.locator('#view-list').click();
  await expect(page.locator('#view-list')).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(() => params(page).get('view')).toBe('list');
  const exploration = page.locator('#exploration');
  await expect(exploration).toContainText('Personne · Point de départ');
  for (const name of aliceNeighbourhood) await expect(exploration).toContainText(name);
  await expect(exploration.getByRole('button', { name: /Voir la fiche/ })).toHaveCount(aliceNeighbourhood.length);
});

test('masquer un type d’identité filtre le graphe et se retrouve après rechargement', async ({ page }) => {
  await explore(page, 'Alice Exemple');
  await page.locator('#toggle-filters').click();
  await page.locator('#filters').getByRole('checkbox', { name: /^Lieu/ }).uncheck();
  await expect(graphNode(page, 'Nantes fictive')).toHaveCount(0);
  await expect(graphNode(page, 'Brest fictive')).toHaveCount(0);
  await expect(graphNode(page, 'Bernard Exemple')).toBeVisible();
  await expect.poll(() => params(page).getAll('exclude-kind')).toEqual(['place']);
  await page.reload();
  await expect(graphNode(page, 'Bernard Exemple')).toBeVisible();
  await expect(graphNode(page, 'Nantes fictive')).toHaveCount(0);
  await page.locator('#toggle-filters').click();
  await page.locator('#reset-filters').click();
  await expect(graphNode(page, 'Nantes fictive')).toBeVisible();
  await expect.poll(() => params(page).has('exclude-kind')).toBe(false);
});

test('un filtre sur une propriété typée garde seulement les relations correspondantes', async ({ page }) => {
  await explore(page, 'Alice Exemple');
  await page.locator('#toggle-filters').click();
  await page.locator('#property-filter-type').selectOption({ label: 'Travaille avec' });
  await page.locator('#property-filter-name').selectOption({ label: 'Ancienneté (ans)' });
  await page.locator('#property-filter-op').selectOption('gte');
  await page.locator('#property-filter-value').fill('5');
  await page.locator('#add-property-filter').click();
  await expect(graphNode(page, 'Karim Collègue')).toHaveCount(0);
  await expect(graphNode(page, 'Jules Collègue')).toBeVisible();
  await expect.poll(() => params(page).get('p.TRAVAILLE_AVEC.anciennete.gte')).toBe('5');
});

test('une période restreint les relations datées', async ({ page }) => {
  await explore(page, 'Alice Exemple');
  await page.locator('#toggle-period').click();
  await page.locator('#time-from').fill('1990');
  await page.locator('#time-unknown').uncheck();
  await page.locator('#time-apply').click();
  // Nantes fictive : habitée de 1960 à 1999 ; Brest fictive : depuis 2000.
  await expect(graphNode(page, 'Brest fictive')).toHaveCount(0);
  await expect(graphNode(page, 'Nantes fictive')).toBeVisible();
  await expect.poll(() => params(page).get('from')).toBe('1990');
  await expect.poll(() => params(page).get('unknown')).toBe('0');
  // Le panneau se replie après application ; le bouton de la barre résume la période.
  await expect(page.locator('#toggle-period')).toHaveText('Période : 1990 · périodes non renseignées masquées');
  await page.locator('#toggle-period').click();
  await page.locator('#time-clear').click();
  await expect(graphNode(page, 'Brest fictive')).toBeVisible();
  await expect(page.locator('#toggle-period')).toHaveText('Toutes périodes');
  await expect.poll(() => params(page).has('from')).toBe(false);
});

test('un lien d’URL invalide est signalé sans casser la page', async ({ page }) => {
  await page.goto('/graph/?v=1&root=00000000-0000-4000-8000-000000000000');
  await expect(page.locator('main')).toContainText(/n’est plus disponible|introuvable|Relancez la recherche/);
});

test('@mobile la recherche et la fiche restent utilisables sur petit écran', async ({ page }) => {
  await page.goto('/graph/?section=explorer');
  await search(page, 'Alice');
  await page.locator('#search-panel').getByRole('button', { name: /Alice Exemple/ }).click();
  await expect(graphNode(page, 'Bernard Exemple')).toBeVisible();
  const width = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(width, 'pas de défilement horizontal').toBeLessThanOrEqual(1);
});
