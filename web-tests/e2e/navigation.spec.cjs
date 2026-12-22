'use strict';
const { test, expect } = require('./fixtures.cjs');

// La connexion OAuth et la déconnexion relèvent du serveur de production (tests Go) :
// le harnais local ouvre une session par ticket, partagée par toute la suite.
test('la navigation principale bascule entre les quatre vues', async ({ page }) => {
  await page.goto('/graph/');
  const nav = page.getByRole('navigation', { name: 'Vues principales' });
  for (const [name, pattern, region] of [['Journal', /section=journal/, '#journal'], ['Arbre', /view=tree/, '#family-tree'], ['Cadeaux', /section=gifts/, '#gifts'], ['Explorer', /section=explorer/, '#exploration']]) {
    await nav.getByRole('link', { name }).click();
    await expect(page).toHaveURL(pattern);
    await expect(page.locator(region)).toBeVisible();
    await expect(nav.getByRole('link', { name })).toHaveAttribute('aria-current', 'page');
  }
});

test('la page d’accueil mène aux vues, aux derniers ajouts et à la recherche', async ({ page }) => {
  await page.goto('/graph/');
  await expect(page.locator('#home')).toBeVisible();
  await expect(page.locator('#workspace')).toBeHidden();
  await expect(page.getByRole('link', { name: 'Personal Memory, accueil' })).toHaveAttribute('aria-current', 'page');
  await expect(page).toHaveTitle('Accueil · Personal Memory');
  const views = page.getByRole('navigation', { name: 'Ouvrir une vue' });
  await expect(views.getByRole('link')).toHaveCount(4);
  await expect(page.locator('#home-recent-entities li')).toHaveCount(5);
  await expect(page.locator('#home-recent-memories li').first()).toBeVisible();

  await page.getByRole('searchbox', { name: 'Rechercher une identité' }).fill('Alice');
  await page.getByRole('button', { name: 'Rechercher', exact: true }).click();
  await expect(page).toHaveURL(/section=explorer/);
  await expect(page.locator('#search-panel').getByRole('button', { name: /Alice Exemple/ })).toBeVisible();

  await page.getByRole('link', { name: 'Personal Memory, accueil' }).click();
  await expect(page).toHaveURL(/\/graph\/$/);
  await expect(page.locator('#home')).toBeVisible();
  await page.locator('#home-recent-entities a').first().click();
  await expect(page).toHaveURL(/root=/);
  await expect(page.locator('#exploration')).toBeVisible();
  await page.goBack();
  await expect(page.locator('#home')).toBeVisible();
});
