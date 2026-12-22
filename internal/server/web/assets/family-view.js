'use strict';
((root, factory) => {
  const api = factory();
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  else root.PersonalFamilyView = api;
})(typeof globalThis !== 'undefined' ? globalThis : this, () => {
  const cardFieldControls = [['density','value','standard'],['birth','value','recorded'],['death','value','recorded'],['birthPlace','checked',false],['deathPlace','checked',false],['birthName','checked',true],['otherGiven','checked',true]];
  const relativeBranchLabels = {siblings:'frères et sœurs',children:'enfants',partners:'unions'};
  const shortUnionLabels = {couple:'Couple',pacs:'PACS',marriage:'Mariage',divorce:'Divorce'};
  const familyHeartPath='M12 19.5 5.3 13a4.5 4.5 0 0 1 0-6.4 4.5 4.5 0 0 1 6.4 0l.3.4.3-.4a4.5 4.5 0 0 1 6.4 0 4.5 4.5 0 0 1 0 6.4Z';

  function createFamilyView(context, platform = globalThis) {
    const {family, state, familyFilters, familyModel, familyBiography, familyFilterLabel, familyLabels, familyTypes, familyCardWidth, familySiblingOffset, familyParentStrokes, familyUnionStrokes, familyDrawnEdges, api, $, svgElement, text, append, button, editingBlocksNavigation, setPanel, setView, scheduleGraphURL, rememberEntity, selectEntity, notify} = context;
    const relationOrder=Object.keys(familyLabels);
    const compactToolbar=platform.matchMedia?.('(max-width:700px), (max-height:500px) and (max-width:1000px)') ?? {matches:false,addEventListener(){}};
    function unionStatus({kind,assertion},today) {
      if(!shortUnionLabels[kind] || kind==='divorce')return '';
      const end=assertion.valid_to, status=assertion.properties?.validity_status;
      if(status==='ended' || status==='former' || end && end<today.slice(0,end.length))return 'terminé';
      return status==='ongoing'?'en cours':'';
    }
    function relationLabels(records,compact=false) {
      const today=new Date().toISOString().slice(0,10);
      return relationOrder.flatMap(kind=>{
        const matches=records.filter(record=>record.kind===kind);
        if(!matches.length)return [];
        const label=(compact && shortUnionLabels[kind]) || familyLabels[kind];
        const statuses=[...new Set(matches.map(record=>unionStatus(record,today)).filter(Boolean))];
        return [statuses.length?`${label} (${statuses.join(' / ')})`:label];
      });
    }
    function showSharedBranch(id) {
      const grant = family.partnerBranches[id];
      family.root = id;
      family.filters = id === family.sharedSource
        ? { ...family.sharedSourceFilters }
        : familyFilters({ filters:{ ...grant, siblings:family.fullPartnerBranches } });
      family.expanded.clear();
      family.collapsed.clear();
      family.openedRelatives = [];
      family.foldedRelatives = [];
      family.firstFrame = family.center = true;
      family.overview = false;
      renderFamily();
    }

    function openSharedPerson(id, assertions) {
      const dialog = $('shared-person'), title = $('shared-person-name');
      const details = $('shared-person-details'), relatives = $('shared-person-relatives');
      const entity = family.people.get(id);
      const biography = familyBiography(id, assertions, entity, family.cardFields, family.places);
      title.textContent = biography.given && biography.surname ? `${biography.fullGiven} ${biography.surname}` : entity.name;
      details.replaceChildren();
      if (biography.name && biography.name !== entity.name) details.append(text('p', `Nom de naissance : ${biography.name}`));
      for (const date of biography.dates) details.append(text('p', `${date.kind === 'birth' ? 'Naissance' : 'Décès'} · ${date.value}`));

      const connected = new Map();
      for (const assertion of assertions) {
        if (assertion.kind !== 'relation') continue;
        const {subject_id: from, object_id: to} = assertion;
        const peer = from === id ? to : to === id ? from : '';
        const kind = familyTypes[assertion.type];
        if (!kind || !family.people.has(peer) || peer === id) continue;
        const label = kind === 'parent' ? (from === id ? 'Enfant' : 'Parent') : familyLabels[kind];
        if (!connected.has(peer)) connected.set(peer, new Set());
        connected.get(peer).add(label);
      }
      relatives.replaceChildren();
      const names = [...connected.keys()].sort((a,b) => family.people.get(a).name.localeCompare(family.people.get(b).name, 'fr'));
      for (const peer of names) {
        const name = family.people.get(peer).name;
        const relation = [...connected.get(peer)].join(', ');
        relatives.append(button(`${name} · ${relation}`, () => openSharedPerson(peer, assertions), 'secondary'));
      }
      const start = $('shared-person-start');
      const source = family.sharedSource;
      start.hidden = id === source;
      start.onclick = () => {
        if (family.root === source) openSharedPerson(source, assertions);
        else {
          dialog.close();
          showSharedBranch(source);
          $('family-home').focus();
        }
      };
      const tree = $('shared-person-tree');
      tree.hidden = !family.partnerBranches ||
        id === family.root || id !== source && !Object.hasOwn(family.partnerBranches, id);
      tree.onclick = () => {
        dialog.close();
        showSharedBranch(id);
        $('family-home').focus();
      };
      if (!dialog.open) dialog.showModal();
      title.focus();
    }
    const {document} = platform;
    let branchAnchor, cameraPadding;
    function resetFamily() {
    family.controller?.abort(); family.epoch++; family.controller = null; family.loading = false;
    family.root = ''; family.filters = familyFilters(); family.cardFields = {}; family.generations=2; family.allUnions=false; family.people.clear(); family.profiles.clear();
    family.foldedRelatives = []; family.openedRelatives = [];
    family.places.clear();
    family.expandAll=false; family.expanded.clear(); family.collapsed.clear(); family.error = ''; family.zoom = 1; family.center = true; family.firstFrame=true; family.overview=false;
  }
  function familyAssertions() {
    const assertions = new Map();
    for (const profile of family.profiles.values()) for (const a of profile.items) assertions.set(a.id, a);
    return [...assertions.values()];
  }
  // Occurrences, rather than identities, form the ancestry tree. The same
  // ancestor may occur in two branches; a cycle stops at an explicit marker.
  // Old saved modes are translated into the corresponding filter selection.
  function currentFamilyModel() { return familyModel(family.root, family.people, familyAssertions(), family); }
  function openFamily(entity) {
    if (editingBlocksNavigation()) return;
    setPanel('detail',false);
    setPanel('search',false);
    if (entity?.kind === 'person' && !entity.merged_into) {
      family.controller?.abort(); family.epoch++; family.loading = false; family.root = entity.id;
      family.filters=familyFilters(); family.foldedRelatives = []; family.openedRelatives = [];
      family.people.set(entity.id,entity); family.expandAll=false; family.expanded.clear(); family.collapsed.clear(); family.error=''; family.center=true; family.firstFrame=true; family.overview=false;
    }
    setView('tree');
  }
  async function loadFamily() {
    if (family.shared || family.loading || !family.root || state.view !== 'tree') return;
    const epoch = family.epoch, controller = new platform.AbortController(); family.controller = controller;
    family.loading = true; family.error = ''; renderFamily();
    try {
      // Read one page per visible person before looking for newly revealed branches.
      // A person shown in several branches only needs one profile.
      let lastRender = Date.now();
      while (epoch === family.epoch && state.view === 'tree') {
        const model = currentFamilyModel();
        const pending = new Set(model.nodes.filter(n => !n.cycle && !family.profiles.get(n.id)?.complete).map(n => n.id));
        if (!pending.size) break;
        for (const id of pending) {
          const profile = family.profiles.get(id) || {items:[],cursor:''};
          const timeout = platform.setTimeout(()=>controller.abort(),15000);
          let page;
          try { page = await api(`entities/${encodeURIComponent(id)}/family`,{after:profile.cursor},controller.signal); }
          finally { platform.clearTimeout(timeout); }
          if (epoch !== family.epoch) return;
          const cursor = page.next_cursor || '';
          if (cursor && cursor <= profile.cursor) throw new Error('La pagination des liens familiaux n’a pas avancé.');
          family.people.set(page.entity.id,page.entity);
          for (const e of page.related_entities || []) {
            if (e.merged_into) continue;
            if (e.kind === 'person') family.people.set(e.id,e);
            if (e.kind === 'place') family.places.set(e.id,e.name);
          }
          const items = new Map(profile.items.map(a=>[a.id,a]));
          for (const a of page.assertions || []) items.set(a.id,a);
          family.profiles.set(id,{items:[...items.values()],cursor,complete:!cursor});
          if (Date.now() - lastRender >= 120) {
            renderFamily();
            lastRender = Date.now();
          }
        }
      }
    } catch (error) {
      if (epoch !== family.epoch) return;
      family.error = error.name === 'AbortError' ? 'Le chargement a pris trop de temps. Les branches déjà lues sont conservées.' : error.message;
    } finally {
      if (epoch === family.epoch) { family.loading=false; family.controller=null; renderFamily(); branchAnchor=null; }
    }
  }
  // Mars, Venus, Baby and Tombstone icons from Lucide: https://lucide.dev (ISC License).
  // Copyright (c) 2026 Lucide Icons and Contributors
  // Permission to use, copy, modify, and/or distribute this software for any
  // purpose with or without fee is hereby granted, provided that the above
  // copyright notice and this permission notice appear in all copies.
  // THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
  // WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
  // MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
  // ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
  // WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
  // ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
  // OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
  function familySexIcon(sex, label) {
    const symbol=text('span',sex==='unknown'?'?':'','family-sex');
    symbol.setAttribute('role','img'); symbol.setAttribute('aria-label',label);
    if (sex==='unknown') return symbol;
    const icon=svgElement('svg',{viewBox:'0 0 24 24',fill:'none',stroke:'currentColor','stroke-width':'2','stroke-linecap':'round','stroke-linejoin':'round','aria-hidden':'true',focusable:'false'});
    if (sex==='male') append(icon,svgElement('path',{d:'M16 3h5v5'}),svgElement('path',{d:'m21 3-6.75 6.75'}),svgElement('circle',{cx:10,cy:14,r:6}));
    else append(icon,svgElement('path',{d:'M12 15v7'}),svgElement('path',{d:'M9 19h6'}),svgElement('circle',{cx:12,cy:9,r:6}));
    symbol.append(icon); return symbol;
  }
  function familyDateIcon(kind) {
    const icon=svgElement('svg',{viewBox:'0 0 24 24',fill:'none',stroke:'currentColor','stroke-width':'2','stroke-linecap':'round','stroke-linejoin':'round',role:'img','aria-label':kind==='birth'?'Naissance':'Décès',focusable:'false'});
    const paths=kind==='birth'
      ? ['M10 16c.5.3 1.2.5 2 .5s1.5-.2 2-.5','M15 12h.01','M19.38 6.813A9 9 0 0 1 20.8 10.2a2 2 0 0 1 0 3.6 9 9 0 0 1-17.6 0 2 2 0 0 1 0-3.6A9 9 0 0 1 12 3c2 0 3.5 1.1 3.5 2.5s-.9 2.5-2 2.5c-.8 0-1.5-.4-1.5-1','M9 12h.01']
      : ['M11 10h2','M19 21V10a7 7 0 00-14 0v11','M2 21h20','M9 14h6'];
    for (const d of paths) icon.append(svgElement('path',{d}));
    return icon;
  }
  function familyBranch(action, name, expanded, toggle) {
    const branch=button('',event=>{
      if(editingBlocksNavigation()||family.loading)return;
      if(!family.overview) {
        const occurrence=event.currentTarget.closest('.family-occurrence');
        branchAnchor={key:occurrence.dataset.occurrence,id:occurrence.firstElementChild.dataset.personId,epoch:family.epoch};
        family.center=false; family.firstFrame=false;
      }
      toggle();
      if(!family.loading)branchAnchor=null;
    },expanded?'quiet':'secondary');
    branch.dataset.familyAction=action;
    branch.setAttribute('aria-label',name);
    branch.setAttribute('aria-expanded',String(expanded));
    if(family.loading)branch.setAttribute('aria-disabled','true');
    branch.className='family-branch-control';
    branch.title=name;
    const icon=svgElement('svg',{viewBox:'0 0 24 24','aria-hidden':'true',focusable:'false'});
    if(action==='branch' || action==='siblings') {
      const href=action==='branch'?'#icon-git-fork':'#icon-users-round';
      icon.append(svgElement('use',{href,x:3,y:3,width:18,height:18,'stroke-width':2,'stroke-linejoin':'round'}));
    } else {
      const path=action==='partners'?familyHeartPath:
        expanded?'M7 12h10':'M7 12h10m-5-5v10';
      icon.append(svgElement('path',{d:path}));
    }
    branch.replaceChildren(icon);
    return branch;
  }
  function familyCard(node, assertions, byKey) {
    const entity=family.people.get(node.id), card=text('article','','family-person');
    const occurrence=text('div','','family-occurrence');
    card.dataset.personId=node.id; occurrence.dataset.occurrence=node.key;
    occurrence.style.left=`${node.x}px`; occurrence.style.top=`${node.y}px`;
    occurrence.style.width=`${familyCardWidth}px`; occurrence.style.height=`${node.height}px`;
    if(node.siblingSide) {
      occurrence.dataset.siblingSide=node.siblingSide;
      occurrence.style.setProperty('--family-sibling-offset',`${familySiblingOffset}px`);
    }
    occurrence.append(card);
    if (node.id===family.root) {
      card.classList.add('family-origin');
      if (!node.cycle) card.setAttribute('aria-current','true');
    }
    const biography=familyBiography(node.id,assertions,entity,family.cardFields,family.places);
    card.dataset.sex=biography.sex;
    const heading=text('h3','');
    const read=family.shared && !family.scopeDepth && !family.partnerBranches ? text('span','','family-name') : button('',()=>{
      if(family.shared) {
        openSharedPerson(entity.id, assertions);
        return;
      }
      if(editingBlocksNavigation())return;
      rememberEntity(entity); selectEntity(entity.id,{entity,focus:true});
    },'family-name');
    read.title=biography.surname && biography.given ? `${biography.fullGiven} ${biography.surname}` : entity.name;
    if(family.shared && !family.scopeDepth && !family.partnerBranches) read.tabIndex=-1;
    else read.setAttribute('aria-label',`Voir la fiche de ${family.cardFields.otherGiven===false ? read.title : entity.name}`);
    if(biography.surname && biography.given)append(read,text('span',biography.surname,'family-surname'),text('span',biography.given,'family-given'));
    else read.append(text('span',entity.name,'family-full-name'));
    if(biography.otherGiven) read.append(text('span',biography.otherGiven,'family-other-given'));
    const symbol=familySexIcon(biography.sex,biography.sexLabel);
    heading.append(read,symbol); card.append(heading);
    if (biography.name && biography.name!==entity.name) card.append(text('p',`Nom de naissance : ${biography.name}`,'family-birth-name'));
    for (const date of biography.dates) { const row=text('p','','family-dates'); append(row,familyDateIcon(date.kind),text('span',date.value)); card.append(row); }
    if (!biography.dates.length && !family.profiles.get(node.id)?.complete) {
      if (family.cardFields.birthPlace || family.cardFields.deathPlace) card.append(text('p','Lecture des lieux et dates…','family-dates'));
      else if (family.cardFields.birth!=='hidden' || family.cardFields.death!=='hidden') card.append(text('p','Lecture des dates…','family-dates'));
    }
    const hasParents=assertions.some(a=>a.kind==='relation'&&familyTypes[a.type]==='parent'&&a.object_id===node.id);
    const noParents=family.profiles.get(node.id)?.complete&&!hasParents;
    const notes=[];
    if(node.cycle)notes.push('Cycle de filiation · branche arrêtée');
    else if(node.repeated)notes.push('Présent dans plusieurs branches');
    if(biography.conflict)notes.push(family.shared?'Valeurs contradictoires':'Valeurs à vérifier dans la fiche');
    if(noParents && !family.shared)notes.push('Parents non renseignés');
    if(node.records)notes.push(...relationLabels(node.records,true));
    if(notes.length)card.append(text('p',notes.join(' · '),'family-person-note'));
    const expand=node.canExpand && !noParents;
    if(expand || node.canCollapse) {
      const label=expand?'Déplier':'Replier';
      occurrence.append(familyBranch('branch',`${label} les ascendants de ${entity.name}`,!expand,()=>{
        if(expand) {
          family.filters.ancestors=true;
          family.collapsed.delete(node.id);family.expanded.add(node.id);family.center=false;
          renderFamily();loadFamily();
        } else {
          family.collapsed.add(node.id);family.expanded.delete(node.id);renderFamily();
        }
      }));
    }
    for (const [group, noun] of Object.entries(relativeBranchLabels)) {
      const expanded=node.relativeBranches?.[group];
      if(expanded===undefined)continue;
      const label=`${expanded?'Replier':'Déplier'} les ${noun}`;
      const branch=familyBranch(group,`${label} de ${entity.name}`,expanded,()=>{
        if(group==='partners' && node.id===family.root)family.filters.partners=!expanded;
        else {
          if(group!=='partners' && !family.filters[group]) {
            family.openedRelatives=family.openedRelatives.filter(key=>!key.startsWith(group+':'));
            // Opening elsewhere must preserve the root's closed state in shared links.
            if(node.id!==family.root && !family.foldedRelatives.includes(group))family.foldedRelatives.push(group);
            family.filters[group]=true;
          }
          if(node.id===family.root) {
            family.foldedRelatives = expanded ? [...family.foldedRelatives,group] : family.foldedRelatives.filter(key=>key!==group);
          } else {
            const key=group+':'+node.id;
            family.openedRelatives = expanded ? family.openedRelatives.filter(value=>value!==key) : [...family.openedRelatives,key];
          }
          const coveredIds=group==='siblings'?node.coveredSiblingIds:group==='children'?node.coveredChildrenIds:null;
          if(expanded && coveredIds?.length) {
            const covered=new Set(coveredIds.map(id=>group+':'+id));
            family.openedRelatives=family.openedRelatives.filter(key=>!covered.has(key));
          }
        }
        family.center=false;
        renderFamily();
        if(!expanded)loadFamily();
      });
      if(group==='children' && node.childrenJunction) {
        const [left,right]=node.childrenJunction.split(':').map(key=>byKey.get(key));
        branch.style.left=`${(left.x+right.x)/2+familyCardWidth/2-node.x}px`;
        branch.style.top=`calc(100% + ${8+node.filiationOffset}px)`;
        branch.classList.add('family-shared-children');
      }
      occurrence.append(branch);
    }
    return occurrence;
  }
  let familyPDFBusy = false;
  async function exportFamilyPDF() {
    if (state.view !== 'tree' || !family.root || family.loading || familyPDFBusy || editingBlocksNavigation()) return;
    const epoch = family.epoch, root = family.root;
    const assertions = familyAssertions(), model = currentFamilyModel();
    const nodes = model.nodes.map(node => ({ ...node, name: family.people.get(node.id).name,
      biography: familyBiography(node.id, assertions, family.people.get(node.id),family.cardFields,family.places),
      incomplete: !family.profiles.get(node.id)?.complete,
      relations: relationLabels(node.records || []) }));
    const origin = nodes.find(node => node.key===model.origin);
    const {surname,given} = origin.biography;
    const name = family.cardFields.otherGiven===false && surname && given ? `${given} ${surname}` : origin.name;
    const snapshot = {
      root, name, filterLabel: familyFilterLabel({
        ancestors:nodes.some(node=>node.level<0),
        children:nodes.some(node=>node.level>0 || node.relativeBranches?.children===true && node.id!==root),
        siblings:nodes.some(node=>node.relativeBranches?.siblings===true),
        partners:model.edges.some(edge=>shortUnionLabels[edge.kind])
      }), colors: family.colors,
      density:family.cardFields.density, created: new Date(), error: family.error, nodes, edges: familyDrawnEdges(model.edges)
    };
    familyPDFBusy = true; renderFamily();
    try {
      const resources = await platform.FamilyPDF.load();
      // A logout or a new family selection cancels a pending export.
      if (family.epoch !== epoch || family.root !== root || state.view !== 'tree') return;
      const pdf = platform.FamilyPDF.create(snapshot, resources);
      const filename = `arbre-${snapshot.name.normalize('NFC').replace(/[^\p{L}\p{N}._-]+/gu, '-').slice(0,100) || 'genealogique'}.pdf`;
      pdf.save(filename);
      notify('Le PDF de l’arbre a été généré.',{tone:'success'});
    } catch (error) {
      if (family.epoch === epoch && family.root === root) notify(`L’export PDF a échoué. ${error.message}`,{tone:'error'});
    } finally {
      familyPDFBusy = false; renderFamily();
    }
  }
  function familyFitZoom(model, viewport) {
    return Math.min(1,Math.max(1,viewport.clientWidth-16)/model.width,Math.max(1,viewport.clientHeight-16)/model.height);
  }
  function familyStartFrame(model, viewport, byKey) {
    const origin=byKey.get(model.origin);
    if(!origin)return null;
    const width=Math.max(1,viewport.clientWidth-16), height=Math.max(1,viewport.clientHeight-16);
    // Include the 26px branch button and its 2px gap above the card.
    const top=node=>node.y-(node.canExpand||node.canCollapse?28:0);
    const bounds=(nodes,namesOnly=false)=>({
      left:Math.min(...nodes.map(node=>node.x-(node.siblingSide==='left'?2*familySiblingOffset:0))),
      right:Math.max(...nodes.map(node=>node.x+familyCardWidth+(node.siblingSide==='right'?2*familySiblingOffset:0))),
      top:Math.min(...nodes.map(top)),
      bottom:Math.max(...nodes.map(node=>node.y+(namesOnly?Math.min(node.height,96):node.height+(node.relativeBranches?.children!==undefined?28:0)))),
    });
    const scale=box=>Math.min(1,width/(box.right-box.left),height/(box.bottom-box.top));
    const parents=model.edges.filter(edge=>edge.kind==='parent'&&edge.to===model.origin);
    const nearby=parents.length ? parents : model.edges.filter(edge=>edge.from===model.origin || edge.to===model.origin);
    const neighbors=[...new Set(nearby.map(edge=>byKey.get(edge.from===model.origin?edge.to:edge.from)))];
    const visible=[origin];
    for (const neighbor of neighbors) {
      if(scale(bounds([...visible,neighbor]))>=.76)visible.push(neighbor);
    }
    let frame=bounds(visible);
    if(visible.length===1) {
      for (const neighbor of neighbors) {
        const candidate=bounds([origin,neighbor],true);
        if(scale(candidate)>=.76) { frame=candidate; break; }
      }
    }
    const zoom=Math.max(.76,scale(frame));
    const y=Math.min((frame.top+frame.bottom)/2,top(origin)+height/(2*zoom));
    return {zoom,x:(frame.left+frame.right)/2,y};
  }
  function familySiblingPath(owner,siblings,nodes) {
    const y=owner.y+owner.height/2, members=new Set(siblings.map(node=>node.key));
    const paths=[];
    for(const direction of [-1,1]) {
      const left=direction<0;
      const side=siblings.filter(node=>left?node.x<owner.x:node.x>owner.x).sort((a,b)=>direction*(a.x-b.x));
      const edge=owner.x+(left?0:familyCardWidth);
      const hasButton=owner.siblingSide===(left?'left':'right');
      const buttonX=edge+(hasButton?direction*familySiblingOffset:0);
      const start=`M${edge} ${y}`;
      if(!side.length) {
        if(hasButton)paths.push(`${start} H${buttonX}`);
        continue;
      }
      const far=side.at(-1), nearEdge=node=>node.x+(left?familyCardWidth:0);
      const blocked=nodes.some(node=>node.level===owner.level && !members.has(node.key) &&
        node.x>Math.min(owner.x,far.x) && node.x<Math.max(owner.x,far.x));
      const finish=node=>`V${node.y+node.height/2} H${nearEdge(node)}`;
      if(!blocked) {
        // The cards mask the part of the shared line behind them.
        paths.push(side.length>1?`${start} H${nearEdge(far)}`:
          `${start} H${(buttonX+nearEdge(far))/2} ${finish(far)}`);
      } else {
        const laneY=owner.y-34, gutter=node=>nearEdge(node)-direction*12;
        paths.push(`${start} H${buttonX+direction*12} V${laneY} H${gutter(far)} ${finish(far)}`);
        for(const node of side.slice(0,-1))paths.push(`M${gutter(node)} ${laneY} ${finish(node)}`);
      }
    }
    return paths.join(' ');
  }
  function renderFamily() {
    if(!family.shared)scheduleGraphURL();
    const container=$('family-tree'); if(!container || state.view!=='tree')return;
    for(const [id,entity] of family.people) { const current=state.entities.get(id); if(current && current.version>entity.version)family.people.set(id,current); }
    const root=family.people.get(family.root);
    syncFamilyToolbar(root);
    $('family-topbar').hidden = !root || family.shared;
    const hasRelativeChanges=!family.filters.ancestors || family.filters.partners || family.filters.siblings || family.filters.children ||
      family.foldedRelatives.length>0 || family.openedRelatives.length>0;
    $('family-expand-all').disabled = !root || family.loading;
    $('family-collapse-all').disabled = !root || (!family.expandAll && !family.expanded.size && !family.collapsed.size && !hasRelativeChanges);
    const exportButton=$('family-export');
    const exportLabel=familyPDFBusy ? 'Préparation du PDF…' : 'Exporter en PDF';
    exportButton.disabled = !root || family.loading || familyPDFBusy;
    exportButton.title = exportLabel;
    exportButton.setAttribute('aria-label',exportLabel);
    $('family-export-label').textContent = exportLabel;
    $('graph-title').textContent=root?`Arbre de ${root.name}`:'Arbre généalogique';
    $('graph-subtitle').hidden = Boolean(root);
    $('graph-subtitle').textContent = root ? '' : 'Choisissez une personne pour explorer sa famille.';
    for (const [key,property,defaultValue] of cardFieldControls) {
      $('family-card-'+key)[property]=family.cardFields[key] ?? defaultValue;
    }
    $('family-navigation').hidden=!root;
    $('family-branch-actions').hidden=family.shared || !root;
    $('family-home').setAttribute('aria-label', family.partnerBranches && family.root !== family.sharedSource
      ? 'Revenir à la personne source' : 'Point de départ');
    $('family-overview').setAttribute('aria-pressed',String(family.overview));
    $('family-overview').disabled=$('family-zoom-reset').disabled=!root;
    container.dataset.colors=String(family.colors);$('family-colors').checked=family.colors;
    $('family-all-unions').checked=family.allUnions;
    $('family-generations').value=String(family.generations);
    container.dataset.density=family.cardFields.density || 'standard';
    $('family-viewport').hidden=!root;
    const viewport=$('family-viewport'),assertions=familyAssertions(),model=currentFamilyModel(),byKey=new Map(model.nodes.map(n=>[n.key,n]));
    const status=$('family-status'); status.replaceChildren(); container.setAttribute('aria-busy',String(family.loading));
    if(!root) {
      status.append(button('Choisir une personne',()=>{setPanel('search',true);$('search').focus();},'primary'));return;
    }
    if(family.loading)status.append(text('span','Chargement des branches…'));
    else if(family.sharedSummary)status.append(text('span',family.sharedSummary));
    if(family.error) {
      status.append(text('p',family.error,'family-warning'));
      status.append(button('Charger la suite / réessayer',()=>loadFamily(),'secondary'));
    }
    const origin=byKey.get(model.origin);
    const hasFamily=model.edges.length || origin.relativeBranches ||
      assertions.some(a=>a.kind==='relation' && familyTypes[a.type]==='parent' && a.object_id===origin.id);
    if(!family.shared && !family.loading && !family.error && !hasFamily)status.append(text('p','Aucun lien familial enregistré pour cette personne.','empty-copy'));
    if(family.overview && familyFitZoom(model,viewport)<.65)status.append(text('p','Vue d’ensemble · Revenez au point de départ pour lire les noms.','family-overview-note'));
    const fit=familyFitZoom(model,viewport);
    const frame=!family.overview && family.center && family.firstFrame ? familyStartFrame(model,viewport,byKey) : null;
    if(frame)family.zoom=frame.zoom;
    if(family.overview)family.zoom=fit;
    $('family-zoom-level').textContent=`${(family.zoom*100).toLocaleString('fr-FR',{maximumFractionDigits:1})} %`;
    $('family-zoom-in').disabled=!root||family.zoom>=1.4;
    $('family-zoom-out').disabled=!root||family.zoom<=Math.min(.2,fit)+1e-9;
    const active=document.activeElement, occurrence=active?.closest('[data-occurrence]')?.dataset.occurrence;
    const canvas=$('family-canvas'), scroll={left:viewport.scrollLeft,top:viewport.scrollTop};
    const previousLeft=canvas.firstElementChild?.dataset.diagramLeft;
    const anchorCard=()=>{
      if(branchAnchor?.epoch!==family.epoch)return null;
      const card=canvas.querySelector(`[data-occurrence="${branchAnchor.key}"] > .family-person`);
      if(card?.dataset.personId===branchAnchor.id)return card;
      const matches=[...canvas.querySelectorAll('.family-person')].filter(candidate=>candidate.dataset.personId===branchAnchor.id);
      return matches.length===1?matches[0]:null;
    };
    const previousAnchor=anchorCard()?.getBoundingClientRect();
    if(previousAnchor || family.center || family.overview || cameraPadding?.epoch!==family.epoch || cameraPadding.zoom!==family.zoom) {
      cameraPadding={epoch:family.epoch,zoom:family.zoom,left:0,top:0,right:0,bottom:0};
    }
    canvas.replaceChildren();
    const world=text('div','','family-world'); world.style.width=`${model.width}px`;world.style.height=`${model.height}px`;world.style.transform=`scale(${family.zoom})`;
    world.style.setProperty('--family-zoom-factor',family.zoom);
    const width=model.width*family.zoom,height=model.height*family.zoom;
    const offsetX=Math.max(0,(viewport.clientWidth-width)/2),offsetY=Math.max(0,(viewport.clientHeight-height)/2);
    const positionWorld=()=>{
      const x=offsetX+cameraPadding.left,y=offsetY+cameraPadding.top;
      world.dataset.diagramLeft=String(x+model.leftInset*family.zoom);
      world.style.left=`${x}px`;world.style.top=`${y}px`;
      canvas.style.width=`${Math.max(viewport.clientWidth,x+width)+cameraPadding.right}px`;
      canvas.style.height=`${Math.max(viewport.clientHeight,y+height)+cameraPadding.bottom}px`;
    };
    positionWorld();
    const ns='http://www.w3.org/2000/svg', lines=document.createElementNS(ns,'svg');lines.classList.add('family-lines');lines.setAttribute('width',model.width);lines.setAttribute('height',model.height);lines.setAttribute('aria-hidden','true');
    const siblings=new Map(), incoming=new Map(), junctions=new Set();
    const appendFiliation=segments=>lines.append(svgElement('path',{
      d:segments.map(([[x,y],[tx,ty]])=>`M${x} ${y} L${tx} ${ty}`).join(' '),class:'family-filiation'
    }));
    for(const group of familyParentStrokes(model.edges,byKey)) {
      junctions.add(group.parents.join(':'));
      for(const child of group.children)incoming.set(child,group.parents);
      appendFiliation(group.lines);
    }
    for(const edge of model.edges) {
      if(edge.kind!=='sibling')continue;
      if(!siblings.has(edge.from))siblings.set(edge.from,[]);
      siblings.get(edge.from).push(byKey.get(edge.to));
    }
    for(const stroke of familyUnionStrokes(model.edges,byKey)) {
      const points=[stroke[0][0],...stroke.map(segment=>segment[1])];
      lines.append(svgElement('path',{d:points.map(([x,y],index)=>`${index?'L':'M'}${x} ${y}`).join(' '),class:'family-union'}));
      const [[left,y],[right]]=stroke[1], x=(left+right)/2;
      lines.append(svgElement('path',{d:familyHeartPath,transform:`translate(${x-8} ${y-8}) scale(${2/3})`,class:'family-union-heart'}));
    }
    for(const node of model.nodes) {
      if(node.childrenJunction && !junctions.has(node.childrenJunction)) {
        junctions.add(node.childrenJunction);
        const [a,b]=node.childrenJunction.split(':').map(key=>byKey.get(key));
        const x=a.x+familyCardWidth/2,tx=b.x+familyCardWidth/2,y=a.y+a.height,center=(x+tx)/2;
        const rail=y+8+node.filiationOffset;
        appendFiliation([[[x,y],[x,rail]],[[x,rail],[tx,rail]],[[tx,rail],[tx,y]],[[center,rail],[center,rail+4]]]);
      }
      if(!node.siblingSide && !siblings.has(node.key))continue;
      const related=siblings.get(node.key) || [], parents=incoming.get(node.key) || [];
      const lateral=related.filter(sibling=>!incoming.get(sibling.key)?.some(parent=>parents.includes(parent)));
      if(related.length && !lateral.length)continue;
      const d=familySiblingPath(node,lateral,model.nodes);
      if(d)lines.append(svgElement('path',{d,class:'family-sibling-connector'}));
    }
    world.append(lines);for(const node of model.nodes)world.append(familyCard(node,assertions,byKey));canvas.append(world);
    if(occurrence) {
      const card=canvas.querySelector(`[data-occurrence="${occurrence}"]`);
      const action=active.dataset.familyAction;
      const next=action && card?.querySelector(`[data-family-action="${action}"]`);
      (next || card?.querySelector('.family-name'))?.focus({preventScroll:true});
    }
    if(family.overview){viewport.scrollLeft=0;viewport.scrollTop=0;family.center=false;}
    else if(!family.center){
      const nextAnchor=previousAnchor && anchorCard()?.closest('[data-occurrence]');
      if(nextAnchor) {
        const node=byKey.get(nextAnchor.dataset.occurrence), box=viewport.getBoundingClientRect();
        const x=offsetX+node.x*family.zoom+box.left+viewport.clientLeft-previousAnchor.left;
        const y=offsetY+node.y*family.zoom+box.top+viewport.clientTop-previousAnchor.top;
        // A shorter branch can otherwise clamp the scroll position and move the clicked card.
        cameraPadding.left+=Math.max(0,-x); cameraPadding.top+=Math.max(0,-y);
        cameraPadding.right+=Math.max(0,x-(viewport.scrollWidth-viewport.clientWidth));
        cameraPadding.bottom+=Math.max(0,y-(viewport.scrollHeight-viewport.clientHeight));
        positionWorld();
        viewport.scrollLeft=Math.max(0,x); viewport.scrollTop=Math.max(0,y);
      } else {
        viewport.scrollLeft=scroll.left+(previousLeft===undefined?0:Number(world.dataset.diagramLeft)-Number(previousLeft));
        viewport.scrollTop=scroll.top;
      }
    }
    else {
      const origin=byKey.get(model.origin);
      if(origin) {
        viewport.scrollLeft=offsetX+(frame?.x ?? origin.x+familyCardWidth/2)*family.zoom-viewport.clientWidth/2;
        viewport.scrollTop=offsetY+(frame?.y ?? origin.y+origin.height/2)*family.zoom-viewport.clientHeight/2;
      }
      if(!family.loading && (family.error || !model.nodes.some(n=>!n.cycle && !family.profiles.get(n.id)?.complete))) {
        family.center=false; family.firstFrame=false;
      }
    }
  }
  function placeFamilyUndo() {
    const undo=$('undo'), topbar=$('family-topbar');
    if (!topbar.contains(undo)) return;
    if (compactToolbar.matches) $('family-output-menu').prepend(undo);
    else topbar.insertBefore(undo,$('graph-view-links'));
  }
  function syncFamilyToolbar(root) {
    if (family.shared) return;
    const tools=$('workspace-tools'), actions=$('family-view-actions'), saved=$('saved-views');
    const search=$('toggle-search'), topbar=$('family-topbar');
    const links=$('graph-view-links'), headingActions=$('exploration-heading-actions');
    const newTree=$('new-exploration'), undo=$('undo'), save=$('save-view');
    const linksParent=root ? topbar : headingActions;
    if (links.parentElement!==linksParent) {
      const focused=links.contains(document.activeElement) ? document.activeElement : null;
      if (root) topbar.insertBefore(links,topbar.querySelector('.family-export-actions'));
      else headingActions.append(links);
      if (focused?.getClientRects().length) focused.focus({preventScroll:true});
    }
    if (Boolean(root) !== (tools.parentElement === actions)) {
      const restoreSearchFocus=document.activeElement===search;
      if (root) {
        topbar.prepend(search,newTree);
        topbar.insertBefore(undo,links);
        $('family-output-menu').prepend(save);
        placeFamilyUndo();
        actions.append(tools,saved);
      } else {
        tools.insertBefore(search,$('toggle-detail'));
        const menu=tools.querySelector('.workspace-menu-items');
        menu.prepend(newTree,undo);
        menu.insertBefore(save,$('quality-review'));
        $('workspace-bar').prepend(saved,tools);
      }
      actions.hidden=!root;
      if (restoreSearchFocus) search.focus({preventScroll:true});
    }
    const label=root ? `Arbre de ${root.name}` : 'Rechercher';
    const searchLabel=$('toggle-search-label');
    if (searchLabel.textContent!==label) {
      searchLabel.textContent=label;
      if (root) search.setAttribute('aria-label',`Changer de personne, ${label}`);
      else search.removeAttribute('aria-label');
    }
  }
  function setupFamily() {
    const options=$('family-options'), undo=$('undo');
    const exportButton=$('family-export'), exportToggle=$('family-export-toggle');
    const exportActions=exportToggle.parentElement, saveView=$('save-view');
    const exportOpen=()=>exportToggle.getAttribute('aria-expanded')==='true';
    const closeExport=(restoreFocus=false)=>{
      exportToggle.setAttribute('aria-expanded','false');
      if(restoreFocus)exportToggle.focus({preventScroll:true});
    };
    const closeOptions=()=>{options.open=false;options.querySelector('summary').focus({preventScroll:true});};
    const adaptOptions=()=>{
      const focusInside=options.contains(document.activeElement);
      options.open=false;
      if(focusInside)options.querySelector('summary').focus({preventScroll:true});
      const focused=document.activeElement;
      placeFamilyUndo();
      closeExport(compactToolbar.matches && (focused===exportButton || focused===saveView || focused===undo));
      if(!compactToolbar.matches && focused===exportToggle)exportButton.focus({preventScroll:true});
      if(!compactToolbar.matches && focused===undo)undo.focus({preventScroll:true});
    };
    compactToolbar.addEventListener('change',adaptOptions);adaptOptions();
    $('family-options-close').addEventListener('click',closeOptions);
    options.addEventListener('focusout',event=>{
      const destination=event.relatedTarget;
      // Safari can focus the exploration container before delivering a click inside Options.
      if (options.open && destination && destination!==$('exploration') && !options.contains(destination)) options.open=false;
    });
    $('family-overview').addEventListener('click',()=>{
      family.overview=!family.overview;family.center=family.firstFrame=!family.overview;renderFamily();
    });
    $('family-zoom-reset').addEventListener('click',()=>{
      family.overview=false;family.zoom=1;family.center=true;family.firstFrame=false;renderFamily();
    });
    document.addEventListener('click',event=>{
      if(options.open && !options.contains(event.target))options.open=false;
      if(exportOpen() && !exportActions.contains(event.target))closeExport();
    });
    document.addEventListener('keydown',event=>{
      if(event.defaultPrevented || event.key!=='Escape' || state.view!=='tree' || $('workspace').hidden || $('exploration').inert)return;
      if(exportOpen()){event.preventDefault();closeExport(true);return;}
      if(options.open){event.preventDefault();closeOptions();}
    });
    $('family-expand-all').addEventListener('click',()=>{
      if(editingBlocksNavigation() || family.loading || !family.root)return;
      family.filters.ancestors=true;
      family.expandAll=true;family.expanded.clear();family.collapsed.clear();
      family.firstFrame=family.overview||family.zoom<.76;family.overview=false;family.center=true;
      renderFamily();loadFamily();
    });
    $('family-collapse-all').addEventListener('click',()=>{
      if(editingBlocksNavigation() || !family.root)return;
      family.controller?.abort();family.epoch++;family.controller=null;family.loading=false;
      family.expandAll=false;family.expanded.clear();family.collapsed.clear();family.error='';
      family.filters=familyFilters();family.foldedRelatives=[];family.openedRelatives=[];
      family.firstFrame=family.overview||family.zoom<.76;family.overview=false;family.center=true;
      renderFamily();loadFamily();
    });
    exportToggle.addEventListener('click',()=>exportToggle.setAttribute('aria-expanded',String(!exportOpen())));
    exportActions.addEventListener('focusout',event=>{
      if(exportOpen() && event.relatedTarget && !exportActions.contains(event.relatedTarget))closeExport();
    });
    for(const action of [saveView,undo]) {
      action.addEventListener('click',()=>{if(exportOpen())closeExport();});
    }
    exportButton.addEventListener('click',()=>{
      if(exportOpen())closeExport(true);
      exportFamilyPDF();
    });
    $('family-colors').addEventListener('change',()=>{family.colors=$('family-colors').checked;renderFamily();});
    $('family-all-unions').addEventListener('change',()=>{
      family.allUnions=$('family-all-unions').checked;
      renderFamily();loadFamily();
    });
    $('family-generations').addEventListener('change',event=>{
      family.generations=Number(event.currentTarget.value);
      renderFamily();loadFamily();
    });
    for (const [key,property,defaultValue] of cardFieldControls) {
      const control=$('family-card-'+key);
      control.addEventListener('change',()=>{
        const value=control[property];
        if (value===defaultValue) delete family.cardFields[key];
        else family.cardFields[key]=value;
        renderFamily();
      });
    }
    const showStart=()=>{family.firstFrame=family.overview;family.overview=false;family.center=true;renderFamily();};
    $('family-home').addEventListener('click', () => {
      if (family.partnerBranches && family.root !== family.sharedSource) showSharedBranch(family.sharedSource);
      else showStart();
    });
    for(const [id,step] of [['family-zoom-in',.1],['family-zoom-out',-.1]])$(id).addEventListener('click',()=>{
      const viewport=$('family-viewport'),world=$('family-canvas').firstElementChild;
      const x=(viewport.scrollLeft+viewport.clientWidth/2-parseFloat(world.style.left))/family.zoom;
      const y=(viewport.scrollTop+viewport.clientHeight/2-parseFloat(world.style.top))/family.zoom;
      const next=family.zoom<.2 || family.zoom<=.2 && step<0 ? Math.min(.2,family.zoom*(step>0?2:.5)) : Math.round((family.zoom+step)*100)/100;
      family.zoom=Math.max(Math.min(.2,familyFitZoom(currentFamilyModel(),viewport)),Math.min(1.4,next));
      family.overview=false;family.center=false;family.firstFrame=false;renderFamily();
      const updated=$('family-canvas').firstElementChild;
      viewport.scrollLeft=x*family.zoom+parseFloat(updated.style.left)-viewport.clientWidth/2;
      viewport.scrollTop=y*family.zoom+parseFloat(updated.style.top)-viewport.clientHeight/2;
    });
    const viewport=$('family-viewport');let drag=null;
    if(typeof platform.ResizeObserver!=='undefined'){
      let frame=0;
      new platform.ResizeObserver(()=>{
        platform.cancelAnimationFrame(frame);frame=platform.requestAnimationFrame(()=>{
          if(state.view!=='tree' || !family.root)return;
          if(family.overview)renderFamily();
          else $('family-zoom-out').disabled=family.zoom<=Math.min(.2,familyFitZoom(currentFamilyModel(),viewport))+1e-9;
        });
      }).observe(viewport);
    }
    viewport.addEventListener('pointerdown',event=>{
      if(event.pointerType!=='mouse'||event.button!==0||event.target.closest('button'))return;
      // Stop native text selection before it starts, even below the pan threshold.
      event.preventDefault();viewport.focus({preventScroll:true});viewport.classList.add('is-panning');
      const selection=platform.window.getSelection();
      if(selection && (viewport.contains(selection.anchorNode)||viewport.contains(selection.focusNode)))selection.removeAllRanges();
      drag={x:event.clientX,y:event.clientY,left:viewport.scrollLeft,top:viewport.scrollTop,moving:false};viewport.setPointerCapture(event.pointerId);
    });
    viewport.addEventListener('pointermove',event=>{
      if(!drag)return;
      if(!drag.moving){
        if(Math.hypot(event.clientX-drag.x,event.clientY-drag.y)<4)return;
        drag.moving=true;
      }
      viewport.scrollLeft=drag.left+drag.x-event.clientX;viewport.scrollTop=drag.top+drag.y-event.clientY;
    });
    viewport.addEventListener('selectstart',event=>{if(drag)event.preventDefault();});
    viewport.addEventListener('dragstart',event=>{if(drag)event.preventDefault();});
    for(const event of ['pointerup','pointercancel','lostpointercapture'])viewport.addEventListener(event,()=>{drag=null;viewport.classList.remove('is-panning');});
    viewport.addEventListener('keydown',event=>{if(event.key==='Home' && event.target===viewport){event.preventDefault();showStart();}});
  }

    return {resetFamily,familyAssertions,currentFamilyModel,openFamily,loadFamily,familySexIcon,familyDateIcon,familyCard,exportFamilyPDF,familyFitZoom,renderFamily,syncFamilyToolbar,setupFamily};
  }
  return {createFamilyView};
});
