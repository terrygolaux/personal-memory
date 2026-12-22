'use strict';
const { test, expect } = require('./fixtures.cjs');

const region = page => page.locator('#quality');
const entries = page => region(page).locator('.quality-entry');
const category = (page, name) => page.getByRole('navigation', { name: 'Signaux à examiner' }).getByRole('link', { name });

test('l’accueil résume les informations à compléter et ouvre la bonne liste @mobile', async ({ page }) => {
  await page.goto('/graph/');
  const panel = page.getByRole('region', { name: 'À compléter' });
  await expect(panel.getByRole('link', { name: /Possessions à préciser\s*2/ })).toBeVisible();
  await expect(panel.getByRole('link', { name: /À vérifier\s*\d+/ })).toBeVisible();
  await panel.getByRole('link', { name: /Possessions à préciser/ }).click();
  await expect(page).toHaveURL(/section=quality&category=possession/);
  await expect(page).toHaveTitle('Qualité du graphe · Personal Memory');
  await expect(page.locator('#home')).toBeHidden();
  await expect(entries(page)).toHaveCount(2);
  await expect(entries(page).filter({ hasText: 'Nadia Voisine → Voiture fictive' })).toContainText('Situation non renseignée');
  await expect(entries(page).filter({ hasText: 'Nadia Voisine → Moto fictive' })).toContainText('Situation inconnue');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.goBack();
  await expect(page.locator('#home')).toBeVisible();
  await expect(region(page)).toBeHidden();
  await panel.getByRole('link', { name: 'Tout voir' }).click();
  await expect(category(page, /Naissances manquantes/)).toHaveAttribute('aria-current', 'page');
});

test('l’accueil reste utilisable si l’analyse échoue, et l’encart disparaît sans signal', async ({ page }) => {
  await page.route('**/graph/api/quality?*', route => route.fulfill({ status: 503, json: { error: 'UNAVAILABLE' } }));
  await page.goto('/graph/');
  await expect(page.locator('#home-recent-entities li')).toHaveCount(5);
  await expect(page.locator('#home-quality')).toBeHidden();
  await expect(page.locator('#home-error')).toBeHidden();
  await page.unroute('**/graph/api/quality?*');
  await page.route('**/graph/api/quality?*', route => route.fulfill({ json: { items: [], counts: { birth: 0, source: 0 }, revision: 1 } }));
  const answered = page.waitForResponse(/api\/quality/);
  await page.reload();
  await answered;
  await expect(page.locator('#home-recent-entities li')).toHaveCount(5);
  await expect(page.locator('#home-quality')).toBeHidden();
});

test('chaque signal mène à la fiche, puis revient à la même ligne', async ({ page }) => {
  await page.goto('/graph/?section=quality&category=conflicts');
  await expect(entries(page)).toHaveCount(1);
  await expect(entries(page)).toContainText('Dates enregistrées : 1970 · 1971-02');
  await entries(page).getByRole('link', { name: 'Ouvrir la fiche · Nadia Voisine' }).click();
  await expect(page).toHaveURL(/root=/);
  await expect(page.locator('#detail h2')).toHaveText('Nadia Voisine');
  await page.getByRole('button', { name: 'Revenir aux signalements' }).click();
  await expect(page).toHaveURL(/category=conflicts/);
  await expect(entries(page).getByRole('link', { name: 'Ouvrir la fiche · Nadia Voisine' })).toBeFocused();

  await category(page, /Naissances manquantes/).click();
  const second = entries(page).nth(1).getByRole('link');
  const name = await second.getAttribute('aria-label');
  await second.click();
  await expect(page.locator('#detail h2')).toHaveText(name.replace('Ouvrir la fiche · ', ''));
  await page.goBack();
  await expect(page).toHaveURL(/category=birth/);
  await expect(page.getByRole('button', { name: name.replace('Ouvrir la fiche', 'Saisir la date') })).toBeFocused();
});

test('les sources d’un souvenir sans date restent consultables', async ({ page }) => {
  await page.goto('/graph/?section=quality&category=undated');
  const memory = entries(page).filter({ hasText: 'Souvenir sans date connue au sujet de Gaston.' });
  await memory.getByRole('button', { name: /^Sources/ }).click();
  await expect(page.getByRole('heading', { name: 'Provenance de la version actuelle' })).toBeVisible();
  await expect(page.locator('#detail')).toContainText('Souvenir sans date connue au sujet de Gaston.');
  await page.getByRole('button', { name: 'Revenir aux signalements' }).click();
  await expect(memory.getByRole('link')).toBeFocused();
});

test('au retour, un signal résolu disparaît et le focus passe au suivant @mobile', async ({ page }) => {
  await page.goto('/graph/?section=quality&category=possession');
  await expect(entries(page)).toHaveCount(2);
  await entries(page).filter({ hasText: 'Moto fictive' }).getByRole('link').click();
  await expect(page.locator('#detail h2')).toHaveText('Nadia Voisine');
  // La correction elle-même est couverte par editor.spec.cjs ; ici la réponse suivante simule son effet.
  const remaining = { revision: 1, counts: { possession: 1 }, items: [{ category: 'assertion', id: '11111111-1111-4111-8111-111111111111', entity_id: '22222222-2222-4222-8222-222222222222', label: 'Nadia Voisine → Voiture fictive', kind: 'relation' }] };
  await page.route('**/graph/api/quality?*', route => route.fulfill({ json: remaining }));
  await page.getByRole('button', { name: 'Revenir aux signalements' }).click();
  await expect(entries(page)).toHaveCount(1);
  await expect(entries(page).getByRole('button', { name: /^Corriger/ })).toBeFocused();
  await expect(category(page, /Possessions à préciser/)).toContainText('1');
});

test('pagination, lecture interrompue et actualisation', async ({ page }) => {
  const item = index => ({ category: 'entity', id: `00000000-0000-4000-8000-${String(index).padStart(12, '0')}`, entity_id: `00000000-0000-4000-8000-${String(index).padStart(12, '0')}`, label: `Personne ${index}`, kind: 'person' });
  let stale = true;
  await page.route('**/graph/api/quality?*', route => {
    const cursor = new URL(route.request().url()).searchParams.get('cursor');
    if (cursor && stale) return route.fulfill({ status: 409, json: { error: 'VERSION_CONFLICT' } });
    const start = cursor ? 20 : 0;
    return route.fulfill({ json: { counts: { birth: 25 }, revision: 1, items: Array.from({ length: cursor ? 5 : 20 }, (_, i) => item(start + i)), ...(cursor ? {} : { next_cursor: 'suite' }) } });
  });
  await page.goto('/graph/?section=quality&category=inconnue');
  await expect(category(page, /Naissances manquantes/)).toHaveAttribute('aria-current', 'page');
  await expect(region(page).getByRole('status')).toHaveText('20 affichés sur 25.');
  await page.getByRole('button', { name: 'Charger la suite' }).click();
  await expect(region(page).getByRole('status')).toContainText('actualisez-la');
  stale = false;
  await page.getByRole('button', { name: 'Actualiser la liste' }).click();
  await expect(entries(page)).toHaveCount(20);
  await page.getByRole('button', { name: 'Charger la suite' }).click();
  await expect(entries(page)).toHaveCount(25);
  await expect(entries(page).nth(20).getByRole('button')).toBeFocused();
  await expect(page.locator('#quality-more')).toBeHidden();
});

test('le menu Outils ouvre la page, et les autres vues la referment', async ({ page }) => {
  await page.goto('/graph/?section=explorer');
  await page.getByText('Outils', { exact: true }).click();
  await page.getByRole('button', { name: 'Qualité du graphe' }).click();
  await expect(region(page)).toBeVisible();
  await expect(page.locator('#workspace')).toBeHidden();
  const nav = page.getByRole('navigation', { name: 'Vues principales' });
  for (const [name, target] of [['Journal', '#journal'], ['Cadeaux', '#gifts'], ['Explorer', '#exploration']]) {
    await nav.getByRole('link', { name }).click();
    await expect(page.locator(target)).toBeVisible();
    await expect(region(page)).toBeHidden();
    await page.goBack();
    await expect(region(page)).toBeVisible();
    await expect(page.locator(target)).toBeHidden();
  }
});

test('« Corriger » ouvre la bonne possession sans quitter la liste @mobile', async ({ page }) => {
  await page.goto('/graph/?section=quality&category=possession');
  const row = entries(page).filter({ hasText: 'Moto fictive' });
  const dialog = page.locator('#fact-editor');
  const correct = async (from, label) => {
    await from.getByRole('button', { name: /^Corriger/ }).click();
    const status = dialog.getByRole('combobox', { name: 'Situation' });
    await expect(status).toBeFocused();
    await expect(status).toBeInViewport();
    await expect(dialog).toContainText('Moto fictive');
    await status.selectOption({ label });
    await dialog.getByRole('button', { name: 'Vérifier les changements' }).click();
    await dialog.getByRole('button', { name: 'Enregistrer', exact: true }).click();
    await expect(dialog).toBeHidden();
  };

  await row.getByRole('button', { name: /^Corriger/ }).click();
  await dialog.getByRole('button', { name: 'Annuler' }).click();
  await expect(dialog).toBeHidden();
  await expect(entries(page)).toHaveCount(2);

  await correct(row, 'Possession en cours');
  await expect(page).toHaveURL(/category=possession/);
  await expect(row).toHaveCount(0);
  await expect(entries(page)).toHaveCount(1);
  await expect(category(page, /Possessions à préciser/)).toContainText('1');

  // Rétablit la donnée partagée depuis la fiche, qui n’est pas courte chez une personne réelle.
  await page.goto('/graph/?section=explorer');
  await page.getByRole('searchbox', { name: 'Nom ou alias' }).fill('Nadia');
  await page.locator('#search-panel').getByRole('button', { name: /Nadia Voisine/ }).click();
  if (await page.locator('#detail').isHidden()) await page.getByRole('button', { name: 'Fiche', exact: true }).click();
  const relation = page.locator('#detail article').filter({ hasText: 'Moto fictive' });
  await relation.getByRole('button', { name: 'Corriger' }).click();
  const form = page.locator('#detail form');
  await form.getByRole('combobox', { name: 'Situation' }).selectOption({ label: 'Situation inconnue' });
  await form.getByRole('button', { name: 'Vérifier les changements' }).click();
  await form.getByRole('button', { name: 'Enregistrer', exact: true }).click();
  await expect(relation).toContainText('Situation inconnue');
});

test('« Saisir la date » complète une naissance sans quitter la liste @mobile', async ({ page }) => {
  await page.goto('/graph/?section=quality&category=birth');
  const row = entries(page).filter({ hasText: 'Karim Collègue' });
  await expect(row).toHaveCount(1);
  const total = await entries(page).count();
  await row.getByRole('button', { name: 'Saisir la date · Karim Collègue' }).click();
  const dialog = page.getByRole('dialog', { name: 'Ajouter : Date de naissance' });
  const value = dialog.getByRole('textbox', { name: 'Date de naissance' });
  await expect(value).toBeFocused();
  await expect(dialog).toContainText('Karim Collègue');
  await value.fill('1984-02-30');
  await dialog.getByRole('button', { name: 'Vérifier les changements' }).click();
  await expect(dialog.getByRole('status')).toContainText('cette date n’existe pas');
  await value.fill('02/1984');
  await dialog.getByRole('button', { name: 'Vérifier les changements' }).click();
  await expect(dialog.getByRole('region', { name: 'Changements à enregistrer' })).toContainText('Date de naissance : 1984-02');
  await dialog.getByRole('button', { name: 'Enregistrer', exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(page).toHaveURL(/category=birth/);
  await expect(row).toHaveCount(0);
  await expect(entries(page)).toHaveCount(total - 1);
  await expect(page.locator('#quality-list :focus')).toHaveCount(1);
  await expect(category(page, /Naissances manquantes/)).toContainText(String(total - 1));

  // Rétablit la donnée partagée.
  await page.goto('/graph/?section=explorer');
  await page.getByRole('searchbox', { name: 'Nom ou alias' }).fill('Karim');
  await page.locator('#search-panel').getByRole('button', { name: /Karim Collègue/ }).click();
  if (await page.locator('#detail').isHidden()) await page.getByRole('button', { name: 'Fiche', exact: true }).click();
  const attribute = page.locator('#detail article').filter({ hasText: 'Date de naissance' });
  await expect(attribute).toContainText('1984-02');
  await attribute.getByRole('button', { name: /^Détails/ }).click();
  page.once('dialog', confirm => confirm.accept());
  await page.locator('#detail').getByRole('button', { name: 'Supprimer' }).click();
  await expect(attribute).toHaveCount(0);
});
