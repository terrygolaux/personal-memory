'use strict';
((root, factory) => {
  const api = factory();
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  else root.PersonalGraphLayout = api;
})(typeof globalThis !== 'undefined' ? globalThis : this, () => {
  // Cached positions are anchors. Only new identities participate in placement.
  function segmentHitsBox(a, b, box) {
    let low = 0, high = 1;
    for (const [start,delta,min,max] of [[a.x,b.x-a.x,box.left,box.right],[a.y,b.y-a.y,box.top,box.bottom]]) {
      if (Math.abs(delta) < .00001) { if (start < min || start > max) return false; }
      else { const t1=(min-start)/delta,t2=(max-start)/delta; low=Math.max(low,Math.min(t1,t2));high=Math.min(high,Math.max(t1,t2)); if (low > high) return false; }
    }
    return true;
  }
  function segmentsCross(a,b,c,d) {
    const turn=(p,q,r)=>(q.x-p.x)*(r.y-p.y)-(q.y-p.y)*(r.x-p.x);
    return turn(a,b,c)*turn(a,b,d)<0 && turn(c,d,a)*turn(c,d,b)<0;
  }
  function nodeBounds(position) { return { left: position.x - 88, right: position.x + 88, top: position.y - 30, bottom: position.y + 90 }; }
  function layoutGraph(nodes, edges, previousPositions, root) {
    const positions = new Map(previousPositions);
    const adjacency = new Map(nodes.map(node => [node.id, new Set()]));
    for (const edge of edges) { adjacency.get(edge.from)?.add(edge.to); adjacency.get(edge.to)?.add(edge.from); }
    const collides = candidate => { const a = nodeBounds(candidate); return [...positions.values()].some(p => { const b = nodeBounds(p); return a.left < b.right && a.right > b.left && a.top < b.bottom && a.bottom > b.top; }); };
    if (root && !positions.has(root) && !collides({ x: 450, y: 310 })) positions.set(root, { x: 450, y: 310, column: 0, row: 0 });
    const ordered = [...nodes].sort((a, b) => a.id === root ? -1 : b.id === root ? 1 : (adjacency.get(b.id)?.size || 0) - (adjacency.get(a.id)?.size || 0) || a.name.localeCompare(b.name, 'fr') || a.id.localeCompare(b.id));
    for (const node of ordered) {
      if (positions.has(node.id)) continue;
      const neighborIds = [...(adjacency.get(node.id) || [])].filter(id => positions.has(id));
      const neighbors = neighborIds.map(id => positions.get(id));
      const anchor = neighbors.length ? { x:neighbors.reduce((sum,p)=>sum+p.x,0)/neighbors.length, y:neighbors.reduce((sum,p)=>sum+p.y,0)/neighbors.length } : positions.get(root) || {x:450,y:310};
      const radius = Math.ceil(Math.sqrt(positions.size + nodes.length)) + 3;
      const candidates = [];
      for (let column=-radius;column<=radius;column++) for(let row=-radius;row<=radius;row++) {
        const x=Math.round(anchor.x+column*200),y=Math.round(anchor.y+row*168);
        candidates.push({x,y,column:(x-450)/200,row:(y-310)/168});
      }
      const placedEdges = edges.filter(e=>positions.has(e.from)&&positions.has(e.to));
      let best = null; let bestScore = Infinity;
      for (const candidate of candidates) {
        if (collides(candidate)) continue;
        let score = ((candidate.x-anchor.x)**2+(candidate.y-anchor.y)**2)/40000;
        for (const [i,neighbor] of neighbors.entries()) {
          for(const [id,p] of positions) if(id!==neighborIds[i] && segmentHitsBox(candidate,neighbor,nodeBounds(p))) score+=18;
          for(const edge of placedEdges) if(edge.from!==neighborIds[i]&&edge.to!==neighborIds[i]&&segmentsCross(candidate,neighbor,positions.get(edge.from),positions.get(edge.to))) score+=6;
        }
        if (score < bestScore) { best = candidate; bestScore = score; }
      }
      if (best) positions.set(node.id, best);
    }
    return positions;
  }
  function routeConnection(from, to, slot, obstacles, direction = 1) {
    if (from.x===to.x && from.y===to.y) return {d:`M${from.x-20},${from.y-15} C${from.x-85},${from.y-110-slot*24} ${from.x+85},${from.y-110-slot*24} ${from.x+20},${from.y-15}`,label:{x:from.x,y:from.y-88-slot*24},score:0};
    const dx=to.x-from.x,dy=to.y-from.y,distance=Math.hypot(dx,dy);
    let best=null;
    for(const bend of [0,96,-96,192,-192,320,-320,480,-480,720,-720]) {
      const curve=(slot*48+bend)*direction,control={x:(from.x+to.x)/2-dy/distance*curve,y:(from.y+to.y)/2+dx/distance*curve};
      const point=t=>({x:(1-t)**2*from.x+2*(1-t)*t*control.x+t*t*to.x,y:(1-t)**2*from.y+2*(1-t)*t*control.y+t*t*to.y});
      let score=Math.abs(bend)*.02;
      const samples=Array.from({length:25},(_,i)=>point(i/24));
      for(const obstacle of obstacles) {
        let hitsNode=false,hitsLabel=false;
        for(let i=1;i<samples.length;i++) {
          hitsNode ||= segmentHitsBox(samples[i-1],samples[i],{left:obstacle.x-30,right:obstacle.x+30,top:obstacle.y-30,bottom:obstacle.y+30});
          hitsLabel ||= segmentHitsBox(samples[i-1],samples[i],{left:obstacle.x-88,right:obstacle.x+88,top:obstacle.y+32,bottom:obstacle.y+90});
        }
        score += hitsNode?40:hitsLabel?8:0;
      }
      if(!best || score<best.score) {
        const startLength=Math.hypot(control.x-from.x,control.y-from.y)||1,endLength=Math.hypot(to.x-control.x,to.y-control.y)||1;
        const start={x:from.x+(control.x-from.x)/startLength*28,y:from.y+(control.y-from.y)/startLength*28},end={x:to.x-(to.x-control.x)/endLength*28,y:to.y-(to.y-control.y)/endLength*28};
        best={d:`M${start.x},${start.y} Q${control.x},${control.y} ${end.x},${end.y}`,label:point(.5),score};
      }
      if(score===0) break;
    }
    return best;
  }
  function layoutBounds(nodes, positions) {
    const bounds = nodes.map(node => positions.get(node.id)).filter(Boolean).map(nodeBounds);
    if (!bounds.length) return { left: 360, right: 540, top: 280, bottom: 380 };
    return { left: Math.min(...bounds.map(b => b.left)), right: Math.max(...bounds.map(b => b.right)), top: Math.min(...bounds.map(b => b.top)), bottom: Math.max(...bounds.map(b => b.bottom)) };
  }
  function wrapLabel(name, measure, maxWidth = 168, maxLines = 2) {
    const chars = Array.from(name); const lines = []; let index = 0;
    while (index < chars.length && lines.length < maxLines) {
      let line = ''; let lastSpace = -1; const start = index;
      while (index < chars.length && measure(line + chars[index]) <= maxWidth) { line += chars[index++]; if (/\s/u.test(line.at(-1))) lastSpace = index; }
      if (index === start) { line = chars[index++]; }
      if (index < chars.length && lastSpace > start && lines.length < maxLines - 1) { index = lastSpace; line = chars.slice(start, index).join('').trim(); }
      if (index < chars.length && lines.length === maxLines - 1) { while (line && measure(line + '…') > maxWidth) line = Array.from(line).slice(0, -1).join(''); line = line.trimEnd() + '…'; }
      lines.push(line.trim());
    }
    return lines.length ? lines : ['?'];
  }
  function zoomCamera(camera, factor, point, origin) {
    const zoom=Math.max(.12,Math.min(8,camera.zoom*factor)),ratio=zoom/camera.zoom;
    return {zoom,panX:point.x-origin.x-(point.x-origin.x-camera.panX)*ratio,panY:point.y-origin.y-(point.y-origin.y-camera.panY)*ratio};
  }
  return {segmentHitsBox,segmentsCross,layoutGraph,routeConnection,nodeBounds,layoutBounds,wrapLabel,zoomCamera};
});
