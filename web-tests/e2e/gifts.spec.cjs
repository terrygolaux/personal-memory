'use strict';
const { test, expect, unique, params } = require('./fixtures.cjs');

const giftTitles = page => page.locator('#gifts').getByRole('button', { name: /fictif/ });

async function chooseIdentity(page, role, name) {
  const picker = page.locator(role === 'donor' ? '#gift-donor-search' : '#gift-recipient-search');
  await picker.getByRole('searchbox').fill(name);
  await picker.locator('.picker-result', { hasText: name }).first().click();
}
async function showGifts(page, { donor, recipient, occasion, year }) {
  await page.goto('/graph/?section=gifts');
  if (donor) await chooseIdentity(page, 'donor', donor);
  if (recipient) await chooseIdentity(page, 'recipient', recipient);
  await page.locator('#gift-occasion').selectOption(occasion);
  await page.locator('#gift-year').selectOption(String(year));
  await page.getByRole('button', { name: 'Appliquer' }).click();
  await expect(page.locator('#gifts')).toContainText(`${occasion} ${year}`);
}

test('sans filtre, la vue demande un donateur ou un destinataire', async ({ page }) => {
  await page.goto('/graph/?section=explorer');
  await page.getByRole('link', { name: 'Cadeaux' }).click();
  await expect(page).toHaveURL(/section=gifts/);
  await expect(page.locator('#gifts')).toContainText('Choisissez au moins un donateur ou un destinataire.');
});

test('les cadeaux d’un donateur pour une occasion, retrouvés après rechargement', async ({ page }) => {
  await showGifts(page, { donor: 'Alice Exemple', occasion: 'Noël', year: 2025 });
  await expect(page.locator('#gifts')).toContainText('1 cadeau · 1 direct · 0 commun');
  await expect(giftTitles(page)).toHaveText(['Livre de contes fictif']);
  await expect.poll(() => params(page).get('occasion')).toBe('Noël');
  await expect.poll(() => params(page).get('year')).toBe('2025');
  await expect.poll(() => params(page).get('root')).toMatch(/^[0-9a-f-]{36}$/);
  await page.reload();
  await expect(giftTitles(page)).toHaveText(['Livre de contes fictif']);
});

test('un foyer peut être donateur', async ({ page }) => {
  await showGifts(page, { donor: 'Foyer Exemple fictif', occasion: 'Anniversaire', year: 2025 });
  await expect(giftTitles(page)).toHaveText(['Vélo fictif']);
  await expect(page.locator('#gifts')).toContainText('Félix Exemple');
});

test('filtrer par destinataire', async ({ page }) => {
  await showGifts(page, { recipient: 'Inès Imaginaire', occasion: 'Noël', year: 2024 });
  await expect(giftTitles(page)).toHaveText(['Puzzle fictif']);
  await expect(page.locator('#gifts')).toContainText('Alice Exemple');
});

test('le détail d’un cadeau présente ses propriétés typées', async ({ page }) => {
  await showGifts(page, { donor: 'Alice Exemple', occasion: 'Noël', year: 2025 });
  await page.getByRole('button', { name: 'Livre de contes fictif' }).click();
  const details = page.locator('#gifts');
  await expect(details).toContainText('Propriétés du cadeau');
  await expect(details).toContainText('25,00 €');
  await expect(details.getByRole('button', { name: 'Modifier le cadeau' })).toBeVisible();
});

test('choisir le statut directement sur la carte, sans ouvrir le formulaire', async ({ page }) => {
  await showGifts(page, { donor: 'Alice Exemple', occasion: 'Noël', year: 2025 });
  const status = page.locator('#gift-diagram').getByRole('combobox', { name: 'Statut de Livre de contes fictif' });
  await expect(status).toHaveValue('');
  await expect(status.locator('option')).toHaveText(['À préciser', 'Idée', 'Commandé', 'Reçu', 'Emballé', 'Offert', 'Géré par un autre']);
  await status.selectOption({ label: 'Emballé' });
  await expect(status).toHaveValue('wrapped');
  await expect(page.locator('#gift-editor')).not.toBeVisible();
  await page.reload();
  await expect(status).toHaveValue('wrapped');
  await status.selectOption({ label: 'À préciser' });
  await expect(status).toHaveValue('');
  await page.reload();
  await expect(status).toHaveValue('');
});

test('les compteurs de statut filtrent la vue, la carte modifiée restant affichée', async ({ page }) => {
  await showGifts(page, { donor: 'Alice Exemple', occasion: 'Noël', year: 2025 });
  const counters = page.locator('#gift-status-filter');
  await expect(counters.getByRole('button')).toHaveText(['Tous1', 'À préciser1']);
  await counters.getByRole('button', { name: /À préciser/ }).click();
  await expect.poll(() => params(page).get('status')).toBe('none');
  await expect(counters.getByRole('button', { name: /À préciser/ })).toHaveAttribute('aria-pressed', 'true');
  const status = page.locator('#gift-diagram').getByRole('combobox', { name: 'Statut de Livre de contes fictif' });
  await status.selectOption({ label: 'Commandé' });
  await expect(status).toHaveValue('ordered');
  await expect(giftTitles(page)).toHaveText(['Livre de contes fictif']);
  await expect(counters.getByRole('button')).toHaveText(['Tous1', 'À préciser0', 'Commandé1']);
  await page.reload();
  await expect(page.locator('#gifts')).toContainText('Aucun cadeau pour ces filtres.');
  await counters.getByRole('button', { name: /Commandé/ }).click();
  await expect.poll(() => params(page).get('status')).toBe('ordered');
  await expect(giftTitles(page)).toHaveText(['Livre de contes fictif']);
  await counters.getByRole('button', { name: /Commandé/ }).click();
  await expect.poll(() => params(page).get('status')).toBeNull();
  await status.selectOption({ label: 'À préciser' });
  await expect(status).toHaveValue('');
});

test('un ancien lien « emballés » ouvre le statut Emballé', async ({ page }) => {
  await showGifts(page, { donor: 'Alice Exemple', occasion: 'Noël', year: 2025 });
  const url = new URL(page.url());
  url.searchParams.set('wrapped', 'yes');
  await page.goto(url.pathname + url.search);
  await expect(page.locator('#gift-status-filter').getByRole('button', { name: /Emballé/ })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('#gifts')).toContainText('Aucun cadeau pour ces filtres.');
});

test('ajouter un cadeau puis le retrouver dans la liste', async ({ page }) => {
  const title = unique('Jeu fictif');
  await showGifts(page, { donor: 'Alice Exemple', occasion: 'Noël', year: 2025 });
  await page.locator('#gift-add').click();
  const editor = page.locator('#gift-editor');
  await expect(editor).toContainText('Offert par Alice Exemple');
  await editor.getByRole('searchbox', { name: 'Destinataire' }).fill('Gaston');
  await editor.locator('.picker-result', { hasText: 'Gaston Exemple' }).click();
  await editor.getByRole('textbox', { name: 'Cadeau', exact: true }).fill(title);
  await editor.getByRole('combobox', { name: 'Occasion' }).selectOption({ label: 'Noël' });
  await editor.getByRole('textbox', { name: 'Année' }).fill('2025');
  await editor.getByRole('textbox', { name: 'Prix (€)' }).fill('42');
  await editor.getByRole('textbox', { name: /Source ou information/ }).fill('Ajout fictif par le test de bout en bout.');
  await editor.getByRole('button', { name: 'Vérifier les changements' }).click();
  await expect(editor.getByRole('region', { name: 'Changements à enregistrer' })).toContainText(title);
  await editor.getByRole('button', { name: 'Enregistrer' }).click();
  await expect(editor).toBeHidden();
  await expect(page.locator('#gifts').getByRole('button', { name: title })).toBeVisible();
  await page.reload();
  await expect(page.locator('#gifts').getByRole('button', { name: title })).toBeVisible();
  await expect(page.locator('#gifts')).toContainText('Gaston Exemple');
});

test('les listes proposent les occasions et années des personnes choisies', async ({ page }) => {
  await page.goto('/graph/?section=gifts');
  await chooseIdentity(page, 'recipient', 'Inès Imaginaire');
  await expect(page.locator('#gift-year option', { hasText: '2024' })).toHaveCount(1);
  await expect(page.locator('#gift-occasion option')).toHaveText(['Toutes', 'Noël', 'Sans occasion']);
});

test('un cadeau sans occasion se retrouve sous « Sans occasion » et « Toutes »', async ({ page }) => {
  const title = unique('Guirlande fictive');
  await showGifts(page, { donor: 'Alice Exemple', occasion: 'Noël', year: 2025 });
  await page.locator('#gift-add').click();
  const editor = page.locator('#gift-editor');
  await editor.getByRole('searchbox', { name: 'Destinataire' }).fill('Gaston');
  await editor.locator('.picker-result', { hasText: 'Gaston Exemple' }).click();
  await editor.getByRole('textbox', { name: 'Cadeau', exact: true }).fill(title);
  await editor.getByRole('combobox', { name: 'Occasion' }).selectOption({ label: 'Non renseigné' });
  await editor.getByRole('textbox', { name: 'Année' }).fill('');
  await editor.getByRole('textbox', { name: /Source ou information/ }).fill('Ajout fictif sans occasion.');
  await editor.getByRole('button', { name: 'Vérifier les changements' }).click();
  await editor.getByRole('button', { name: 'Enregistrer' }).click();
  await expect(editor).toBeHidden();
  const card = page.locator('#gifts').getByRole('button', { name: title });
  await expect(card).toHaveCount(0);

  await page.getByRole('button', { name: 'Filtres' }).click();
  await page.locator('#gift-occasion').selectOption({ label: 'Sans occasion' });
  await expect(page.locator('#gift-year')).toHaveValue('');
  await page.getByRole('button', { name: 'Appliquer' }).click();
  await expect(page.locator('#gift-title')).toHaveText('Sans occasion · toutes les années');
  await expect(card).toBeVisible();
  await page.reload();
  await expect(card).toBeVisible();

  await page.getByRole('button', { name: 'Filtres' }).click();
  await page.locator('#gift-occasion').selectOption({ label: 'Toutes' });
  await page.getByRole('button', { name: 'Appliquer' }).click();
  await expect(page.locator('#gift-title')).toHaveText('Tous les cadeaux');
  await expect(card).toBeVisible();
  await expect(page.locator('#gifts').getByRole('button', { name: 'Livre de contes fictif' })).toBeVisible();
});

test('grouper les cadeaux par destinataire, donateur ou statut, choix conservé', async ({ page }) => {
  await showGifts(page, { donor: 'Alice Exemple', recipient: 'Emma Exemple', occasion: 'Noël', year: 2025 });
  const headings = page.locator('#gift-diagram').getByRole('heading', { level: 2 }).and(page.locator('.gift-group-heading h2'));
  const grouping = page.getByRole('combobox', { name: 'Grouper par' });
  await expect(grouping).toHaveValue('recipient');
  await expect(headings).toHaveText(['Emma Exemple']);
  await expect(page.locator('.gift-group-total')).toHaveText('1 cadeau');

  await page.locator('#gift-display > summary').click();
  await page.getByRole('checkbox', { name: /Prix/ }).check();
  await expect(page.locator('.gift-group-total')).toHaveText('1 cadeau · 25,00 €');

  await grouping.selectOption({ label: 'Donateur' });
  await expect(headings).toHaveText(['Alice Exemple']);
  await grouping.selectOption({ label: 'Statut' });
  await expect(headings).toHaveText(['À préciser']);
  await page.reload();
  await expect(grouping).toHaveValue('status');
  await expect(headings).toHaveText(['À préciser']);
  await grouping.selectOption({ label: 'Aucun' });
  await expect(headings).toHaveCount(0);
  await expect(giftTitles(page)).toHaveText([/Livre de contes fictif/]);
});
