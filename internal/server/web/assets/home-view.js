'use strict';
// Page d’accueil : une recherche, les quatre vues, les dernières modifications, les informations à compléter et les vues enregistrées.
globalThis.PersonalHome = (() => {
  const $ = id => document.getElementById(id);
  const limit = 5;
  const views = [
    ['explorer', 'Explorer', 'Partir d’une identité et parcourir les liens qui l’entourent.', 'network'],
    ['journal', 'Journal', 'Relire les souvenirs datés, jour après jour.', 'book-open'],
    ['tree', 'Arbre', 'Voir la famille sur plusieurs générations.', 'family-tree'],
    ['gifts', 'Cadeaux', 'Suivre les idées et les cadeaux de chaque occasion.', 'gift'],
  ];
  const dateFormat = new Intl.DateTimeFormat('fr-FR', { dateStyle: 'long' });
  const monthFormat = new Intl.DateTimeFormat('fr-FR', { month: 'long', year: 'numeric' });
  let ui = null, request = 0, active = false;

  function setup(helpers) {
    ui = helpers;
    const cards = $('home-views');
    for (const [name, label, description, icon] of views) {
      const link = ui.text('a', '', 'home-card');
      link.id = `home-open-${name}`;
      link.href = $(`open-${name}`).getAttribute('href');
      const title = ui.text('span', '', 'home-card-title');
      title.append(ui.icon(icon, 'home-card-icon'), document.createTextNode(label));
      link.append(title, ui.text('span', description, 'home-card-copy'));
      ui.followLink(link, () => ui.navigate(link.getAttribute('href')));
      cards.append(link);
    }
    $('home-search-form').addEventListener('submit', event => {
      event.preventDefault();
      ui.searchExplorer($('home-search').value.trim());
    });
    ui.followLink($('home-quality-all'), () => ui.navigate($('home-quality-all').getAttribute('href')));
    $('home-retry').addEventListener('click', () => load());
  }

  function show() {
    // Les liens des cartes suivent ceux de la navigation (dernier arbre ouvert, par exemple).
    for (const [name] of views) $(`home-open-${name}`).href = $(`open-${name}`).getAttribute('href');
    $('home').hidden = false;
    if (!active) { active = true; $('home-search').value = ''; }
    renderSavedViews();
    load();
    loadQuality();
  }

  function hide() {
    active = false; request++;
    $('home').hidden = true;
    $('home-quality').hidden = true;
    $('home-quality-list').replaceChildren();
  }

  function item(child) {
    const element = document.createElement('li');
    element.append(child);
    return element;
  }

  function entityURL(id) {
    return '/graph/?' + new URLSearchParams({ v: '1', root: id, detail: '1' });
  }

  function entityRow(entity) {
    const link = ui.text('a', '', 'home-row');
    link.href = entityURL(entity.id);
    link.append(ui.text('strong', entity.name), ui.text('small', ui.kindLabel(entity.kind)));
    ui.followLink(link, () => ui.navigate(link.getAttribute('href')));
    return item(link);
  }

  function memoryLabel(record) {
    const date = record.journal_date || '';
    // La précision enregistrée est conservée : jour, mois ou année.
    const day = /^\d{4}-\d{2}-\d{2}$/.test(date), month = /^\d{4}-\d{2}$/.test(date);
    if (!day && !month) return date;
    const parsed = new Date(`${day ? date : `${date}-01`}T12:00:00`);
    if (!Number.isFinite(parsed.getTime())) return date;
    return (day ? dateFormat : monthFormat).format(parsed);
  }

  function memoryRow(record) {
    const link = ui.text('a', '', 'home-row home-memory');
    link.href = '/graph/?section=journal';
    const copy = record.text.length > 160 ? `${record.text.slice(0, 157).trimEnd()}…` : record.text;
    link.append(ui.text('span', copy, 'home-memory-text'), ui.text('small', memoryLabel(record)));
    ui.followLink(link, () => ui.navigate(link.getAttribute('href')));
    return item(link);
  }

  function fill(list, items, row, empty) {
    $(list).replaceChildren(...(items.length ? items.map(row) : [ui.text('li', empty, 'home-empty')]));
    $(list).removeAttribute('aria-busy');
  }

  async function load() {
    const current = ++request;
    $('home-error').hidden = true;
    for (const list of ['home-recent-entities', 'home-recent-memories']) $(list).setAttribute('aria-busy', 'true');
    const [entities, memories] = await Promise.allSettled([
      ui.api('entities', { q: '', kind: '', sort: 'activity-desc', cursor: '', limit }),
      ui.api('journal', { limit }),
    ]);
    if (current !== request) return;
    if (entities.status === 'fulfilled') fill('home-recent-entities', (entities.value.items || []).slice(0, limit), entityRow, 'Aucune identité pour l’instant.');
    else $('home-recent-entities').replaceChildren();
    if (memories.status === 'fulfilled') fill('home-recent-memories', (memories.value.items || []).slice(0, limit), memoryRow, 'Aucun souvenir daté pour l’instant.');
    else $('home-recent-memories').replaceChildren();
    const failed = [entities, memories].find(result => result.status === 'rejected');
    if (failed) {
      $('home-error-text').textContent = `Les derniers ajouts n’ont pas pu être chargés. ${failed.reason?.message || ''}`.trim();
      $('home-error').hidden = false;
    }
  }

  // Complément facultatif : une lecture en échec laisse simplement l’encart masqué.
  async function loadQuality() {
    const current = request;
    try {
      const { counts } = await ui.api('quality', { limit:1 });
      if (current !== request) return;
      const rows = globalThis.PersonalQuality.summary(counts);
      $('home-quality-list').replaceChildren(...rows.map(({ label, count, href }) => {
        const link = ui.text('a', '', 'home-quality-row');
        link.href = href;
        link.append(ui.text('span', label), ui.text('strong', String(count)));
        ui.followLink(link, () => ui.navigate(href));
        return item(link);
      }));
      $('home-quality').hidden = !rows.length;
    } catch { if (current === request) $('home-quality').hidden = true; }
  }

  function renderSavedViews() {
    const saved = ui.savedViews();
    $('home-saved').hidden = !saved.length;
    $('home-saved-list').replaceChildren(...saved.map(view => item(ui.button(view.name, () => ui.openView(view), 'secondary'))));
  }

  return { setup, show, hide };
})();
