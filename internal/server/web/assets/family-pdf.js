/* PDF generation uses only the displayed family model, never the screen camera. */
(() => {
  'use strict';
  let resources;
  function load() {
    if (!resources) resources = Promise.all([
      new Promise((resolve, reject) => {
        if (window.jspdf) return resolve(window.jspdf.jsPDF);
        const script = document.createElement('script');
        script.src = '/graph/assets/vendor/jspdf-4.2.1.umd.min.js';
        const timer = setTimeout(() => { script.remove(); reject(new Error('Le générateur PDF ne répond pas. Réessayez.')); }, 20000);
        script.onload = () => { clearTimeout(timer); script.remove(); resolve(window.jspdf.jsPDF); };
        script.onerror = () => { clearTimeout(timer); script.remove(); reject(new Error('Le générateur PDF n’a pas pu être chargé. Réessayez.')); };
        document.head.append(script);
      }),
      fetch('/graph/assets/vendor/DejaVuSans.ttf', { credentials:'same-origin', signal:AbortSignal.timeout(20000) }).then(async response => {
        if (!response.ok) throw new Error('La police du PDF n’a pas pu être chargée. Réessayez.');
        const bytes = new Uint8Array(await response.arrayBuffer());
        let binary = '';
        for (let i = 0; i < bytes.length; i += 8192) binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
        return btoa(binary);
      })
    ]).then(([jsPDF, font]) => ({ jsPDF, font })).catch(error => { resources = null; throw error; });
    return resources;
  }
  function create(snapshot, { jsPDF, font }) {
    const model=typeof module!=='undefined' && module.exports ? require('./family-model.js') : window.PersonalFamilyModel;
    const cardWidth=240;
    const pdf = new jsPDF({ unit:'pt', compress:true, putOnlyUsedFonts:true });
    pdf.addFileToVFS('DejaVuSans.ttf', font);
    pdf.addFont('DejaVuSans.ttf', 'Family', 'normal');
    pdf.setFont('Family');
    pdf.setProperties({ title:`Arbre de ${snapshot.name}`, creator:'Personal Memory' });
    const wrap = (value, size, width) => {
      pdf.setFontSize(size);
      // Text stays text: no HTML, image or external URL is interpreted.
      return pdf.splitTextToSize(String(value).replace(/[\u0000-\u001f\u007f]/g, ' '), width);
    };
    const cards = snapshot.nodes.map(node => {
      const b = node.biography, rows = [];
      const row = (value, size = 12) => { if (value) rows.push({ lines:wrap(value, size, 216), size }); };
      if (b.surname && b.fullGiven) { row(b.surname.toLocaleUpperCase('fr'), 16); row(b.fullGiven, 14); }
      else row(node.name, 16);
      row(b.sexLabel);
      if (b.name && b.name !== node.name) row(`Nom de naissance : ${b.name}`);
      for (const date of b.dates) row(`${date.kind === 'birth' ? 'Naissance' : 'Décès'} : ${date.value}`);
      if (node.id === snapshot.root) row('Point de départ');
      if (node.cycle) row('Cycle de filiation · branche arrêtée');
      else if (node.repeated) row('Présent dans plusieurs branches');
      if (b.conflict) row('Valeurs à vérifier dans la fiche');
      for (const relation of node.relations) row(relation);
      if (node.incomplete) row('Données partiellement chargées');
      return { ...node, x:node.x*cardWidth/model.familyCardWidth, rows, height:24 + rows.reduce((height, r) => height + r.lines.length * r.size * 1.35 + 5, 0) };
    });
    const width = Math.max(720, ...cards.map(n => n.x + 272));
    const cardHeight = Math.max(snapshot.density==='compact'?124:180, ...cards.map(n => n.height));
    const minLevel = Math.min(...cards.map(n => n.level));
    const maxLevel = Math.max(...cards.map(n => n.level));
    const header = [
      { lines:wrap(`Arbre de ${snapshot.name}`, 22, width - 64), size:22 },
      { lines:wrap(`${snapshot.filterLabel || (snapshot.mode === 'relatives' ? 'Ascendants · Conjoints et partenaires · Frères et sœurs · Enfants' : 'Ascendants')} · ${new Set(cards.map(n => n.id)).size} personne(s) · ${snapshot.created.toLocaleDateString('fr-FR')}`, 12, width - 64), size:12 },
      { lines:wrap('Branches affichées uniquement · Toutes périodes · Traits pleins : filiation ; pointillés : autres liens familiaux.', 11, width - 64), size:11 }
    ];
    if (snapshot.error || cards.some(n => n.incomplete)) header.push({ lines:wrap(
      `Export partiel : ${snapshot.error ? snapshot.error+' ' : ''}Certaines branches ou données peuvent manquer.`, 12, width - 64), size:12 });
    const headerHeight = 32 + header.reduce((h, r) => h + r.lines.length * r.size * 1.35 + 8, 0);
    const offsets=new Map(cards.map(card=>[card.level,card.filiationOffset || 0]));
    const rowsByLevel=new Map();
    let height=headerHeight+40;
    for(let level=minLevel;level<=maxLevel;level++) {
      rowsByLevel.set(level,height);
      height+=cardHeight+64+(offsets.get(level) || 0);
    }
    // Keep the complete vector tree on one poster page, within PDF's size limit.
    const scale = Math.min(.75, 14000 / width, 14000 / height);
    pdf.addPage([width * scale, height * scale], width > height ? 'landscape' : 'portrait');
    pdf.deletePage(1);
    pdf.setFont('Family');
    const line = (x, y, tx, ty) => pdf.line(x * scale, y * scale, tx * scale, ty * scale);
    const drawText = (lines, size, x, y) => {
      pdf.setFontSize(size * scale);
      pdf.text(lines, x * scale, y * scale, { lineHeightFactor:1.35 });
    };
    pdf.setTextColor(30, 41, 59);
    let y = 32;
    for (const row of header) { drawText(row.lines, row.size, 32, y + row.size); y += row.lines.length * row.size * 1.35 + 8; }
    for (const card of cards) { card.y=rowsByLevel.get(card.level); card.height=cardHeight; }
    const byKey = new Map(cards.map(n => [n.key, n]));
    pdf.setDrawColor(100, 116, 139);
    pdf.setLineWidth(1.5 * scale);
    const drawStroke=stroke=>stroke.forEach(([[x,y],[tx,ty]])=>line(x,y,tx,ty));
    for(const group of model.familyParentStrokes(snapshot.edges,byKey,cardWidth))drawStroke(group.lines);
    pdf.setLineDashPattern([5 * scale, 4 * scale], 0);
    for(const stroke of model.familyUnionStrokes(snapshot.edges,byKey,cardWidth))drawStroke(stroke);
    let lane=0;
    for (const edge of snapshot.edges.filter(edge=>edge.kind==='sibling')) {
      const a = byKey.get(edge.from), b = byKey.get(edge.to);
      const x=a.x+cardWidth/2, tx=b.x+cardWidth/2, y=a.y-12-(lane++ % 3)*8;
      line(x,a.y,x,y); line(x,y,tx,y); line(tx,y,tx,b.y);
    }
    pdf.setLineDashPattern([], 0);
    for (const card of cards) {
      const fill = snapshot.colors ? ({ male:[232, 242, 255], female:[255, 235, 242] }[card.biography.sex] || [255, 255, 255]) : [255, 255, 255];
      pdf.setFillColor(...fill);
      pdf.setDrawColor(...(card.id === snapshot.root ? [37, 99, 235] : [148, 163, 184]));
      pdf.setLineWidth((card.id === snapshot.root ? 2 : 1) * scale);
      pdf.roundedRect(card.x * scale, card.y * scale, cardWidth * scale, cardHeight * scale, 8 * scale, 8 * scale, 'FD');
      let y = card.y + 12;
      for (const row of card.rows) { drawText(row.lines, row.size, card.x + 12, y + row.size); y += row.lines.length * row.size * 1.35 + 5; }
    }
    return pdf;
  }
  if (typeof module !== 'undefined' && module.exports) module.exports = { create };
  else window.FamilyPDF = { load, create };
})();
