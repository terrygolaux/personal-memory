'use strict';
const { test, expect, explore } = require('./fixtures.cjs');

// Un invité n’a ni session ni cookie : il ne voit que ce que le lien autorise.
async function guestPage(browser, baseURL) {
  const context = await browser.newContext({ baseURL, storageState: { cookies: [], origins: [] } });
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  return { page, errors, close: () => context.close() };
}

async function createLink(page) {
  const dialog = page.locator('#share-dialog');
  await expect(dialog).toBeVisible();
  await dialog.locator('#share-create').click();
  await expect(dialog.locator('#share-url')).toHaveValue(/\/graph\/share\/#[A-Za-z0-9_-]{43}$/);
  return dialog.locator('#share-url').inputValue();
}

async function revokeAll(page) {
  const dialog = page.locator('#share-dialog');
  page.on('dialog', d => d.accept());
  for (const revoke of await dialog.getByRole('button', { name: 'Révoquer' }).all()) await revoke.click();
  await expect(dialog.locator('#share-empty')).toBeVisible();
}

test('partager l’arbre familial puis révoquer le lien', async ({ page, browser, baseURL }) => {
  await explore(page, 'Alice Exemple');
  await page.locator('#detail').getByRole('button', { name: 'Voir son arbre' }).click();
  await page.locator('#family-share').click();
  await expect(page.locator('#share-summary-text')).toContainText('Ascendants, descendants');
  const link = await createLink(page);
  await expect(page.locator('#share-links')).toContainText('Arbre de Alice Exemple');

  // Après réouverture de la fenêtre, la même adresse reste copiable.
  await page.locator('#share-close').click();
  await page.locator('#family-share').click();
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.locator('#share-links').getByRole('button', { name: 'Copier le lien' }).click();
  await expect(page.locator('#share-management-status')).toHaveText('Lien privé copié.');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(link);

  const guest = await guestPage(browser, baseURL);
  try {
    await guest.page.goto(link);
    const tree = guest.page.locator('main');
    await expect(tree).toContainText('Alice');
    for (const given of ['Bernard', 'Claire', 'Emma', 'Félix', 'Gaston']) await expect(tree).toContainText(given);
    await expect(tree, 'les relations hors famille ne sont pas partagées').not.toContainText('Jules');
    await expect(guest.page.getByRole('link', { name: 'Journal' })).toHaveCount(0);

    await revokeAll(page);
    await guest.page.reload();
    await expect(guest.page.locator('main')).not.toContainText('Bernard');
    await expect(guest.page.locator('main')).toContainText(/plus disponible|introuvable|révoqué|n’existe pas/i);
    expect(guest.errors).toEqual([]);
  } finally {
    await guest.close();
  }
});

test('partager une liste de cadeaux', async ({ page, browser, baseURL }) => {
  await page.goto('/graph/?section=gifts');
  await page.locator('#gift-donor-search').getByRole('searchbox').fill('Alice');
  await page.locator('#gift-donor-search .picker-result', { hasText: 'Alice Exemple' }).click();
  await page.locator('#gift-occasion').selectOption('Noël');
  await page.locator('#gift-year').selectOption('2025');
  await page.getByRole('button', { name: 'Appliquer' }).click();
  await expect(page.locator('#gifts')).toContainText('Livre de contes fictif');
  await page.locator('#gift-share').click();
  const link = await createLink(page);

  const guest = await guestPage(browser, baseURL);
  try {
    await guest.page.goto(link);
    await expect(guest.page.locator('main')).toContainText('Livre de contes fictif');
    await expect(guest.page.locator('main')).toContainText('Emma Exemple');
    await revokeAll(page);
    expect(guest.errors).toEqual([]);
  } finally {
    await guest.close();
  }
});

test('un lien inconnu ne révèle rien', async ({ browser, baseURL }) => {
  const guest = await guestPage(browser, baseURL);
  try {
    const response = guest.page.waitForResponse(r => r.url().endsWith('/graph/api/shared'));
    await guest.page.goto(`/graph/share/#${'A'.repeat(43)}`);
    expect((await response).status()).toBe(404);
    await expect(guest.page.locator('main')).not.toContainText('Alice');
  } finally {
    await guest.close();
  }
});
