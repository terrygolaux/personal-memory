'use strict';
const { test, expect, unique, explore, graphNode } = require('./fixtures.cjs');

const detail = page => page.locator('#detail');
async function save(page, justification) {
  const form = detail(page).locator('form');
  // Toute écriture exige une source ; une correction peut aussi demander sa justification.
  for (const field of await form.locator('textarea[required]').all()) if (!await field.inputValue()) await field.fill(justification);
  // La fiche enregistre directement ; les autres formulaires passent par un récapitulatif.
  const review = form.getByRole('button', { name: 'Vérifier les changements' });
  if (await review.count()) {
    await review.click();
    await expect(form.getByRole('region', { name: 'Changements à enregistrer' })).toBeVisible();
  }
  await form.getByRole('button', { name: 'Enregistrer' }).click();
  await expect(detail(page).locator('form')).toHaveCount(0);
}

test('modifier les alias d’une identité', async ({ page }) => {
  const alias = unique('Alias fictif');
  await explore(page, 'Karim Collègue');
  await detail(page).getByRole('button', { name: 'Modifier', exact: true }).click();
  await detail(page).getByRole('textbox', { name: /Alias/ }).fill(alias);
  await save(page, 'Alias ajouté par le test de bout en bout.');
  await expect(detail(page)).toContainText(`Aussi nommé·e : ${alias}`);
  await page.goto('/graph/?section=explorer');
  await page.getByRole('searchbox', { name: 'Nom ou alias' }).fill(alias);
  await expect(page.locator('#search-panel').getByRole('button', { name: /Karim Collègue/ })).toBeVisible();
});

test('ajouter, corriger puis supprimer une relation typée', async ({ page }) => {
  await explore(page, 'Gaston Exemple');
  await expect(graphNode(page, 'Karim Collègue')).toHaveCount(0);
  const relation = () => detail(page).locator('article').filter({ hasText: 'Gaston Exemple → Karim Collègue' });

  await test.step('ajout', async () => {
    await detail(page).getByText('Ajouter et organiser').click();
    await detail(page).getByRole('button', { name: 'Ajouter une relation' }).click();
    const form = detail(page).locator('form');
    await form.getByRole('combobox', { name: /Type de relation/ }).selectOption('TRAVAILLE_AVEC');
    await form.getByRole('searchbox', { name: 'Vers' }).fill('Karim');
    await form.locator('.picker-result', { hasText: 'Karim Collègue' }).click();
    await form.getByRole('textbox', { name: 'Début connu' }).fill('2024');
    await form.getByRole('textbox', { name: 'Ancienneté (ans)' }).fill('2');
    await form.getByRole('combobox', { name: 'Équipe' }).selectOption({ label: 'Support' });
    await save(page, 'Relation fictive ajoutée par le test.');
    await expect(graphNode(page, 'Karim Collègue')).toBeVisible();
    await expect(relation()).toContainText('Support');
  });

  await test.step('correction', async () => {
    await relation().getByRole('button', { name: 'Corriger' }).click();
    await detail(page).locator('form').getByRole('textbox', { name: /Fin connue/ }).fill('2025');
    await save(page, 'Fin de collaboration fictive.');
    await expect(relation()).toBeVisible();
    await relation().getByRole('button', { name: 'Détails' }).click();
    await expect(detail(page).getByRole('heading', { name: 'Travaille avec' })).toBeVisible();
    await expect(detail(page)).toContainText('Du 2024 au 2025');
    await expect(detail(page)).toContainText('Version actuelle : 2');
    await expect(detail(page)).toContainText('Relation fictive ajoutée par le test.');
    await detail(page).getByRole('button', { name: 'Revenir à la fiche' }).click();
  });

  await test.step('suppression', async () => {
    page.once('dialog', dialog => dialog.accept());
    await relation().getByRole('button', { name: 'Supprimer' }).click();
    await expect(relation()).toHaveCount(0);
    await expect(graphNode(page, 'Karim Collègue')).toHaveCount(0);
    await expect(detail(page).locator('h2')).toHaveText('Gaston Exemple');
  });
});

test('annuler un formulaire ne modifie rien', async ({ page }) => {
  await explore(page, 'Jules Collègue');
  await detail(page).getByRole('button', { name: 'Modifier', exact: true }).click();
  await detail(page).getByRole('textbox', { name: /Alias/ }).fill('Ne doit pas être enregistré');
  await page.getByRole('button', { name: 'Annuler' }).first().click();
  await expect(detail(page).locator('form')).toHaveCount(0);
  await expect(detail(page)).not.toContainText('Ne doit pas être enregistré');
});
