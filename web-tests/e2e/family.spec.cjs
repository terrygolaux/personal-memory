'use strict';
const fs = require('node:fs');
const { test, expect, explore, params } = require('./fixtures.cjs');

const cards = page => page.locator('#family-canvas .family-person');
const card = (page, given) => cards(page).filter({ has: page.locator('.family-given', { hasText: new RegExp(`^${given}$`) }) });
const givenNames = async page => (await cards(page).locator('.family-given').allTextContents()).sort();
const branch = (page, label) => page.getByRole('button', { name: label });

async function openTree(page) {
  await explore(page, 'Alice Exemple');
  const open = page.locator('#detail').getByRole('button', { name: 'Voir son arbre' });
  // Sur petit écran, la fiche est repliée par défaut.
  if (!await open.isVisible()) await page.locator('#toggle-detail').click();
  await open.click();
  await expect(card(page, 'Alice')).toBeVisible();
}

test('l’arbre s’ouvre depuis la fiche avec les ascendants', async ({ page }) => {
  await openTree(page);
  await expect.poll(() => params(page).get('view')).toBe('tree');
  await expect.poll(() => params(page).get('tree-root')).toBe(params(page).get('root'));
  await expect(page.locator('#family-tree')).toContainText('Arbre de Alice Exemple');
  expect(await givenNames(page)).toEqual(['Alice', 'Bernard', 'Claire']);
  await expect(card(page, 'Alice')).toHaveAttribute('aria-current', 'true');
  await expect(card(page, 'Alice').locator('.family-dates')).toHaveText('12 avril 1960');
  await expect(card(page, 'Bernard')).toContainText('3 février 1930');
  await expect(card(page, 'Bernard')).toContainText('septembre 2010');
  await expect(card(page, 'Claire')).toContainText('Nom de naissance : Durand');
});

test('déplier les branches ajoute enfants, unions et fratrie, et l’URL les conserve', async ({ page }) => {
  await openTree(page);
  await branch(page, 'Déplier les enfants de Alice Exemple').click();
  await expect(card(page, 'Emma')).toBeVisible();
  await expect(card(page, 'Félix')).toBeVisible();
  await expect(card(page, 'David'), 'les enfants restent rattachés à leur autre parent').toBeVisible();
  await branch(page, 'Déplier les frères et sœurs de Alice Exemple').click();
  await expect(card(page, 'Gaston')).toBeVisible();
  await branch(page, 'Déplier les unions de Emma Exemple').click();
  await expect(card(page, 'Hugo')).toBeVisible();
  const expected = ['Alice', 'Bernard', 'Claire', 'David', 'Emma', 'Félix', 'Gaston', 'Hugo'];
  expect(await givenNames(page)).toEqual(expected);

  await page.reload();
  await expect(card(page, 'Gaston')).toBeVisible();
  expect(await givenNames(page)).toEqual(expected);

  await branch(page, 'Replier les ascendants de Alice Exemple').click();
  await expect(card(page, 'Bernard')).toHaveCount(0);
});

test('les réglages des cartes changent l’affichage et sont partagés par l’URL', async ({ page }) => {
  await openTree(page);
  await page.getByRole('button', { name: 'Réglages de l’arbre' }).or(page.locator('#family-options > summary')).first().click();
  await page.locator('#family-card-birth').selectOption('year');
  await expect(card(page, 'Alice').locator('.family-dates')).toHaveText('1960');
  await page.locator('#family-card-birthName').uncheck();
  await expect(card(page, 'Claire')).not.toContainText('Durand');
  // L’adresse suit l’affichage après un court délai.
  await expect.poll(() => params(page).get('tree-birth')).toBe('year');
  await expect.poll(() => params(page).get('tree-birth-name')).toBe('0');
  await page.reload();
  await expect(card(page, 'Alice').locator('.family-dates')).toHaveText('1960');
});

test('le nom d’une carte ouvre la fiche de la personne', async ({ page }) => {
  await openTree(page);
  await page.getByRole('button', { name: 'Voir la fiche de Bernard Exemple' }).click();
  await expect(page.locator('#detail').getByRole('heading', { name: 'Bernard Exemple' })).toBeVisible();
});

test('l’onglet Arbre sans personne invite à en choisir une', async ({ page }) => {
  await page.goto('/graph/?section=explorer');
  await page.getByRole('link', { name: 'Arbre' }).click();
  await expect(page).toHaveURL(/view=tree/);
  await expect(page.locator('#family-tree')).toContainText('Choisir une personne');
});

test('l’export PDF produit un document valide', async ({ page }) => {
  await openTree(page);
  const exportButton = page.locator('#family-export');
  if (!await exportButton.isVisible()) await page.locator('#family-export-toggle').click();
  const [download] = await Promise.all([page.waitForEvent('download'), exportButton.click()]);
  expect(download.suggestedFilename()).toMatch(/\.pdf$/);
  const pdf = fs.readFileSync(await download.path());
  expect(pdf.subarray(0, 5).toString()).toBe('%PDF-');
  expect(pdf.toString('latin1')).toMatch(/\/Type \/Page\b/);
  expect(pdf.length).toBeGreaterThan(5_000);
});

test('@mobile l’arbre tient dans l’écran', async ({ page }) => {
  await openTree(page);
  await page.locator('#family-overview').click();
  const overflow = await page.locator('#family-viewport').evaluate(viewport => {
    const frame = viewport.getBoundingClientRect();
    return [...viewport.querySelectorAll('.family-person')].filter(card => {
      const box = card.getBoundingClientRect();
      return box.left < frame.left - 1 || box.right > frame.right + 1 || box.top < frame.top - 1 || box.bottom > frame.bottom + 1;
    }).length;
  });
  expect(overflow, 'cartes hors du cadre en vue d’ensemble').toBe(0);
});
