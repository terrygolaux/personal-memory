'use strict';
// The journal owns its read state: it never depends on the graph's loaded nodes.
(() => {
  const $ = id => document.getElementById(id);
  const months = ['janvier','février','mars','avril','mai','juin','juillet','août','septembre','octobre','novembre','décembre'];
  const j = {active:false, initialized:false, request:0, controller:null, page:null, cursor:'', edit:null, period:'', focus:'', selectedDate:'', month:'', person:null, tag:'', from:'', to:'', timer:0, peopleRequest:0, peopleCursor:'', peopleTimer:0, peopleController:null};
  let ui, tagSuggestions;
  const capital = value => value.charAt(0).toLocaleUpperCase('fr') + value.slice(1);
  const civilDate = date => { const result = new Date(0); result.setUTCFullYear(Number(date.slice(0,4)), Number(date.slice(5,7) || 1)-1, Number(date.slice(8,10) || 1)); result.setUTCHours(12,0,0,0); return result; };
  function dateLabel(date) {
    if (!date) return 'Sans date';
    if (date.length === 4) return `${date} — mois non précisé`;
    const month = `${capital(months[Number(date.slice(5,7))-1])} ${date.slice(0,4)}`;
    if (date.length === 7) return `${month} — jour non précisé`;
    return new Intl.DateTimeFormat('fr-FR',{day:'numeric',month:'long',year:'numeric',timeZone:'UTC'}).format(civilDate(date));
  }
  function monthLabel(value) { return `${capital(months[Number(value.slice(5,7))-1])} ${value.slice(0,4)}`; }
  function calendarDays(month) {
    const first = civilDate(month), offset = (first.getUTCDay()+6)%7;
    const last = new Date(first); last.setUTCMonth(last.getUTCMonth()+1,0);
    return {offset, count:last.getUTCDate()};
  }
  function currentDate() {
    const parts = new Intl.DateTimeFormat('fr-CA',{timeZone:'Europe/Paris',year:'numeric',month:'2-digit',day:'2-digit'}).formatToParts(new Date());
    return ['year','month','day'].map(type=>parts.find(p=>p.type===type).value).join('-');
  }
  const currentMonth=()=>currentDate().slice(0,7);
  function changeMonth(delta) {
    const d = civilDate(j.month); d.setUTCMonth(d.getUTCMonth()+delta);
    const year = d.getUTCFullYear(); if (year < 1 || year > 2200) return;
    navigate(`${String(year).padStart(4,'0')}-${String(d.getUTCMonth()+1).padStart(2,'0')}`,'',true);
  }
  function parameters(cursor='') {
    return {q:$('journal-query').value.trim(), entity_id:j.person?.id || '', tag:j.tag, kind:$('journal-kind').value, content:$('journal-content').value, from:j.from, to:j.to, period:j.period, focus:j.focus, calendar_month:j.month, cursor, limit:30};
  }
  function closeCalendar(focus=false) {
    $('journal').classList.remove('calendar-open'); $('journal-toggle-calendar').setAttribute('aria-expanded','false');
    if (focus) $('journal-toggle-calendar').focus();
  }
  const isDocumentary=tags=>(tags || []).some(tag=>tag.normalize('NFC').toLocaleLowerCase('fr')==='documentaire');
  function navigate(period, focus='', keepCalendar=false) {
    if(!ui.canNavigate()) return;
    j.period=period; j.focus=focus; j.selectedDate=focus.length===10?focus:'';
    if (/^\d{4}-\d{2}$/.test(period)) j.month=period;
    else if(/^\d{4}$/.test(period)) j.month=`${period}-${j.month.slice(5) || currentMonth().slice(5)}`;
    if (keepCalendar) document.querySelector('.journal-main').scrollTop=0;
    else closeCalendar();
    load('',!keepCalendar);
  }
  function choosePerson(person) {
    if(!ui.canNavigate()) return;
    j.person=person; renderFilterLabels(); ui.replaceJournalURL(j.tag,j.person);
    $('journal-person-picker').open=false; $('journal-person-label').focus(); applyFilters();
  }
  function renderFilterLabels() {
    $('journal-person-label').textContent = j.person ? j.person.name || 'Personne sélectionnée' : 'Toutes les personnes';
    $('journal-tag-label').textContent = j.tag || 'Tous les tags';
    const kind=$('journal-kind'), content=$('journal-content'), range=[j.from && `À partir de ${j.from}`,j.to && `Jusqu’au ${j.to}`].filter(Boolean).join(' · ');
    const values=[j.person && $('journal-person-label').textContent,j.tag,kind.value && kind.selectedOptions[0]?.textContent,content.value!=='lived' && content.selectedOptions[0]?.textContent,range].filter(Boolean);
    $('journal-advanced-label').textContent=values.length ? `Filtres (${values.length})` : 'Filtres';
    $('journal-filter-values').replaceChildren(...values.map(value=>ui.text('span',value,'journal-filter-value')));
    $('journal-filter-summary').hidden=!values.length && !$('journal-query').value.trim() && !j.period;
  }
  function chooseTag(tag) {
    if (!ui.canNavigate()) return;
    j.tag = tag;
    renderFilterLabels();
    $('journal-tag-query').value = '';
    $('journal-tag-picker').open = false;
    tagSuggestions.clear();
    $('journal-tag-label').focus();
    ui.replaceJournalURL(j.tag,j.person);
    applyFilters();
  }
  function clearFilters() {
    $('journal-filters').reset();
    j.person = null;
    j.tag = '';
    j.from = j.to = '';
    clearRangeError();
    renderFilterLabels();
    for (const id of ['journal-person-picker','journal-tag-picker','journal-range','journal-advanced']) $(id).open = false;
    tagSuggestions?.clear();
    ui.replaceJournalURL('',null);
  }
  function applyFilters() {
    if(!ui.canNavigate()) return;
    clearTimeout(j.timer); j.timer=0; j.period=''; j.focus=''; renderFilterLabels(); load();
  }
  function clearRangeError() {
    $('journal-from').removeAttribute('aria-invalid');
    $('journal-to').removeAttribute('aria-invalid');
    $('journal-range-error').textContent='';
  }
  function applyRange() {
    if (!ui.canNavigate()) return;
    const start=$('journal-from'), end=$('journal-to');
    const from=start.value.trim(), to=end.value.trim();
    const valid=date=>!date || /^\d{4}(?:-\d{2}(?:-\d{2})?)?$/.test(date) &&
      +date.slice(0,4)>=1 && +date.slice(0,4)<=2200 && civilDate(date).toISOString().slice(0,date.length)===date;
    const invalid=[start,end].find(input=>!valid(input.value.trim()));
    const lastDay=to.length===4 ? `${to}-12-31` : to.length===7 && !invalid ? `${to}-${calendarDays(to).count}` : to;
    clearRangeError();
    if (invalid || (from && to && from>lastDay)) {
      const field=invalid || end;
      $('journal-range-error').textContent=invalid ? 'Saisissez une date réelle entre 0001 et 2200 (AAAA, AAAA-MM ou AAAA-MM-JJ).' : 'La fin de période doit suivre son début.';
      field.setAttribute('aria-invalid','true'); field.focus();
      return;
    }
    j.from=from; j.to=to;
    $('journal-range').open=false;
    $('journal-range').querySelector('summary').focus();
    applyFilters();
  }
  async function people(more=false) {
    j.peopleController?.abort(); const controller=new AbortController(); j.peopleController=controller;
    const request=++j.peopleRequest;
    if (!more) { j.peopleCursor=''; $('journal-people').replaceChildren(); }
    $('journal-people-more').hidden=true; $('journal-person-status').textContent='Recherche…';
    try {
      const page=await ui.api('entities',{q:$('journal-person-query').value.trim(),kind:'person',sort:'relevance',limit:20,cursor:more?j.peopleCursor:''},controller.signal);
      if (request!==j.peopleRequest || !j.active) return;
      for (const entity of page.items || []) if (!entity.merged_into) $('journal-people').append(ui.button(entity.name,()=>choosePerson(entity),'quiet'));
      j.peopleCursor=page.next_cursor || ''; $('journal-people-more').hidden=!j.peopleCursor;
      $('journal-person-status').textContent=$('journal-people').children.length?'':'Aucune personne trouvée.';
    } catch(error) { if(request===j.peopleRequest && error.name!=='AbortError') $('journal-person-status').textContent=error.message; }
  }
  // Souvenirs du mois affiché dont le jour est inconnu : total du mois moins les jours précis.
  function daylessCount(page) {
    const total=page?.buckets?.find(bucket=>bucket.date===page.calendar_month)?.count || 0;
    return total-Object.values(page?.days || {}).reduce((sum,count)=>sum+count,0);
  }
  function renderCalendar() {
    if (!j.month) j.month=currentMonth();
    const today=currentDate();
    const buckets=j.page?.buckets || [], years=[...new Set([...buckets.map(b=>b.date.slice(0,4)),j.month.slice(0,4)])].sort().reverse();
    $('journal-year').replaceChildren(...years.map(year=>new Option(year,year))); $('journal-year').value=j.month.slice(0,4);
    $('journal-month-heading').textContent=monthLabel(j.month);
    $('journal-prev-month').disabled=j.month==='0001-01'; $('journal-next-month').disabled=j.month==='2200-12';
    const calendar=$('journal-calendar'); calendar.replaceChildren();
    for (const label of ['Lun','Mar','Mer','Jeu','Ven','Sam','Dim']) { const day=ui.text('span',label,'journal-weekday'); day.setAttribute('aria-hidden','true'); calendar.append(day); }
    const {offset,count}=calendarDays(j.month);
    for(let i=0;i<offset;i++) { const blank=ui.text('span',''); blank.setAttribute('aria-hidden','true'); calendar.append(blank); }
    for(let day=1;day<=count;day++) {
      const date=`${j.month}-${String(day).padStart(2,'0')}`, n=j.page?.days?.[date] || 0;
      const b=ui.button(String(day),()=>navigate(j.month,date),'journal-day');
      b.setAttribute('aria-label',`${dateLabel(date)} · ${n} souvenir${n>1?'s':''}`);
      if (date===(j.selectedDate || today)) b.setAttribute('aria-current','date');
      if (date===j.selectedDate) b.classList.add('is-selected');
      if (date===today) {b.classList.add('is-today');b.setAttribute('aria-label',`${dateLabel(date)} · Aujourd’hui · ${n} souvenir${n>1?'s':''}`);}
      if(n) b.classList.add('has-memories'); calendar.append(b);
    }
    const dayless=$('journal-dayless'), unknown=j.page?.calendar_month===j.month ? daylessCount(j.page) : 0;
    dayless.hidden=!unknown;
    dayless.replaceChildren(ui.text('span','Jour non précisé'),ui.text('span',String(unknown)));
    dayless.setAttribute('aria-label',`${dateLabel(j.month)} · ${unknown} souvenir${unknown>1?'s':''}`);
    dayless.setAttribute('aria-pressed',String(j.focus===j.month));
    const lastMonth=buckets.map(bucket=>bucket.date).filter(date=>date.length===7).sort().at(-1);
    const jump=$('journal-last-month');
    jump.hidden=!lastMonth || lastMonth===j.month || Object.values(j.page?.days || {}).some(count=>count>0);
    jump.dataset.month=lastMonth || '';
    const list=$('journal-months'); list.replaceChildren();
    const yearBuckets=buckets.filter(b=>b.date.startsWith(j.month.slice(0,4)));
    const maximum=Math.max(1,...yearBuckets.map(bucket=>bucket.count));
    for(const bucket of yearBuckets) {
      const label=bucket.date.length===4?'Mois non précisé':capital(months[Number(bucket.date.slice(5,7))-1]);
      const b=ui.button('',()=>navigate(bucket.date),'quiet');
      b.append(ui.text('span',label),ui.text('span',String(bucket.count),'journal-month-count'),ui.volumeIndicator(bucket.count,maximum));
      if(j.period===bucket.date) b.setAttribute('aria-current','page'); list.append(b);
    }
    $('journal-undated').textContent=`Sans date (${j.page?.undated_count || 0})`;
    $('journal-undated').setAttribute('aria-pressed',String(j.period==='undated'));
    $('journal-all').setAttribute('aria-pressed',String(j.period===''));
  }
  async function loadHistory(details, record) {
    const content=details.querySelector('.journal-provenance');
    if (!details.open || content.dataset.loaded) return;
    content.dataset.loaded='true';
    content.append(ui.source(record.source,'Source du souvenir'));
    if(record.change_source) content.append(ui.source(record.change_source,'Justification de la dernière correction'));
    const list=ui.text('div',''), status=ui.text('p','','muted'), more=ui.button('Versions précédentes',()=>read(cursor));
    more.hidden=true; content.append(status,list,more); let cursor=0,pending=false;
    const epoch=j.request;
    async function read(before=0) {
      if(pending) return; pending=true; more.disabled=true; status.textContent='Chargement de l’historique…';
      try {
        const page=await ui.api('history',{category:'memory',id:record.id,before_version:before || '',limit:5},j.controller?.signal);
        if(epoch!==j.request || !j.active || !content.isConnected) return;
        for(const entry of page.items || []) {
          const section=ui.text('section','','journal-old-version');
          section.append(ui.text('h4',`Version ${entry.version}`),ui.text('p',entry.payload.text),ui.text('p',ui.period(entry.payload),'muted'),ui.source(entry.payload.source,'Source de cette version'));
          if (entry.payload.tags?.length) section.append(ui.text('p', `Tags · ${entry.payload.tags.join(' · ')}`, 'muted'));
          if(entry.correction_source) section.append(ui.source(entry.correction_source,'Justification de la modification'));
          list.append(section);
        }
        cursor=page.next_before_version || 0; more.hidden=!cursor; status.textContent=list.children.length?'':'Aucune version précédente conservée.';
      } catch(error) { if(epoch===j.request && error.name!=='AbortError') { status.textContent=error.message; more.hidden=false; more.textContent='Réessayer le chargement'; } }
      finally { pending=false; more.disabled=false; }
    }
    await read();
  }
  function historyEntry(record) {
    const details=ui.text('details','','journal-history');
    details.append(ui.text('summary','Source et historique'),ui.text('div','','journal-provenance'));
    details.addEventListener('toggle',()=>loadHistory(details,record));
    return details;
  }
  function editingControls(editing) {
    $('journal').classList.toggle('is-editing',editing);
    for(const id of ['journal-navigation','journal-filters']) $(id).inert=editing;
    for(const id of ['journal-add','journal-refresh','journal-newer','journal-older','journal-toggle-calendar']) $(id).disabled=editing;
    for(const button of document.querySelectorAll('.journal-entry-actions button')) button.disabled=editing;
    syncEditorViewport();
  }
  function syncEditorViewport() {
    const compact=!!j.edit && getComputedStyle(j.edit.form).position==='fixed';
    document.querySelector('.app-header').inert=compact;
    for(const entry of document.querySelectorAll('.journal-entry')) entry.inert=compact && !entry.contains(j.edit.form);
    for(const content of document.querySelectorAll('.journal-entry-body > :not(.journal-text-editor)')) content.inert=compact;
    if(compact) revealCreateField(document.activeElement);
  }
  function revealCreateField(input) {
    if(!j.edit?.fields?.contains(input)) return;
    const field=input.getBoundingClientRect(),box=j.edit.fields.getBoundingClientRect();
    if(field.top<box.top+4) j.edit.fields.scrollTop+=field.top-box.top-4;
    else if(field.bottom>box.bottom-4) j.edit.fields.scrollTop+=field.bottom-box.bottom+4;
  }
  function focusTextInput(input) {
    input.focus({preventScroll:true});
    if(getComputedStyle(input.form).position!=='fixed') input.scrollIntoView({block:'nearest'});
    else revealCreateField(input);
  }
  async function writeMemory(edit,route,accept) {
    const alive=()=>j.edit===edit && j.active && edit.form.isConnected;
    const response=await fetch(`/graph/api/write/${route}`,{method:'POST',mode:'cors',credentials:'same-origin',cache:'no-store',headers:{'Content-Type':'application/json',Accept:'application/json'},body:JSON.stringify(edit.frozen),signal:AbortSignal.any([edit.controller.signal,AbortSignal.timeout(15000)])});
    if(!alive()) return null;
    if(response.status===401) { ui.expired(); return null; }
    const result=await response.json().catch(()=>null);
    if(!alive()) return null;
    if(!response.ok) {
      const messages={VERSION_CONFLICT:'Ce souvenir a été modifié ailleurs. Votre texte est conservé ici. Copiez-le si besoin, puis annulez pour charger la version actuelle.',IDEMPOTENCY_CONFLICT:'Cette tentative ne correspond plus à la version attendue. Votre texte est conservé ; annulez pour actualiser le souvenir.',ENTITY_CONFLICT:'Une identité associée a changé. Votre brouillon est conservé ; copiez-le si besoin, puis annulez pour reprendre la sélection.',ENTITY_MERGED:'Une identité associée a été fusionnée. Annulez puis choisissez sa destination.',INVALID_DATE:'La date est invalide. Utilisez une date réelle au format AAAA, AAAA-MM ou AAAA-MM-JJ.',INVALID_TAG:'Vérifiez les tags. Un souvenir peut avoir jusqu’à 12 tags de 60 caractères chacun.'};
      const definitive=response.status<500 && response.status!==429 || response.status===501;
      throw Object.assign(new Error(messages[result?.error] || (response.status===403?'Cette session ne permet plus de modifier les souvenirs. Votre texte est conservé ; annulez puis reconnectez-vous.':response.status===404?'Ce souvenir ou une identité n’est plus disponible. Copiez le texte si besoin avant d’annuler.':'Le souvenir a été refusé. Vérifiez son texte, ses dates et les identités associées.')),{definitive,terminal:response.status===403 || response.status===404 || response.status===409});
    }
    if(!result || !accept(result)) throw new Error('Réponse non confirmée.');
    return result;
  }
  function createMemory() {
    if(!ui.canWrite() || !ui.canNavigate()) return;
    if(!j.initialized || $('journal-entries').getAttribute('aria-busy')==='true') {ui.notify('Attendez la fin du chargement avant d’ajouter un souvenir.');return;}
    closeCalendar();
    const host=$('journal-create'),form=ui.text('form','','journal-text-editor journal-create-editor'),fields=ui.text('div','','edit-fields journal-create-fields');
    const details=ui.text('div','','edit-fields journal-create-details');
    details.id='journal-create-details';
    const controller=new AbortController();let edit;
    const alive=()=>j.edit===edit && j.active && form.isConnected;
    const model=ui.memoryFields(details,{date:j.selectedDate || currentDate(),datePicker:true,kind:$('journal-kind').value || 'event',picker:{active:()=>alive() && !edit.pending && !edit.frozen,signal:controller.signal}});
    const dateField=model.date.closest('label');
    details.prepend(dateField,details.querySelector('.journal-date-tools'));
    const source=ui.text('details','','journal-create-options');source.append(ui.text('summary','Source (facultatif)'));details.append(source);
    const evidence=ui.editField(source,'Source du souvenir',{multiline:true,hint:'Vide : le texte exact du souvenir servira de source.'});
    const textField=model.input.closest('label');
    textField.firstChild.replaceWith(ui.text('span',textField.firstChild.textContent,'journal-create-text-label'));
    model.input.placeholder='Écrivez votre souvenir…';
    fields.append(textField,details);
    const clearingFilters=!!($('journal-query').value.trim() || $('journal-kind').value || $('journal-content').value!=='lived' || j.person || j.tag || $('journal-from').value.trim() || $('journal-to').value.trim());
    const filterMessage=clearingFilters ? 'L’ajout effacera les filtres du Journal.' : '';
    const status=ui.text('p','','journal-edit-status');status.setAttribute('role','status');
    const feedback=(message,tone='info')=>{status.textContent=message || filterMessage;status.dataset.tone=tone;};
    const mode=ui.button('Détails',()=>showFields(fields.dataset.pane==='text'),'secondary journal-create-switch');
    mode.setAttribute('aria-controls',details.id);
    const dateShortcut=ui.button('',()=>showFields(true,model.date.disabled ? null : model.date),'secondary journal-create-date');
    dateShortcut.setAttribute('aria-controls',details.id);
    const heading=ui.text('div','','journal-create-heading');
    heading.append(ui.text('h2','Ajouter un souvenir'),dateShortcut);
    const save=ui.text('button','Enregistrer','primary');save.type='submit';
    const cancel=ui.button('Annuler',requestDiscard,'quiet'),actions=ui.text('div','','journal-editor-actions');
    actions.append(mode,cancel,save);
    const discard=ui.text('dialog','','journal-delete-dialog journal-discard-dialog');
    discard.setAttribute('aria-label','Abandonner ce brouillon ?');
    const discardActions=ui.text('div','','journal-delete-actions');
    const keep=ui.button('Continuer à écrire',()=>discard.close(),'secondary');
    keep.autofocus=true;
    discardActions.append(keep,ui.button('Abandonner',()=>{discard.close();finish();},'danger'));
    discard.append(ui.text('h2','Abandonner ce brouillon ?'),discardActions);
    form.append(heading,fields,actions,status);host.replaceChildren(form,discard);host.hidden=false;
    edit={mode:'create',form,fields,input:model.input,status,controller,scrollTop:document.querySelector('.journal-main').scrollTop,pending:false,uncertain:false,frozen:null,conflict:false};j.edit=edit;editingControls(true);
    function showFields(showDetails,focus) {
      fields.dataset.pane=showDetails?'details':'text';
      mode.textContent=showDetails?'Texte':'Détails';
      mode.setAttribute('aria-expanded',String(showDetails));
      fields.scrollTop=0;
      if(focus) focus.focus({preventScroll:true});
      else if(!showDetails && focus!==false) focusTextInput(model.input);
      if(focus===model.date) {
        if(getComputedStyle(form).position==='fixed') revealCreateField(model.date);
        else model.date.scrollIntoView({block:'nearest'});
      }
    }
    function updateDateShortcut() {
      const value=model.date.validity.valid ? model.date.value : '';
      const date=value && model.date.type==='number' ? value.padStart(4,'0') : value;
      const today=currentDate();
      const yesterday=new Date(civilDate(today).getTime()-86400000).toISOString().slice(0,10);
      const short=date.length===10 ? new Intl.DateTimeFormat('fr-FR',{day:'numeric',month:'short',...(date.slice(0,4)!==today.slice(0,4)?{year:'numeric'}:{}),timeZone:'UTC'}).format(civilDate(date)) : date.length===7 ? monthLabel(date) : date;
      dateShortcut.textContent=date===today ? `Aujourd’hui · ${short}` : date===yesterday ? `Hier · ${short}` : short || (model.date.disabled?'Sans date':model.date.value?'Date à vérifier':'Choisir la date');
      dateShortcut.setAttribute('aria-label',`Modifier la date du souvenir, ${date.length>=4 ? dateLabel(date) : dateShortcut.textContent}`);
    }
    function requestDiscard() {
      if(!alive() || edit.pending || edit.uncertain)return;
      if(model.input.value.trim() || evidence.value.trim()) discard.showModal();
      else finish();
    }
    showFields(false,false);
    updateDateShortcut();
    feedback('');
    const locks=new Map();
    function freeze(value) {
      if(value && !locks.size) for(const field of fields.querySelectorAll('input,select,textarea,button')) { const property=field.tagName==='SELECT' || field.tagName==='BUTTON' || field.type==='checkbox' || field.type==='radio'?'disabled':'readOnly';locks.set(field,{property,value:field[property]});field[property]=true; }
      else if(!value) {for(const [field,lock] of locks)field[lock.property]=lock.value;locks.clear();}
    }
    function finish(record=null) {
      if(!alive() || edit.pending || edit.uncertain) return;
      controller.abort();j.edit=null;editingControls(false);host.replaceChildren();host.hidden=true;
      document.querySelector('.journal-main').scrollTop=edit.scrollTop;$('journal-add').focus({preventScroll:true});
      if(!record) return;
      clearFilters();
      // Show what was just added, even when its tag leaves it out of the default thread.
      if(isDocumentary(record.tags)) { $('journal-content').value='';renderFilterLabels(); }
      const raw=record.occurred_at || '';
      const date=/^\d{4}(?:-\d{2}(?:-\d{2})?)?$/.test(raw)?raw:raw?new Intl.DateTimeFormat('fr-CA',{timeZone:'Europe/Paris',year:'numeric',month:'2-digit',day:'2-digit'}).format(new Date(raw)):'';
      j.period=date.length>=7?date.slice(0,7):date || 'undated';j.focus=date.length===10?date:'';
      if(j.selectedDate!==j.focus) j.selectedDate='';
      j.month=date.length>=7?date.slice(0,7):date?`${date}-${currentMonth().slice(5)}`:currentMonth();j.cursor='';
      ui.notify(clearingFilters?'Souvenir ajouté. Filtres effacés pour afficher cette date.':'Souvenir ajouté.',{tone:'success'});
      load('',true);
      ui.memoryCreated(record);
    }
    fields.addEventListener('input',()=>{if(!edit.frozen && !edit.conflict)feedback('');});
    details.addEventListener('input',event=>{if(event.target===model.date)updateDateShortcut();});
    details.addEventListener('change',updateDateShortcut);
    fields.addEventListener('memoryentitieschange',()=>{if(!edit.frozen && !edit.conflict)feedback('');});
    form.addEventListener('invalid',event=>{
      if([...form.elements].find(field=>field.willValidate && !field.validity.valid)===event.target) showFields(details.contains(event.target),event.target);
    },true);
    form.addEventListener('keydown',event=>{if(event.key==='Escape' && !edit.pending && !edit.uncertain){event.preventDefault();requestDiscard();}});
    form.addEventListener('submit',async event=>{
      event.preventDefault();if(!alive() || edit.pending || edit.conflict)return;
      if(!edit.frozen) {
        try {edit.frozen=model.payload(crypto.randomUUID(),{original_text:evidence.value.trim()?evidence.value:model.input.value});if(new TextEncoder().encode(JSON.stringify(edit.frozen)).length>24000)throw new Error('Ce souvenir est trop volumineux. Réduisez le texte ou la source.');}
        catch(error){
          edit.frozen=null;
          if(!model.input.value.trim())showFields(false);
          else if(document.activeElement===model.date || model.kind.value==='event' && !model.date.value)showFields(true,model.date);
          feedback(error.message,'error');return;
        }
      }
      edit.pending=true;freeze(true);save.disabled=true;cancel.disabled=true;form.setAttribute('aria-busy','true');feedback('Enregistrement…');
      let record;
      try {record=await writeMemory(edit,'memory',result=>typeof result.id==='string' && result.id.length>0 && result.version===1 && result.kind===edit.frozen.kind && typeof result.text==='string');}
      catch(error){
        if(!alive())return;
        edit.uncertain=!error.definitive;edit.conflict=!!error.terminal;
        feedback(edit.uncertain?'L’ajout n’a pas pu être confirmé. Réessayez la même tentative pour éviter un doublon.':error.message,edit.uncertain || edit.conflict?'warning':'error');
        save.textContent=edit.uncertain?'Réessayer l’enregistrement':'Enregistrer';
        if(error.definitive){edit.frozen=null;freeze(false);}
      } finally {if(alive()){edit.pending=false;save.disabled=edit.conflict;cancel.disabled=edit.uncertain;form.setAttribute('aria-busy','false');}}
      if(record && alive()){edit.uncertain=false;finish(record);}
    });
    focusTextInput(model.input);
  }
  function editText(record,article,paragraph,editButton) {
    if(!ui.canWrite() || !ui.canNavigate()) return;
    if(!j.initialized || $('journal-entries').getAttribute('aria-busy')==='true') { ui.notify('Attendez la fin du chargement, ou actualisez le Journal avant de modifier ce souvenir.'); return; }
    const form=ui.text('form','','journal-text-editor'),label=ui.text('label','Texte du souvenir');
    const input=document.createElement('textarea'); input.id=`journal-text-${record.id}`; input.value=record.text; input.rows=7; input.maxLength=4096; input.required=true; label.htmlFor=input.id;
    const fields=ui.text('div','','edit-fields journal-edit-fields');fields.append(label,input);
    const controller=new AbortController();let edit;
    const alive=()=>j.edit===edit && j.active && form.isConnected;
    const selected=ui.memoryEntities(fields,record.entities || [],{active:()=>alive() && !edit.pending && !edit.frozen,signal:controller.signal});
    const selectedTags=ui.memoryTags(fields,record.tags || [],{active:()=>alive() && !edit.pending && !edit.frozen,signal:controller.signal});
    fields.append(ui.text('p','La correction efface la version remplacée.','detail-note'));
    const linksKey=entities=>JSON.stringify(entities.map(({id,role})=>[id,role]).sort((a,b)=>a[0].localeCompare(b[0])));
    const originalLinks=linksKey(record.entities || []);
    const status=ui.text('p','','journal-edit-status'); status.id=`journal-text-status-${record.id}`; status.setAttribute('role','status'); input.setAttribute('aria-describedby',status.id);
    const feedback=(message,tone='info')=>{status.setAttribute('data-tone',tone);status.textContent=message;input.setAttribute('aria-invalid',String(tone==='error'));};
    const save=ui.text('button','Enregistrer','primary'); save.type='submit';
    const cancel=ui.button('Annuler',()=>finish(false),'secondary'),actions=ui.text('div','','journal-editor-actions'); actions.append(save,cancel);
    form.append(fields,actions,status); paragraph.replaceWith(form); editButton.hidden=true;
    edit={form,fields,input,status,record,scrollTop:document.querySelector('.journal-main').scrollTop,pending:false,uncertain:false,frozen:null,conflict:false,controller}; j.edit=edit; editingControls(true);
    const locks=new Map();
    function freeze(value) {
      if(value && !locks.size) for(const field of fields.querySelectorAll('input,textarea,button')) {const property=field.tagName==='BUTTON'?'disabled':'readOnly';locks.set(field,{property,value:field[property]});field[property]=true;}
      else if(!value) {for(const [field,lock] of locks)field[lock.property]=lock.value;locks.clear();}
    }
    fields.addEventListener('focusin',event=>revealCreateField(event.target));
    function finish(saved,updated=null) {
      if(!alive() || edit.pending || edit.uncertain) return;
      const needsRefresh=edit.conflict;
      controller.abort();j.edit=null; editingControls(false);
      if(saved) {
        const entities=edit.frozen.entities || record.entities;
        Object.assign(record,updated,{entities,tags:updated.tags || [],journal_date:record.journal_date}); paragraph.textContent=record.text;
        article.querySelector('.journal-history').replaceWith(historyEntry(record));
        article.querySelector('.journal-entity-links')?.remove();
        if(record.entities?.length) article.querySelector('.journal-history').before(entityLinks(record.entities));
        article.querySelector('.journal-entry-body > .memory-tags')?.remove();
        const links = ui.tagLinks(record.tags,j.person);
        if (links) article.querySelector('.journal-history').before(links);
      }
      form.replaceWith(paragraph); editButton.hidden=false; editButton.focus({preventScroll:true});
      document.querySelector('.journal-main').scrollTop=edit.scrollTop;
      if(saved) {
        ui.memoryRevised(record,edit.linksChanged);
        ui.notify('Souvenir enregistré.',{tone:'success'});
        load(j.cursor,false,{retain:true,anchor:record.id,corrected:true});
      } else if(needsRefresh) load(j.cursor,false,{retain:true,anchor:record.id});
    }
    for(const event of ['input','memoryentitieschange'])fields.addEventListener(event,()=>{if(!edit.frozen && !edit.conflict) feedback('');});
    form.addEventListener('keydown',event=>{if(event.key==='Escape' && !edit.pending && !edit.uncertain){event.preventDefault();finish(false);}});
    form.addEventListener('submit',async event=>{
      event.preventDefault(); if(!alive() || edit.pending || edit.conflict) return;
      if(!edit.frozen) {
        if(!input.value.trim()) { feedback('Le texte du souvenir ne peut pas être vide.','error'); input.focus(); return; }
        if(new TextEncoder().encode(input.value).length>4096 || input.value.includes('\0')) { feedback('Le texte est trop long ou contient un caractère invalide. Raccourcissez-le puis réessayez.','error'); return; }
        let entities, tags;
        try {entities=selected();tags=selectedTags();} catch(error) {feedback(error.message,'error');return;}
        edit.linksChanged=linksKey(entities)!==originalLinks;
        const tagsChanged=JSON.stringify(tags)!==JSON.stringify(record.tags || []);
        if(input.value.trim()===record.text && !edit.linksChanged && !tagsChanged) { finish(false); return; }
        edit.frozen={request_key:crypto.randomUUID(),id:record.id,expected_version:record.version,text:input.value};
        if(edit.linksChanged) edit.frozen.entities=entities;
        if(tagsChanged) edit.frozen.tags=tags;
        if(new TextEncoder().encode(JSON.stringify(edit.frozen)).length>24000) {edit.frozen=null;feedback('Cette modification est trop volumineuse. Réduisez le texte ou les associations.','error');return;}
      }
      edit.pending=true; save.disabled=true; cancel.disabled=true; freeze(true); form.setAttribute('aria-busy','true'); feedback('Enregistrement…');
      let updated;
      try {
        updated=await writeMemory(edit,'memory/revise',result=>result.id===record.id && result.version===record.version+1 && typeof result.text==='string');
      } catch(error) {
        if(!alive()) return;
        edit.uncertain=!error.definitive;
        edit.conflict=!!error.terminal;
        feedback(edit.uncertain?'L’enregistrement n’a pas pu être confirmé. Réessayez la même tentative pour éviter un doublon.':error.message,edit.uncertain || error.terminal?'warning':'error');
        save.textContent=edit.uncertain?'Réessayer l’enregistrement':'Enregistrer';
        if(error.definitive) { edit.frozen=null; freeze(false); }
      } finally {
        if(alive()) { edit.pending=false; form.setAttribute('aria-busy','false'); save.disabled=edit.conflict; cancel.disabled=edit.uncertain; }
      }
      if(updated && alive()) { edit.uncertain=false; finish(true,updated); }
    });
    focusTextInput(input);
  }
  async function deleteMemory(record, article, request) {
    if(!ui.canNavigate()) return;
    if(!j.initialized) { ui.notify('Attendez la fin du chargement avant de supprimer ce souvenir.'); return; }
    const excerpt=record.text.length>120 ? record.text.slice(0,120)+'…' : record.text;
    const dialog=$('journal-delete-dialog');
    if(dialog.open)return;
    $('journal-delete-excerpt').textContent=excerpt;
    dialog.returnValue='cancel';
    const close=new Promise(resolve=>dialog.addEventListener('close',resolve,{once:true}));
    dialog.showModal();
    await close;
    $('journal-delete-excerpt').textContent='';
    if(dialog.returnValue!=='delete'||!j.active||!article.isConnected||!ui.canNavigate())return;
    j.deleting=request;
    editingControls(true);
    const current=()=>j.deleting===request;
    let deleted=false, refresh=false;
    try {
      const result=await ui.write('memory/delete',request,current);
      if(!current()) return;
      if(result?.id!==record.id || result.deleted!==true) throw new Error('Suppression non confirmée.');
      deleted=true;
    } catch(error) {
      if(!current()) return;
      deleted=error.missing;
      refresh=error.conflict;
      if(!deleted) {
        const message=refresh ? 'Ce souvenir a changé. Vérifiez sa nouvelle version avant de le supprimer.'
          : error.forbidden ? 'Cette session ne permet pas de supprimer des souvenirs.'
          : error.definitive ? 'Le serveur a refusé la suppression.'
          : 'Suppression non confirmée. Réessayez depuis ce souvenir.';
        ui.notify(message,{tone:'warning',persistent:true});
      }
    } finally {
      if(current()) { j.deleting=null; editingControls(false); }
    }
    if(deleted) {
      const group=article.parentElement;
      article.remove();
      if(!group.querySelector('.journal-entry')) group.remove();
      ui.memoryDeleted(record);
      ui.notify('Souvenir supprimé.',{tone:'success'});
    }
    if(deleted || refresh) load(j.cursor,false,{retain:true,anchor:record.id});
  }
  function entryAction(label, shape, className, action) {
    const button=ui.button('',action,'quiet '+className);
    button.setAttribute('aria-label',label); button.title=label;
    const ns='http://www.w3.org/2000/svg', icon=document.createElementNS(ns,'svg');
    for(const [key,value] of Object.entries({viewBox:'0 0 24 24',fill:'none',stroke:'currentColor','stroke-width':'1.7','stroke-linecap':'round','stroke-linejoin':'round','aria-hidden':'true',focusable:'false'})) icon.setAttribute(key,value);
    const path=document.createElementNS(ns,'path'); path.setAttribute('d',shape);
    icon.append(path); button.append(icon);
    return button;
  }
  function entityLinks(entities) {
    const links=ui.text('div','','journal-entity-links');links.setAttribute('aria-label','Identités associées');
    for(const entity of entities) {
      const link=ui.text('a',entity.name,'entity-link');
      link.href='/graph/?'+new URLSearchParams({v:'1',root:entity.id,detail:'1',layout:'auto'});
      ui.followLink(link,()=>ui.openEntity(entity,link.getAttribute('href')));
      links.append(link);
    }
    return links;
  }
  function renderEntries(page) {
    const container=$('journal-entries'); container.replaceChildren();
    let previous=null, group=null;
    for(const record of page.items) {
      const date=record.journal_date || '';
      if(date!==previous) {
        group=ui.text('section','','journal-day-group'); group.dataset.date=date;
        const heading=ui.text('h3',dateLabel(date)); heading.tabIndex=-1; group.append(heading); container.append(group); previous=date;
      }
      const article=ui.text('article','','journal-entry'), body=ui.text('div','','journal-entry-body'); article.dataset.id=record.id;
      article.append(ui.text('span',ui.recordKinds[record.kind] || record.kind,'journal-kind'));
      const paragraph=ui.text('p',record.text,'journal-memory-text'); body.append(paragraph);
      if(ui.canWrite()) {
        const actions=ui.text('div','','journal-entry-actions');
        const edit=entryAction('Modifier','m15 5 4 4M4 20l4.5-1L20 7.5a2.8 2.8 0 0 0-4-4L4.5 15Z','journal-edit-button',()=>editText(record,article,paragraph,edit));
        actions.append(edit);
        if(ui.canDelete) {
          let request;
          actions.append(entryAction('Supprimer','M4 6h16M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7','journal-delete-button',()=>{
            if(request?.expected_version!==record.version) request={request_key:crypto.randomUUID(),id:record.id,expected_version:record.version};
            deleteMemory(record,article,request);
          }));
        }
        article.append(actions);
      }
      if(record.valid_from || record.valid_to) body.append(ui.text('p',`Période de validité · ${ui.period({...record,occurred_at:''})}`,'muted'));
      if(record.entities?.length) {
        body.append(entityLinks(record.entities));
      }
      const tags = ui.tagLinks(record.tags,j.person);
      if (tags) body.append(tags);
      body.append(historyEntry(record)); article.append(body); group.append(article);
    }
    if(!page.items.length) {
      const empty=ui.text('div','','journal-empty');
      const query=$('journal-query');
      const searching=Boolean(query.value.trim());
      empty.append(ui.text('h3',searching?'Aucun souvenir ne correspond à la recherche.':'Aucun souvenir dans cette sélection.'));
      if(searching) empty.append(ui.button('Effacer la recherche',()=>{query.value='';query.focus();applyFilters();},'secondary'));
      else if(j.period) empty.append(ui.button('Tous les souvenirs datés',()=>navigate(''),'secondary'));
      else if(!$('journal-filter-summary').hidden) empty.append(ui.button('Effacer les filtres',()=>{clearFilters();query.focus();applyFilters();},'secondary'));
      else empty.append(ui.text('p','Les souvenirs datés apparaîtront ici.'));
      container.append(empty);
    }
  }
  async function load(cursor='', focus=false,options={}) {
    if(!ui.canNavigate()) return;
    const main=document.querySelector('.journal-main'),scroll=main.scrollTop,anchor=options.anchor && document.querySelector(`.journal-entry[data-id="${options.anchor}"]`),top=anchor?.getBoundingClientRect().top;
    j.initialized=false; j.cursor=cursor;
    j.controller?.abort(); const controller=new AbortController(); j.controller=controller; const request=++j.request;
    const parametersNow=parameters(cursor);
    const entries=$('journal-entries'); entries.setAttribute('aria-busy','true');
    if(!options.retain) { entries.replaceChildren(); for(let i=0;i<3;i++) { const skeleton=ui.text('div','','journal-skeleton'); skeleton.setAttribute('aria-hidden','true'); entries.append(skeleton); } }
    $('journal-status').textContent='Chargement des souvenirs…'; $('journal-newer').hidden=true; $('journal-older').hidden=true; $('journal-show-documentary').hidden=true;
    try {
      const page=await ui.api('journal',parametersNow,controller.signal);
      if(request!==j.request || !j.active) return;
      j.page=page; j.cursor=cursor; j.initialized=true;
      if (j.person && page.person_name) j.person.name = page.person_name;
      renderFilterLabels();
      j.month=page.calendar_month || j.month || currentMonth();
      $('journal-period-heading').textContent=j.period==='undated'?'Sans date':j.period.length===7?monthLabel(j.period):j.period?dateLabel(j.period):'Tous les souvenirs datés';
      const n=page.total; $('journal-status').textContent=`${n} souvenir${n>1?'s':''} · ${page.items.length} affiché${page.items.length>1?'s':''}`;
      if(j.focus.length===7) { if(!daylessCount(page)) $('journal-status').textContent+=` · Aucun souvenir sans jour précis en ${monthLabel(j.focus).toLocaleLowerCase('fr')}.`; }
      else if(j.focus && !page.days[j.focus]) $('journal-status').textContent+=` · Aucun souvenir le ${dateLabel(j.focus)}. Les souvenirs précédents restent accessibles.`;
      const hidden=page.hidden_count || 0, reveal=$('journal-show-documentary');
      reveal.hidden=!hidden; reveal.textContent=hidden ? `Afficher ${hidden} documentaire${hidden>1?'s':''} masqué${hidden>1?'s':''}` : '';
      renderCalendar(); renderEntries(page);
      $('journal-newer').hidden=!page.previous_cursor; $('journal-older').hidden=!page.next_cursor;
      if(options.retain) {
        main.scrollTop=scroll;
        const entry=options.anchor && entries.querySelector(`.journal-entry[data-id="${options.anchor}"]`);
        if(entry && top!=null) main.scrollTop+=entry.getBoundingClientRect().top-top;
        const target=entry?.querySelector('.journal-edit-button') || $('journal-period-heading'); target.tabIndex=target.tagName==='BUTTON'?0:-1; target.focus({preventScroll:true});
      }
      if(focus || cursor) {
        const heading=entries.querySelector(`[data-date="${j.focus}"] h3`) || entries.querySelector('h3') || $('journal-period-heading');
        heading.tabIndex=-1; heading.focus({preventScroll:true}); heading.scrollIntoView({block:'start'});
      }
    } catch(error) {
      if(request!==j.request || error.name==='AbortError' || !j.active) return;
      if(options.retain) { ui.notify(options.corrected?'Le texte enregistré reste affiché. Actualisez le Journal pour réappliquer les filtres.':'L’actualisation a échoué. Utilisez Actualiser pour relire les souvenirs.',{tone:'warning',persistent:true}); }
      else entries.replaceChildren(ui.text('h3','Le journal n’a pas pu être chargé.'),ui.text('p',error.message),ui.button('Réessayer',()=>load(cursor,focus)));
      $('journal-status').textContent='Chargement interrompu.';
    } finally { if(request===j.request) entries.setAttribute('aria-busy','false'); }
  }
  function show(active, tag = '', personID = '') {
    const changed = active && (tag !== j.tag || personID !== (j.person?.id || ''));
    if(active===j.active && !changed) return;
    if (changed) {
      j.tag = tag;
      if (personID !== j.person?.id) j.person = personID ? {id:personID} : null;
      j.initialized = false;
      j.period = j.focus = j.cursor = '';
      renderFilterLabels();
    }
    if(active && !j.month) j.month=currentMonth();
    j.active=active; $('workspace').hidden=active; $('journal').hidden=!active;
    if(active) { $('journal-title').focus({preventScroll:true}); if(!j.initialized) load(j.cursor); }
    else { clearTimeout(j.timer); clearTimeout(j.peopleTimer); j.request++; j.controller?.abort(); j.peopleRequest++; j.peopleController?.abort(); $('journal-tag-picker').open=false; tagSuggestions.clear(); closeCalendar(); }
  }
  function reset() {
    j.edit?.controller.abort(); j.edit=null; j.deleting=null; editingControls(false);
    clearTimeout(j.timer); clearTimeout(j.peopleTimer); j.request++; j.peopleRequest++; j.controller?.abort(); j.peopleController?.abort();
    Object.assign(j,{active:false,initialized:false,page:null,cursor:'',period:'',focus:'',selectedDate:'',month:'',person:null,tag:'',from:'',to:'',peopleCursor:''});
    if(!$('journal')) return;
    $('journal').hidden=true; $('app-navigation').hidden=true; $('journal-filters').reset(); clearRangeError();
    if($('journal-delete-dialog').open)$('journal-delete-dialog').close('cancel');
    $('journal-delete-excerpt').textContent='';
    $('journal-create').replaceChildren(); $('journal-create').hidden=true; $('journal-add').hidden=true;
    for(const id of ['journal-entries','journal-people','journal-calendar','journal-months','journal-year']) $(id).replaceChildren();
    for(const id of ['journal-status','journal-person-status','journal-month-heading']) $(id).textContent='';
    $('journal-filter-summary').hidden=true; $('journal-period-heading').textContent='Tous les souvenirs datés'; $('journal-undated').textContent='Sans date';
    $('journal-newer').hidden=true; $('journal-older').hidden=true; $('journal-show-documentary').hidden=true; $('journal-dayless').hidden=true;
    renderFilterLabels();
    for(const id of ['journal-advanced','journal-person-picker','journal-tag-picker','journal-range'])$(id).open=false;
    tagSuggestions?.clear(); closeCalendar();
  }
  function setup(helpers) {
    ui=helpers; $('app-navigation').hidden=false; $('journal-add').hidden=!ui.canWrite();
    $('journal-add').addEventListener('click',createMemory);
    $('journal-refresh').addEventListener('click',()=>load());
    $('journal-prev-month').addEventListener('click',()=>changeMonth(-1)); $('journal-next-month').addEventListener('click',()=>changeMonth(1));
    $('journal-last-month').addEventListener('click',event=>{
      const month=event.currentTarget.dataset.month;
      if(month){$('journal-next-month').focus();navigate(month,'',true);}
    });
    $('journal-year').addEventListener('change',()=>navigate(`${$('journal-year').value}-${j.month.slice(5)}`,'',true));
    $('journal-dayless').addEventListener('click',()=>navigate(j.month,j.month));
    $('journal-all').addEventListener('click',()=>navigate('')); $('journal-undated').addEventListener('click',()=>navigate('undated'));
    $('journal-newer').addEventListener('click',()=>load(j.page?.previous_cursor,true)); $('journal-older').addEventListener('click',()=>load(j.page?.next_cursor,true));
    for (const id of ['journal-kind','journal-content']) $(id).addEventListener('change',applyFilters);
    // Keep the month being read and the way back in view: only the content filter changes.
    $('journal-show-documentary').addEventListener('click',()=>{
      if(!ui.canNavigate()) return;
      $('journal-content').value=''; renderFilterLabels();
      $('journal-reset-filters').focus({preventScroll:true}); document.querySelector('.journal-main').scrollTop=0;
      load();
    });
    $('journal-query').addEventListener('input',()=>{clearTimeout(j.timer); j.initialized=false; j.request++; j.controller?.abort(); j.timer=setTimeout(applyFilters,250);});
    $('journal-query').addEventListener('compositionend',applyFilters);
    $('journal-filters').addEventListener('submit',event=>{event.preventDefault();applyFilters();});
    $('journal-apply-range').addEventListener('click',applyRange);
    for (const id of ['journal-from','journal-to']) {
      $(id).addEventListener('input',clearRangeError);
      $(id).addEventListener('keydown',event=>{
        if (event.key==='Enter' && !event.isComposing) { event.preventDefault();applyRange(); }
      });
    }
    $('journal-reset-filters').addEventListener('click',()=>{ clearFilters(); $('journal-query').focus(); applyFilters(); });
    const pickers=['journal-person-picker','journal-tag-picker','journal-range'].map($);
    for(const picker of pickers)picker.addEventListener('toggle',()=>{
      if(picker.open)for(const other of pickers)if(other!==picker)other.open=false;
    });
    const tagPicker = $('journal-tag-picker');
    tagSuggestions = ui.tagSuggestions($('journal-tag-query'),$('journal-tag-results'),chooseTag,()=>j.active && tagPicker.open && !j.edit && !j.deleting);
    tagPicker.addEventListener('toggle', () => { if (tagPicker.open) tagSuggestions.lookup(); else tagSuggestions.clear(); });
    $('journal-tag-query').addEventListener('keydown',event=>{if(event.key==='Enter'&&!event.isComposing){event.preventDefault();tagSuggestions.lookup();}});
    $('journal-tag-clear').addEventListener('click',()=>chooseTag(''));
    $('journal-person-picker').addEventListener('toggle',()=>{if($('journal-person-picker').open)people();});
    $('journal-person-query').addEventListener('input',()=>{clearTimeout(j.peopleTimer);j.peopleRequest++;j.peopleController?.abort();j.peopleTimer=setTimeout(()=>people(),250);});
    $('journal-person-clear').addEventListener('click',()=>choosePerson(null)); $('journal-people-more').addEventListener('click',()=>people(true));
    $('journal-toggle-calendar').addEventListener('click',()=>{renderCalendar();const open=$('journal').classList.toggle('calendar-open');$('journal-toggle-calendar').setAttribute('aria-expanded',String(open));if(open)$('journal-year').focus();});
    $('journal-close-calendar').addEventListener('click',()=>closeCalendar(true));
    $('journal-navigation').addEventListener('keydown',event=>{if(event.key==='Escape'){event.preventDefault();closeCalendar(true);}});
  }
  function focusEditor() {
    const edit=j.edit; if(!edit) return;
    if(!edit.pending && !edit.uncertain && !edit.conflict) { edit.status.setAttribute('data-tone','info'); edit.status.textContent=edit.mode==='create'?'Enregistrez ou annulez cet ajout avant de poursuivre.':'Enregistrez ou annulez cette correction avant de poursuivre.'; }
    if(edit.input.getClientRects().length) focusTextInput(edit.input);
    else edit.form.querySelector('.journal-create-date')?.focus({preventScroll:true});
  }
  globalThis.PersonalJournal={setup,show,reset,invalidate:()=>{j.initialized=false;},isEditing:()=>!!(j.edit || j.deleting),focusEditor,syncEditorViewport};
  if(typeof module!=='undefined' && module.exports) module.exports={dateLabel,calendarDays};
})();
