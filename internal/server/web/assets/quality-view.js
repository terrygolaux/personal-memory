'use strict';
// Page « Qualité du graphe » : informations à compléter et signaux à vérifier.
globalThis.PersonalQuality = (() => {
  const $ = id => document.getElementById(id);
  const ASSISTANT = 'La date ne se saisit pas encore ici : dictez-la à un assistant relié à Personal Memory.';
  const groups = [
    ['À compléter', [
      ['birth', 'Naissances manquantes', 'Personnes sans date de naissance. Celles qui ont un lien familial viennent en premier.', '« Saisir la date » l’ajoute sans quitter la liste. Une année ou un mois suffit.'],
      ['undated', 'Souvenirs sans date', 'Souvenirs sans date ni période de validité. Un fait durable peut rester sans date.', ASSISTANT],
      ['possession', 'Possessions à préciser', 'Possessions dont la situation est inconnue ou n’a pas été renseignée.', '« Corriger » ouvre directement la relation concernée, sur sa situation.'],
    ]],
    ['À vérifier', [
      ['conflicts', 'Naissances contradictoires', 'Plusieurs dates de naissance incompatibles pour une même personne. Une date plus précise ne contredit pas une année seule.', 'Comparez les sources depuis la fiche avant de corriger.'],
      ['isolated', 'Identités isolées', 'Aucune relation, aucun attribut ni souvenir enregistré, y compris en contexte. Une identité isolée peut être utile.', ''],
      ['source', 'Sources manquantes', 'Source absente de la version actuelle. Elle peut exister dans un souvenir lié ou une ancienne version.', ''],
      ['duplicates', 'Doublons possibles', 'Même nom et même type. Deux homonymes peuvent être distincts ; les variantes proches et les alias ne sont pas comparés.', ''],
    ]],
  ];
  const categories = groups.flatMap(([, entries]) => entries);
  const pageSize = 20, maximum = 50;
  let ui = null, category = '', cursor = '', request = 0, items = new Map(), counts = null, resume = null;

  const url = name => '/graph/?' + new URLSearchParams({ section:'quality', category:name });
  const known = name => categories.some(([key]) => key === name) ? name : categories[0][0];

  function setup(helpers) {
    ui = helpers;
    for (const [title, entries] of groups) {
      const group = ui.text('div', '', 'quality-group'), list = document.createElement('ul');
      for (const [key, label] of entries) {
        const link = ui.text('a', '', 'quality-category'), row = document.createElement('li');
        link.id = `quality-category-${key}`;
        link.href = url(key);
        link.append(ui.text('span', label), ui.text('span', '', 'quality-count'));
        ui.followLink(link, () => ui.navigate(link.getAttribute('href')));
        row.append(link);
        list.append(row);
      }
      group.append(ui.text('h2', title), list);
      $('quality-categories').append(group);
    }
    $('quality-more').addEventListener('click', () => cursor ? loadMore() : reload());
  }

  function show(name) {
    const visible = !$('quality').hidden, next = known(name), changed = next !== category;
    $('quality').hidden = false;
    const restored = !visible && resume?.category === next ? resume : null;
    resume = null;
    category = next;
    drawCategories();
    const [, label, explanation, action] = categories.find(([key]) => key === category);
    $('quality-list-title').textContent = label;
    $('quality-explanation').textContent = explanation;
    $('quality-action').textContent = action;
    $('quality-action').hidden = !action;
    if (!visible) $('quality-title').focus({ preventScroll:true });
    else if (changed) $('quality-list-title').focus();
    return reload(restored);
  }

  function hide() {
    request++;
    $('quality').hidden = true;
    items = new Map(); cursor = ''; category = '';
    $('quality-list').replaceChildren();
    $('quality-status').textContent = '';
  }

  // Session terminée : aucun signal ni position ne doit survivre.
  function reset() {
    counts = resume = null;
    hide();
    if (ui) drawCategories();
  }

  function drawCategories() {
    for (const [key] of categories) {
      const link = $(`quality-category-${key}`);
      link.querySelector('.quality-count').textContent = counts ? String(counts[key] || 0) : '';
      if (key === category) link.setAttribute('aria-current', 'page');
      else link.removeAttribute('aria-current');
    }
  }

  function description(item) {
    if (item.category === 'memory') return ui.recordKinds[item.kind] || item.kind;
    if (category === 'possession') return item.detail === 'inconnue' ? 'Situation inconnue' : 'Situation non renseignée';
    if (item.category === 'assertion') return item.kind === 'attribute' ? 'Attribut' : 'Relation';
    if (category === 'birth' && item.detail) return `Année estimée : ${item.detail}`;
    if (category === 'conflicts') return `Dates enregistrées : ${item.detail}`;
    return ui.kindLabel(item.kind);
  }

  function entry(item) {
    const row = ui.text('li', '', 'quality-entry'), copy = ui.text('div', '', 'quality-entry-copy'), actions = ui.text('div', '', 'quality-entry-actions');
    row.dataset.key = `${item.category}:${item.id}`;
    const title = item.category === 'assertion' && category === 'source' ? ui.typeLabel(item.kind, item.label) : item.label;
    copy.append(ui.text('strong', title), ui.text('small', description(item)));
    const position = () => ({ category, count:items.size, key:row.dataset.key, index:[...items.keys()].indexOf(row.dataset.key) });
    const leave = history => {
      resume = position();
      ui.open(item, { history, back:url(category) });
    };
    const [label, edit] = { birth:['Saisir la date', ui.addBirth], possession:['Corriger', ui.correct] }[category] || [];
    if (edit && ui.canWrite()) {
      const open = ui.button(label, async () => {
        const here = position();
        open.disabled = true;
        await edit(item, () => reload(here));
        open.disabled = false;
      });
      open.setAttribute('aria-label', `${label} · ${title}`);
      actions.append(open);
    }
    if (item.entity_id) {
      const link = ui.text('a', 'Ouvrir la fiche', 'button');
      link.href = ui.entityURL(item.entity_id);
      link.setAttribute('aria-label', `Ouvrir la fiche · ${title}`);
      ui.followLink(link, () => leave(false));
      actions.append(link);
    }
    if (item.category !== 'entity') {
      const sources = ui.button(item.entity_id ? 'Sources' : 'Examiner', () => leave(true), item.entity_id ? 'quiet' : 'secondary');
      sources.setAttribute('aria-label', `${sources.textContent} · ${title}`);
      actions.append(sources);
    }
    row.append(copy, actions);
    return row;
  }

  function drawStatus() {
    const total = counts?.[category] || 0;
    $('quality-status').textContent = !total ? 'Rien à signaler dans cette catégorie.'
      : cursor ? `${items.size} affichés sur ${total}.` : `${total} ${total > 1 ? 'résultats' : 'résultat'}.`;
    $('quality-more').hidden = !cursor;
    $('quality-more').textContent = 'Charger la suite';
  }

  const page = limit => ui.api('quality', { category, cursor, limit });

  function accept(result) {
    counts = result.counts;
    cursor = result.next_cursor || '';
    for (const item of result.items || []) {
      const key = `${item.category}:${item.id}`;
      if (items.has(key)) continue;
      items.set(key, item);
      $('quality-list').append(entry(item));
    }
    drawCategories();
    drawStatus();
  }

  async function read(action) {
    const current = ++request, list = $('quality-list'), more = $('quality-more');
    list.setAttribute('aria-busy', 'true');
    more.disabled = true;
    try {
      await action(() => current === request);
    } catch {
      if (current !== request) return;
      cursor = '';
      more.hidden = false;
      more.textContent = 'Actualiser la liste';
      $('quality-status').textContent = 'La liste n’a pas pu être lue entièrement. Le graphe a peut-être changé : actualisez-la.';
    } finally {
      if (current === request) { more.disabled = false; list.removeAttribute('aria-busy'); }
    }
  }

  function reload(restored = null) {
    items = new Map(); cursor = '';
    $('quality-list').replaceChildren();
    $('quality-more').hidden = true;
    $('quality-status').textContent = 'Analyse du graphe…';
    return read(async alive => {
      // Au retour d’une fiche, relire autant de résultats qu’avant : la correction a pu en retirer.
      do {
        const result = await page(restored ? Math.min(maximum, Math.max(pageSize, restored.count - items.size)) : pageSize);
        if (!alive()) return;
        accept(result);
      } while (restored && cursor && items.size < restored.count);
      if (restored) focusEntry(restored);
    });
  }

  function loadMore() {
    const position = items.size;
    return read(async alive => {
      const result = await page(pageSize);
      if (!alive()) return;
      accept(result);
      $('quality-list').children[position]?.querySelector('a,button')?.focus();
    });
  }

  function focusEntry({ key, index }) {
    const rows = [...$('quality-list').children];
    const row = rows.find(candidate => candidate.dataset.key === key) || rows[Math.min(index, rows.length - 1)];
    if (!row) return;
    row.scrollIntoView({ block:'center' });
    row.querySelector('a,button')?.focus({ preventScroll:true });
  }

  /** Résumé pour l’accueil : une ligne par information à compléter, une seule pour les signaux à vérifier. */
  function summary(values) {
    const [missing, review] = groups.map(([, entries]) => entries);
    const rows = missing.map(([key, label]) => ({ label, count:values[key] || 0, href:url(key) }));
    const first = review.find(([key]) => values[key]);
    if (first) rows.push({ label:'À vérifier', count:review.reduce((sum, [key]) => sum + (values[key] || 0), 0), href:url(first[0]) });
    return rows.filter(row => row.count);
  }

  return { setup, show, hide, reset, summary, url };
})();
