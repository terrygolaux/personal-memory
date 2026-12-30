'use strict';
((root, factory) => {
  const api = factory();
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  else root.PersonalGraphEditor = api;
})(typeof globalThis !== 'undefined' ? globalThis : this, () => {
  function createEditor(context, platform = globalThis) {
    const {v3, notify, setPanel, renderDetail, text, $, append, button, kindLabel, rememberEntity, api, state, temporal, v2, loadCompleteProfile, revealConnections, renderGraph, search, neighborhood, recordKinds, period, relationLabel, relationContextLabel, propertyPresentation, formatProperty, attributeLabel, attributeValue, attributeChoices} = context;
    const {document, Option} = platform;
    let memoryPickerSequence=0, editorDialog;
    function dismissEditorDialog() {
      if (!editorDialog) return;
      editorDialog.close();
      editorDialog.replaceChildren();
      editorDialog.oncancel = null;
      editorDialog = null;
    }
    function editingBlocksNavigation() {
    if (platform.PersonalJournal?.isEditing()) {
      platform.PersonalJournal.focusEditor();
      return true;
    }
    if (!v3.open) return false;
    notify('Terminez ou annulez le formulaire avant de changer d’exploration.');
    if (!editorDialog) setPanel('detail', true);
    return true;
  }
  function closeEditor() {
    if (v3.pending) { notify('Enregistrement en cours. Attendez la confirmation du serveur.'); return; }
    if (v3.uncertain) { notify('Résultat non confirmé : réessayez le même enregistrement avant de fermer.'); return; }
    v3.open = false; v3.target = null; v3.request++;
    if (editorDialog) dismissEditorDialog();
    else renderDetail();
  }
  function editField(form, title, options = {}) {
    const label = text('label', title + (options.required ? ' · obligatoire' : ''), 'edit-field'); const input = document.createElement(options.multiline ? 'textarea' : options.options ? 'select' : 'input');
    if (options.options) for (const [value, name] of options.options) input.add(new Option(name, value));
    else if (!options.multiline) input.type = options.type || 'text';
    if (options.value != null || !options.options) input.value = options.value ?? ''; input.required = !!options.required; input.maxLength = options.multiline ? 12000 : 512;
    if (options.placeholder) input.placeholder = options.placeholder;
    label.append(input); if (options.hint) label.append(text('small', options.hint)); form.append(label);
    return input;
  }
  function entityPicker(form, title, initialEntity = null, required = true, options = {}) {
    const box = text('div', '', 'entity-picker'); const label = text('label', title + (required ? ' · obligatoire' : '')); const input = document.createElement('input'); input.type = 'search'; input.placeholder = options.placeholder || 'Nom ou début de nom…'; input.maxLength = 160; input.setAttribute('aria-label', title); input.autocomplete = 'off'; label.append(input);
    const chosen = text('div', '', 'picker-chosen'); const results = text('div', '', 'picker-results'); results.setAttribute('aria-live', 'polite'); append(box, label, chosen, results); form.append(box);
    let entity = initialEntity, serial = 0, timer;
    const current = (request, editor) => request === serial && (options.active ? options.active() && !options.signal?.aborted : editor === v3.request && v3.open);
    function choose(value) {
      entity = value;
      chosen.replaceChildren();
      if (value) {
        const clear = button('×', () => { choose(null); input.focus(); }, 'quiet');
        clear.setAttribute('aria-label', `Effacer ${title}`);
        chosen.append(text('span', value.name), clear);
      }
      input.value = '';
      results.replaceChildren();
      serial++;
      options.onChange?.(entity);
    }
    input.addEventListener('input', () => {
      entity = null;
      chosen.replaceChildren();
      options.onChange?.(entity);
      platform.clearTimeout(timer);
      const request = ++serial, editor = v3.request;
      const query = input.value.trim();
      results.replaceChildren();
      if (!query) return;
      timer = platform.setTimeout(async () => {
        if (!current(request, editor)) return;
        try {
          const page = await api('entities', { q: query, sort: 'relevance', limit: options.kinds ? 25 : 10 }, options.signal);
          if (!current(request, editor)) return;
          results.replaceChildren(...page.items.filter(e => !e.merged_into && (!options.kinds || options.kinds.includes(e.kind))).map(e => button(`${e.name} · ${kindLabel(e.kind)}`, event => {
            if (!current(request, editor)) return;
            rememberEntity(e);
            choose(e);
            if (options.onChange || event.detail === 0) input.focus();
          }, 'picker-result')));
          if (!results.children.length) results.append(text('p', 'Aucune identité trouvée.', 'detail-note'));
        } catch (error) {
          if (current(request, editor) && error.name !== 'AbortError') results.replaceChildren(text('p', error.message));
        }
      }, 250);
    });
    box.addEventListener('keydown', event => {
      if (event.defaultPrevented || event.isComposing || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
      if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
      const suggestions = [...results.querySelectorAll('button')];
      if (!suggestions.length) return;
      const down = event.key === 'ArrowDown';
      const index = suggestions.indexOf(event.target);
      if (event.target !== input && index < 0) return;
      const next = event.target === input ? suggestions[down ? 0 : suggestions.length - 1]
        : down ? suggestions[Math.min(index + 1, suggestions.length - 1)] : suggestions[index - 1] || input;
      event.preventDefault();
      next.focus();
    });
    choose(entity);
    return { choose, setLabel(value) { title = value; label.textContent = title + (required ? ' · obligatoire' : ''); label.append(input); input.setAttribute('aria-label', title); chosen.lastChild?.setAttribute('aria-label', `Effacer ${title}`); }, get() { if (!entity && (required || options.requireSelection && input.value.trim())) { input.focus(); throw new Error(required?`Choisissez une identité pour « ${title} ».`:`Choisissez un résultat pour « ${title} », ou effacez la recherche facultative.`); } return entity; } };
  }
  function startEditor(title, build, options = {}) {
    if (!v3.canWrite || v3.pending) return;
    if (temporal.pending) { notify('Attendez la vérification de la période.'); return; }
    if (v2.restoring) { notify('Attendez la fin de l’ouverture de la vue avant de modifier une information.'); return; }
    if (v3.open) { notify('Terminez ou annulez le formulaire en cours.'); return; }
    v3.open = true; v3.request++;
    if (!options.dialog) { state.selectionRequest++; v2.edge = null; setPanel('detail', true); }
    const wrapper = text('div', '', 'editor'); const top = text('div', '', 'detail-topline'); append(top, text('span', 'Édition'), button('Annuler', closeEditor, 'quiet')); wrapper.append(top, text('h2', title));
    const form = document.createElement('form'); const fields = text('div', '', 'edit-fields'); form.append(fields); const model = build(fields); const chooseTarget = v3.target;
    fields.append(text('h3', model.correcting && !model.sourceLabel ? 'Justification' : 'Source', 'form-section-heading'));
    const sourceLabel = model.sourceLabel || (model.correcting ? 'Justification de la correction (facultative)' : model.defaultSource ? 'Source (facultative)' : 'Source ou information qui justifie cet ajout');
    const sourceInput = editField(fields, sourceLabel, {
      multiline: true,
      required: !model.memory && !model.correcting && !model.defaultSource,
      hint: model.correcting ? 'Les champs modifiés sont consignés automatiquement si vous laissez ce champ vide.' : model.defaultSource ? 'Acte, document ou personne à l’origine de l’information. Vide : seule la saisie depuis Personal Memory sera consignée.' : model.memory ? 'Vide : le texte exact du souvenir servira de source.' : 'Conservez les mots de la source et les éventuelles incertitudes.',
    });
    const preview = text('section', '', 'edit-preview'); preview.hidden = true; preview.setAttribute('aria-label', 'Changements à enregistrer');
    const message = text('p', '', 'edit-message'); message.setAttribute('role', 'status');
    const controls = text('div', '', 'detail-actions'); const review = text('button', model.direct ? 'Enregistrer' : 'Vérifier les changements', 'primary'); review.type = 'submit'; const save = text('button', 'Enregistrer', 'primary'); save.type = 'button'; save.hidden = true; const back = button('Modifier', () => { if (v3.pending) return; frozen = null; v3.target = chooseTarget; fields.hidden = false; fields.removeAttribute('inert'); preview.hidden = true; save.hidden = true; back.hidden = true; review.hidden = false; fields.querySelector('input,select,textarea')?.focus(); }, 'secondary'); back.hidden = true; append(controls, review, save, back); append(form, preview, message, controls); wrapper.append(form);
    let frozen = null, key = null, uncertain = false;
    back.addEventListener('click', () => { key = null; uncertain = false; v3.uncertain = false; message.textContent = ''; });
    form.addEventListener('submit', event => {
      event.preventDefault();
      if (v3.pending || frozen) return;
      try {
        const sourceText = sourceInput.value.trim() ? sourceInput.value : (model.memory ? model.memoryText() : model.defaultSource || '');
        if (!sourceText.trim() && !model.correcting) throw new Error('Renseignez la source de cet ajout.');
        key = platform.crypto.randomUUID();
        const source = { original_text: sourceText };
        frozen = model.payload(key, source);
        if (model.correcting && !sourceText.trim()) {
          const names = Array.from([...new Set(model.correctionFields(frozen))].join(', '));
          const shortened = names.length > 900;
          const labels = `${names.slice(0, 900).join('')}${shortened ? '…' : '.'}`;
          source.original_text = model.defaultNote || 'Correction enregistrée depuis Personal Memory.';
          if (names.length) source.original_text += ` Champs modifiés : ${labels}`;
        }
        if (new platform.TextEncoder().encode(JSON.stringify(frozen)).length > 24000) throw new Error('Cette modification est trop volumineuse. Réduisez le texte ou la source.');
        // Enregistrement direct, sauf si le modèle demande un récapitulatif (par exemple une suppression définitive).
        if (model.direct && !model.needsReview?.(frozen)) { commit(); return; }
        const sourceSummary = sourceText ? `${model.correcting ? 'Justification' : 'Source'} : ${sourceText}` : source.original_text;
        preview.replaceChildren(text('h3', 'À enregistrer'), ...model.summary(frozen).map(line => text('p', line)), text('p', sourceSummary, 'preview-source'));
        v3.target = null;
        fields.setAttribute('inert', '');
        fields.hidden = true;
        preview.hidden = false;
        review.hidden = true;
        save.hidden = false;
        back.hidden = false;
        message.textContent = model.reviewMessage || 'Vérifiez les identités, le sens et les périodes avant d’enregistrer.';
        save.focus();
      } catch (error) {
        frozen = null;
        key = null;
        message.textContent = error.message;
      }
    });
    save.addEventListener('click', () => commit());
    async function commit() {
      if (!frozen || v3.pending) return; const editorRequest = v3.request; let refreshGeneration = state.generation; const current = () => editorRequest === v3.request; v3.pending = true; save.disabled = true; back.disabled = true; review.disabled = true; top.querySelector('button').disabled = true; message.textContent = 'Enregistrement…';
      try {
        const result = await context.write(model.route, frozen, current);
        if (!current() || result === null) return;
        v3.pending = false; v3.uncertain = false; v3.open = false; v3.target = null;
        refreshGeneration = context.invalidateAfterWrite();
        if (options.dialog) {
          dismissEditorDialog();
          try {
            await options.refresh(result);
            if (current()) notify(options.successMessage || 'Cadeau modifié.', { tone:'success' });
          } catch {
            if (current()) notify('Modification enregistrée. Rechargez la page pour actualiser l’affichage.', { tone:'warning', persistent:true });
          }
          return;
        }
        const anchor = model.anchor; const selected = state.selected; const expanded = [...state.expanded];
        let refreshFailed = false;
        try { const generation = refreshGeneration; if (model.schema) context.schemaChanged(result); for (const id of new Set([...expanded, anchor, selected, result.subject_id, result.object_id])) { if (id) await loadCompleteProfile(id, generation, current); if (!current() || generation !== state.generation) return; } if (model.route.startsWith('relation') && result.id) { state.expanded.add(result.subject_id); v2.visible.add(`a:${result.id}`); if(!v2.reveals.has(result.subject_id))v2.reveals.set(result.subject_id,new Set());v2.reveals.get(result.subject_id).add(`a:${result.id}`); } if (model.memory) revealConnections(anchor, new Set(['shared'])); renderGraph(); renderDetail(); await search(); if (!current() || generation !== state.generation) return; $('detail').scrollTop = 0; $('detail').querySelector('h2')?.focus({ preventScroll: true }); neighborhood(state.selected).then(() => { if (current() && generation === state.generation) renderGraph(); }).catch(() => {}); }
        catch { if (!current() || refreshGeneration !== state.generation) return; refreshFailed = true; $('detail').replaceChildren(text('h2', 'Modification enregistrée'), text('p', 'L’affichage n’a pas pu être actualisé.'), button('Recharger', () => platform.location.reload())); }
        notify(refreshFailed ? 'Modification enregistrée. Rechargez la page pour actualiser l’affichage.' : `Modification enregistrée et affichage actualisé.${temporal.filter ? ' Le filtre temporel reste actif.' : ''}`, {tone:refreshFailed?'warning':'success',persistent:refreshFailed});
      } catch (error) {
        if (!current()) return;
        if (error.forbidden) v3.canWrite = false;
        if (error.schemaForbidden) v3.canManageSchema = false;
        uncertain = !error.definitive; message.textContent = uncertain ? 'Le résultat de l’enregistrement n’a pas pu être confirmé. Réessayez le même enregistrement.' : error.message; v3.uncertain = uncertain; save.textContent = uncertain ? 'Réessayer le même enregistrement' : 'Enregistrer'; save.hidden = !!error.definitive;
        if (uncertain) { back.hidden = true; message.textContent += ' La nouvelle tentative réutilise la même clé pour éviter un doublon.'; } else if (error.conflict) message.append(button('Recharger la page', () => platform.location.reload(), 'secondary'));
        if (model.direct && !fields.hidden) {
          // Sans récapitulatif : une erreur définitive rend le formulaire, un résultat incertain le fige pour réessayer à l’identique.
          if (uncertain) { fields.setAttribute('inert', ''); review.hidden = true; }
          else { frozen = null; key = null; save.hidden = true; review.hidden = false; }
        }
      } finally { if (current()) { v3.pending = false; save.disabled = false; back.disabled = false; review.disabled = false; top.querySelector('button').disabled = v3.uncertain; } }
    }
    const surface = options.dialog || $('detail');
    surface.replaceChildren(wrapper);
    if (options.dialog) {
      editorDialog = options.dialog;
      editorDialog.setAttribute('aria-label', title);
      editorDialog.oncancel = event => { event.preventDefault(); closeEditor(); };
      editorDialog.showModal();
    }
    surface.scrollTop = 0;
    fields.querySelector('input,select,textarea')?.focus();
  }
  const lines = value => value.split('\n').map(x => x.trim()).filter(Boolean);
  /** Champs d’identité. `read` renvoie les seuls champs modifiés, prêts pour le récapitulatif et l’envoi. */
  function identityFields(form, entity) {
    const compact = input => { input.rows = 1; input.classList.add('attribute-text'); return input; };
    const list = values => values.join(' · ');
    const person = entity.kind === 'person', aliasesBefore = entity.aliases || [];
    const givenBefore = Array.isArray(entity.given_names) ? entity.given_names : entity.given_names ? [entity.given_names] : [];
    let name, given, familyName;
    if (person) {
      given = compact(editField(form, 'Prénoms · un par ligne', { value:givenBefore.join('\n'), multiline:true, hint:'Le premier prénom sera affiché au quotidien. Gardez un prénom composé sur une seule ligne.' }));
      familyName = editField(form, 'Nom de famille à l’état civil', { value:entity.family_name || '' });
    } else name = editField(form, 'Nom', { value:entity.name, required:true });
    const aliases = compact(editField(form, 'Alias · un par ligne', { value:aliasesBefore.join('\n'), multiline:true, hint:person ? 'Sans prénoms ni nom de famille, le premier alias sert de nom affiché.' : '' }));
    return { read() {
      const changes = [], add = (field, label, value, before, after, empty) => changes.push({ field, value, label, line:`${label} : ${before || empty} → ${after || empty}` });
      const nextAliases = lines(aliases.value);
      if (person) {
        const nextGiven = lines(given.value), nextFamily = familyName.value.trim();
        if (!nextGiven.length && !nextFamily && !nextAliases.length) { given.focus(); throw new Error('Renseignez des prénoms, un nom de famille ou un alias.'); }
        if (JSON.stringify(nextGiven) !== JSON.stringify(givenBefore)) add('given_names', 'Prénoms', nextGiven, list(givenBefore), list(nextGiven), 'non renseignés');
        if (nextFamily !== (entity.family_name || '')) add('family_name', 'Nom de famille', nextFamily, entity.family_name, nextFamily, 'non renseigné');
      } else {
        const next = name.value.trim();
        if (!next) { name.focus(); throw new Error('Le nom ne peut pas être vide.'); }
        if (next !== entity.name) add('name', 'Nom', next, entity.name, next);
      }
      if (JSON.stringify(nextAliases) !== JSON.stringify(aliasesBefore)) add('aliases', 'Alias', nextAliases, list(aliasesBefore), list(nextAliases), 'aucun');
      return changes;
    } };
  }
  // Attributs proposés d’office quand ils manquent ; les autres s’ajoutent à la demande.
  const usualAttributes = { person:['birth_date', 'sex'] };
  /** Formulaire unique d’une fiche : identité et attributs, enregistrés ensemble ou pas du tout. */
  function editProfile(entity, { focus = '' } = {}) {
    const profile = state.profiles.get(entity.id), complete = !profile?.assertionCursor;
    const attributes = (profile?.assertions || []).filter(a => a.kind === 'attribute' && a.subject_id === entity.id);
    const definitions = attributeDefinitions(entity.kind).sort((a, b) => attributeLabel(a.name).localeCompare(attributeLabel(b.name), 'fr'));
    const inputs = new Map();
    startEditor('Modifier la fiche', form => {
      if (entity.kind === 'person') form.append(text('p', `Nom affiché : ${entity.name}`, 'detail-note'));
      const identity = identityFields(form, entity), rows = [];
      form.append(text('h3', 'Attributs', 'form-section-heading'));
      if (attributes.length && v3.canDelete) form.append(text('p', 'Videz un champ pour supprimer sa valeur.', 'detail-note'));
      if (!complete) form.append(text('p', 'Fiche partielle : certains attributs déjà enregistrés peuvent manquer ici.', 'detail-note'));
      const box = text('div', '', 'edit-fields');
      form.append(box);
      const labels = new Map();
      function row(definition, assertion = null, detailed = false) {
        // Plusieurs valeurs d’un même attribut se distinguent par leur contexte, leur période ou leur rang.
        const context = assertion?.context_id && state.entities.get(assertion.context_id)?.name;
        const base = [attributeLabel(definition.name), context, assertion && period(assertion, { showEmpty:false })].filter(Boolean).join(' · ');
        const rank = (labels.get(base) || 0) + 1;
        labels.set(base, rank);
        const label = rank > 1 ? `${base} · ${rank}` : base;
        const field = attributeValueField(box, definition, { assertion, label, detailed });
        rows.push({ definition, assertion, label, field });
        return field.input;
      }
      const locked = [];
      for (const assertion of attributes) {
        const definition = definitions.find(t => t.name === assertion.type);
        if (definition) inputs.set(assertion.id, row(definition, assertion));
        else locked.push(attributeLabel(assertion.type));
      }
      const present = new Set(attributes.map(a => a.type));
      if (complete) for (const name of usualAttributes[entity.kind] || []) {
        const definition = definitions.find(t => t.name === name);
        if (definition && !present.has(name)) { present.add(name); row(definition); }
      }
      if (locked.length) form.append(text('p', `Non modifiable ici, car le type n’est plus disponible : ${locked.join(', ')}.`, 'detail-note'));
      if (definitions.length) {
        const adder = text('div', '', 'attribute-adder');
        const options = () => [['', 'Choisir un champ'], ...[...definitions].sort((a, b) => present.has(a.name) - present.has(b.name)).map(t => [t.name, present.has(t.name) ? `${attributeLabel(t.name)} · autre valeur` : attributeLabel(t.name)])];
        const choice = editField(adder, 'Ajouter un champ', { options:options() });
        adder.append(button('Ajouter', () => {
          const definition = definitions.find(t => t.name === choice.value);
          if (!definition) { choice.focus(); return; }
          present.add(definition.name);
          const input = row(definition, null, true);
          choice.replaceChildren(...options().map(([value, name]) => new Option(name, value)));
          input.focus();
        }, 'secondary'));
        form.append(adder);
      } else if (!attributes.length) form.append(text('p', `Aucun attribut n’est défini pour le type « ${kindLabel(entity.kind)} ».`, 'detail-note'));
      let changes = [];
      return {
        correcting:true, anchor:entity.id, route:'profile', sourceLabel:'Source ou justification (facultative)',
        defaultNote:'Fiche modifiée depuis Personal Memory, sans source précisée.',
        direct:true, needsReview:payload => !!payload.delete?.length,
        reviewMessage:'Les valeurs vidées seront supprimées définitivement. Vérifiez avant d’enregistrer.',
        payload(key, source) {
          const names = identity.read(), payload = { request_key:key, id:entity.id, source };
          changes = [...names];
          if (names.length) payload.identity = { expected_version:entity.version, ...Object.fromEntries(names.map(c => [c.field, c.value])) };
          for (const { definition, assertion, label, field } of rows) {
            const value = field.read();
            if (value === undefined) continue;
            const shown = value === null ? '' : attributeValue({ type:definition.name, value });
            if (!assertion) {
              (payload.create ||= []).push({ type:definition.name, value });
              changes.push({ label, line:`${label} : non renseigné → ${shown}` });
              continue;
            }
            const target = { id:assertion.id, expected_version:assertion.version };
            if (value === null) {
              if (!v3.canDelete) { field.input.focus(); throw new Error(`${label} : cette session ne permet pas de supprimer une valeur.`); }
              (payload.delete ||= []).push(target);
              changes.push({ label, line:`${label} : ${attributeValue(assertion)} → supprimé définitivement` });
            } else {
              (payload.update ||= []).push({ ...target, value });
              changes.push({ label, line:`${label} : ${attributeValue(assertion)} → ${shown}` });
            }
          }
          if (!changes.length) throw new Error('Modifiez au moins un champ avant d’enregistrer.');
          return payload;
        },
        summary:() => changes.map(c => c.line),
        correctionFields:() => changes.map(c => c.label),
      };
    });
    inputs.get(focus)?.focus();
  }
  function manageRelationProperties(typeName) {
    if (editingBlocksNavigation()) return;
    if (!v3.canManageSchema) {
      setPanel('detail', true);
      const box = text('section', '', 'schema-access');
      box.append(text('h2', 'Gérer les propriétés du type'), text('p', 'Les noms et les nouveaux champs s’appliquent à toutes les relations du même type. Les valeurs déjà renseignées sont conservées.', 'detail-note'), text('p', 'Une connexion avec le droit de gérer les types est nécessaire.'));
      const actions = text('div', '', 'detail-actions');
      actions.append(button('Se connecter pour gérer les propriétés', () => platform.location.assign(`/graph/auth/login?manage_schema=1&return_to=${encodeURIComponent('/graph/' + (platform.location.search || ''))}`), 'primary'), button('Revenir à la fiche', renderDetail, 'secondary'));
      box.append(actions); $('detail').replaceChildren(box); return;
    }
    startEditor('Gérer les propriétés du type', form => {
      form.append(text('p', 'Ces changements s’appliquent à toutes les relations du type choisi. Renommer un champ conserve ses valeurs et les filtres existants. Un nouveau champ reste non renseigné sur les relations existantes.', 'detail-note'));
      const type = editField(form, 'Type de relation', { options:state.schema.filter(t => t.category === 'relation' && t.status !== 'retired').map(t => [t.name,relationLabel(t.name)]), value:typeName, required:true });
      const container = text('div', '', 'edit-fields'); form.append(container);
      const drafts = new Map();
      const typeNames = {string:'Texte',number:'Nombre',date:'Date',boolean:'Oui / Non',enum:'Choix'};
      function build() {
        if (drafts.has(type.value)) { container.replaceChildren(drafts.get(type.value).section); return; }
        const definition = state.schema.find(t => t.category === 'relation' && t.name === type.value);
        const section = text('div', '', 'edit-fields'), labels = [], additions = new Set();
        section.append(text('h3', 'Propriétés existantes', 'form-section-heading'));
        for (const [name, property] of Object.entries(definition?.properties || {})) {
          const before = propertyPresentation(type.value,name).label;
          const input = editField(section, `Nom de la propriété : ${before}`, {value:before,required:true,hint:`${property.enum ? 'Choix' : typeNames[property.value_type]}${property.description ? ' · '+property.description : ''}`});
          input.maxLength = 128; labels.push({name,before,input});
        }
        if (!labels.length) section.append(text('p', 'Aucune propriété n’est encore définie pour ce type.', 'detail-note'));
        section.append(text('h3', 'Nouvelles propriétés', 'form-section-heading'));
        const rows = text('div', '', 'edit-fields'); section.append(rows);
        const count = text('p', '', 'detail-note'); count.setAttribute('aria-live','polite');
        const add = button('Ajouter une propriété', () => {
          const row = text('fieldset', '', 'schema-property');
          row.append(text('legend', 'Nouvelle propriété'));
          const label = editField(row, 'Nom de la nouvelle propriété', {required:true,placeholder:'Ex. Salaire brut'}); label.maxLength = 128;
          const valueType = editField(row, 'Type de la nouvelle propriété', {options:Object.entries(typeNames).map(([name,title])=>[name,title]),value:'string'}); valueType.setAttribute('aria-label','Type de la nouvelle propriété');
          const description = editField(row, 'Description (facultatif)', {placeholder:'Ce que cette propriété représente'});
          const choicesBox = text('div', '', 'edit-fields'); choicesBox.hidden = true; row.append(choicesBox);
          const choices = editField(choicesBox, 'Choix autorisés · un par ligne', {multiline:true,hint:'De 1 à 32 choix distincts. Une valeur non renseignée reste possible.'}); choices.setAttribute('aria-label','Choix autorisés');
          valueType.addEventListener('change',()=>{choicesBox.hidden=valueType.value!=='enum';choices.required=valueType.value==='enum';});
          const draft = {row,label,valueType,description,choices}; additions.add(draft);
          row.append(button('Retirer cette nouvelle propriété',()=>{additions.delete(draft);row.remove();updateCount();},'quiet')); rows.append(row);updateCount();label.focus();
        },'secondary');
        function updateCount() { const total=labels.length+additions.size;count.textContent=`${total} propriété${total>1?'s':''} sur 32 au maximum.`;add.disabled=total>=32; }
        section.append(add,count);updateCount();drafts.set(type.value,{section,definition,labels,additions});container.replaceChildren(section);
      }
      type.addEventListener('change',build);build();
      function changes() {
        const draft=drafts.get(type.value),labelChanges={},additions=[];
        if (!draft.definition?.version) throw new Error('La définition du type doit être actualisée. Rechargez la page.');
        for (const field of draft.labels) {
          const label=field.input.value.trim();
          if(!label || label.length>128 || label.includes('\0')) {field.input.focus();throw new Error('Donnez à chaque propriété un nom de 1 à 128 caractères.');}
          if(label!==field.before) labelChanges[field.name]=label;
        }
        for (const field of draft.additions) {
          const label=field.label.value.trim(),kind=field.valueType.value;
          if(!label || label.length>128 || label.includes('\0')) {field.label.focus();throw new Error('Donnez un nom à chaque nouvelle propriété.');}
          const item={label,description:field.description.value.trim(),value_type:kind==='enum'?'string':kind};
          if(kind==='enum') {
            item.enum=field.choices.value.split('\n').map(value=>value.trim()).filter(Boolean);
            if(!item.enum.length || item.enum.length>32 || item.enum.some(value=>value.length>1024 || value.includes('\0')) || new Set(item.enum).size!==item.enum.length) {field.choices.focus();throw new Error('Renseignez de 1 à 32 choix distincts.');}
          }
          additions.push(item);
        }
        if(!Object.keys(labelChanges).length && !additions.length) throw new Error('Modifiez un nom ou ajoutez une propriété avant de vérifier.');
        return {draft,labelChanges,additions};
      }
      return {correcting:true,schema:true,anchor:state.selected,route:'relation/properties',reviewMessage:'Ces changements s’appliqueront à toutes les relations de ce type. Les valeurs existantes sont conservées.',
        payload(key,source) { const {draft,labelChanges,additions}=changes();return {request_key:key,type:type.value,expected_version:draft.definition.version,label_changes:labelChanges,additions,source}; },
        summary(p) {const draft=drafts.get(type.value);return [`Type : ${relationLabel(p.type)}`, 'Portée : toutes les relations de ce type. Valeurs existantes conservées.', ...Object.entries(p.label_changes).map(([name,label])=>`Renommer « ${draft.labels.find(field=>field.name===name).before} » en « ${label} »`), ...p.additions.map(property=>`Ajouter « ${property.label} » · ${property.enum ? 'Choix : '+property.enum.join(', ') : typeNames[property.value_type]}`)];},
        correctionFields(p) {
          return [...Object.values(p.label_changes), ...p.additions.map(property => property.label)];
        },
      };
    });
  }
  /** Convertit une saisie non vide selon le type déclaré dans le schéma ; `fail` interrompt avec un message. */
  function readScalar(valueType, raw, fail, textLimit = 1024) {
    if (valueType === 'boolean') {
      if (!['true','false'].includes(raw)) fail('choisissez Oui ou Non.');
      return raw === 'true';
    }
    if (valueType === 'number') {
      const normalized = raw.trim().replace(',', '.');
      if (!/^-?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?$/i.test(normalized)) fail('saisissez un nombre.');
      const value = Number(normalized);
      if (!Number.isFinite(value) || Math.abs(value) > Number.MAX_SAFE_INTEGER) fail('saisissez un nombre compris entre −9 007 199 254 740 991 et 9 007 199 254 740 991.');
      return value;
    }
    if (valueType === 'date') {
      const value = raw.trim();
      // Certains relevés portent aussi une heure : le serveur l’accepte avec son fuseau.
      if (/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) && Number.isFinite(Date.parse(value))) return value;
      const match = /^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?$/.exec(value);
      if (!match || +match[1] < 1 || +match[1] > 2200 || match[2] && (+match[2] < 1 || +match[2] > 12)) fail('utilisez une date réelle au format AAAA, AAAA-MM ou AAAA-MM-JJ.');
      if (match[3]) {
        const date = new Date(`${value}T00:00:00Z`);
        if (!Number.isFinite(date.getTime()) || date.toISOString().slice(0,10) !== value) fail('cette date n’existe pas.');
      }
      return value;
    }
    if (raw.length > textLimit || raw.includes('\0')) fail('la valeur dépasse la longueur autorisée ou contient un caractère invalide.');
    return raw;
  }
  const attributeDefinitions = kind => state.schema.filter(t => t.category === 'attribute' && t.status !== 'retired' && t.subject_kinds?.includes(kind));
  /** Champ adapté au type déclaré. `read` renvoie la valeur typée, `null` si elle est effacée, `undefined` si rien n’a changé. */
  /** Bouton calendrier à côté d’un champ date texte : il remplit un jour précis, la saisie libre garde l’année ou le mois seuls. */
  function datePicker(input, label) {
    const entry = text('span', '', 'date-entry'), native = document.createElement('input');
    native.type = 'date'; native.tabIndex = -1; native.className = 'date-entry-native'; native.setAttribute('aria-hidden', 'true'); native.min = '0001-01-01'; native.max = '2200-12-31';
    const open = button('', () => {
      const value = input.value.trim();
      native.value = /^\d{4}-\d{2}-\d{2}$/.test(value) ? value : /^\d{4}-\d{2}$/.test(value) ? `${value}-01` : /^\d{4}$/.test(value) ? `${value}-01-01` : '';
      try { native.showPicker(); } catch { native.focus(); native.click(); }
    }, 'secondary date-entry-open');
    open.setAttribute('aria-label', `Choisir ${label} dans un calendrier`); open.title = 'Choisir dans un calendrier';
    const ns = 'http://www.w3.org/2000/svg', icon = document.createElementNS(ns, 'svg');
    for (const [key, value] of Object.entries({ viewBox:'0 0 24 24', fill:'none', stroke:'currentColor', 'stroke-width':'1.7', 'stroke-linecap':'round', 'stroke-linejoin':'round', 'aria-hidden':'true', focusable:'false' })) icon.setAttribute(key, value);
    const path = document.createElementNS(ns, 'path'); path.setAttribute('d', 'M7 3v3M17 3v3M4 9h16M5 5h14a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z');
    icon.append(path); open.append(icon);
    native.addEventListener('change', () => { if (!native.value) return; input.value = native.value; input.dispatchEvent(new platform.Event('input', { bubbles:true })); input.focus(); });
    input.replaceWith(entry);
    entry.append(input, open, native);
  }
  function attributeValueField(form, definition, { assertion = null, label, required = false, detailed = false }) {
    const type = definition.value_type;
    const isTranscription = definition.name === 'civil_record_transcription';
    const textLimit = isTranscription ? 16000 : 1024;
    const empty = required ? 'Choisir…' : 'Non renseigné';
    const known = Object.entries(attributeChoices[definition.name] || {});
    const before = assertion ? String(assertion.value_display ?? assertion.value) : '';
    if (known.length && before && !known.some(([value]) => value === before)) known.push([before, before]);
    const options = known.length ? [['', empty], ...known]
      : type === 'boolean' ? [['', empty], ['true', 'Oui'], ['false', 'Non']] : null;
    const format = type === 'date' ? 'Année seule, mois ou jour précis : AAAA, AAAA-MM ou AAAA-MM-JJ. JJ/MM/AAAA est aussi accepté.' : '';
    const input = editField(form, label, { options, value:before, required, multiline:!options && type === 'string',
      placeholder:type === 'date' ? 'Ex. 1960, 1960-04 ou 1960-04-12' : '', hint:detailed ? [format, definition.description].filter(Boolean).join(' ') : '' });
    input.setAttribute('aria-label', label);
    if (!options) input.maxLength = textLimit;
    if (type === 'string' && !options) { input.rows = isTranscription ? 8 : 1; input.classList.add('attribute-text'); }
    if (type === 'number') input.inputMode = 'decimal';
    if (type === 'date' && !options) datePicker(input, label);
    const fail = message => { input.focus(); throw new Error(`${label} : ${message}`); };
    return { input, read() {
      let raw = input.value.trim();
      if (raw === before.trim()) {
        if (required) fail('renseignez une valeur.');
        return undefined;
      }
      if (!raw) return null;
      if (type === 'date') raw = raw.replace(/^(?:(\d{1,2})\/)?(\d{1,2})\/(\d{4})$/, (_, day, month, year) => [year, month, day].filter(Boolean).map(part => part.padStart(2, '0')).join('-'));
      const value = readScalar(type, raw, fail, textLimit);
      if (type === 'string' && new platform.TextEncoder().encode(value).length > textLimit) fail('ce texte est trop long. Réduisez-le.');
      return assertion && Object.is(value, assertion.value) ? undefined : value;
    } };
  }
  /** Ajoute un attribut précis sans ouvrir la fiche, par exemple depuis la page Qualité. */
  function addAttribute(entity, { type, note = '', ...options }) {
    const definition = attributeDefinitions(entity.kind).find(t => t.name === type), label = attributeLabel(type);
    if (!definition) { notify(`L’attribut « ${label} » n’est pas disponible. Rechargez la page pour réessayer.`); return; }
    startEditor(`Ajouter : ${label}`, form => {
      form.append(text('p', `Pour ${entity.name}.`, 'detail-note'));
      if (note) form.append(text('p', note, 'detail-note'));
      const field = attributeValueField(form, definition, { label, required:true, detailed:true });
      return {
        route:'attribute', defaultSource:'Attribut saisi depuis Personal Memory, sans source précisée.',
        reviewMessage:'Vérifiez l’identité et la valeur avant d’enregistrer.',
        payload:(key, source) => ({ request_key:key, kind:'attribute', type, subject_id:entity.id, value:field.read(), source }),
        summary:p => [entity.name, `${label} : ${attributeValue(p)}`],
      };
    }, options);
  }
  function relationPropertyFields(form, type, assertion, title = 'Propriétés de la relation') {
    const box = text('div', '', 'edit-fields relation-property-fields'); form.append(box);
    const drafts = new Map(), original = assertion?.properties || {};
    const unsafe = value => typeof value === 'number' && (!Number.isFinite(value) || Math.abs(value) > Number.MAX_SAFE_INTEGER);
    function originalValue(name) {
      if (!Object.hasOwn(original, name)) return 'non renseigné';
      return unsafe(original[name]) ? 'valeur numérique conservée' : formatProperty(assertion.type, name, original[name]);
    }
    function build() {
      if (drafts.has(type.value)) { box.replaceChildren(drafts.get(type.value).section); return; }
      const section = text('div', '', 'edit-fields'), controls = [];
      section.append(text('h3', title, 'form-section-heading'));
      const definitions = state.schema.find(t => t.category === 'relation' && t.name === type.value)?.properties || {};
      const names = [...new Set([...Object.keys(definitions), ...Object.keys(original)])];
      section.append(text('p', names.length ? 'Ces champs sont facultatifs. Effacez une valeur pour la retirer ; une valeur absente reste inconnue.' : 'Ce type de relation ne définit aucune propriété supplémentaire.', 'detail-note'));
      for (const name of names) {
        const definition = definitions[name], before = original[name], exists = Object.hasOwn(original, name);
        const presentation = propertyPresentation(type.value, name), label = presentation.label;
        const fail = message => { input?.focus(); throw new Error(`${label} : ${message}`); };
        let input;
        if (!definition) {
          const row = text('div', '', 'edit-field'); let removed = false;
          row.append(text('span', `${label} : ${originalValue(name)}`), text('small', 'Cette propriété ne figure pas dans la définition de ce type.'));
          const remove = button('Retirer cette propriété', () => { removed = !removed; remove.textContent = removed ? 'Conserver cette propriété' : 'Retirer cette propriété'; remove.setAttribute('aria-label', `${removed ? 'Conserver' : 'Retirer'} ${label}`); }, 'quiet');
          remove.setAttribute('aria-label', `Retirer ${label}`); input = remove;
          row.append(remove); section.append(row);
          controls.push({ name, label, read() { if (!removed && assertion.type !== type.value) fail('retirez cette propriété, qui n’est pas définie pour le nouveau type.'); return removed ? { value:null } : null; } });
          continue;
        }
        const opaque = exists && unsafe(before);
        const allowed = definition.enum;
        const options = allowed ? [['', 'Non renseigné'], ...allowed.map((value, index) => [`v${index}`, unsafe(value) ? 'Valeur numérique hors précision de l’éditeur' : formatProperty(type.value, name, value)])]
          : definition.value_type === 'boolean' ? [['', 'Non renseigné'], ['true', 'Oui'], ['false', 'Non']] : null;
        let initial = !exists || opaque ? '' : allowed ? `v${allowed.findIndex(value => Object.is(value, before))}` : String(before);
        if (allowed && exists && (opaque || initial === 'v-1')) { initial = 'preserved'; options.push(['preserved', opaque ? 'Valeur numérique conservée' : 'Valeur actuelle hors des choix autorisés']); }
        const hint = [definition.description, definition.value_type === 'date' ? 'AAAA, AAAA-MM ou AAAA-MM-JJ, selon la précision connue.' : '', opaque ? 'La valeur existante est conservée exactement tant que vous ne la remplacez pas.' : ''].filter(Boolean).join(' ');
        input = editField(section, label, { options, value:initial, hint, multiline:!options && presentation.multiline, placeholder:opaque ? 'Valeur existante conservée' : definition.value_type === 'date' ? 'AAAA, AAAA-MM ou AAAA-MM-JJ' : 'Non renseigné' });
        input.maxLength = 1024; input.setAttribute('aria-label', label);
        const initialInput = input.value;
        if (definition.value_type === 'number' && !allowed) input.inputMode = 'decimal';
        if (allowed) for (let index = 0; index < allowed.length; index++) if (unsafe(allowed[index])) input.children[index + 1].disabled = true;
        let explicitlyRemoved = false;
        if (opaque && !allowed) {
          const remove = button('Effacer la valeur conservée', () => { explicitlyRemoved = true; input.value = ''; input.placeholder = 'Non renseigné'; remove.hidden = true; }, 'quiet');
          remove.setAttribute('aria-label', `Effacer ${label}`);
          input.addEventListener('input', () => { explicitlyRemoved = !input.value.trim(); }); section.append(remove);
        }
        controls.push({ name, label, read() {
          const raw = input.value;
          // Unchanged fields never cross JavaScript's numeric boundary.
          if (!explicitlyRemoved && raw === initialInput && assertion?.type === type.value) return null;
          if (!explicitlyRemoved && opaque && raw === initialInput) return null;
          let value;
          if (!raw.trim()) value = null;
          else if (allowed) { if (!/^v\d+$/.test(raw) || !Object.hasOwn(allowed, Number(raw.slice(1)))) fail('choisissez une valeur autorisée.'); value = allowed[Number(raw.slice(1))]; if (unsafe(value)) fail('ce nombre dépasse la précision de l’éditeur.'); }
          else value = readScalar(definition.value_type, raw, fail);
          if (value === null ? !exists : Object.is(value, before)) return null;
          return { value };
        } });
      }
      drafts.set(type.value, { section, controls }); box.replaceChildren(section);
    }
    type.addEventListener?.('change', build); build();
    return {
      changes() { return Object.fromEntries(drafts.get(type.value).controls.flatMap(control => { const change = control.read(); return change ? [[control.name, change.value]] : []; })); },
      summary(changes) { return Object.entries(changes).map(([name, value]) => `${propertyPresentation(type.value,name).label} : ${originalValue(name)} → ${value === null ? 'non renseigné (valeur retirée)' : formatProperty(type.value,name,value)}`); },
    };
  }
  // L’occasion et l’année sont facultatives ; renseignées, elles restent contrôlées.
  function validateGiftProperties(properties) {
    const { cadeau, occasion, annee } = properties;
    if (typeof cadeau !== 'string' || !cadeau.trim() ||
        (occasion != null && (typeof occasion !== 'string' || !occasion.trim() || occasion.length > 160)) ||
        (annee != null && (!Number.isInteger(annee) || annee < 1 || annee > 9999))) {
      throw new Error('Renseignez le nom du cadeau. L’occasion (160 caractères maximum) et l’année (1 à 9999) sont facultatives.');
    }
  }
  function giftVisibilityNote(properties, recipientId, scope) {
    if (scope.excluded.includes(recipientId)) return 'Le destinataire est exclu de la vue actuelle. Le cadeau sera masqué ici.';
    if (scope.included.length && !scope.included.includes(recipientId)) return 'Le destinataire ne fait pas partie de la sélection actuelle. Le cadeau sera masqué ici.';
    const { occasion, annee } = properties;
    if ((scope.occasion && (scope.occasion === '~none' ? occasion : occasion !== scope.occasion)) ||
        (scope.year && annee !== Number(scope.year))) {
      const period = [occasion || 'Sans occasion', annee].filter(Boolean).join(' ');
      return `Ce cadeau apparaîtra dans la vue ${period}.`;
    }
    return '';
  }
  function editGift(assertion, recipient, scope, codonors, refresh) {
    if (!state.schema.some(type => type.name === assertion.type && type.category === 'relation')) {
      notify('Le schéma des cadeaux est indisponible. Rechargez la page pour réessayer.');
      return;
    }
    startEditor('Modifier le cadeau', form => {
      form.append(text('p', 'La correction efface la version remplacée.', 'detail-note'));
      const { id, version, kind, type, subject_id, object_id, context_id, period_label, valid_from, valid_to } = assertion;
      const recipientPicker = entityPicker(form, 'Destinataire', recipient, true, { kinds:['person', 'foyer'] });
      const editable = codonors && state.schema.some(definition => definition.name === 'CONTRIBUE_AU_CADEAU' && definition.status !== 'retired');
      const contributions = editable ? giftContributors(form, codonors).contributors : null;
      const properties = relationPropertyFields(form, { value:type }, assertion, 'Propriétés du cadeau');
      let contributionSummary = [];
      return {
        correcting: true, route: codonors ? 'gift/revise' : 'relation/revise',
        payload(key, source) {
          const nextRecipient = recipientPicker.get();
          const changes = properties.changes();
          if (typeof changes.occasion === 'string') {
            changes.occasion = changes.occasion.trim();
            if (changes.occasion === assertion.properties?.occasion) delete changes.occasion;
          }
          validateGiftProperties({ ...assertion.properties, ...changes });
          const revision = contributions ? giftContributionChanges(codonors, contributions, subject_id) : null;
          contributionSummary = revision?.summary || [];
          if (nextRecipient.id === object_id && !Object.keys(changes).length && !contributionSummary.length) {
            throw new Error(contributions ? 'Modifiez le destinataire, une propriété ou un codonateur du cadeau.' : 'Modifiez le destinataire ou une propriété du cadeau.');
          }
          if (codonors) {
            return {
              request_key:key, id, expected_version:version, recipient_id:nextRecipient.id, property_changes:changes, source,
              ...(contributionSummary.length ? { contributions:revision.payload } : {}),
            };
          }
          return {
            request_key:key, id, expected_version:version, property_changes:changes,
            replacement:{ request_key:key, kind, type, subject_id, object_id:nextRecipient.id, context_id, period_label, valid_from, valid_to, source },
          };
        },
        summary(p) {
          const lines = properties.summary(p.property_changes);
          const nextRecipient = p.recipient_id || p.replacement.object_id;
          if (nextRecipient !== object_id) lines.unshift(`Destinataire : ${recipient.name} → ${recipientPicker.get().name}`);
          lines.push(...contributionSummary);
          const note = giftVisibilityNote({ ...assertion.properties, ...p.property_changes }, nextRecipient, scope);
          if (note) lines.push(note);
          return lines;
        },
        correctionFields(p) {
          const fields = Object.keys(p.property_changes).map(name => propertyPresentation(type, name).label);
          if ((p.recipient_id || p.replacement.object_id) !== object_id) fields.unshift('Destinataire');
          if (contributionSummary.length) fields.push('Codonateurs et parts');
          return fields;
        },
        reviewMessage: 'Vérifiez les changements avant d’enregistrer.',
      };
    }, { dialog:$('gift-editor'), refresh });
  }
  async function setGiftProperty(assertion, name, value, common) {
    if (!v3.canWrite || v3.pending || v3.open) throw new Error('Terminez ou annulez le formulaire en cours avant de modifier le cadeau.');
    const { id, version, kind, type, subject_id, object_id, context_id, period_label, valid_from, valid_to } = assertion;
    const key = platform.crypto.randomUUID();
    const source = { original_text: `Correction enregistrée depuis Personal Memory. Champs modifiés : ${propertyPresentation(type, name).label}.` };
    const property_changes = { [name]: value };
    v3.pending = true;
    try {
      const result = common
        ? await context.write('gift/revise', { request_key:key, id, expected_version:version, recipient_id:object_id, property_changes, source }, () => true)
        : await context.write('relation/revise', { request_key:key, id, expected_version:version, property_changes, replacement:{ request_key:key, kind, type, subject_id, object_id, context_id, period_label, valid_from, valid_to, source } }, () => true);
      context.invalidateAfterWrite();
      return result;
    } catch (error) {
      if (error.forbidden) v3.canWrite = false;
      throw error;
    } finally { v3.pending = false; }
  }
  function giftPart(input) {
    const raw = input.value.trim().replace(',', '.');
    if (!raw) return undefined;
    const amount = Number(raw);
    if (!/^\d+(?:\.\d{1,2})?$/.test(raw) || !Number.isSafeInteger(Math.round(amount * 100))) {
      input.focus();
      throw new Error('Saisissez une part positive ou nulle, avec au plus deux décimales.');
    }
    return amount;
  }
  function giftContributionChanges(original, rows, principal) {
    const changes = [], summary = [];
    const existing = new Set(rows.map(row => row.existing?.id));
    const next = rows.map(row => ({ ...row, donor:row.picker.get() }));
    const counts = new Map();
    for (const { donor } of next) counts.set(donor.id, (counts.get(donor.id) || 0) + 1);
    const currency = new Intl.NumberFormat('fr-FR', { style:'currency', currency:'EUR' });
    const description = (donor, part) => part == null ? donor.name : `${donor.name} (${currency.format(part)})`;
    const showPart = part => part == null ? 'non renseignée' : currency.format(part);
    for (const row of original) {
      if (existing.has(row.id)) continue;
      changes.push({ id:row.id, remove:true });
      summary.push(`Retirer ${description(row.donor, row.part)}`);
    }
    for (const { donor, existing, amount } of next) {
      const donorChanged = donor.id !== existing?.donor.id;
      if (donorChanged && (donor.id === principal || counts.get(donor.id) > 1)) {
        throw new Error('Choisissez chaque donateur une seule fois.');
      }
      const initialPart = existing?.part;
      const part = amount.value === String(initialPart ?? '') ? initialPart : giftPart(amount);
      if (!donorChanged && part === initialPart) continue;
      changes.push({
        ...(existing ? { id:existing.id } : {}),
        ...(donorChanged ? { donor_id:donor.id } : {}),
        ...(part !== initialPart ? { part:part ?? null } : {}),
      });
      const after = description(donor, part);
      if (!existing) summary.push(`Ajouter ${after}`);
      else if (donorChanged) summary.push(`${description(existing.donor, initialPart)} → ${after}`);
      else summary.push(`Part de ${donor.name} · ${showPart(initialPart)} → ${showPart(part)}`);
    }
    return { payload:{ expected_versions:Object.fromEntries(original.map(row => [row.id, row.version])), changes }, summary };
  }
  function giftContributors(form, initial = null) {
    const section = text('div', '', 'edit-fields');
    const list = text('div', '', 'edit-fields');
    const contributors = [];
    const share = initial ? null : editField(section, 'Part du donateur (€)');
    if (share) share.inputMode = 'decimal';
    const limit = Math.max(16, initial?.length || 0);
    const updateControls = () => {
      if (share) share.parentElement.hidden = !contributors.length;
      add.disabled = contributors.length >= limit;
    };
    function addRow(existing = null) {
      const box = text('fieldset', '', 'gift-donor-fields');
      box.append(text('legend', `Codonateur ${contributors.length + 1}`));
      const picker = entityPicker(box, 'Donateur', existing?.donor, true, { kinds:['person', 'foyer'] });
      const amount = editField(box, 'Part (€)', { value:existing?.part });
      amount.inputMode = 'decimal';
      const entry = { picker, amount, box, existing };
      box.append(button('Retirer ce codonateur', () => {
        contributors.splice(contributors.indexOf(entry), 1);
        box.remove();
        contributors.forEach(({ box }, index) => { box.querySelector('legend').textContent = `Codonateur ${index + 1}`; });
        updateControls();
        add.focus();
      }, 'quiet'));
      contributors.push(entry);
      list.append(box);
      updateControls();
      return box;
    }
    const add = button('Ajouter un codonateur', () => addRow().querySelector('input').focus(), 'secondary');
    for (const existing of initial || []) addRow(existing);
    updateControls();
    section.prepend(text('h3', initial ? 'Codonateurs' : 'Cadeau commun', 'form-section-heading'));
    section.append(list, add);
    form.append(section);
    return { contributors, share };
  }
  function addGift(scope, refresh) {
    const type = 'A_PRIS_CADEAU_POUR';
    if (!state.schema.some(definition => definition.name === type && definition.category === 'relation' && definition.status !== 'retired')) {
      notify('Le schéma des cadeaux est indisponible. Rechargez la page pour réessayer.');
      return;
    }
    startEditor('Ajouter un cadeau', form => {
      const donorSearch = scope.donors.length ? null : entityPicker(form, 'Offert par', null, true, { kinds:['person', 'foyer'] });
      const donor = scope.donors.length > 1
        ? editField(form, 'Offert par', { options:[['', 'Choisir un donateur'], ...scope.donors.map(entity => [entity.id, entity.name])], required:true })
        : null;
      if (scope.donors.length === 1) form.append(text('p', `Offert par ${scope.donors[0].name}`, 'detail-note'));
      const recipient = entityPicker(form, 'Destinataire', null, true, { kinds:['person', 'foyer'] });
      const defaults = {
        ...(scope.occasion && scope.occasion !== '~none' ? { occasion:scope.occasion } : {}),
        ...(scope.year ? { annee:Number(scope.year) } : {}),
      };
      const properties = relationPropertyFields(form, { value:type }, { type, properties:defaults }, 'Propriétés du cadeau');
      const canAddContributors = state.schema.some(definition => definition.name === 'CONTRIBUE_AU_CADEAU' && definition.status !== 'retired') &&
        state.schema.some(definition => definition.name === 'cadeau_commun' && definition.category === 'entity' && definition.status !== 'retired');
      const shared = canAddContributors ? giftContributors(form) : { contributors:[] };
      let recipientName, donorName, participants;
      return {
        route:'gift',
        payload(key, source) {
          const giver = donorSearch ? donorSearch.get() : donor ? scope.donors.find(entity => entity.id === donor.value) : scope.donors[0];
          if (!giver) throw new Error('Choisissez le donateur du cadeau.');
          donorName = giver.name;
          const to = recipient.get();
          recipientName = to.name;
          const values = { ...defaults, ...properties.changes() };
          for (const [name, value] of Object.entries(values)) if (value === null) delete values[name];
          if (typeof values.occasion === 'string') values.occasion = values.occasion.trim();
          validateGiftProperties(values);
          const ids = new Set([giver.id]);
          participants = shared.contributors.map(({ picker, amount }) => {
            const person = picker.get();
            if (ids.has(person.id)) throw new Error('Choisissez chaque donateur une seule fois.');
            ids.add(person.id);
            return { id:person.id, name:person.name, part:giftPart(amount) };
          });
          const payload = { request_key:key, household_id:giver.id, recipient_id:to.id, properties:values, source };
          if (participants.length) {
            payload.context_name = [`${values.cadeau} pour ${to.name}`, [values.occasion, values.annee].filter(Boolean).join(' '), donorName].filter(Boolean).join(' · ');
            payload.household_part = giftPart(shared.share);
            payload.contributors = participants.map(({ id, part }) => ({ id, part }));
          }
          return payload;
        },
        summary(p) {
          const amount = part => part == null ? '' : ` · ${new Intl.NumberFormat('fr-FR', { style:'currency', currency:'EUR' }).format(part)}`;
          const lines = [`${p.properties.cadeau} pour ${recipientName}`, [p.properties.occasion, p.properties.annee].filter(Boolean).join(' ') || 'Sans occasion',
            ...Object.entries(p.properties).filter(([name]) => !['cadeau','occasion','annee'].includes(name))
              .map(([name,value]) => `${propertyPresentation(type,name).label} · ${formatProperty(type,name,value)}`)];
          if (participants.length) lines.push(donorName + amount(p.household_part), ...participants.map(person => person.name + amount(person.part)));
          else if (donor || donorSearch) lines.push(`Offert par ${donorName}`);
          const note = giftVisibilityNote(p.properties, p.recipient_id, scope);
          if (note) lines.push(note);
          return lines;
        },
      };
    }, { dialog:$('gift-editor'), refresh, successMessage:'Cadeau ajouté.' });
  }
  function editRelation(assertion = null, from = null, options = {}) {
    startEditor(assertion ? 'Corriger la relation' : 'Ajouter une relation', form => {
      if (assertion) form.append(text('p', 'La correction efface la version remplacée. Pour un autre fait ou une nouvelle période, ajoutez une relation.', 'detail-note'));
      form.append(text('h3', 'Sens de la relation', 'form-section-heading'));
      const type = editField(form, 'Type de relation', { options: state.schema.filter(t => t.category === 'relation' && t.status !== 'retired').map(t => [t.name, relationLabel(t.name)]), value: assertion?.type || state.schema.find(t => t.category === 'relation')?.name || '', required: true });
      const subject = entityPicker(form, 'De', assertion ? state.entities.get(assertion.subject_id) : from);
      const object = entityPicker(form, 'Vers', assertion ? state.entities.get(assertion.object_id) : null);
      if (!assertion) { form.append(text('p', 'Vous pouvez aussi choisir la cible en cliquant une identité dans le graphe.', 'detail-note')); v3.target = entity => object.choose(entity); }
      const contextTitle = () => relationContextLabel({ kind: 'relation', type: type.value });
      const context = entityPicker(form, `${contextTitle()} (facultatif)`, assertion?.context_id ? state.entities.get(assertion.context_id) : null, false);
      type.addEventListener('change', () => context.setLabel(`${contextTitle()} (facultatif)`));
      form.append(text('h3', 'Période', 'form-section-heading'));
      const label = editField(form, 'Période nommée', { value: assertion?.period_label, placeholder: 'Ex. année scolaire 2025–2026' });
      const fromDate = editField(form, 'Début connu', { value: assertion?.valid_from, placeholder: 'AAAA, AAAA-MM ou AAAA-MM-JJ' });
      const toDate = editField(form, 'Fin connue (incluse)', { value: assertion?.valid_to, placeholder: 'Laisser vide si inconnue', hint: 'Un fait terminé reste dans le graphe. Ne déduisez pas une date précise d’une période nommée.' });
      const properties = relationPropertyFields(form, type, assertion);
      return {
        correcting: !!assertion, anchor: from?.id || assertion?.subject_id, route: assertion ? 'relation/revise' : 'relation',
        payload(key, source) {
          const a = subject.get(), b = object.get(), c = context.get();
          if (!type.value) throw new Error('Choisissez un type de relation existant.');
          const definition = state.schema.find(t => t.category === 'relation' && t.name === type.value);
          for (const [entity, allowed, title] of [[a, definition?.subject_kinds, 'De'], [b, definition?.object_kinds, 'Vers']]) {
            if (allowed?.length && !allowed.includes(entity.kind)) throw new Error(`« ${title} » : ${type.value} attend ${allowed.map(kindLabel).join(' ou ')} ; ${entity.name} est de type ${kindLabel(entity.kind)}.`);
          }
          const replacement = { request_key:key, kind:'relation', type:type.value, subject_id:a.id, object_id:b.id, context_id:c?.id || '', period_label:label.value.trim(), valid_from:fromDate.value.trim(), valid_to:toDate.value.trim(), source };
          const changes = properties.changes();
          if (assertion) return { request_key:key, id:assertion.id, expected_version:assertion.version, replacement, ...(Object.keys(changes).length ? {property_changes:changes} : {}) };
          if (Object.keys(changes).length) replacement.properties = changes;
          return replacement;
        },
        summary(p) {
          const a = p.replacement || p;
          const before = assertion ? [`Avant : ${state.entities.get(assertion.subject_id)?.name} → ${assertion.type} → ${state.entities.get(assertion.object_id)?.name}`, `${relationContextLabel(assertion)} avant : ${state.entities.get(assertion.context_id)?.name || 'aucun'}`, period(assertion)] : [];
          return [...before, `Après : ${subject.get().name} → ${a.type} → ${object.get().name}`, `${relationContextLabel(a)} : ${context.get()?.name || 'aucun'}`, period(a), ...properties.summary(p.property_changes || a.properties || {})];
        },
        correctionFields(p) {
          const revised = p.replacement;
          const structuralFields = {
            type: 'Type de relation', subject_id: 'De', object_id: 'Vers', context_id: relationContextLabel(revised),
            period_label: 'Période nommée', valid_from: 'Début connu', valid_to: 'Fin connue',
          };
          return [
            ...Object.entries(structuralFields).filter(([name]) => (assertion[name] || '') !== revised[name]).map(([, label]) => label),
            ...Object.keys(p.property_changes || {}).map(name => propertyPresentation(revised.type, name).label),
          ];
        },
      };
    }, options);
  }
  function memoryEntities(form, initial = [], options = {}) {
      const related=text('details','','journal-create-options journal-identity-picker'),chosen=text('div','','journal-create-identities');
      const heading=text('summary','Éléments associés');heading.append(text('small','Facultatif'));related.append(heading);form.append(related);related.open=initial.length>0;
      const controls=text('div','','journal-identity-controls');related.append(controls);
      const input=document.createElement('input');input.className='journal-identity-search';input.setAttribute('aria-label','Rechercher un élément par nom');
      input.setAttribute('role','combobox');input.setAttribute('aria-autocomplete','list');input.setAttribute('aria-expanded','false');
      input.type='search';input.placeholder='Rechercher par nom…';input.maxLength=160;input.autocomplete='off';controls.append(input,chosen);
      const results=text('div','','picker-results journal-identity-results');results.id=`journal-identity-options-${++memoryPickerSequence}`;results.setAttribute('role','listbox');results.setAttribute('aria-label','Résultats de recherche');input.setAttribute('aria-controls',results.id);
      const feedback=text('p','','journal-identity-feedback');feedback.setAttribute('role','status');controls.append(results,feedback);
      const items=new Map(initial.map(e=>[e.id,e])),roles=new Map(initial.map(e=>[e.id,e.role]));let serial=0,timer,activeIndex=-1;
      const active=request=>request===serial && related.isConnected && !options.signal?.aborted && (!options.active || options.active());
      function clearResults(){
        activeIndex=-1;input.removeAttribute('aria-activedescendant');input.setAttribute('aria-expanded','false');results.replaceChildren();feedback.textContent='';
      }
      function revealResult(result){
        const row=result.getBoundingClientRect(),list=results.getBoundingClientRect();
        if(row.bottom>list.bottom)results.scrollTop+=row.bottom-list.bottom;
        else if(row.top<list.top)results.scrollTop+=row.top-list.top;
        const scroller=related.closest('.journal-create-fields,.journal-edit-fields');
        if(scroller){
          const visible=result.getBoundingClientRect(),box=scroller.getBoundingClientRect();
          if(visible.bottom>box.bottom-4)scroller.scrollTop+=visible.bottom-box.bottom+8;
          else if(visible.top<box.top+4)scroller.scrollTop+=visible.top-box.top-4;
        }
      }
      function selectResult(index){
        activeIndex=index;
        for(const [position,result] of [...results.children].entries())result.setAttribute('aria-selected',String(position===index));
        const result=results.children[index];
        if(result){input.setAttribute('aria-activedescendant',result.id);revealResult(result);}
        else input.removeAttribute('aria-activedescendant');
      }
      function changed(){input.dispatchEvent(new platform.Event('memoryentitieschange',{bubbles:true}));}
      function renderChosen(){
        chosen.replaceChildren();
        for(const entity of items.values()){
          const row=text('div','','journal-create-identity');const remove=button('×',()=>{items.delete(entity.id);renderChosen();input.focus();changed();},'quiet');
          remove.setAttribute('aria-label',`Retirer ${entity.name}`);append(row,text('span',entity.name),remove);chosen.append(row);
        }
        input.disabled=items.size>=20;input.placeholder=input.disabled?'20 sélections maximum':'Rechercher par nom…';
      }
      input.addEventListener('keydown',event=>{
        if(event.isComposing || !active(serial))return;
        const count=results.children.length;
        if((event.key==='ArrowDown' || event.key==='ArrowUp') && count){
          event.preventDefault();selectResult(event.key==='ArrowDown'?(activeIndex+1)%count:activeIndex<0?count-1:(activeIndex-1+count)%count);
        }else if(event.key==='Enter' && count){
          event.preventDefault();event.stopPropagation();if(activeIndex>=0)results.children[activeIndex].click();
        }else if(event.key==='Escape' && (input.value || count || feedback.textContent)){
          event.preventDefault();event.stopPropagation();platform.clearTimeout(timer);serial++;input.value='';clearResults();changed();
        }
      });
      input.addEventListener('input',()=>{
        platform.clearTimeout(timer);const request=++serial,query=input.value.trim();clearResults();if(!query)return;
        timer=platform.setTimeout(async()=>{
          if(!active(request))return;
          try{
            const page=await api('entities',{q:query,sort:'relevance',limit:10},options.signal);if(!active(request))return;
            const matches=page.items.filter(e=>!e.merged_into && !items.has(e.id));
            results.replaceChildren(...matches.map((e,index)=>{const result=button('',()=>{
              if(!active(request))return;rememberEntity(e);items.set(e.id,e);input.value='';clearResults();serial++;renderChosen();if(!input.disabled)input.focus();changed();
            },'picker-result');result.id=`${results.id}-${request}-${index}`;result.tabIndex=-1;result.setAttribute('role','option');result.setAttribute('aria-selected','false');result.append(text('span',e.name),text('small',kindLabel(e.kind)));return result;}));
            input.setAttribute('aria-expanded',String(matches.length>0));
            feedback.textContent=matches.length?`${matches.length} résultat${matches.length>1?'s':''}. Utilisez les flèches puis Entrée pour ajouter.`:'Aucune nouvelle identité trouvée.';
            if(results.firstElementChild && document.activeElement===input)revealResult(results.firstElementChild);
          }catch(error){if(active(request) && error.name!=='AbortError'){clearResults();feedback.textContent=error.message;}}
        },250);
      });
      renderChosen();
      return ()=>{if(input.value.trim()){input.focus();throw new Error('Choisissez un résultat ou effacez la recherche.');}return [...items.values()].map(e=>({id:e.id,name:e.name,kind:e.kind,role:roles.get(e.id) || (e.kind==='place'?'place':'participant')}));};
  }
  function tagSuggestions(input, results, choose, active) {
    let timer, controller;
    function clear() {
      platform.clearTimeout(timer);
      controller?.abort();
      results.replaceChildren();
    }
    function lookup(delay = 0) {
      clear();
      timer = platform.setTimeout(async () => {
        if (!active()) return;
        const request = new AbortController();
        controller = request;
        results.replaceChildren(text('p', 'Recherche des tags…', 'muted'));
        try {
          const tags = await api('journal/tags', {q:input.value.trim().normalize('NFC')}, request.signal);
          if (request.signal.aborted || !active()) return;
          results.replaceChildren(...tags.map(tag => button(tag, () => choose(tag), 'quiet picker-result')));
          if (!tags.length) results.append(text('p', 'Aucun tag trouvé.', 'muted'));
        } catch (error) {
          if (!request.signal.aborted && active()) results.replaceChildren(text('p', error.message, 'muted'));
        }
      }, delay);
    }
    input.addEventListener('input', () => { if (!input.readOnly) lookup(200); });
    return {lookup, clear};
  }

  function memoryTags(form, initial = [], options = {}) {
    const details = text('details', '', 'journal-create-options');
    details.open = initial.length > 0;
    details.append(text('summary', 'Tags (facultatif)'));
    const selected = text('div', '', 'memory-tags');
    const input = editField(details, 'Rechercher ou créer un tag', {type:'search'});
    details.insertBefore(selected, input.closest('label'));
    input.maxLength = 120; // HTML measures UTF-16 units; validation below counts code points.
    input.autocomplete = 'off';
    const results = text('div', '', 'picker-results tag-results');
    results.setAttribute('aria-live', 'polite');
    const feedback = text('p', '', 'journal-identity-feedback');
    feedback.setAttribute('role', 'status');
    const tags = [...initial];
    const active = () => details.open && details.isConnected && !input.readOnly && !options.signal?.aborted && (!options.active || options.active());
    const suggestions = tagSuggestions(input, results, add, active);
    options.signal?.addEventListener('abort', suggestions.clear, {once:true});
    function render() {
      selected.replaceChildren(...tags.map((tag, i) => {
        const remove = button(`${tag} ×`, () => { tags.splice(i, 1); render(); input.focus(); }, 'quiet memory-tag');
        remove.setAttribute('aria-label', `Retirer le tag ${tag}`);
        return remove;
      }));
    }
    function get(raw = input.value) {
      const label = raw.trim().normalize('NFC');
      if (!label) return [...tags];
      if ([...label].length > 60 || /\p{Cc}/u.test(raw)) throw new Error('Utilisez un tag de 60 caractères au maximum, sans caractère de contrôle.');
      if (tags.some(tag => tag.toLowerCase() === label.toLowerCase())) return [...tags];
      if (tags.length >= 12) throw new Error('Un souvenir peut avoir jusqu’à 12 tags.');
      return [...tags, label];
    }
    function add(label) {
      if (!active()) return;
      try { tags.splice(0, tags.length, ...get(label)); }
      catch (error) { feedback.textContent = error.message; input.focus(); return; }
      input.value = '';
      feedback.textContent = '';
      suggestions.clear();
      render();
      input.focus();
    }
    input.addEventListener('input', () => { feedback.textContent = ''; });
    input.addEventListener('keydown', event => {
      if (event.key === 'Enter' && !event.isComposing) { event.preventDefault(); add(input.value); }
      if (event.key === 'Escape' && (input.value || results.children.length)) {
        event.preventDefault();
        event.stopPropagation();
        input.value = '';
        feedback.textContent = '';
        suggestions.clear();
      }
    });
    details.addEventListener('toggle', () => { if (details.open) suggestions.lookup(); else suggestions.clear(); });
    const addButton = button('Ajouter le tag', () => add(input.value), 'secondary');
    details.append(addButton, results, feedback);
    form.append(details);
    render();
    return () => get();
  }

  function memoryFields(form, options = {}) {
    const entity=options.entity;
    if(entity) form.append(text('p', `Souvenir lié à ${entity.name}.`, 'detail-note'));
    const kind = editField(form, 'Nature', { options: [['fact','Fait'],['event','Événement'],['decision','Décision']], value:options.kind || 'fact' });
    kind.setAttribute('aria-label','Nature');
    const copy = editField(form, 'Texte du souvenir', { multiline: true, required: true });
    copy.maxLength=4096;
    if(entity) form.append(text('h3', 'Dates et période', 'form-section-heading'));
    const date = editField(form, 'Date du souvenir', { type:options.datePicker?'date':'text', value:options.date || '', placeholder:options.datePicker?'':'AAAA, AAAA-MM ou AAAA-MM-JJ', hint: 'Obligatoire pour un événement, facultative pour un fait ou une décision. Distincte de sa période de validité.' });
    let dateValue=()=>date.value.trim();
    let syncDateNature=()=>{};
    if(options.datePicker) {
      const tools=text('div','','journal-date-tools'),precisionBox=text('details','','journal-date-precision');
      const summary=text('summary','Date imprécise');precisionBox.append(summary);tools.append(precisionBox);
      const precision=editField(precisionBox,'Précision de la date',{options:[['day','Jour précis'],['month','Mois seulement'],['year','Année seulement']]});precision.setAttribute('aria-label','Précision de la date');
      const withoutLabel=text('label','Sans date','journal-without-date'),without=document.createElement('input');without.type='checkbox';withoutLabel.prepend(without);tools.append(withoutLabel);form.append(tools);
      let datedValue=date.value;
      const syncWithoutDate=()=>{if(without.checked){datedValue=date.value || datedValue;date.value='';}else date.value=datedValue;date.disabled=without.checked;precision.disabled=without.checked;};
      without.addEventListener('change',syncWithoutDate);
      syncDateNature=()=>{withoutLabel.hidden=kind.value==='event';if(kind.value==='event' && without.checked){without.checked=false;syncWithoutDate();}};
      const updatePrecision=()=>{
        const value=date.value,mode=precision.value;
        date.type=mode==='year'?'number':mode==='month'?'month':'date';date.inputMode=mode==='year'?'numeric':'';date.step='1';
        date.removeAttribute('maxlength');date.removeAttribute('placeholder');
        date.min=mode==='year'?'1':mode==='month'?'0001-01':'0001-01-01';date.max=mode==='year'?'2200':mode==='month'?'2200-12':'2200-12-31';
        // Unsupported native month controls fall back to the ISO text value.
        if(mode==='month' && date.type!=='month'){date.type='text';date.pattern='[0-9]{4}-[0-9]{2}';date.placeholder='AAAA-MM';}else date.removeAttribute('pattern');
        date.value=mode==='year'?(value?String(parseInt(value.slice(0,4),10)):''):mode==='month'?(value.length>=7?value.slice(0,7):''):(value.length===10?value:'');
        summary.textContent=mode==='day'?'Date imprécise':`Date imprécise · ${mode==='month'?'mois':'année'}`;
      };
      precision.value=date.value.length===4?'year':date.value.length===7?'month':'day';precisionBox.open=precision.value!=='day';updatePrecision();
      precision.addEventListener('change',updatePrecision);
      dateValue=()=>without.checked?'':precision.value==='year' && date.value?String(Number(date.value)).padStart(4,'0'):date.value.trim();
    }
    const validity=entity?form:text('details','','journal-create-options');
    if(!entity) { validity.append(text('summary','Période de validité (facultatif)')); form.append(validity); }
    const from = editField(validity, 'Début de validité', { placeholder: 'Facultatif' }); const to = editField(validity, 'Fin de validité', { placeholder: 'Facultatif' });
    const updateValidity = () => { syncDateNature();if(!entity) validity.hidden=kind.value==='event'; for (const input of [from,to]) { input.closest('label').hidden = kind.value === 'event'; input.disabled = kind.value === 'event'; } };
    kind.addEventListener('change',updateValidity); updateValidity();
    let selected;
    if(entity) {
      form.append(text('h3','Identités associées','form-section-heading'));
      const other=entityPicker(form,'Autre identité liée (facultatif)',null,false);
      const role=editField(form,'Rôle de cette autre identité',{options:[['participant','Participant'],['place','Lieu'],['subject','Sujet']]});
      selected=()=>{const peer=other.get(),items=[{id:entity.id,name:entity.name,kind:entity.kind,role:'subject'}];if(peer && peer.id!==entity.id)items.push({id:peer.id,name:peer.name,kind:peer.kind,role:role.value});return items;};
    } else {
      selected=memoryEntities(form,[],options.picker);
    }
    const tags = memoryTags(form, [], options.picker);
    return { memory:true, anchor:entity?.id || '', route:'memory', input:copy, date, kind, memoryText:()=>copy.value, payload(key,source){
      if(!copy.value.trim()){copy.focus();throw new Error('Le texte du souvenir est nécessaire.');}
      if(new platform.TextEncoder().encode(copy.value).length>4096 || copy.value.includes('\0'))throw new Error('Le texte est trop long ou contient un caractère invalide.');
      if(kind.value==='event' && !dateValue()){date.focus();throw new Error('Renseignez la date réelle de l’événement, même partielle.');}
      return {kind:kind.value,memory:{request_key:key,text:copy.value.trim(),occurred_at:dateValue(),valid_from:kind.value==='event'?'':from.value.trim(),valid_to:kind.value==='event'?'':to.value.trim(),entities:selected(),tags:tags(),source}};
    },summary:p=>[recordKinds[p.kind],p.memory.text,p.memory.entities.length?`Avec : ${p.memory.entities.map(e=>`${e.name} (${({subject:'sujet',participant:'participant',place:'lieu'})[e.role] || e.role})`).join(', ')}`:'Sans identité associée',period(p.memory),...(p.memory.tags.length?[`Tags : ${p.memory.tags.join(', ')}`]:[])]};
  }
  function addMemory(entity) {
    startEditor('Ajouter un souvenir',form=>memoryFields(form,{entity}));
  }

    return {editingBlocksNavigation,closeEditor,dismissEditorDialog,editField,entityPicker,startEditor,editProfile,editRelation,addAttribute,addGift,editGift,setGiftProperty,manageRelationProperties,memoryEntities,memoryTags,tagSuggestions,memoryFields,addMemory};
  }
  return {createEditor};
});
