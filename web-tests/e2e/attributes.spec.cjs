'use strict';
const { test, expect, explore } = require('./fixtures.cjs');

const detail = page => page.locator('#detail');
const form = page => detail(page).locator('form');
const field = (page, name, role = 'textbox') => form(page).getByRole(role, { name, exact: true });
const attribute = (page, label) => detail(page).locator('article').filter({ hasText: label });
const preview = page => form(page).getByRole('region', { name: 'Changements à enregistrer' });

const edit = page => detail(page).getByRole('button', { name: 'Modifier', exact: true }).click();
// Le formulaire de fiche enregistre directement ; seul un champ vidé fait passer par un récapitulatif.
const submit = page => form(page).getByRole('button', { name: 'Enregistrer', exact: true }).click();
async function save(page) {
  await submit(page);
  await expect(form(page)).toHaveCount(0);
}
async function addField(page, label) {
  await form(page).getByRole('combobox', { name: 'Ajouter un champ' }).selectOption({ label });
  await form(page).getByRole('button', { name: 'Ajouter', exact: true }).click();
}

test('un seul formulaire ajoute, corrige puis supprime les attributs d’un véhicule', async ({ page }) => {
  await explore(page, 'Voiture fictive');
  await edit(page);
  await expect(form(page).getByRole('combobox', { name: 'Ajouter un champ' }).locator('option')).toHaveText(['Choisir un champ', 'Année du modèle', 'Immatriculation', 'Vehicle imported']);
  await submit(page);
  await expect(form(page).getByRole('status')).toHaveText('Modifiez au moins un champ avant d’enregistrer.');
  await addField(page, 'Immatriculation');
  await expect(field(page, 'Immatriculation')).toBeFocused();
  await field(page, 'Immatriculation').fill('AB-123-CD');
  await addField(page, 'Vehicle imported');
  await field(page, 'Vehicle imported', 'combobox').selectOption({ label: 'Non' });
  await addField(page, 'Année du modèle');
  await field(page, 'Année du modèle').fill('récent');
  await submit(page);
  await expect(form(page).getByRole('status')).toHaveText('Année du modèle : saisissez un nombre.');
  await field(page, 'Année du modèle').fill('2021');
  await save(page);
  await expect(attribute(page, 'Immatriculation')).toContainText('AB-123-CD');
  await expect(attribute(page, 'Année du modèle')).toContainText('2021');
  await expect(attribute(page, 'Vehicle imported')).toContainText('Non');
  await expect(detail(page).getByRole('button', { name: /^Corriger · (Imm|Ann|Veh)/ })).toHaveCount(0);
  await attribute(page, 'Immatriculation').getByRole('button', { name: /^Détails/ }).click();
  await expect(detail(page)).toContainText('Fiche modifiée depuis Personal Memory, sans source précisée.');
  await detail(page).getByRole('button', { name: 'Revenir à la fiche' }).click();

  await edit(page);
  await field(page, 'Immatriculation').fill('');
  await field(page, 'Année du modèle').fill('2022');
  await field(page, 'Vehicle imported', 'combobox').selectOption({ label: 'Non renseigné' });
  await submit(page);
  await expect(form(page).getByRole('status')).toContainText('supprimées définitivement');
  await expect(preview(page)).toContainText('Immatriculation : AB-123-CD → supprimé définitivement');
  await expect(preview(page)).toContainText('Année du modèle : 2021 → 2022');
  await expect(preview(page)).not.toContainText('Nom :');
  await save(page);
  await expect(attribute(page, 'Immatriculation')).toHaveCount(0);
  await expect(attribute(page, 'Année du modèle')).toContainText('2022');

  // Corriger un attribut suffit à faire remonter l’identité sur l’accueil.
  await page.getByRole('link', { name: 'Personal Memory, accueil' }).click();
  await expect(page.getByRole('heading', { name: 'Dernières identités ajoutées ou modifiées' })).toBeVisible();
  await expect(page.locator('#home-recent-entities li').first()).toContainText('Voiture fictive');
  await page.goBack();

  await edit(page);
  await field(page, 'Année du modèle').fill('');
  await submit(page);
  await expect(preview(page)).toBeVisible();
  await save(page);
  await expect(attribute(page, 'Année du modèle')).toHaveCount(0);
});

test('modifier ensemble l’identité et les attributs d’une personne @mobile', async ({ page }) => {
  await page.goto('/graph/?section=explorer');
  await page.getByRole('searchbox', { name: 'Nom ou alias' }).fill('Jules');
  await page.locator('#search-panel').getByRole('button', { name: /Jules Collègue/ }).click();
  if (await detail(page).isHidden()) await page.getByRole('button', { name: 'Fiche', exact: true }).click();

  await edit(page);
  await form(page).getByRole('textbox', { name: /^Alias/ }).fill('Juju fictif');
  await field(page, 'Sexe', 'combobox').selectOption({ label: 'Masculin' });
  await field(page, 'Date de naissance').fill('4/11/1979');
  await form(page).getByRole('textbox', { name: /Source ou justification/ }).fill('Acte entièrement fictif.');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await save(page);
  await expect(attribute(page, 'Date de naissance')).toContainText('1979');
  await expect(detail(page)).toContainText('Aussi nommé·e : Juju fictif');
  await expect(attribute(page, 'Sexe')).toContainText('Masculin');

  // Depuis les détails, « Corriger » ouvre la fiche sur le bon champ ; la source d’origine est conservée.
  const birth = attribute(page, 'Date de naissance');
  await birth.getByRole('button', { name: /^Détails/ }).click();
  await detail(page).getByRole('button', { name: 'Corriger', exact: true }).click();
  await expect(field(page, 'Date de naissance')).toBeFocused();
  await field(page, 'Date de naissance').fill('1979-11');
  await save(page);
  await birth.getByRole('button', { name: /^Détails/ }).click();
  await expect(detail(page)).toContainText('1979-11');
  await expect(detail(page)).toContainText('Acte entièrement fictif.');
  await detail(page).getByRole('button', { name: 'Revenir à la fiche' }).click();

  await edit(page);
  await form(page).getByRole('textbox', { name: /^Alias/ }).fill('');
  await field(page, 'Sexe', 'combobox').selectOption({ label: 'Non renseigné' });
  await field(page, 'Date de naissance').fill('');
  await submit(page);
  for (const line of ['Sexe : Masculin → supprimé définitivement', 'Alias : Juju fictif → aucun']) await expect(preview(page)).toContainText(line);
  await save(page);
  await expect(attribute(page, 'Sexe')).toHaveCount(0);
  await expect(birth).toHaveCount(0);
});

test('une version périmée ne remplace pas la correction d’un autre', async ({ page }) => {
  await explore(page, 'Claire Exemple');
  await page.route('**/graph/api/write/profile', route => route.fulfill({ status: 409, json: { error: 'VERSION_CONFLICT' } }));
  await edit(page);
  await field(page, 'Date de naissance').fill('1933');
  await submit(page);
  await expect(form(page).getByRole('status')).toContainText('Cette information a changé');
  await expect(field(page, 'Date de naissance')).toBeEditable();
  await detail(page).getByRole('button', { name: 'Annuler' }).click();
  await expect(attribute(page, 'Date de naissance')).toContainText('1932');
});

test('un résultat incertain fige le formulaire pour réessayer à l’identique', async ({ page }) => {
  await explore(page, 'Claire Exemple');
  const keys = [];
  await page.route('**/graph/api/write/profile', route => { keys.push(route.request().postDataJSON().request_key); return keys.length === 1 ? route.abort() : route.continue(); });
  await edit(page);
  await field(page, 'Date de naissance').fill('1933');
  await submit(page);
  await expect(form(page).getByRole('status')).toContainText('n’a pas pu être confirmé');
  await expect(form(page).getByRole('button', { name: 'Enregistrer', exact: true })).toHaveCount(0);
  await expect(form(page).locator('.edit-fields').first()).toHaveAttribute('inert', '');
  await form(page).getByRole('button', { name: 'Réessayer le même enregistrement' }).click();
  await expect(form(page)).toHaveCount(0);
  expect(keys).toHaveLength(2);
  expect(keys[1]).toBe(keys[0]);
  await expect(attribute(page, 'Date de naissance')).toContainText('1933');

  // Rétablit la donnée partagée.
  await edit(page);
  await field(page, 'Date de naissance').fill('1932');
  await save(page);
  await expect(attribute(page, 'Date de naissance')).toContainText('1932');
});

test('le calendrier remplit un jour précis sans empêcher une date partielle @mobile', async ({ page }) => {
  await explore(page, 'Claire Exemple');
  if (await detail(page).isHidden()) await page.getByRole('button', { name: 'Fiche', exact: true }).click();
  await edit(page);
  const open = form(page).getByRole('button', { name: 'Choisir Date de naissance dans un calendrier' });
  await expect(open).toBeVisible();
  // Le sélecteur natif ne se pilote pas ; on remplit directement le champ date qu’il ouvre.
  await form(page).locator('.date-entry-native').fill('1932-05-17');
  await expect(field(page, 'Date de naissance')).toHaveValue('1932-05-17');
  await expect(field(page, 'Date de naissance')).toBeFocused();
  await expect(field(page, 'Date de naissance')).toBeEditable();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  // Rien n’est enregistré : d’autres tests partagent cette fiche.
  await detail(page).getByRole('button', { name: 'Annuler' }).click();
  await expect(form(page)).toHaveCount(0);
});

test('la notice d’un appareil s’ouvre par un lien, sauf si l’adresse n’est pas en HTTPS', async ({ page }) => {
  const url = 'https://example.test/notice.pdf';
  await explore(page, 'Ordinateur fictif');
  const notice = attribute(page, 'Notice');
  const link = notice.getByRole('link', { name: 'Ouvrir la notice (nouvel onglet)' });
  await expect(link).toHaveAttribute('href', url);
  await expect(link).toHaveAttribute('target', '_blank');
  await expect(link).toHaveAttribute('rel', 'noopener noreferrer');

  await edit(page);
  await expect(field(page, 'Notice')).toHaveValue(url);
  await field(page, 'Notice').fill('javascript:alert(1)');
  await save(page);
  await expect(notice).toContainText('javascript:alert(1)');
  await expect(notice.getByRole('link')).toHaveCount(0);

  await edit(page);
  await field(page, 'Notice').fill(url);
  await save(page);
  await expect(link).toHaveAttribute('href', url);
});
