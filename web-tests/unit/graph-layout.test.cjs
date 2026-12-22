'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { layoutGraph, nodeBounds, layoutBounds, wrapLabel, zoomCamera, segmentsCross, segmentHitsBox } = require('./assets.cjs')('graph-layout.js');

const overlaps = (a, b) => a.left < b.right && a.right > b.left && a.top < b.bottom && a.bottom > b.top;

function star(count) {
  const nodes = Array.from({ length: count }, (_, i) => ({ id: `n${String(i).padStart(3, '0')}`, name: `Identité fictive ${i}` }));
  const edges = nodes.slice(1).map(node => ({ from: nodes[0].id, to: node.id }));
  return { nodes, edges, root: nodes[0].id };
}

test('la racine est placée au centre du canevas', () => {
  const { nodes, edges, root } = star(1);
  assert.deepEqual(layoutGraph(nodes, edges, new Map(), root).get(root), { x: 450, y: 310, column: 0, row: 0 });
});

test('aucune carte ne se chevauche, même avec beaucoup de voisins', () => {
  const { nodes, edges, root } = star(60);
  const positions = layoutGraph(nodes, edges, new Map(), root);
  assert.equal(positions.size, nodes.length);
  const boxes = nodes.map(n => nodeBounds(positions.get(n.id)));
  for (let a = 0; a < boxes.length; a++) for (let b = a + 1; b < boxes.length; b++) {
    assert.equal(overlaps(boxes[a], boxes[b]), false, `${nodes[a].id} / ${nodes[b].id}`);
  }
});

test('les positions déjà placées restent stables quand des voisins arrivent', () => {
  const first = star(5);
  const before = layoutGraph(first.nodes, first.edges, new Map(), first.root);
  const more = star(12);
  const after = layoutGraph(more.nodes, more.edges, before, more.root);
  for (const [id, position] of before) assert.deepEqual(after.get(id), position, id);
});

test('le placement est déterministe', () => {
  const { nodes, edges, root } = star(20);
  const a = layoutGraph(nodes, edges, new Map(), root), b = layoutGraph([...nodes].reverse(), edges, new Map(), root);
  for (const node of nodes) assert.deepEqual(a.get(node.id), b.get(node.id));
});

test('layoutBounds englobe toutes les cartes', () => {
  const { nodes, edges, root } = star(8);
  const positions = layoutGraph(nodes, edges, new Map(), root);
  const bounds = layoutBounds(nodes, positions);
  for (const node of nodes) {
    const box = nodeBounds(positions.get(node.id));
    assert.ok(box.left >= bounds.left && box.right <= bounds.right && box.top >= bounds.top && box.bottom <= bounds.bottom);
  }
});

test('wrapLabel coupe aux espaces et termine par une ellipse', () => {
  const measure = text => Array.from(text).length * 10;
  assert.deepEqual(wrapLabel('Alice', measure), ['Alice']);
  assert.deepEqual(wrapLabel('Bureau équipement', measure, 100), ['Bureau', 'équipement']);
  const lines = wrapLabel('Un nom très long qui ne tiendra jamais sur deux lignes', measure, 100);
  assert.equal(lines.length, 2);
  assert.ok(lines[1].endsWith('…'));
  assert.ok(lines.every(line => measure(line) <= 100));
  assert.deepEqual(wrapLabel('', measure), ['?']);
});

test('zoomCamera garde le point visé fixe et borne le zoom', () => {
  const camera = { zoom: 1, panX: 0, panY: 0 }, point = { x: 300, y: 200 }, origin = { x: 0, y: 0 };
  const zoomed = zoomCamera(camera, 2, point, origin);
  assert.equal(zoomed.zoom, 2);
  // Le point du monde sous le pointeur reste sous le pointeur.
  assert.equal((point.x - zoomed.panX) / zoomed.zoom, (point.x - camera.panX) / camera.zoom);
  assert.equal(zoomCamera(camera, 100, point, origin).zoom, 8);
  assert.equal(zoomCamera(camera, 0.001, point, origin).zoom, 0.12);
});

test('détection des croisements de segments et d’obstacles', () => {
  assert.equal(segmentsCross({ x: 0, y: 0 }, { x: 10, y: 10 }, { x: 0, y: 10 }, { x: 10, y: 0 }), true);
  assert.equal(segmentsCross({ x: 0, y: 0 }, { x: 10, y: 0 }, { x: 0, y: 5 }, { x: 10, y: 5 }), false);
  const box = { left: 40, right: 60, top: -10, bottom: 10 };
  assert.equal(segmentHitsBox({ x: 0, y: 0 }, { x: 100, y: 0 }, box), true);
  assert.equal(segmentHitsBox({ x: 0, y: 50 }, { x: 100, y: 50 }, box), false);
});
