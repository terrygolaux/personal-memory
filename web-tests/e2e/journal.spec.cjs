'use strict';
const { test, expect, unique, params } = require('./fixtures.cjs');

const entries = page => page.locator('#journal-entries .journal-entry');
const texts = page => page.locator('#journal-entries .journal-memory-text');
const settled = page => expect(page.locator('#journal-entries')).toHaveAttribute('aria-busy', 'false');

async function openJournal(page, query = '') {
  // Date fixe : le calendrier s’ouvre sur novembre 2026, mois des souvenirs fictifs.
  await page.clock.setFixedTime(new Date('2026-11-18T12:00:00Z'));
  await page.goto(`/graph/?section=journal${query}`);
  await settled(page);
}
async function searchJournal(page, text) {
  const query = new URLSearchParams({ q: text }).toString();
  const response = page.waitForResponse(r => r.url().includes('/graph/api/journal?') && r.url().includes(query));
  await page.locator('#journal-query').fill(text);
  await response;
  await settled(page);
}

test('le fil regroupe les souvenirs par date en respectant leur précision', async ({ page }) => {
  await page.goto('/graph/?section=explorer');
  await page.getByRole('link', { name: 'Journal' }).click();
  await expect(page).toHaveURL(/section=journal/);
  await settled(page);
  const journal = page.locator('#journal-entries');
  await expect(journal).toContainText('14 novembre 2026');
  await expect(journal).toContainText('Novembre 2026 — jour non précisé');
  await expect(entries(page).first()).toContainText(/Décision|Événement/);
  await expect(entries(page)).toHaveCount(30);
  const first = entries(page).filter({ hasText: 'Balade au bord de la Loire' });
  await expect(first.locator('.entity-link')).toHaveText(['Alice Exemple', 'Emma Exemple']);
  await expect(first.locator('.memory-tag')).toHaveText(['famille', 'sortie']);
});

test('la recherche porte sur les débuts de mots, sans tenir compte des accents', async ({ page }) => {
  await openJournal(page);
  await searchJournal(page, 'bal loi');
  await expect(texts(page)).toHaveText(['Balade au bord de la Loire avec Emma.']);
  await searchJournal(page, 'VÉL');
  await expect(texts(page)).toHaveText(['Le nouveau trajet à vélo est plus agréable en passant par le parc.']);
  await searchJournal(page, 'introuvablexyz');
  await expect(entries(page)).toHaveCount(0);
});

test('la pagination parcourt tous les résultats sans doublon', async ({ page }) => {
  await openJournal(page);
  await searchJournal(page, 'ancien fictif');
  const ids = async () => entries(page).evaluateAll(rows => rows.map(row => row.dataset.id));
  const seen = await ids();
  expect(seen).toHaveLength(30);
  await page.locator('#journal-older').click();
  await settled(page);
  seen.push(...await ids());
  expect(seen).toHaveLength(40);
  expect(new Set(seen).size).toBe(40);
  await expect(page.locator('#journal-older')).toBeHidden();
  await page.locator('#journal-newer').click();
  await settled(page);
  await expect(entries(page)).toHaveCount(30);
});

test('un tag filtre le fil et se partage par l’URL', async ({ page }) => {
  await openJournal(page);
  await entries(page).filter({ hasText: 'Balade au bord' }).getByRole('link', { name: 'famille' }).click();
  await settled(page);
  await expect.poll(() => params(page).get('tag')).toBe('famille');
  await expect(texts(page)).toHaveText(['Balade au bord de la Loire avec Emma.', 'Mariage d’Alice et David à Nantes fictive.']);
  await page.reload();
  await settled(page);
  await expect(entries(page)).toHaveCount(2);
});

test('les filtres avancés restreignent la nature des souvenirs', async ({ page }) => {
  await openJournal(page);
  await page.locator('#journal-advanced > summary').click();
  await page.locator('#journal-kind').selectOption('decision');
  await settled(page);
  await expect(texts(page)).toHaveText(['Nous avons choisi de passer les prochaines vacances à la montagne.', 'Une décision dont seule l’année est connue.']);
  await page.locator('#journal-reset-filters').click();
  await settled(page);
  await expect(entries(page)).toHaveCount(30);
});

test('le documentaire reste hors du fil jusqu’à ce qu’on l’affiche', async ({ page }) => {
  await openJournal(page);
  const documentary = entries(page).filter({ hasText: 'Acte fictif de 1845' });
  await expect(documentary).toHaveCount(0);
  await page.locator('#journal-months').getByRole('button', { name: /Novembre/ }).click();
  await settled(page);
  const reveal = page.getByRole('button', { name: 'Afficher 1 documentaire masqué' });
  await reveal.click();
  await settled(page);
  await expect(documentary).toHaveCount(1);
  await expect(page.locator('#journal-period-heading')).toHaveText('Novembre 2026');
  await expect(page.locator('#journal-show-documentary')).toBeHidden();
  await expect(page.locator('#journal-reset-filters')).toBeInViewport();
  await expect(page.locator('#journal-reset-filters')).toBeFocused();
  await page.locator('#journal-advanced > summary').click();
  await page.locator('#journal-content').selectOption('documentary');
  await settled(page);
  await expect(texts(page)).toHaveText(['Acte fictif de 1845 retrouvé aux archives.']);
  await page.locator('#journal-reset-filters').click();
  await settled(page);
  await expect(page.locator('#journal-content')).toHaveValue('lived');
  await expect(documentary).toHaveCount(0);
  await openJournal(page, '&tag=documentaire');
  await expect(documentary).toHaveCount(1);
});

test('les souvenirs sans date ont leur propre accès', async ({ page }) => {
  await openJournal(page);
  await page.locator('#journal-undated').click();
  await settled(page);
  await expect(texts(page)).toHaveText(['Souvenir sans date connue au sujet de Gaston.']);
});

test('le calendrier rejoint un mois', async ({ page }) => {
  await openJournal(page);
  await page.locator('#journal-months').getByRole('button', { name: /Octobre/ }).click();
  await settled(page);
  await expect(entries(page).first()).toContainText('Souvenir ancien entièrement fictif numéro 28.');
  await expect(page.locator('#journal-entries')).not.toContainText('Balade au bord de la Loire');
});

test('le calendrier rejoint les souvenirs du mois dont le jour est inconnu', async ({ page }) => {
  await openJournal(page);
  const dayless = page.locator('#journal-dayless');
  await expect(dayless).toHaveText('Jour non précisé1');
  await expect(dayless).toHaveAttribute('aria-pressed', 'false');
  await dayless.click();
  await settled(page);
  await expect(dayless).toHaveAttribute('aria-pressed', 'true');
  await expect(texts(page)).toHaveText(['Félix a repris ses cours de piano.']);
  await expect(page.locator('#journal-entries h3')).toBeFocused();
  await expect(page.locator('#journal-status')).not.toContainText('Aucun souvenir');
  // Les jours précis du mois restent accessibles au-dessus.
  await page.locator('#journal-newer').click();
  await settled(page);
  await expect(page.locator('#journal-entries')).toContainText('Balade au bord de la Loire');
  await page.locator('#journal-calendar').getByRole('button', { name: /^14 novembre/ }).click();
  await settled(page);
  await expect(dayless).toHaveAttribute('aria-pressed', 'false');
  // Le bouton suit les filtres et disparaît quand le mois n’en contient pas.
  await searchJournal(page, 'balade');
  await expect(dayless).toBeHidden();
  await searchJournal(page, 'piano');
  await expect(dayless).toBeVisible();
  await openJournal(page);
  await expect(dayless).toBeVisible();
  await page.locator('#journal-prev-month').click();
  await settled(page);
  await expect(dayless).toBeHidden();
});

test('créer, corriger puis supprimer un souvenir', async ({ page }) => {
  const text = unique('Souvenir créé par le test');
  await openJournal(page);
  await page.locator('#journal-add').click();
  const form = page.locator('#journal-create form');
  await form.locator('textarea').first().fill(text);
  // En affichage compact, les détails sont repliés derrière un bouton.
  const details = form.getByRole('button', { name: 'Détails' });
  if (await details.isVisible()) await details.click();
  await form.getByRole('combobox', { name: 'Nature' }).selectOption('event');
  await form.locator('.journal-identity-picker > summary').click();
  await form.getByRole('combobox', { name: 'Rechercher un élément par nom' }).fill('Gaston');
  await form.getByRole('option', { name: /Gaston Exemple/ }).click();
  await expect(form.locator('.journal-create-identities')).toContainText('Gaston Exemple');
  await form.getByRole('button', { name: 'Enregistrer' }).click();
  await expect(page.locator('#journal-create')).toBeHidden();
  await settled(page);

  await expect(entries(page).filter({ hasText: text })).toHaveCount(1);
  // En édition, le texte passe dans un champ : l’entrée est suivie par son identifiant.
  const id = await entries(page).filter({ hasText: text }).getAttribute('data-id');
  const entry = page.locator(`.journal-entry[data-id="${id}"]`);
  await expect(entry.locator('.journal-kind')).toHaveText('Événement');
  await expect(entry.locator('.entity-link')).toHaveText(['Gaston Exemple']);

  const corrected = `${text} (corrigé)`;
  await entry.getByRole('button', { name: 'Modifier' }).click();
  await expect(entry.locator('textarea')).toHaveValue(text);
  await entry.locator('textarea').fill(corrected);
  await entry.getByRole('button', { name: 'Enregistrer' }).click();
  await expect(entry.locator('form')).toHaveCount(0);
  await expect(entry.locator('.journal-memory-text')).toHaveText(corrected);
  await page.reload();
  await settled(page);
  await expect(entries(page).filter({ hasText: corrected })).toHaveCount(1);

  await entries(page).filter({ hasText: corrected }).getByRole('button', { name: 'Supprimer' }).click();
  await page.locator('#journal-delete-dialog').getByRole('button', { name: /Supprimer/ }).click();
  await expect(entries(page).filter({ hasText: corrected })).toHaveCount(0);
  await page.reload();
  await settled(page);
  await expect(entries(page).filter({ hasText: corrected })).toHaveCount(0);
});

test('@mobile les filtres fermés restent alignés sur petit écran', async ({ page }, { project }) => {
  await openJournal(page);
  await page.locator('#journal-advanced > summary').click();
  const box = selector => page.locator(selector).boundingBox();
  const [person, tag] = [await box('#journal-person-label'), await box('#journal-tag-label')];
  expect(tag.y).toBeCloseTo(person.y, 0);
  expect(tag.height).toBeCloseTo(person.height, 0);
  if (project.name !== 'mobile') return;
  const [content, range] = [await box('#journal-content'), await box('#journal-range > summary')];
  expect(range.width).toBeCloseTo(content.width, 0);
});

test('@mobile le calendrier s’ouvre en panneau sur petit écran', async ({ page }, { project }) => {
  await openJournal(page);
  const toggle = page.locator('#journal-toggle-calendar');
  const calendar = page.locator('#journal-navigation');
  if (project.name === 'mobile') {
    await expect(calendar).toBeHidden();
    await toggle.click();
    await expect(calendar).toBeVisible();
    await page.locator('#journal-close-calendar').click();
    await expect(calendar).toBeHidden();
  } else {
    await expect(toggle).toBeHidden();
    await expect(calendar).toBeVisible();
  }
  await expect(entries(page).first()).toBeVisible();
});
