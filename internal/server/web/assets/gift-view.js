'use strict';
globalThis.PersonalGifts = (() => {
  const giftType = 'A_PRIS_CADEAU_POUR';
  const contributionType = 'CONTRIBUE_AU_CADEAU';
  const donorKinds = ['person', 'foyer'];
  const maxDonors = 16;
  const propertyOrder = ['cadeau', 'statut', 'occasion', 'annee', 'prix_eur', 'details', 'url'];
  const displayOrder = ['statut', 'prix_eur', 'part_eur', 'details', 'occasion', 'annee', 'url'];
  // Parcours d’un cadeau, dans l’ordre ; « delegated » est suivi par quelqu’un d’autre.
  const statusOrder = ['idea', 'ordered', 'received', 'wrapped', 'gifted', 'delegated'];
  const noStatus = 'none';
  // Valeur de filtre pour les cadeaux sans occasion ; une occasion ou une année vide signifie « Toutes ».
  const noOccasion = '~none';
  const retiredProperties = new Set(['cadeau', 'emballe']);
  const displayStorage = 'personal-memory.graph.gift-properties.v3';
  const groupingStorage = 'personal-memory.graph.gift-grouping.v1';
  const groupings = ['recipient', 'donor', 'status', 'none'];
  const euros = new Intl.NumberFormat('fr-FR', { style: 'currency', currency: 'EUR' });
  const collator = new Intl.Collator('fr', { sensitivity: 'base' });
  const peopleList = new Intl.ListFormat('fr');
  const donorFilter = { label: 'Donateurs', search: 'gift-donor-search', list: 'gift-selected-donors', parameter: 'root', selected: new Map() };
  const recipientFilter = { label: 'Destinataires', search: 'gift-recipient-search', list: 'gift-selected-recipients', parameter: 'recipient', selected: new Map() };
  const identityFilters = [donorFilter, recipientFilter];

  function readFilters(parameters, uuid, currentYear) {
    const roots = [...new Set(parameters.getAll('root').filter(Boolean).map(id => id.toLowerCase()))];
    const occasion = (parameters.get('occasion') ?? 'Noël').trim();
    const year = (parameters.get('year') ?? String(currentYear)).trim();
    const included = [...new Set(parameters.getAll('recipient').map(id => id.toLowerCase()))];
    const excluded = [...new Set(parameters.getAll('exclude').map(id => id.toLowerCase()))];
    // Les anciens liens « wrapped=yes » ouvrent le statut Emballé.
    const requested = parameters.get('status') ?? (parameters.get('wrapped') === 'yes' ? 'wrapped' : '');
    const status = [...statusOrder, noStatus].includes(requested) ? requested : '';
    return {
      roots, occasion, year, included, excluded, status,
      valid: roots.length <= maxDonors && roots.every(uuid) && occasion.length <= 160 &&
        (!year || (/^[0-9]{1,4}$/.test(year) && Number(year) > 0)) && included.every(uuid) && excluded.every(uuid),
    };
  }

  function viewURL({ roots, occasion, year, included, excluded, status }) {
    const query = new URLSearchParams({ section: 'gifts' });
    for (const id of [...roots].sort()) query.append('root', id);
    query.set('occasion', occasion);
    query.set('year', year && String(Number(year)));
    for (const id of [...included].sort()) query.append('recipient', id);
    for (const id of [...excluded].sort()) query.append('exclude', id);
    if (status) query.set('status', status);
    return '/graph/?' + query;
  }

  function matchesPeriod(properties = {}, { occasion, year }) {
    return (!occasion || (occasion === noOccasion ? !properties.occasion : properties.occasion === occasion)) &&
      (!year || properties.annee === Number(year));
  }

  function periodLabel({ occasion, year }) {
    const name = occasion === noOccasion ? 'Sans occasion' : occasion;
    if (name) return year ? `${name} ${Number(year)}` : `${name} · toutes les années`;
    return year ? `Toutes les occasions ${Number(year)}` : 'Tous les cadeaux';
  }

  /** Occasions et années présentes dans les cadeaux des personnes choisies. */
  function periodChoices(assertions) {
    const occasions = new Set(), years = new Set();
    for (const { properties } of assertions) {
      if (properties?.occasion) occasions.add(properties.occasion);
      if (Number.isInteger(properties?.annee)) years.add(properties.annee);
    }
    return { occasions: [...occasions].sort(collator.compare), years: [...years].sort((a, b) => b - a).map(String) };
  }

  function giftTitle(assertions) {
    return [...new Set(assertions.map(assertion => assertion.properties?.cadeau).filter(title => typeof title === 'string' && title.trim()))].join(' · ');
  }

  function profileTitle(profile) {
    const { entity, assertions } = profile;
    if (entity.kind !== 'cadeau_commun') return entity.name;
    return giftTitle(assertions.filter(assertion => assertion.type === giftType && assertion.context_id === entity.id)) || entity.name;
  }

  async function readPages(read) {
    const seen = new Set();
    let cursor = '';
    for (let page = 0; page < 100; page++) {
      cursor = (await read(cursor)) || '';
      if (!cursor) return;
      if (seen.has(cursor)) break;
      seen.add(cursor);
    }
    throw new Error('La lecture des résultats est incomplète.');
  }

  async function readExploration(api, signal, labels, id, filter, consume, at = '') {
    await readPages(async cursor => {
      const page = await api('exploration', { id, filter: JSON.stringify(filter), cursor, at }, signal);
      for (const entity of [page.entity, ...(page.related_entities || [])]) labels.set(entity.id, entity);
      for (const assertion of page.assertions.items) consume(assertion);
      return page.assertions.next_cursor;
    });
  }

  /** Tous les cadeaux des personnes choisies : ils alimentent les listes et le filtre « Sans occasion ». */
  async function readAssignments(api, { roots, included, excluded }, signal) {
    const labels = new Map(), assertions = new Map();
    const anchors = roots.length ? roots : included;
    const filter = { relations: [giftType], direction: roots.length ? 'out' : 'in' };
    for (let offset = 0; offset < anchors.length; offset += 4) {
      await Promise.all(anchors.slice(offset, offset + 4).map(id =>
        readExploration(api, signal, labels, id, filter, assertion => assertions.set(assertion.id, assertion))));
    }
    const choices = periodChoices([...assertions.values()].filter(({ object_id: id }) =>
      !excluded.includes(id) && (!included.length || included.includes(id))));
    return { labels, assertions: [...assertions.values()], choices };
  }

  async function loadGifts(api, filters, signal) {
    const contributors = new Map();
    const now = new Date().toISOString();
    const { labels, assertions, choices } = await readAssignments(api, filters, signal);
    const donors = filters.roots.map(id => labels.get(id));
    if (donors.some(donor => !donorKinds.includes(donor?.kind) || donor.merged_into)) {
      throw Object.assign(new Error('Choisissez une personne ou un foyer pour afficher ses cadeaux.'), { missing: true });
    }

    const matching = assertions.filter(assertion => matchesPeriod(assertion.properties, filters));
    const { groups, recipientIds } = groupGifts(matching, labels, filters);
    const contexts = [...groups.values()].filter(gift => gift.common);
    for (let offset = 0; offset < contexts.length; offset += 4) {
      await Promise.all(contexts.slice(offset, offset + 4).map(async ({ id }) => {
        const parts = [];
        await readExploration(api, signal, labels, id, { relations: [contributionType], direction: 'in' }, assertion => parts.push(assertion), now);
        contributors.set(id, parts);
      }));
    }

    const candidates = new Set([...recipientIds, ...filters.included, ...filters.excluded]);
    const unresolved = [...candidates].filter(id => !labels.has(id));
    for (let offset = 0; offset < unresolved.length; offset += 4) {
      await Promise.all(unresolved.slice(offset, offset + 4).map(async id => {
        try {
          const { entity } = await api(`entities/${id}`, { limit: 1, graph_limit: 1 }, signal);
          if (entity?.id === id) labels.set(id, entity);
        } catch (error) {
          if (signal.aborted) throw error;
        }
      }));
    }

    const recipients = [...candidates].map(id => labels.get(id) || { id, name: 'Destinataire indisponible' });
    return { donors, choices, gifts: giftDisplayData(groups, labels, contributors, new Set(filters.excluded)), recipients: recipients.sort((a, b) => collator.compare(a.name, b.name)) };
  }

  function groupContributions(parts) {
    const shares = new Map();
    for (const assertion of parts) {
      const subject = assertion.subject_id;
      if (!shares.has(subject)) shares.set(subject, new Set());
      const part = assertion.properties?.part_eur;
      if (Number.isFinite(part)) shares.get(subject).add(part);
    }
    return shares;
  }

  function groupGifts(assertions, labels, { included = [], excluded = [] } = {}) {
    const recipientIds = new Set();
    const groups = new Map();
    const allowed = new Set(included);
    const hidden = new Set(excluded);
    for (const assertion of assertions) {
      const { id, object_id: recipient, context_id: context } = assertion;
      recipientIds.add(recipient);
      if (hidden.has(recipient) || (allowed.size && !allowed.has(recipient))) continue;
      const common = labels.get(context)?.kind === 'cadeau_commun';
      const key = common ? context : id;
      if (!groups.has(key)) groups.set(key, { id: key, common, assertions: [], recipientIds: new Set() });
      const gift = groups.get(key);
      gift.assertions.push(assertion);
      gift.recipientIds.add(recipient);
    }

    return { groups, recipientIds };
  }

  function giftDisplayData(groups, labels, contributors, excludedDonors = new Set()) {
    const label = id => labels.get(id) || { id, name: 'Destinataire indisponible' };
    const sortPeople = ids => [...ids].map(label).sort((a, b) => collator.compare(a.name, b.name));
    return [...groups.values()].map(gift => {
      const parts = contributors.get(gift.id) || [];
      const shares = groupContributions(parts.filter(part => !excludedDonors.has(part.subject_id)));
      const attributed = new Set(gift.assertions.map(assertion => assertion.subject_id));
      const people = [...sortPeople(attributed), ...sortPeople([...shares.keys()].filter(id => !attributed.has(id)))];
      gift.assertions.sort((a, b) => collator.compare(label(a.subject_id).name, label(b.subject_id).name));
      return {
        id: gift.id, common: gift.common, assertions: gift.assertions, recipients: sortPeople(gift.recipientIds),
        title: giftTitle(gift.assertions) || (gift.common ? label(gift.id).name : 'Cadeau sans nom'),
        donors: people.map(entity => ({ ...entity, amounts: [...(shares.get(entity.id) || [])] })),
        contributions: parts.map(part => ({ id:part.id, version:part.version, donor:label(part.subject_id), part:part.properties?.part_eur }))
          .sort((a, b) => collator.compare(a.donor.name, b.donor.name)),
      };
    }).sort((a, b) => collator.compare(a.recipients[0].name, b.recipients[0].name) || collator.compare(a.title, b.title));
  }

  let ui, request, parameters, appliedURL, shared;
  let displayedProperties = new Set(['statut', 'part_eur']);
  let visibleGifts = [];
  let visibleGroups = [];
  let grouping = 'recipient';
  let allGifts = [];
  let statusFilter = '';
  // Un cadeau dont on vient de changer le statut reste visible jusqu’au prochain filtrage.
  const pinnedGifts = new Set();
  const $ = id => document.getElementById(id);
  function node(tag, className, value) {
    const element = document.createElement(tag);
    if (className) element.className = className;
    if (value) element.textContent = value;
    return element;
  }
  function profileURL(id) {
    return '/graph/?' + new URLSearchParams({ v: '1', root: id, detail: '1' });
  }
  function productLink(raw) {
    try {
      const url = new URL(raw);
      if (url.protocol !== 'https:' && url.protocol !== 'http:') return null;
      if (shared && url.origin === location.origin && url.pathname.startsWith('/graph')) return null;
      const link = node('a', '', 'Voir le produit');
      link.href = url.href;
      return link;
    } catch { return null; }
  }

  function propertyField(name, values) {
    const field = node('div', ['details', 'url'].includes(name) ? 'gift-property-wide' : '');
    field.append(node('dt', '', ui.propertyPresentation(giftType, name).label));
    for (const value of values) {
      const definition = node('dd');
      const link = name === 'url' && productLink(value);
      definition.append(link || document.createTextNode(ui.formatProperty(giftType, name, value)));
      field.append(definition);
    }
    return field;
  }

  function giftProperties(assertion, recipient, gift, title = 'Propriétés du cadeau') {
    const section = node('section', 'gift-record');
    const header = node('header', 'gift-record-heading');
    header.append(node('h2', '', title));
    if (ui.canWrite()) {
      const edit = node('button', 'secondary', 'Modifier le cadeau');
      edit.type = 'button';
      edit.addEventListener('click', () => {
        const scope = readFilters(parameters, ui.GraphURL.uuid, new Date().getFullYear());
        const codonors = gift.common ? gift.contributions.filter(row => row.donor.id !== assertion.subject_id) : null;
        ui.editGift(assertion, recipient, scope, codonors, () => refreshGifts(gift.id));
      });
      header.append(edit);
    }
    section.append(header);
    const properties = assertion.properties || {};
    const fields = node('dl', 'gift-properties');
    for (const name of new Set([...propertyOrder, ...Object.keys(properties)])) {
      if (Object.hasOwn(properties, name)) fields.append(propertyField(name, [properties[name]]));
    }
    if (fields.childElementCount) section.append(fields);
    else section.append(node('p', '', 'Aucune propriété renseignée.'));
    return section;
  }

  function cardProperties(gift) {
    const fields = node('dl', 'gift-properties gift-card-properties');
    for (const name of new Set([...displayOrder, ...displayedProperties])) {
      if (name === 'statut' || name === 'part_eur' || name === 'prix_eur' || retiredProperties.has(name) || !displayedProperties.has(name)) continue;
      const values = new Set(gift.assertions.map(assertion => assertion.properties?.[name]));
      values.delete(undefined);
      values.delete(null);
      values.delete('');
      if (values.size) fields.append(propertyField(name, values));
    }
    return fields;
  }

  function giftRow(gift, expanded) {
    const row = node('li', gift.common ? 'gift-row gift-row-common' : 'gift-row');
    row.dataset.gift = gift.id;
    const donors = node('ul', 'gift-donors');
    donors.setAttribute('aria-label', 'Donateurs');
    for (const donor of gift.donors) {
      const chip = node('li', 'gift-person');
      chip.append(node('span', '', donor.name));
      if (donor.amounts.length) {
        const part = node('span', 'gift-part', 'Part ' + donor.amounts.map(amount => euros.format(amount)).join(' / '));
        part.hidden = !displayedProperties.has('part_eur');
        chip.append(part);
      }
      donors.append(chip);
    }
    const card = node('div', 'gift-card');
    const summary = node('button', 'gift-summary');
    summary.type = 'button';
    summary.setAttribute('aria-expanded', String(expanded));
    summary.append(node('span', 'gift-name', gift.title));
    if (gift.common) summary.append(node('span', 'gift-badge gift-common-badge', 'Commun'));
    const detail = node('div', 'gift-detail');
    detail.id = `gift-detail-${gift.id}`;
    detail.hidden = !expanded;
    summary.setAttribute('aria-controls', detail.id);
    summary.addEventListener('click', () => {
      detail.hidden = !detail.hidden;
      summary.setAttribute('aria-expanded', String(!detail.hidden));
    });
    for (const assertion of gift.assertions) {
      const recipient = gift.recipients.find(entity => entity.id === assertion.object_id);
      const donor = gift.donors.find(entity => entity.id === assertion.subject_id);
      const title = gift.assertions.length > 1 ? `${donor.name} → ${recipient.name}` : undefined;
      detail.append(giftProperties(assertion, recipient, gift, title));
    }
    if (!shared) {
      const profile = node('a', '', gift.common ? 'Ouvrir la fiche du cadeau commun' : 'Ouvrir la fiche du destinataire');
      profile.href = profileURL(gift.common ? gift.id : gift.recipients[0].id);
      detail.append(profile);
    }
    card.append(summary);

    const recipients = node('ul', 'gift-recipients');
    recipients.setAttribute('aria-label', 'Destinataires');
    for (const recipient of gift.recipients) recipients.append(node('li', 'gift-person', recipient.name));
    row.append(donors, card, recipients, detail);
    return row;
  }

  function fillExclusions(recipients, excluded) {
    const display = new Map(recipients.map(entity => [entity.id, entity.name]));
    for (const id of excluded) {
      if (!display.has(id)) display.set(id, 'Destinataire indisponible');
    }
    const list = $('gift-recipient-options');
    list.replaceChildren();
    const selected = new Set(excluded);
    for (const [id, label] of display) {
      const row = node('label');
      const field = node('input');
      field.type = 'checkbox';
      field.name = 'exclude';
      field.value = id;
      field.checked = selected.has(id);
      row.append(field, node('span', '', label));
      list.append(row);
    }
    $('gift-exclusions').hidden = !display.size;
    updateExclusionCount();
  }

  function updateExclusionCount() {
    const count = $('gift-recipient-options').querySelectorAll('input:checked').length;
    $('gift-exclusion-count').textContent = count ? '(' + count + ')' : '';
  }

  function fillSelect(id, selected, options) {
    const select = $(id);
    select.replaceChildren(...options.map(([value, label]) => {
      const option = node('option', '', label);
      option.value = value;
      return option;
    }));
    select.value = selected;
  }

  function fillPeriodChoices({ occasion, year }, { occasions, years } = { occasions: [], years: [] }) {
    // La valeur filtrée reste proposée, même sans aucun cadeau correspondant.
    const names = new Set(occasions), numbers = new Set(years);
    if (occasion && occasion !== noOccasion) names.add(occasion);
    if (year) numbers.add(String(Number(year)));
    fillSelect('gift-occasion', occasion, [['', 'Toutes'], ...[...names].sort(collator.compare).map(name => [name, name]), [noOccasion, 'Sans occasion']]);
    fillSelect('gift-year', year && String(Number(year)), [['', 'Toutes'], ...[...numbers].sort((a, b) => b - a).map(value => [value, value])]);
  }

  function formFilters() {
    const query = new URLSearchParams(new FormData($('gift-filters')));
    for (const { parameter, selected } of identityFilters) {
      for (const id of selected.keys()) query.append(parameter, id);
    }
    if (statusFilter) query.set('status', statusFilter);
    return readFilters(query, ui.GraphURL.uuid, new Date().getFullYear());
  }

  let choicesRead = 0;
  async function refreshPeriodChoices(controller) {
    const turn = ++choicesRead;
    const { roots, included, excluded } = formFilters();
    try {
      const { choices } = await readAssignments(ui.api, { roots, included, excluded }, controller.signal);
      if (turn !== choicesRead || controller.signal.aborted || request !== controller) return;
      const { occasion, year } = formFilters();
      fillPeriodChoices({ occasion, year }, choices);
    } catch { /* Les listes restent inchangées ; « Appliquer » signalera l’erreur. */ }
  }

  function renderIdentitySelection(filter) {
    const list = $(filter.list);
    list.replaceChildren();
    list.hidden = !filter.selected.size;
    const search = $(filter.search).querySelector('input');
    if (search) search.placeholder = filter.selected.size ? 'Ajouter une personne ou un foyer…' : 'Personne ou foyer…';
    for (const entity of filter.selected.values()) {
      const chip = node('li', '', entity.name);
      const remove = node('button', 'quiet', '×');
      remove.type = 'button';
      remove.setAttribute('aria-label', `Retirer ${entity.name}`);
      remove.addEventListener('click', () => {
        filter.selected.delete(entity.id);
        renderIdentitySelection(filter);
        syncCopy();
        refreshPeriodChoices(request);
        search.focus();
      });
      chip.append(remove);
      list.append(chip);
    }
  }

  function setupIdentityPicker(filter, controller) {
    const picker = ui.entityPicker($(filter.search), filter.label, null, false, {
      kinds: donorKinds, placeholder: 'Personne ou foyer…', signal: controller.signal,
      active: () => request === controller,
      onChange(entity) {
        if (!entity) return;
        picker.choose(null);
        if (filter.selected.has(entity.id)) return;
        if (filter === donorFilter && filter.selected.size >= maxDonors) {
          ui.notify(`Choisissez jusqu’à ${maxDonors} donateurs.`);
          return;
        }
        filter.selected.set(entity.id, entity);
        renderIdentitySelection(filter);
        syncCopy();
        refreshPeriodChoices(controller);
      },
    });
  }

  function syncCopy() {
    updateExclusionCount();
    const draft = formFilters();
    const dirty = Boolean(appliedURL) && (!draft.valid || viewURL(draft) !== appliedURL);
    $('gift-unapplied').hidden = !dirty;
    $('gift-copy').disabled = !appliedURL || dirty;
    $('gift-add').hidden = !appliedURL || !ui.canWrite();
    $('gift-add').disabled = dirty;
    if ($('gift-copy').disabled) {
      $('gift-copy-fallback').hidden = true;
      $('gift-link').value = '';
    }
  }

  /** Statut commun à toutes les assertions du cadeau : '' sans statut, 'mixed' s’ils diffèrent. */
  function giftStatus(gift) {
    const values = new Set(gift.assertions.map(assertion => assertion.properties?.statut ?? ''));
    return values.size === 1 ? [...values][0] : 'mixed';
  }

  function statusLabels() {
    const values = ui.propertyPresentation(giftType, 'statut').values || {};
    return statusOrder.filter(status => Object.hasOwn(values, status)).map(status => [status, values[status]]);
  }

  function statusSelect(gift) {
    const current = giftStatus(gift);
    const select = node('select', 'gift-status-select');
    select.setAttribute('aria-label', `Statut de ${gift.title}`);
    if (current === 'mixed') {
      const mixed = node('option', '', 'Plusieurs statuts');
      mixed.value = 'mixed';
      mixed.disabled = true;
      select.append(mixed);
    }
    const blank = node('option', '', 'À préciser');
    blank.value = '';
    select.append(blank);
    for (const [status, label] of statusLabels()) {
      const option = node('option', '', label);
      option.value = status;
      select.append(option);
    }
    if (current && current !== 'mixed' && ![...select.options].some(option => option.value === current)) {
      const legacy = node('option', '', ui.formatProperty(giftType, 'statut', current));
      legacy.value = current;
      select.append(legacy);
    }
    select.value = current;
    select.dataset.status = current || noStatus;
    select.addEventListener('change', async () => {
      const next = select.value;
      select.dataset.status = next || noStatus;
      select.disabled = true;
      try {
        for (const assertion of gift.assertions) {
          if ((assertion.properties?.statut ?? '') === next) continue;
          await ui.setGiftProperty(assertion, 'statut', next || null, gift.common);
        }
        if (activeStatusFilter()) pinnedGifts.add(gift.id);
        await refreshGifts(gift.id);
      } catch (error) {
        select.value = current;
        select.dataset.status = current || noStatus;
        select.disabled = false;
        ui.notify(error.message || 'Le cadeau n’a pas pu être modifié.', { tone:'warning' });
        if (error.conflict) await refreshGifts(gift.id).catch(() => {});
      }
    });
    return select;
  }

  function syncDisplayedProperties() {
    for (const part of $('gift-diagram').querySelectorAll('.gift-part')) part.hidden = !displayedProperties.has('part_eur');
    const statuses = ui.propertyPresentation(giftType, 'statut').values || {};
    const editable = !shared && ui.canWrite();
    for (const gift of visibleGifts) {
      const card = $('gift-diagram').querySelector(`[data-gift="${CSS.escape(gift.id)}"] .gift-card`);
      const summary = card.firstElementChild;
      for (const badge of summary.querySelectorAll('[data-status],[data-price]')) badge.remove();
      card.querySelector('.gift-status-select')?.remove();
      card.classList.toggle('has-status-select', editable && displayedProperties.has('statut'));
      if (displayedProperties.has('statut')) {
        if (editable) card.append(statusSelect(gift));
        else for (const status of new Set(gift.assertions.map(assertion => assertion.properties?.statut))) {
          if (!Object.hasOwn(statuses, status)) continue;
          const badge = node('span', 'gift-badge', statuses[status]);
          badge.dataset.status = status;
          summary.append(badge);
        }
      }
      if (displayedProperties.has('prix_eur')) {
        const prices = new Set(gift.assertions.map(assertion => assertion.properties?.prix_eur).filter(value => value !== undefined && value !== null && value !== ''));
        if (prices.size) {
          const badge = node('span', 'gift-badge gift-price-badge', [...prices].map(value => ui.formatProperty(giftType, 'prix_eur', value)).join(' / '));
          badge.dataset.price = '';
          badge.title = ui.propertyPresentation(giftType, 'prix_eur').label;
          summary.append(badge);
        }
      }
      card.querySelector('.gift-card-properties')?.remove();
      const fields = cardProperties(gift);
      if (fields.childElementCount) card.append(fields);
    }
    const totals = $('gift-diagram').querySelectorAll('.gift-group-total');
    for (const [index, group] of visibleGroups.entries()) totals[index].textContent = groupSummary(group.gifts);
  }

  /** Nombre de cadeaux et, si le prix est affiché, budget du groupe. */
  function groupSummary(gifts) {
    const summary = gifts.length === 1 ? '1 cadeau' : gifts.length + ' cadeaux';
    if (!displayedProperties.has('prix_eur')) return summary;
    let total = 0, priced = 0;
    for (const gift of gifts) {
      // Un cadeau commun répète son prix sur chaque attribution : il ne compte qu’une fois.
      const prices = new Set(gift.assertions.map(assertion => assertion.properties?.prix_eur).filter(Number.isFinite));
      if (prices.size !== 1) continue;
      total += [...prices][0];
      priced++;
    }
    if (!priced) return summary;
    const unpriced = gifts.length - priced;
    return `${summary} · ${euros.format(total)}${unpriced ? ` (${unpriced} sans prix unique)` : ''}`;
  }

  /** Répartit les cadeaux par destinataires, par donateurs ou par statut, chaque cadeau dans un seul groupe. */
  function groupRows(gifts, mode) {
    const groups = new Map();
    const ranks = [noStatus, ...statusOrder];
    const labels = new Map([[noStatus, 'À préciser'], ['mixed', 'Plusieurs statuts'], ...statusLabels()]);
    for (const gift of gifts) {
      let key, label, rank = 0;
      if (mode === 'status') {
        key = giftStatus(gift) || noStatus;
        label = labels.get(key) || ui.formatProperty(giftType, 'statut', key);
        rank = ranks.includes(key) ? ranks.indexOf(key) : ranks.length;
      } else {
        const people = mode === 'donor' ? gift.donors : gift.recipients;
        const sorted = [...people].sort((a, b) => collator.compare(a.name, b.name));
        key = sorted.map(person => person.id).join(' ');
        label = peopleList.format(sorted.map(person => person.name));
      }
      if (!groups.has(key)) groups.set(key, { label, rank, gifts: [] });
      groups.get(key).gifts.push(gift);
    }
    return [...groups.values()].sort((a, b) => a.rank - b.rank || collator.compare(a.label, b.label));
  }

  function giftGroup(group, expanded) {
    const section = node('li', 'gift-group');
    const heading = node('div', 'gift-group-heading');
    heading.append(node('h2', '', group.label), node('span', 'gift-group-total'));
    const list = node('ol', 'gift-group-list');
    list.setAttribute('aria-label', group.label);
    list.append(...group.gifts.map(gift => giftRow(gift, expanded.has(gift.id))));
    section.append(heading, list);
    return section;
  }

  function renderDisplayOptions(gifts) {
    const display = $('gift-display');
    display.hidden = shared || !gifts.length;
    if (display.hidden) display.open = false;
    const options = $('gift-display-options');
    const names = new Set([...displayOrder, ...displayedProperties]);
    for (const gift of gifts) for (const assertion of gift.assertions) {
      for (const name of Object.keys(assertion.properties || {})) if (!retiredProperties.has(name)) names.add(name);
    }
    const focus = options.contains(document.activeElement) && document.activeElement.value;
    options.replaceChildren();
    for (const name of names) {
      const label = node('label');
      const checkbox = node('input');
      checkbox.type = 'checkbox';
      checkbox.value = name;
      checkbox.checked = displayedProperties.has(name);
      label.append(checkbox, node('span', '', name === 'part_eur' ? 'Parts des donateurs' : ui.propertyPresentation(giftType, name).label));
      options.append(label);
      if (name === focus) checkbox.focus();
    }
  }

  function activeStatusFilter() {
    return !shared && displayedProperties.has('statut') ? statusFilter : '';
  }

  function matchesStatus(gift, filter) {
    const status = giftStatus(gift);
    return filter === noStatus ? status === '' : status === filter;
  }

  /** Compteurs par statut : un résumé de l’avancement qui sert aussi de filtre. */
  function renderStatusFilter(all) {
    const bar = $('gift-status-filter');
    bar.replaceChildren();
    bar.hidden = shared || !displayedProperties.has('statut') || (!all.length && !statusFilter);
    if (bar.hidden) return;
    const active = activeStatusFilter();
    const choices = [['', 'Tous', all.length], [noStatus, 'À préciser', all.filter(gift => giftStatus(gift) === '').length],
      ...statusLabels().map(([status, label]) => [status, label, all.filter(gift => matchesStatus(gift, status)).length])];
    for (const [status, label, count] of choices) {
      if (status && !count && status !== active) continue;
      const button = node('button', 'gift-status-choice');
      button.type = 'button';
      button.dataset.status = status || 'all';
      button.setAttribute('aria-pressed', String(status === active));
      button.append(node('span', '', label), node('span', 'gift-status-count', String(count)));
      button.addEventListener('click', () => {
        const filters = readFilters(parameters ?? new URLSearchParams(), ui.GraphURL.uuid, new Date().getFullYear());
        if (!filters.valid || !(filters.roots.length || filters.included.length)) return;
        ui.navigate(viewURL({ ...filters, status: status === active ? '' : status }));
      });
      bar.append(button);
    }
  }

  function expandedGifts() {
    return new Set([...$('gift-diagram').querySelectorAll('.gift-summary[aria-expanded=true]')].map(button => button.closest('li').dataset.gift));
  }

  function drawGifts(all, expanded = new Set()) {
    allGifts = all;
    const mode = activeStatusFilter();
    const gifts = mode ? all.filter(gift => pinnedGifts.has(gift.id) || matchesStatus(gift, mode)) : all;
    visibleGifts = gifts;
    // Une vue partagée reste groupée par destinataire, sans réglage.
    const groupedBy = shared ? 'recipient' : grouping;
    visibleGroups = groupedBy === 'none' ? [] : groupRows(gifts, groupedBy);
    $('gift-diagram').replaceChildren(...(groupedBy === 'none'
      ? gifts.map(gift => giftRow(gift, expanded.has(gift.id)))
      : visibleGroups.map(group => giftGroup(group, expanded))));
    $('gift-grouping').hidden = shared || !all.length;
    syncDisplayedProperties();
    renderDisplayOptions(all);
    renderStatusFilter(all);
    const common = gifts.filter(gift => gift.common).length;
    const count = gifts.length;
    const summary = count === 1 ? '1 cadeau' : count + ' cadeaux';
    const direct = count - common;
    const hidden = all.length - count;
    $('gift-status').textContent = count
      ? `${summary} · ${direct} direct${direct > 1 ? 's' : ''} · ${common} commun${common > 1 ? 's' : ''}${hidden ? ` · ${hidden} masqué${hidden > 1 ? 's' : ''}` : ''}`
      : 'Aucun cadeau pour ces filtres.';
  }

  async function refreshGifts(giftId, added = false) {
    const signal = request?.signal;
    if (!signal) return;
    const filters = readFilters(parameters, ui.GraphURL.uuid, new Date().getFullYear());
    const graph = $('gift-diagram');
    graph.setAttribute('aria-busy', 'true');
    try {
      const result = await loadGifts(ui.api, filters, signal);
      if (signal.aborted) return;
      const expanded = expandedGifts();
      const restoreFocus = graph.contains(document.activeElement);
      if (added) expanded.add(giftId);
      const { excluded } = formFilters();
      const recipients = new Map(result.recipients.map(entity => [entity.id, entity]));
      for (const input of $('gift-recipient-options').querySelectorAll('input:checked')) {
        if (!recipients.has(input.value)) recipients.set(input.value, { id:input.value, name:input.nextElementSibling.textContent });
      }
      fillExclusions([...recipients.values()], excluded);
      drawGifts(result.gifts, expanded);
      const card = graph.querySelector(`[data-gift="${CSS.escape(giftId)}"] .gift-summary`);
      if (added) card?.focus();
      else if (restoreFocus) (card || $('gift-title')).focus({ preventScroll:true });
      syncCopy();
    } catch (error) {
      if (!signal.aborted) throw error;
    } finally {
      if (!signal.aborted) graph.setAttribute('aria-busy', 'false');
    }
  }

  async function show(query) {
    reset();
    parameters = query;
    $('gifts').hidden = false;
    const controller = new AbortController();
    request = controller;
    const { signal } = controller;
    const filters = readFilters(query, ui.GraphURL.uuid, new Date().getFullYear());
    statusFilter = filters.status;
    pinnedGifts.clear();
    const status = $('gift-status');
    const graph = $('gift-diagram');
    const form = $('gift-filters');
    if (filters.valid) fillPeriodChoices(filters);
    if (filters.valid) fillExclusions([], filters.excluded);
    status.textContent = 'Chargement des cadeaux…';
    graph.setAttribute('aria-busy', 'true');
    form.inert = true;
    for (const filter of identityFilters) setupIdentityPicker(filter, controller);
    try {
      if (!filters.valid) { status.textContent = 'Corrigez les filtres du lien, puis affichez les cadeaux.'; return; }
      if (!filters.roots.length && !filters.included.length) { status.textContent = 'Choisissez au moins un donateur ou un destinataire.'; return; }
      const result = await loadGifts(ui.api, filters, signal);
      if (signal.aborted) return;
      for (const donor of result.donors) donorFilter.selected.set(donor.id, donor);
      const included = new Set(filters.included);
      for (const recipient of result.recipients) {
        if (included.has(recipient.id)) recipientFilter.selected.set(recipient.id, recipient);
      }
      for (const filter of identityFilters) renderIdentitySelection(filter);
      fillExclusions(result.recipients, filters.excluded);
      fillPeriodChoices(filters, result.choices);
      graph.classList.toggle('gift-multiple-donors', result.donors.length !== 1);
      drawGifts(result.gifts);
      $('gift-title').textContent = periodLabel(filters);
      const applied = $('gift-applied');
      const labels = [];
      if (result.donors.length) labels.push(peopleList.format(result.donors.map(donor => donor.name)));
      const names = ids => peopleList.format(result.recipients.filter(entity => ids.includes(entity.id)).map(entity => entity.name));
      if (filters.included.length) labels.push('Pour ' + names(filters.included));
      if (filters.excluded.length) labels.push('Sans ' + names(filters.excluded));
      applied.textContent = labels.join(' · ');
      applied.hidden = false;
      appliedURL = viewURL(filters);
      setFiltersOpen(false);
    } catch (error) {
      if (signal.aborted) return;
      status.textContent = error.message;
      $('gift-retry').hidden = error.missing === true;
    } finally {
      if (!signal.aborted) {
        graph.setAttribute('aria-busy', 'false');
        form.inert = false;
        syncCopy();
      }
    }
  }

  function reset() {
    request?.abort();
    request = null;
    parameters = null;
    appliedURL = '';
    visibleGifts = [];
    visibleGroups = [];
    allGifts = [];
    statusFilter = '';
    pinnedGifts.clear();
    $('gift-status-filter').hidden = true;
    $('gift-status-filter').replaceChildren();
    const section = $('gifts');
    if (!section) return;
    section.hidden = true;
    $('gift-filters').reset();
    $('gift-filters').inert = false;
    setFiltersOpen(true);
    $('gift-applied').replaceChildren();
    $('gift-applied').hidden = true;
    $('gift-unapplied').hidden = true;
    $('gift-title').textContent = 'Cadeaux';
    for (const filter of identityFilters) {
      filter.selected.clear();
      $(filter.search).replaceChildren();
      renderIdentitySelection(filter);
    }
    $('gift-recipient-options').replaceChildren();
    $('gift-exclusions').open = false;
    $('gift-exclusions').hidden = true;
    $('gift-diagram').replaceChildren();
    $('gift-diagram').setAttribute('aria-busy', 'false');
    $('gift-grouping').hidden = true;
    $('gift-display').hidden = true;
    $('gift-display').open = false;
    $('gift-display-options').replaceChildren();
    $('gift-status').textContent = '';
    $('gift-copy').disabled = true;
    $('gift-add').hidden = true;
    $('gift-copy-fallback').hidden = true;
    $('gift-link').value = '';
    $('gift-retry').hidden = true;
  }

  function setFiltersOpen(open) {
    $('gift-filter-toggle').setAttribute('aria-expanded', String(open));
    $('gift-filters').hidden = !open;
  }

  function shareScope() {
    syncCopy();
    if ($('gift-copy').disabled || $('gift-diagram').getAttribute('aria-busy') === 'true') return null;
    const { roots, occasion, year, included, excluded } = formFilters();
    // Un partage porte toujours sur une occasion et une année précises.
    if (!occasion || occasion === noOccasion || !year) return null;
    const [root, ...additionalRoots] = [...roots].sort();
    return { kind: 'gifts', settings: { root, additional_roots: additionalRoots, occasion, year: Number(year), included, excluded, fields: [...displayedProperties] } };
  }

  function showShared(helpers, settings, data) {
    shared = true;
    ui = { ...helpers, canWrite: () => false, propertyPresentation(type, name) {
      const property = helpers.propertyPresentation(type, name);
      return { ...property, label: data.field_labels?.[name] || property.label };
    } };
    displayedProperties = new Set(settings.fields);
    const labels = new Map(Object.entries(data.labels));
    const { groups } = groupGifts(data.assignments, labels);
    const contributors = new Map(Object.entries(data.contributions));
    $('gift-title').textContent = settings.occasion + ' ' + settings.year;
    const roots = settings.root ? [settings.root, ...(settings.additional_roots || [])] : [];
    const recipients = [...new Set(data.assignments.map(gift => labels.get(gift.object_id)?.name).filter(Boolean))].sort(collator.compare);
    $('gift-applied').textContent = roots.length ? peopleList.format(roots.map(id => labels.get(id).name))
      : recipients.length ? 'Pour ' + peopleList.format(recipients) : '';
    $('gift-applied').hidden = !$('gift-applied').textContent;
    $('gifts').hidden = false;
    $('gift-diagram').classList.toggle('gift-multiple-donors', roots.length !== 1);
    drawGifts(giftDisplayData(groups, labels, contributors));
  }

  function setup(helpers) {
    ui = helpers;
    const filterToggle = $('gift-filter-toggle');
    filterToggle.addEventListener('click', () => setFiltersOpen(filterToggle.getAttribute('aria-expanded') === 'false'));
    const display = $('gift-display');
    document.addEventListener('click', event => {
      if (display.open && !display.contains(event.target)) display.open = false;
    });
    display.addEventListener('focusout', event => {
      if (event.relatedTarget && !display.contains(event.relatedTarget)) display.open = false;
    });
    display.addEventListener('keydown', event => {
      if (event.key !== 'Escape' || !display.open) return;
      event.preventDefault();
      display.open = false;
      display.querySelector('summary').focus();
    });
    try {
      const stored = localStorage.getItem(displayStorage);
      const previous = stored === null && localStorage.getItem('personal-memory.graph.gift-properties.v2');
      const saved = JSON.parse(stored ?? (previous || localStorage.getItem('personal-memory.graph.gift-properties.v1')));
      if (Array.isArray(saved)) {
        displayedProperties = new Set(saved.filter(name => typeof name === 'string' && !retiredProperties.has(name) && /^[a-z][a-z0-9_]{0,63}$/.test(name)));
        // Le statut devient le cœur de la vue : il s’affiche une fois même si un ancien réglage le masquait.
        if (stored === null) displayedProperties.add('statut');
        if (stored === null && !previous) displayedProperties.add('part_eur');
      }
    } catch { /* Storage may be unavailable. */ }
    $('gift-display-options').addEventListener('change', ({ target }) => {
      if (target.checked) displayedProperties.add(target.value);
      else displayedProperties.delete(target.value);
      if (target.value === 'statut') drawGifts(allGifts, expandedGifts());
      else syncDisplayedProperties();
      try { localStorage.setItem(displayStorage, JSON.stringify([...displayedProperties])); }
      catch { ui.notify('Vos choix d’affichage restent disponibles pour cette session.'); }
    });
    const groupSelect = $('gift-group');
    try {
      const stored = localStorage.getItem(groupingStorage);
      if (groupings.includes(stored)) grouping = stored;
    } catch { /* Storage may be unavailable. */ }
    groupSelect.value = grouping;
    groupSelect.addEventListener('change', () => {
      grouping = groupSelect.value;
      drawGifts(allGifts, expandedGifts());
      try { localStorage.setItem(groupingStorage, grouping); }
      catch { ui.notify('Vos choix d’affichage restent disponibles pour cette session.'); }
    });
    const form = $('gift-filters');
    // Un cadeau sans occasion n’a souvent pas d’année non plus.
    $('gift-occasion').addEventListener('change', ({ target }) => {
      if (target.value === noOccasion) $('gift-year').value = '';
    });
    form.addEventListener('submit', event => {
      event.preventDefault();
      const filters = formFilters();
      if (filters.valid && (filters.roots.length || filters.included.length)) {
        filterToggle.focus();
        ui.navigate(viewURL(filters));
      } else {
        $('gift-status').textContent = 'Choisissez un donateur ou un destinataire et vérifiez l’occasion et l’année.';
        if (!filters.roots.length && !filters.included.length) $(donorFilter.search).querySelector('input').focus();
      }
    });
    form.addEventListener('input', syncCopy);
    form.addEventListener('change', syncCopy);
    $('gift-retry').addEventListener('click', () => show(parameters));
    $('gift-add').addEventListener('click', () => {
      syncCopy();
      if ($('gift-add').hidden || $('gift-add').disabled) return;
      const scope = formFilters();
      scope.donors = [...donorFilter.selected.values()];
      ui.addGift(scope, result => refreshGifts(result.context_id || result.id, true));
    });
    $('gift-copy').addEventListener('click', async () => {
      syncCopy();
      if ($('gift-copy').disabled) return;
      const current = request;
      const link = location.origin + appliedURL;
      try {
        await navigator.clipboard.writeText(link);
        if (request === current && !$('gift-copy').disabled) ui.notify('Lien de la vue copié.', { tone: 'success' });
      } catch {
        if (request !== current || $('gift-copy').disabled) return;
        $('gift-copy-fallback').hidden = false;
        $('gift-link').value = link;
        $('gift-link').focus();
        $('gift-link').select();
      }
    });
  }

  return { setup, show, reset, profileTitle, shareScope, showShared };
})();
