'use strict';
((root, factory) => {
  const api = factory();
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  else root.PersonalFamilyModel = api;
})(typeof globalThis !== 'undefined' ? globalThis : this, () => {
  const familyTypes = {
    EST_PARENT_DE:'parent', PARENT_OF:'parent',
    EST_FRERE_OU_SOEUR_DE:'sibling', SIBLING_OF:'sibling',
    EST_MARIE_AVEC:'marriage', MARRIED_TO:'marriage',
    EST_EN_COUPLE_AVEC:'couple', EST_DIVORCE_DE:'divorce', A_CONCLU_PACS_AVEC:'pacs'
  };
  const familyLabels = {parent:'Parent de',sibling:'Fratrie',couple:'Relation de couple enregistrée',pacs:'PACS enregistré',marriage:'Mariage enregistré',divorce:'Divorce enregistré'};
  const familyCardWidth = 168;
  const familyColumnStep = familyCardWidth + 24;
  const coupleGap = 16;
  const familyGap = 36;
  const familySiblingOffset = 28;
  const siblingSpace = 2*familySiblingOffset-12;
  function familyDrawnEdges(edges) {
    const unions=new Set();
    return edges.filter(({from,to,kind})=>{
      if(kind==='parent' || kind==='sibling')return true;
      const pair=[from,to].sort().join(':');
      if(unions.has(pair))return false;
      unions.add(pair);
      return true;
    });
  }
  function familyUnionStrokes(edges,byKey,cardWidth=familyCardWidth) {
    return familyDrawnEdges(edges).filter(edge=>edge.kind!=='parent' && edge.kind!=='sibling').map(edge=>{
      const a=byKey.get(edge.from), b=byKey.get(edge.to);
      const [left,right]=a.x<=b.x?[a,b]:[b,a];
      const x=left.x+cardWidth*.65, tx=right.x+cardWidth*.35;
      const bottom=left.y+left.height, rail=bottom+(edge.unionDepth ?? 12);
      return [[[x,bottom],[x,rail]],[[x,rail],[tx,rail]],[[tx,rail],[tx,bottom]]];
    });
  }
  function familyParentGroups(edges) {
    const parentsByChild=new Map(), families=new Map();
    for(const {from,to,kind} of edges) {
      if(kind!=='parent')continue;
      if(!parentsByChild.has(to))parentsByChild.set(to,[]);
      parentsByChild.get(to).push(from);
    }
    for(const [child,parents] of parentsByChild) {
      const key=parents.sort().join(':');
      if(!families.has(key))families.set(key,{parents,children:[]});
      families.get(key).children.push(child);
    }
    return [...families.values()];
  }
  function familyParentStrokes(edges,byKey,cardWidth=familyCardWidth) {
    const rows=new Map();
    const groups=familyParentGroups(edges).map(({parents,children})=>{
      const upper=parents.map(key=>byKey.get(key)), lower=children.map(key=>byKey.get(key));
      const parentX=upper.map(node=>node.x+cardWidth/2).sort((a,b)=>a-b);
      const childX=lower.map(node=>node.x+cardWidth/2).sort((a,b)=>a-b);
      const y=upper[0].y+upper[0].height, bottom=lower[0].y;
      return {parents,children,parentX,childX,y,bottom,offset:upper[0].filiationOffset || 0,left:Math.min(...parentX,...childX),right:Math.max(...parentX,...childX)};
    }).sort((a,b)=>a.left-b.left);
    for(const group of groups) {
      if(!rows.has(group.y))rows.set(group.y,[]);
      const lanes=rows.get(group.y);
      let lane=lanes.findIndex(right=>right<group.left);
      if(lane===-1)lane=lanes.length;
      lanes[lane]=group.right;
      group.lane=lane;
    }
    for(const group of groups) {
      const {parentX,childX,y,bottom,lane,offset}=group;
      const gap=bottom-y, count=rows.get(y).length;
      const center=(parentX[0]+parentX.at(-1))/2;
      const bridge=y+offset+8+lane*Math.min(4,8/count);
      const rail=Math.max(bridge+8,y+gap*(.57+.23*(lane+.5)/count));
      group.lines=[...parentX.map(x=>[[x,y],[x,bridge]]),
        [[parentX[0],bridge],[parentX.at(-1),bridge]],[[center,bridge],[center,rail]],
        [[Math.min(center,childX[0]),rail],[Math.max(center,childX.at(-1)),rail]],
        ...childX.map(x=>[[x,rail],[x,bottom]])];
    }
    return groups;
  }
  function familyFilters(options = {}) {
    return options.filters ? Object.fromEntries(['ancestors','partners','siblings','children'].map(key=>[key,options.filters[key]===true])) : {ancestors:true, partners:options.mode==='relatives', siblings:options.mode==='relatives', children:options.mode==='relatives'};
  }
  function familyFilterLabel(filters) {
    return [['ancestors','Ascendants'],['partners','Conjoints et partenaires'],['siblings','Frères et sœurs'],['children','Enfants']].filter(([key])=>filters[key]).map(([,label])=>label).join(' · ') || 'Point de départ uniquement';
  }
  const unionPair=({subject_id,object_id})=>[subject_id,object_id].sort().join(':');
  function compareFamilyDates(first,second) {
    if(!first || !second)return 0;
    const precision=Math.min(first.length,second.length);
    return first.slice(0,precision).localeCompare(second.slice(0,precision));
  }
  function currentFamilyLinks(links,assertions) {
    const today=new Date().toISOString().slice(0,10);
    const deceased=new Set(assertions.filter(a=>a.kind==='attribute' && a.type==='death_date' && typeof a.value==='string' &&
      /^\d{4}(?:-\d{2}(?:-\d{2})?)?$/.test(a.value) && compareFamilyDates(a.value,today)<=0).map(a=>a.subject_id));
    const divorces=new Map();
    for(const a of links) {
      if(familyTypes[a.type]!=='divorce' || compareFamilyDates(a.valid_from,today)>0)continue;
      const key=unionPair(a);
      if(!divorces.has(key))divorces.set(key,[]);
      divorces.get(key).push(a.valid_from);
    }
    return links.filter(a=>{
      const kind=familyTypes[a.type];
      if(kind==='parent' || kind==='sibling')return true;
      if(typeof a.current_union==='boolean')return a.current_union;
      if(kind==='divorce' || deceased.has(a.subject_id) || deceased.has(a.object_id))return false;
      const status=a.properties?.validity_status;
      if(['ended','former','unknown'].includes(status) || compareFamilyDates(a.valid_to,today)<0 || compareFamilyDates(a.valid_from,today)>0)return false;
      if(status==='ongoing' && !a.valid_from)return true;
      if(divorces.get(unionPair(a))?.some(date=>compareFamilyDates(a.valid_from,date)<=0))return false;
      if(status==='ongoing')return true;
      // These types describe a situation. Concluding a PACS records an event;
      // it needs a documented period or explicit status to establish an ongoing union.
      return kind==='couple' || kind==='marriage' || kind==='pacs' && Boolean(a.valid_from && a.valid_to);
    });
  }
  function familyModel(root, people, assertions, options = {}) {
    const cardHeight=options.cardFields?.density==='compact'?124:168;
    const filters = familyFilters(options);
    const expanded = options.expanded || new Set(), collapsed = options.collapsed || new Set();
    const recordedLinks=assertions.filter(a => a.kind === 'relation' && familyTypes[a.type] && a.subject_id !== a.object_id && people.has(a.subject_id) && people.has(a.object_id));
    const currentLinks=currentFamilyLinks(recordedLinks,assertions);
    const links=options.allUnions ? recordedLinks : currentLinks;
    const currentPairs=new Set(currentLinks.filter(a=>familyTypes[a.type]!=='parent' && familyTypes[a.type]!=='sibling').map(unionPair));
    const biographies = new Map([...people.keys()].map(id=>[id,familyBiography(id,assertions,people.get(id),options.cardFields)]));
    const parents = new Map(), relatives = new Map();
    const order = ids => [...new Set(ids)].sort((a,b) => people.get(a).name.localeCompare(people.get(b).name,'fr') || a.localeCompare(b));
    const addRelative = (owner, id, group, kind, assertion) => {
      if (!relatives.has(owner)) relatives.set(owner, []);
      relatives.get(owner).push({id,group,kind,assertion});
    };
    for (const a of links) {
      const kind=familyTypes[a.type], {subject_id:from,object_id:to}=a;
      if (kind==='parent') {
        if (!parents.has(to)) parents.set(to,[]);
        parents.get(to).push(from);
        addRelative(from,to,'children',kind,a);
      } else {
        const group=kind==='sibling'?'siblings':'partners';
        addRelative(from,to,group,kind,a);
        addRelative(to,from,group,kind,a);
      }
    }
    const parentOrder = ids => { const list=order(ids); return list.length===2 && new Set(list.map(id=>biographies.get(id).sex)).size===2 && list.every(id=>biographies.get(id).sex!=='unknown') ? list.sort((a,b)=>Number(biographies.get(a).sex==='female')-Number(biographies.get(b).sex==='female')) : list; };
    const nodes = [], edges = [];
    const visit = (id, level, path, remaining) => {
      if (!people.has(id)) return null;
      const node = {id,key:`occurrence-${nodes.length}`,level,cycle:path.includes(id),children:[]}; nodes.push(node);
      if (filters.ancestors && !node.cycle && !collapsed.has(id) && (remaining > 0 || options.expandAll || expanded.has(id))) {
        for (const parent of parentOrder(parents.get(id) || [])) {
          const child = visit(parent, level - 1, [...path,id], Math.max(0,remaining - 1));
          if (child) { child.lineageChild=id; node.children.push(child); edges.push({from:child.key,to:node.key,kind:'parent'}); }
        }
      }
      node.canExpand = !node.cycle && (filters.ancestors
        ? collapsed.has(id) || (remaining === 0 && !options.expandAll && !expanded.has(id))
        : id===root);
      node.canCollapse = node.children.length > 0;
      return node;
    };
    const origin = visit(root,0,[],options.generations ?? 2);
    const visible=new Map();
    const register=node=>{
      if(!visible.has(node.id))visible.set(node.id,[]);
      visible.get(node.id).push(node);
    };
    nodes.filter(node=>!node.cycle).forEach(register);
    const opened=new Set(options.openedRelatives);
    const folded=new Set(options.foldedRelatives);
    const recordsFor=node=>(relatives.get(node.id) || []).filter(({id,group})=>{
      // The ancestry path already connects this child to the card.
      if(group==='children' && id===node.lineageChild)return false;
      const level=node.level+Number(group==='children');
      return !visible.has(id) || visible.get(id).some(other=>other.level===level);
    });
    const setBranches=(node,records)=>{
      const branches={};
      for(const {group} of records) {
        const enabled=node!==origin && group==='partners' || filters[group];
        branches[group]=enabled && (node===origin?!folded.has(group):opened.has(group+':'+node.id));
      }
      if(Object.keys(branches).length)node.relativeBranches=branches;
    };
    const addOccurrence=(id,level)=>{
      const node={id,key:'relative-'+id,level,children:[],records:[]};
      nodes.push(node);register(node);setBranches(node,recordsFor(node));
      return node;
    };
    const branchSpace=node=>node.relativeBranches?.siblings===undefined?0:siblingSpace;
    for(const node of nodes)if(!node.cycle)setBranches(node,recordsFor(node));
    const ancestryStep=familyColumnStep+2*Math.max(0,...nodes.filter(node=>node!==origin).map(branchSpace));
    let cursor = 0;
    const position = node => {
      if (!node.children.length) { node.x = cursor++ * ancestryStep; return; }
      node.children.forEach(position);
      node.x = (node.children[0].x + node.children.at(-1).x)/2;
    };
    if (origin) position(origin);

    const edgeKeys=new Set(edges.map(({from,to})=>'parent:'+from+':'+to));
    const connect=(from,to,kind,assertion)=>{
      const ends=kind==='sibling'?[from.key,to.key].sort():[from.key,to.key];
      const key=[kind,...ends,kind!=='parent' && kind!=='sibling'?assertion.id:''].filter(Boolean).join(':');
      if(edgeKeys.has(key))return false;
      edgeKeys.add(key);
      const edge={from:from.key,to:to.key,kind};
      if(kind!=='parent')edge.assertion=assertion;
      edges.push(edge);
      return true;
    };
    const childTargets=new Set(), siblingTargets=new Set(), placedChildren=new Set(), shownPartners=new Map();
    function fitRow(level,left,right,toLeft=false,exclude) {
      const direction=toLeft?-1:1;
      const row=nodes.filter(node=>node.level===level && node.x!==undefined && !exclude?.has(node)).sort((a,b)=>direction*(a.x-b.x));
      let shift=0;
      for(const other of row) {
        const start=other.x-branchSpace(other);
        const next=other.x+familyColumnStep+branchSpace(other);
        if(left+shift<next && right+shift>start)shift=toLeft?start-right:next-left;
      }
      return shift;
    }
    function placeRelatives(pending,positions) {
      if(!pending.length)return;
      const left=positions[0]-branchSpace(pending[0]);
      const right=positions.at(-1)+familyColumnStep+branchSpace(pending.at(-1));
      const exclude=new Set(pending);
      const rightShift=fitRow(pending[0].level,left,right,false,exclude);
      const leftShift=rightShift?fitRow(pending[0].level,left,right,true,exclude):0;
      const shift=-leftShift<rightShift?leftShift:rightShift;
      pending.forEach((node,index)=>{node.x=positions[index]+shift;});
    }
    function packRow(spaces) {
      let width=0;
      const positions=spaces.map(space=>{
        const x=width+space;
        width+=familyColumnStep+2*space;
        return x;
      });
      return {positions,width};
    }
    function peerPositions(owner,spaces,allowLeft) {
      const {positions,width}=packRow(spaces);
      const right=owner.x+familyColumnStep+branchSpace(owner);
      const left=owner.x-branchSpace(owner)-width;
      const rightShift=fitRow(owner.level,right,right+width);
      const leftShift=allowLeft && rightShift>0 ? fitRow(owner.level,left,left+width,true) : -Infinity;
      const toLeft=-leftShift<rightShift;
      const start=toLeft?left+leftShift:right+rightShift;
      return {side:toLeft?'left':'right',positions:positions.map(x=>start+x)};
    }
    function siblingPositions(owner,ids) {
      const count=ids.filter(id=>!visible.has(id)).length;
      if(!count) {
        const positions=ids.map(id=>visible.get(id)?.find(node=>node.level===owner.level)?.x).filter(x=>x!==undefined);
        const left=Math.min(Infinity,...positions.filter(x=>x<owner.x).map(x=>owner.x-x));
        const right=Math.min(Infinity,...positions.filter(x=>x>=owner.x).map(x=>x-owner.x));
        owner.siblingSide=left<right?'left':'right';
        return [];
      }
      // Use the same slot for the closed button and for the cards it will reveal.
      const layout=peerPositions(owner,Array(count).fill(siblingSpace),true);
      owner.siblingSide=layout.side;
      return layout.positions;
    }
    function placePeers(owner,peers,allowLeft=false) {
      if(!peers.length)return;
      const {positions}=peerPositions(owner,peers.map(branchSpace),allowLeft);
      peers.forEach((node,index)=>{node.x=positions[index];});
    }
    function birthOrder(children) {
      // Stable topological ordering avoids non-transitive comparisons of partial dates.
      const ordered=[];let pending=[...children];
      const precedes=(first,second)=>{
        if(options.birthPrecedes)return options.birthPrecedes[first.id]?.includes(second.id);
        const a=biographies.get(first.id).birthRange,b=biographies.get(second.id).birthRange;
        return a&&b&&a.end<=b.start;
      };
      while(pending.length){
        const next=pending.find(n=>!pending.some(other=>precedes(other,n)));
        ordered.push(next);pending=pending.filter(n=>n!==next);
      }
      return ordered;
    }
    const midpoint=positions=>(Math.min(...positions)+Math.max(...positions))/2;
    function placeChildren(children,center) {
      const ordered=birthOrder(children);
      const {positions}=packRow(ordered.map(branchSpace));
      const left=center-midpoint(positions);
      placeRelatives(ordered,positions.map(x=>left+x));
    }
    // Newly displayed relatives can expose their own branches. Reuse an existing
    // occurrence at that generation and keep the original ancestry paths intact.
    for(const owner of nodes) {
      if(owner.cycle)continue;
      const records=recordsFor(owner);
      for(const group of ['partners','children','siblings']) {
        const branch=records.filter(record=>record.group===group);
        const ids=order(branch.map(record=>record.id));
        const siblingSlots=group==='siblings' && owner.relativeBranches?.siblings!==undefined ? siblingPositions(owner,ids) : [];
        if(!owner.relativeBranches?.[group])continue;
        const level=owner.level+Number(group==='children');
        const pending=[], children=[];
        for(const id of ids) {
          let node=visible.get(id)?.find(other=>other.level===level);
          const matches=branch.filter(record=>record.id===id);
          if(!node) {
            if(visible.has(id))continue;
            node=addOccurrence(id,level);
            pending.push(node);
          }
          if(group==='children'){childTargets.add(node);children.push(node);}
          if(group==='siblings' && filters.ancestors)siblingTargets.add(node);
          for(const {kind,assertion} of matches) {
            if(group==='partners') {
              const incoming=assertion.subject_id===id;
              if(connect(incoming?node:owner,incoming?owner:node,kind,assertion)) {
                (node.records ??= []).push({kind,assertion});
              }
            } else {
              node.records?.push({kind,assertion});
              connect(owner,node,kind,assertion);
            }
          }
        }
        if(group==='children') {
          // Both filiations are drawn independently of any recorded union.
          const otherParents=[];
          for(const id of order(children.flatMap(child=>parents.get(child.id) || []))) {
            if(visible.has(id))continue;
            otherParents.push(addOccurrence(id,owner.level));
          }
          placePeers(owner,otherParents,true);
          placeChildren(pending,owner.x);
          for(const child of pending)placedChildren.add(child);
        } else if(group==='siblings')pending.forEach((node,index)=>{node.x=siblingSlots[index];});
        else {
          if(pending.length)shownPartners.set(owner,pending);
          placePeers(owner,pending);
        }
      }
    }
    for(const child of new Set([...childTargets,...siblingTargets])) {
      for(const id of parents.get(child.id) || []) {
        for(const parent of visible.get(id) || []) {
          if(parent.level===child.level-1)connect(parent,child,'parent');
        }
      }
    }
    const byKey=new Map(nodes.map(node=>[node.key,node]));
    const visibleParents=new Map(), visibleChildren=new Map(), companions=new Map();
    const appendNode=(map,key,node)=>{
      if(!map.has(key))map.set(key,[]);
      map.get(key).push(node);
    };
    for(const {from,to,kind} of edges) {
      if(kind==='parent') {
        appendNode(visibleParents,to,byKey.get(from));
        appendNode(visibleChildren,from,byKey.get(to));
      } else if(kind!=='sibling') {
        appendNode(companions,from,byKey.get(to));
        appendNode(companions,to,byKey.get(from));
      }
    }
    for(const node of nodes) {
      if(node.relativeBranches?.partners===undefined || shownPartners.has(node))continue;
      if(recordsFor(node).every(({id,group})=>group!=='partners' || visible.get(id)?.some(peer=>peer.level===node.level))) {
        delete node.relativeBranches.partners;
      }
    }
    const childFamilies=familyParentGroups(edges).map(group=>({
      parents:group.parents.map(key=>byKey.get(key)),children:group.children.map(key=>byKey.get(key))
    }));
    for(const parents of visibleParents.values()) {
      for(const parent of parents) {
        for(const other of parents) {
          if(other.id!==parent.id)appendNode(companions,parent.key,other);
        }
      }
    }
    const onlyCompanion=new Map();
    for(const [key,peers] of companions) {
      if(peers.every(peer=>peer===peers[0]))onlyCompanion.set(byKey.get(key),peers[0]);
    }
    const aPair=(a,b)=>onlyCompanion.get(a)===b && onlyCompanion.get(b)===a;
    const sharedControls=new Map();
    for(const node of nodes) {
      const expanded=node.relativeBranches?.children;
      if(expanded===undefined)continue;
      const childIds=order(recordsFor(node).filter(record=>record.group==='children').map(record=>record.id));
      const displayed=new Set((visibleChildren.get(node.key) || []).map(child=>child.id));
      if(!expanded && childIds.every(id=>displayed.has(id))) {
        delete node.relativeBranches.children;
        continue;
      }
      const parentIds=order(parents.get(childIds[0]) || []);
      const sameParents=childIds.every(id=>order(parents.get(id) || []).join(':')===parentIds.join(':'));
      if(parentIds.length!==2 || !sameParents)continue;
      const otherParent=(visible.get(parentIds.find(id=>id!==node.id)) || []).find(parent=>parent.level===node.level);
      if(!otherParent)continue;
      node.childrenJunction=[node.key,otherParent.key].sort().join(':');
      appendNode(sharedControls,[node.childrenJunction,...childIds].join(':'),node);
    }
    for(const group of sharedControls.values()) {
      const owner=group.find(node=>node.relativeBranches.children) || group[0];
      for(const duplicate of group.filter(node=>node!==owner)) {
        if(duplicate.relativeBranches.children) {
          owner.coveredChildrenIds ??= [];
          owner.coveredChildrenIds.push(duplicate.id);
        }
        delete duplicate.relativeBranches.children;
        delete duplicate.childrenJunction;
      }
    }
    for(const node of nodes) {
      if(node.relativeBranches?.siblings!==false)continue;
      const currentParents=visibleParents.get(node.key) || [];
      if(!currentParents.length)continue;
      const covered=recordsFor(node).every(({id,group})=>group!=='siblings' ||
        visible.get(id)?.some(sibling=>visibleParents.get(sibling.key)?.some(parent=>currentParents.includes(parent))));
      if(covered) {
        delete node.relativeBranches.siblings;
        delete node.siblingSide;
      }
    }
    // A visible fratrie already covers the reciprocal branches within that group.
    const siblingGroups=new Map();
    for(const {from,to,kind} of edges) {
      if(kind!=='sibling')continue;
      if(!siblingGroups.has(from))siblingGroups.set(from,new Set([from]));
      siblingGroups.get(from).add(to);
    }
    const redundantGroups=new Set();
    for(const [owner,members] of siblingGroups) {
      if([...siblingGroups.values()].some(group=>group.size>members.size && [...members].every(key=>group.has(key)))) {
        redundantGroups.add(owner);
      }
    }
    for(const owner of redundantGroups)siblingGroups.delete(owner);
    const coveredOpenedBranches=[];
    for(const node of nodes) {
      if(node.relativeBranches?.siblings===undefined || siblingGroups.has(node.key))continue;
      const groups=[...siblingGroups].filter(([,group])=>group.has(node.key));
      if(!groups.length)continue;
      const covered=new Set(groups.flatMap(([,group])=>[...group]));
      const hasOtherSiblings=recordsFor(node).some(({id,group})=>group==='siblings' &&
        !visible.get(id)?.some(other=>covered.has(other.key)));
      if(hasOtherSiblings)continue;
      if(node.relativeBranches.siblings)coveredOpenedBranches.push({id:node.id,owners:groups.map(([owner])=>owner)});
      delete node.relativeBranches.siblings;
      delete node.siblingSide;
    }
    const openSiblingIds=new Set(nodes.filter(node=>node.relativeBranches?.siblings).map(node=>node.id));
    for(const node of nodes) {
      if(!siblingGroups.has(node.key))continue;
      node.coveredSiblingIds=coveredOpenedBranches
        .filter(({id,owners})=>owners.includes(node.key) && !openSiblingIds.has(id)).map(({id})=>id);
    }
    const groupsByLevel=new Map();
    for(const [key,group] of siblingGroups) {
      const owner=byKey.get(key);
      appendNode(groupsByLevel,owner.level,[...group].map(member=>byKey.get(member)));
    }
    function reserveSiblingSpace(level,left,right,members,aligned) {
      const row=nodes.filter(node=>node.level===level && !members.has(node)).sort((a,b)=>a.x-b.x);
      const clusters=[];
      for(const node of row) {
        const last=clusters.at(-1);
        if(last && companions.get(last.at(-1).key)?.includes(node))last.push(node);
        else clusters.push([node]);
      }
      const bounds=group=>({first:group[0].x-branchSpace(group[0]),
        last:group.at(-1).x+familyColumnStep+branchSpace(group.at(-1))});
      const before=[], after=[];
      for(const group of clusters) {
        const {first,last}=bounds(group);
        (last-left<=right-first?before:after).push(group);
      }
      const shifts=[];
      for(const group of before.reverse()) {
        const {first,last}=bounds(group), shift=Math.min(0,left-last);
        if(shift)shifts.push({group,shift});
        left=first+shift;
      }
      for(const group of after) {
        const {first,last}=bounds(group), shift=Math.max(0,right-first);
        if(shift)shifts.push({group,shift});
        right=last+shift;
      }
      if(shifts.some(({group})=>group.some(node=>aligned.has(node))))return false;
      for(const {group,shift} of shifts)group.forEach(node=>{node.x+=shift;});
      return true;
    }
    const sideSpace=(node,side)=>node.siblingSide===side?branchSpace(node):0;
    function packCouples(row) {
      const taken=new Set(), blocks=[];
      for(const node of row) {
        if(taken.has(node))continue;
        const peer=onlyCompanion.get(node);
        const pair=peer?.level===node.level && aPair(node,peer);
        const members=pair?[node,peer].sort((a,b)=>a.x-b.x):[node];
        members.forEach(member=>taken.add(member));
        const [left,right]=members;
        const step=pair?familyCardWidth+coupleGap+sideSpace(left,'right')+sideSpace(right,'left'):0;
        const keepsPosition=member=>visibleParents.has(member.key) || member===origin;
        const x=pair?(keepsPosition(left)===keepsPosition(right)?(left.x+right.x-step)/2:
          keepsPosition(left)?left.x:right.x-step):node.x;
        const key=members.map(member=>member.key).sort().join(':');
        const children=childrenByParents.get(key) || [];
        // Reserve room centered on the parents for the visible child cards below.
        const width=familyCardWidth+step;
        const childWidth=children.reduce((space,child)=>space+familyColumnStep+2*branchSpace(child),0)-24;
        const flank=Math.max(0,(childWidth-width)/2);
        blocks.push({members,step,x,hasChildren:children.length>0,left:Math.max(flank,sideSpace(left,'left')),
          right:width+Math.max(flank,sideSpace(members.at(-1),'right'))});
      }
      if(!blocks.some(block=>block.members.length===2))return;
      blocks.sort((a,b)=>a.x-b.x);
      // Move neighboring blocks only when their cards or descendants need room.
      let end=-Infinity, previous;
      for(const block of blocks) {
        const gap=previous?.hasChildren && block.hasChildren?familyGap:24;
        const x=Math.max(block.x,end+gap+block.left);
        block.members.forEach((member,index)=>{member.x=x+index*block.step;});
        end=x+block.right;
        previous=block;
      }
    }
    const movedWithPartners=new Set();
    function placeAdjacentPartners(row) {
      const groups=row.filter(owner=>shownPartners.has(owner));
      if(!groups.length)return;
      const partners=new Set(groups.flatMap(owner=>shownPartners.get(owner)));
      function blockFor(owner) {
        const peers=shownPartners.get(owner);
        if(!peers)return [owner];
        const coparents=new Set((visibleChildren.get(owner.key) || []).flatMap(child=>visibleParents.get(child.key)).filter(node=>node!==owner));
        const neighbour=[...coparents].filter(node=>!peers.includes(node)).sort((a,b)=>Math.abs(a.x-owner.x)-Math.abs(b.x-owner.x))[0];
        const isCurrent=peer=>currentPairs.has(unionPair({subject_id:owner.id,object_id:peer.id}));
        const ordered=peers.slice().sort((a,b)=>Number(isCurrent(b))-Number(isCurrent(a)) || Number(coparents.has(b))-Number(coparents.has(a)));
        if(neighbour?.x<owner.x)return [...ordered.reverse().flatMap(blockFor),owner];
        return [owner,...ordered.flatMap(blockFor)];
      }
      let end=-Infinity;
      for(const owner of row.filter(node=>!partners.has(node))) {
        const block=blockFor(owner), positions=[0];
        for(let i=1;i<block.length;i++)positions.push(positions.at(-1)+familyCardWidth+coupleGap+
          sideSpace(block[i-1],'right')+sideSpace(block[i],'left'));
        const left=block[0], right=block.at(-1);
        const desired=owner.x-positions[block.indexOf(owner)];
        const x=Math.max(desired,end+24+sideSpace(left,'left'));
        block.forEach((node,index)=>{
          const next=x+positions[index];
          if(next!==node.x)movedWithPartners.add(node);
          node.x=next;
        });
        end=x+positions.at(-1)+familyCardWidth+sideSpace(right,'right');
      }
    }
    const childrenByParents=new Map(childFamilies.map(({parents,children})=>[parents.map(node=>node.key).sort().join(':'),children]));
    for(const level of [...new Set(nodes.map(node=>node.level))].sort((a,b)=>a-b)) {
      for(const node of nodes.filter(node=>node.level===level && node.children.some(parent=>movedWithPartners.has(parent)))) {
        const before=node.x;
        placeRelatives([node],[midpoint(node.children.map(parent=>parent.x))]);
        if(node.x!==before)movedWithPartners.add(node);
      }
      const aligned=new Set();
      for(const siblings of groupsByLevel.get(level) || []) {
        const members=new Set(siblings), sharedParents=new Map();
        for(const sibling of siblings) {
          for(const parent of visibleParents.get(sibling.key) || []) {
            sharedParents.set(parent,(sharedParents.get(parent)||0)+1);
          }
        }
        const parents=[...sharedParents].filter(([,count])=>count>1).map(([parent])=>parent.x);
        const ordered=siblings.slice().sort((a,b)=>a.x-b.x);
        let separated=false;
        const block=ordered.flatMap(sibling=>{
          const peers=[...new Set(companions.get(sibling.key) || [])].filter(peer=>peer.level===level && !members.has(peer)).sort((a,b)=>a.x-b.x);
          for(const peer of peers) {
            members.add(peer);
            if(siblings.some(other=>other.x>Math.min(sibling.x,peer.x) && other.x<Math.max(sibling.x,peer.x)))separated=true;
          }
          if(sibling===ordered[0])return [...peers,sibling];
          if(sibling===ordered.at(-1))return [sibling,...peers];
          return [...peers.filter(peer=>peer.x<sibling.x),sibling,...peers.filter(peer=>peer.x>=sibling.x)];
        });
        if((!parents.length && !separated) || block.some(node=>aligned.has(node)))continue;
        const {positions,width}=packRow(block.map(branchSpace));
        const first=positions[block.indexOf(ordered[0])], last=positions[block.indexOf(ordered.at(-1))];
        const center=parents.length?(Math.min(...parents)+Math.max(...parents))/2:(ordered[0].x+ordered.at(-1).x)/2;
        const left=center-(first+last)/2;
        let shift=0;
        if(!parents.length || !reserveSiblingSpace(level,left,left+width,members,aligned)) {
          const rightShift=fitRow(level,left,left+width,false,members), leftShift=fitRow(level,left,left+width,true,members);
          shift=-leftShift<rightShift?leftShift:rightShift;
        }
        block.forEach((node,index)=>{node.x=left+shift+positions[index];});
        for(const node of block)aligned.add(node);
      }
      // Repack each descent under its own parents once the sibling row is settled.
      const families=childFamilies.filter(({children})=>children[0].level===level)
        .map(({parents,children})=>({center:midpoint(parents.map(parent=>parent.x)),
          children:children.filter(child=>placedChildren.has(child) && !aligned.has(child))}))
        .filter(({children})=>children.length).sort((a,b)=>a.center-b.center);
      const attached=new Map();
      for(const {children} of families) {
        for(const child of children) {
          const peers=[...new Set(companions.get(child.key) || [])];
          const peer=peers.find(other=>!aligned.has(other) && !visibleParents.has(other.key) &&
            companions.get(other.key).every(contact=>contact===child));
          if(peer)attached.set(child,peer);
        }
      }
      const partnersToLeft=new Set([...attached].filter(([child,peer])=>peer.x<child.x).map(([,peer])=>peer));
      for(const {children} of families)for(const child of children)delete child.x;
      for(const peer of attached.values())delete peer.x;
      for(const {center,children} of families) {
        const ordered=birthOrder(children);
        const block=ordered.flatMap(child=>{
          const peer=attached.get(child);
          return !peer?[child]:partnersToLeft.has(peer)?[peer,child]:[child,peer];
        });
        const {positions}=packRow(block.map(branchSpace));
        const offset=center-midpoint(ordered.map(child=>positions[block.indexOf(child)]));
        placeRelatives(block,positions.map(x=>offset+x));
      }
      packCouples(nodes.filter(node=>node.level===level).sort((a,b)=>a.x-b.x));
      placeAdjacentPartners(nodes.filter(node=>node.level===level).sort((a,b)=>a.x-b.x));
    }
    // A recorded union between visible cards is readable without opening a branch.
    for(const node of nodes) {
      if(node.cycle)continue;
      for(const {id,group,kind,assertion} of recordsFor(node)) {
        if(group!=='partners' || assertion.subject_id!==node.id)continue;
        const peer=visible.get(id)?.filter(other=>other.level===node.level)
          .sort((a,b)=>Math.abs(a.x-node.x)-Math.abs(b.x-node.x))[0];
        if(peer)connect(node,peer,kind,assertion);
      }
    }
    const leftInset = Math.max(20,...nodes.map(n=>(n.siblingSide==='left'?2*familySiblingOffset:20)-n.x));
    const rows=new Map();
    for (const node of nodes) {
      node.height=cardHeight;
      if(!rows.has(node.level))rows.set(node.level,[]);
      rows.get(node.level).push(node);
    }
    const unionLanes=new Map();
    const unions=familyDrawnEdges(edges).filter(edge=>edge.kind!=='parent' && edge.kind!=='sibling').map(edge=>{
      const a=byKey.get(edge.from), b=byKey.get(edge.to);
      return {edge,level:a.level,left:Math.min(a.x,b.x),right:Math.max(a.x,b.x)};
    }).sort((a,b)=>a.left-b.left || a.right-b.right);
    for(const {edge,level,left,right} of unions) {
      if(!unionLanes.has(level))unionLanes.set(level,[]);
      const lanes=unionLanes.get(level);
      let lane=lanes.findIndex(end=>end<=left);
      if(lane===-1)lane=lanes.length;
      lanes[lane]=right;
      edge.unionDepth=12+8*lane;
    }
    const rowGap=56;
    let rowTop=rowGap, previousChildren=false;
    for (const level of [...rows.keys()].sort((a,b)=>a-b)) {
      const row=rows.get(level);
      if(previousChildren && row.some(node=>node.canExpand || node.canCollapse))rowTop+=rowGap;
      const lanes=unionLanes.get(level);
      const offset=lanes?16+8*(lanes.length-1):0;
      for(const node of row) { node.y=rowTop; node.filiationOffset=offset; }
      rowTop+=cardHeight+rowGap+offset;
      previousChildren=row.some(node=>node.relativeBranches?.children!==undefined);
    }
    const occurrences = new Map();
    for (const n of nodes) occurrences.set(n.id,(occurrences.get(n.id)||0)+1);
    for (const n of nodes) { n.x += leftInset; n.repeated = occurrences.get(n.id)>1; }
    const right = nodes.map(n=>n.x+familyCardWidth+(n.siblingSide==='right'?2*familySiblingOffset:20));
    const bottom = nodes.map(n=>n.y+n.height+n.filiationOffset+('children' in (n.relativeBranches || {}) ? rowGap : 24));
    const displayedEdges=edges.filter(edge=>edge.kind!=='sibling' || !redundantGroups.has(edge.from));
    return {nodes,edges:displayedEdges,leftInset,width:Math.max(240,...right),height:Math.max(220,...bottom),origin:origin?.key};
  }
  function familyBiography(id, assertions, entity, cardFields = {}, places = new Map()) {
    const values = types => [...new Set(assertions.filter(a => a.kind === 'attribute' && a.subject_id === id && types.includes(a.type) && typeof a.value === 'string' && a.value.trim()).map(a=>a.value.trim()))];
    const formatDate = (value, yearOnly) => {
      const match=/^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?$/.exec(value);
      if (!match) return yearOnly ? '' : value;
      const year=Number(match[1]), month=Number(match[2] || 1), day=Number(match[3] || 1);
      const date=new Date(0); date.setUTCFullYear(year,month-1,day); date.setUTCHours(0,0,0,0);
      if (year<1 || date.getUTCFullYear()!==year || date.getUTCMonth()!==month-1 || date.getUTCDate()!==day) return yearOnly ? '' : value;
      if (yearOnly) return match[1];
      const months=['janvier','février','mars','avril','mai','juin','juillet','août','septembre','octobre','novembre','décembre'];
      return [match[3]?String(day):'',match[2]?months[month-1]:'',match[1]].filter(Boolean).join(' ');
    };
    const born=values(['birth_date']), died=values(['death_date']);
    const names=cardFields.birthName===false ? [] : values(['birth_name','name_at_birth']);
    const surnames=entity?.family_name?[entity.family_name]:[];
    const parts=Array.isArray(entity?.given_names) ? entity.given_names : entity?.given_names ? [entity.given_names] : [];
    const given=parts.length ? [parts[0]] : [];
    const sexes=values(['sex']);
    const normalize = value => ({m:'male',male:'male',masculin:'male',homme:'male',f:'female',female:'female',feminin:'female',femme:'female'})[value.toLocaleLowerCase('fr').normalize('NFD').replace(/[\u0300-\u036f]/g,'')];
    const normalized=[...new Set(sexes.map(normalize))];
    const sex=sexes.length && normalized.length===1 && normalized[0] ? normalized[0] : 'unknown';
    // Sorting only compares disjoint date intervals. A year and a day within
    // that year are not enough to establish a birth order.
    let birthRange=null;
    if(born.length===1 && /^\d{4}(?:-\d{2}(?:-\d{2})?)?$/.test(born[0])) {
      const parts=born[0].split('-').map(Number),[year,month=1,day=1]=parts;
      const date=new Date(0);date.setUTCFullYear(year,month-1,day);date.setUTCHours(0,0,0,0);
      if(date.getUTCFullYear()===year && date.getUTCMonth()===month-1 && date.getUTCDate()===day){
        const end=new Date(date);if(parts.length===1)end.setUTCFullYear(year+1);else if(parts.length===2)end.setUTCMonth(month);else end.setUTCDate(day+1);
        birthRange={start:date.getTime(),end:end.getTime()};
      }
    }
    const dates=[];
    let dateConflict=false;
    for (const [kind, recorded, placeRelation] of [
      ['birth',born,'EST_NE_DANS_COMMUNE'],['death',died,'EST_DECEDE_DANS_COMMUNE'],
    ]) {
      const yearOnly=cardFields[kind]==='year';
      const displayed=cardFields[kind]==='hidden' ? [] : [...new Set(recorded.map(value=>formatDate(value,yearOnly)).filter(Boolean))];
      const placeNames=cardFields[kind+'Place'] ? [...new Set(assertions
        .filter(a=>a.kind==='relation' && a.type===placeRelation && a.subject_id===id)
        .map(a=>places.get(a.object_id)?.trim()).filter(Boolean))].sort((a,b)=>a.localeCompare(b,'fr')) : [];
      const value=[displayed.join(' / '),placeNames.join(' / ')].filter(Boolean).join(displayed.length===1 && placeNames.length===1 ? ' à ' : ' · ');
      if (!value) continue;
      dates.push({kind,value});
      dateConflict ||= displayed.length>0 && recorded.length>1 || placeNames.length>1;
    }
    const shownGiven=cardFields.otherGiven===false ? given : parts;
    return {otherGiven:shownGiven.slice(1).join(' · '),fullGiven:shownGiven.join(' '),dates,name:names.join(' / '),surname:surnames.length===1?surnames[0]:'',given:given.length===1?given[0]:'',sex,sexLabel:sex==='male'?'Masculin':sex==='female'?'Féminin':sexes.length?`Sexe non classé : ${sexes.join(' / ')}`:'Sexe non renseigné',birthRange,conflict:dateConflict||names.length>1||normalized.length>1};
  }
  return {familyTypes,familyLabels,familyFilters,familyFilterLabel,familyModel,familyBiography,familyCardWidth,familySiblingOffset,familyParentStrokes,familyUnionStrokes,familyDrawnEdges};
});
