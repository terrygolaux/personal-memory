'use strict';
// Public, versioned exploration contract. No sources, labels or camera state.
((scope) => {
  const uuid = value => typeof value === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value);
  const name = value => typeof value === 'string' && /^[A-Za-z][A-Za-z0-9_]{0,63}$/.test(value);
  const property = value => /^[a-z][a-z0-9_]{0,63}$/.test(value);
  const operators = ['eq','ne','lt','lte','gt','gte'];
  const graphScope = value => ['auto','all','categories'].includes(value) || (typeof value === 'string' && value.startsWith('kind:') && name(value.slice(5)));
  const key = value => typeof value === 'string' && (value.startsWith('a:') && uuid(value.slice(2)) || value.startsWith('m:') && value.slice(2).split(':').length === 2 && value.slice(2).split(':').every(uuid));
  const unique = values => [...new Set(values)].sort();
  const relativeBranch = value => {
    if(typeof value!=='string')return false;
    const [group,id,...rest]=value.split(':');
    return !rest.length && ['children','siblings','partners'].includes(group) && uuid(id);
  };
  const maxRelativeBranches = 200;
  const treeDateParams = [['birth','tree-birth'],['death','tree-death']];
  const treeNameParams = [['birthName','tree-birth-name'],['otherGiven','tree-other-given']];
  const treePlaceParams = [['birthPlace','tree-birth-place'],['deathPlace','tree-death-place']];
  function read(search) {
    const q = new URLSearchParams(search), issues = [];
    const result = {root:'',selected:'',expanded:[],links:[],hidden:[],view:'graph',openDetail:false,filters:{kinds:[],relations:[],hiddenKinds:[],hiddenRelations:[],shared:true,direction:'both',properties:[],edgeProperties:{}},temporal:null,family:null,issues,blocked:false};
    result.graphScope = 'all';
    if (!q.size) return result;
    const fail = (message, filter=false) => { issues.push(message); if(filter)result.blocked=true; };
    const single = (field, fallback='', filter=false) => {
      if(q.getAll(field).length>1) {fail(`Paramètre répété : ${field}.`,filter);return fallback;}
      return q.get(field) ?? fallback;
    };
    const list = (field, validate, limit, filter=false) => {
      const values=q.getAll(field);if(values.length>limit){fail(`Trop de valeurs : ${field}.`,filter);return [];}
      return unique(values.filter(value=>{if(validate(value))return true;fail(`Valeur incorrecte : ${field}.`,filter);return false;}));
    };
    if (search.length>65536) {fail('Cette URL dépasse la limite de lecture.',true);return result;}
    if (single('v','1')!=='1') {fail('Version de lien non prise en charge.',true);return result;}
    result.root=single('root');if(result.root&&!uuid(result.root)){fail('Point de départ incorrect.');result.root='';}
    result.selected=single('selected',result.root);if(result.selected&&!uuid(result.selected)){fail('Sélection incorrecte.');result.selected=result.root;}
    result.view=single('view','graph');if(!['graph','list','tree'].includes(result.view)){fail('Mode d’affichage incorrect.');result.view='graph';}
    const scope=single('layout','all');
    if(graphScope(scope))result.graphScope=scope;else fail('Disposition du graphe incorrecte.');
    result.openDetail=single('detail')==='1';
    result.expanded=q.has('expand') ? list('expand',value=>value==='none'||uuid(value),80).filter(uuid) : (result.root?[result.root]:[]);
    result.hidden=list('hide',uuid,500);
    for(const [field,target] of [['kind','kinds'],['relation','relations'],['exclude-kind','hiddenKinds'],['exclude-relation','hiddenRelations']])result.filters[target]=list(field,name,1000,true);
    const shared=single('shared','1',true);if(!['0','1'].includes(shared))fail('Choix des souvenirs partagés incorrect.',true);result.filters.shared=shared!=='0';
    result.filters.direction=single('direction','both',true);if(!['both','in','out'].includes(result.filters.direction))fail('Sens des relations incorrect.',true);
    for(const [field,value] of q) {
      if(field.startsWith('p.')) {
        const parts=field.split('.');
        if(parts.length!==4||!name(parts[1])||!property(parts[2])||!operators.includes(parts[3])||value.length>1024||q.getAll(field).length!==1) {fail(`Filtre de propriété incorrect : ${field}.`,true);continue;}
        result.filters.properties.push({type:parts[1],name:parts[2],op:parts[3],value});
      }
      if(field.startsWith('shown.')) {
        const type=field.slice(6),names=value?value.split(','):[];
        if(!name(type)||names.length>32||!names.every(property)||q.getAll(field).length!==1){fail('Choix des propriétés affichées incorrect.',true);continue;}
        Object.defineProperty(result.filters.edgeProperties,type,{value:unique(names),enumerable:true,configurable:true});
      }
    }
    result.filters.properties.sort((a,b)=>JSON.stringify(a).localeCompare(JSON.stringify(b)));
    if(result.filters.properties.length>128||result.filters.properties.some(p=>result.filters.properties.filter(f=>f.type===p.type).length>4))fail('Au plus quatre comparaisons par type de relation.',true);
    if(q.has('links')) {
      try { const links=JSON.parse(single('links'));if(!Array.isArray(links)||links.length>80||new Set(links.map(row=>Array.isArray(row)?row[0]:null)).size!==links.length||!links.every(row=>Array.isArray(row)&&row.length===2&&uuid(row[0])&&Array.isArray(row[1])&&row[1].length<=1200&&row[1].every(key)))throw Error();result.links=links.map(([id,keys])=>[id,unique(keys)]); }
      catch {fail('Sélection des connexions incorrecte.',true);}
    }
    if(q.has('from')||q.has('to')||q.has('unknown')) {
      result.temporal={from:single('from','',true),to:single('to','',true),unknown:single('unknown','1',true)!=='0'};
      if(!result.temporal.from||result.temporal.from.length>32||result.temporal.to.length>32||!['0','1'].includes(q.get('unknown')??'1'))fail('Période incorrecte.',true);
    }
    if(q.has('tree-root')) {
      const root=single('tree-root');if(!uuid(root))fail('Personne de départ incorrecte.');
      else {
        const choices=list('family',value=>['ancestors','partners','siblings','children','none'].includes(value),4,true);
        const all=single('tree-all','0',true),colors=single('colors','1',true);
        if(![all,colors].every(value=>['0','1'].includes(value)))fail('Options de l’arbre incorrectes.',true);
        result.family={root,filters:Object.fromEntries(['ancestors','partners','siblings','children'].map(k=>[k,q.has('family')?choices.includes(k):k==='ancestors'])),expandAll:all==='1',expanded:list('tree-expand',uuid,100),collapsed:list('tree-collapse',uuid,100),colors:colors==='1'};
        const generations=single('tree-generations','2');
        if(['1','3'].includes(generations))result.family.generations=Number(generations);
        else if(generations!=='2')fail('Nombre de générations incorrect.');
        const density=single('tree-density','standard');
        if(!['standard','compact'].includes(density))fail('Densité des cartes incorrecte.');
        const unions=single('tree-unions','current');
        if(unions==='all')result.family.allUnions=true;
        else if(unions!=='current')fail('Choix des unions incorrect.');
        if(q.has('tree-open'))result.family.openedRelatives=list('tree-open',relativeBranch,maxRelativeBranches);
        if(q.has('tree-fold'))result.family.foldedRelatives=list('tree-fold',value=>['children','siblings'].includes(value),2);
        if (density==='compact' || [...treeDateParams,...treeNameParams,...treePlaceParams].some(([,param])=>q.has(param))) {
          const cardFields=result.family.cardFields={};
          if(density==='compact')cardFields.density=density;
          for (const [key,param] of treeDateParams) {
            const value=single(param,'recorded');
            if (value==='year' || value==='hidden') cardFields[key]=value;
            else if (value!=='recorded') fail(`Valeur incorrecte : ${param}.`);
          }
          for (const [key,param] of treeNameParams) {
            const value=single(param,'1');
            if (value==='0') cardFields[key]=false;
            else if (value!=='1') fail(`Valeur incorrecte : ${param}.`);
          }
          for (const [key,param] of treePlaceParams) {
            const value=single(param,'0');
            if (value==='1') cardFields[key]=true;
            else if (value!=='0') fail(`Valeur incorrecte : ${param}.`);
          }
        }
      }
    }
    return result;
  }
  function write(view) {
    const q=new URLSearchParams();if(!view.root)return view.view==='tree'?'?view=tree':'?section=explorer';
    q.set('v','1');q.set('root',view.root);
    if(view.selected&&view.selected!==view.root)q.set('selected',view.selected);
    if(view.view!=='graph')q.set('view',view.view);
    if(graphScope(view.graphScope)&&view.graphScope!=='all')q.set('layout',view.graphScope);
    if(view.openDetail)q.set('detail','1');
    const add=(field,values)=>{for(const value of unique(values||[]))q.append(field,value);};
    if(view.expanded.length!==1||view.expanded[0]!==view.root) {if(!view.expanded.length)q.set('expand','none');else add('expand',view.expanded);}
    if(view.links?.length)q.set('links',JSON.stringify([...view.links].sort(([a],[b])=>a.localeCompare(b)).map(([id,keys])=>[id,unique(keys)])));
    add('hide',view.hidden);
    const f=view.filters;
    for(const [field,values] of [['kind',f.kinds],['relation',f.relations],['exclude-kind',f.hiddenKinds],['exclude-relation',f.hiddenRelations]])add(field,values);
    if(!f.shared)q.set('shared','0');if(f.direction&&f.direction!=='both')q.set('direction',f.direction);
    for(const p of [...f.properties].sort((a,b)=>`${a.type}.${a.name}.${a.op}`.localeCompare(`${b.type}.${b.name}.${b.op}`)))q.set(`p.${p.type}.${p.name}.${p.op}`,p.value);
    for(const type of Object.keys(f.edgeProperties||{}).sort())q.set(`shown.${type}`,unique(f.edgeProperties[type]).join(','));
    if(view.temporal) {q.set('from',view.temporal.from);if(view.temporal.to)q.set('to',view.temporal.to);if(!view.temporal.unknown)q.set('unknown','0');}
    if(view.family?.root) {
      const tree=view.family;q.set('tree-root',tree.root);const choices=Object.keys(tree.filters).filter(k=>tree.filters[k]).sort();add('family',choices.length?choices:['none']);
      if(tree.expandAll)q.set('tree-all','1');add('tree-expand',tree.expanded);add('tree-collapse',tree.collapsed);if(tree.colors===false)q.set('colors','0');
      add('tree-open',tree.openedRelatives);
      if(tree.foldedRelatives?.length)add('tree-fold',tree.foldedRelatives);
      if([1,3].includes(tree.generations))q.set('tree-generations',String(tree.generations));
      if(tree.cardFields?.density==='compact')q.set('tree-density','compact');
      if(tree.allUnions)q.set('tree-unions','all');
      for (const [key,param] of treeDateParams) {
        const value=tree.cardFields?.[key];
        if (value==='year' || value==='hidden') q.set(param,value);
      }
      for (const [key,param] of treeNameParams) if (tree.cardFields?.[key]===false) q.set(param,'0');
      for (const [key,param] of treePlaceParams) if (tree.cardFields?.[key]===true) q.set(param,'1');
    }
    return '?'+q.toString();
  }
  const api={read,write,uuid,operators,relativeBranch,maxRelativeBranches};
  if(typeof module!=='undefined'&&module.exports)module.exports=api;else scope.GraphURL=api;
})(globalThis);
