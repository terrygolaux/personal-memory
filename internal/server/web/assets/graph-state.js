'use strict';
((root, factory) => {
  if (typeof module !== 'undefined' && module.exports) module.exports = factory();
  else root.PersonalGraphState = factory();
})(globalThis, () => {
  function createState(familyFilters) {
    const state = { entities: new Map(), profiles: new Map(), expanded: new Set(), root: '', selected: '', searchCursor: '', searchItems: [], searchRequest: 0, selectionRequest: 0, generation: 0, view: 'graph', graphScope: 'auto', zoom: 1, panX: 0, panY: 0, busy: new Set(), schema: [], searchQuery: null, assertionIds: new Set(), memoryIds: new Set(), baseZoom: 1, layoutPositions: new Map(), layoutCenter: { x: 450, y: 320 } };
    const family = { root:'', filters:familyFilters(), expandAll:false, expanded:new Set(), collapsed:new Set(), foldedRelatives:[], openedRelatives:[], people:new Map(), places:new Map(), profiles:new Map(), loading:false, error:'', controller:null, epoch:0, colors:true, cardFields:{}, generations:2, allUnions:false, zoom:1, center:true, firstFrame:true, overview:false };
    const display = { kind:'', relation:'', hiddenKinds:new Set(), hiddenRelations:new Set(), shared:true, edgeProperties:{}, kinds:[], relations:[], direction:'both', properties:[] };
    const searchFlow = { timer:0, controller:null, pending:false, composing:false, error:null, query:null, dates:new Map() };
    const v2 = { visible: new Set(), reveals:new Map(), hidden: new Set(), pins: new Set(), neighborhoods: new Map(), history: [], saved: [], edge: null, restoring: false, manualCamera: false };
    const urlView = { enabled:false, restoring:false, request:0, timer:0, blocked:false, issues:[], last:null, source:'', exact:new Map(), profiles:new Map(), pending:new Map(), ids:new Set(), signature:'', epoch:0 };
    const v3 = { canWrite: false, canDelete: false, canManageSchema: false, open: false, target: null, pending: false, uncertain: false, request: 0 };
    const temporal = { filter:null, request:0, pending:false };
    return { state, family, display, searchFlow, v2, urlView, v3, temporal };
  }

  // Every confirmed write invalidates reads and presentation history together.
  // The policy preserves the current exploration; only its cached data changes.
  function invalidateAfterWrite(store, { kind = 'graph', record } = {}) {
    const { state, family, v2, urlView, searchFlow } = store;
    const deleted = kind === 'memory-deleted';
    const linksChanged = kind === 'memory-links-revised' || deleted;
    const affected = kind === 'memory-created' || linksChanged
      ? [...state.profiles].filter(([id,profile]) => {
        const items = Array.isArray(profile.memories) ? profile.memories : profile.memories?.items;
        return (record.entities || []).some(e => e.id === id) || (linksChanged && (items || []).some(m => m.id === record.id));
      }).map(([id]) => id) : [];
    if (kind === 'memory-revised') {
      for (const cache of [state.profiles, urlView.profiles, family.profiles]) {
        for (const profile of cache.values()) {
          const items = Array.isArray(profile.memories) ? profile.memories : profile.memories?.items;
          for (const memory of items || []) if (memory.id === record.id) {
            Object.assign(memory, { text:record.text, version:record.version, updated_at:record.updated_at, source:record.source, change_source:record.change_source });
            if (record.tags?.length) memory.tags = record.tags;
            else delete memory.tags;
          }
        }
      }
    }
    state.generation++; state.selectionRequest++; state.busy.clear();
    // Memory text/links do not change identity search results. Keep an active
    // query alive: Journal callbacks do not launch a replacement identity search.
    if (kind === 'graph') {
      state.searchRequest++; searchFlow.controller?.abort(); searchFlow.controller = null;
      searchFlow.pending = false; searchFlow.error = null;
    }
    v2.history = []; v2.neighborhoods.clear(); v2.edge = null;
    family.controller?.abort(); family.controller = null; family.epoch++; family.loading = false; family.error = '';
    urlView.epoch++; urlView.pending.clear();
    if (kind !== 'memory-revised') {
      family.profiles.clear(); family.places.clear(); urlView.profiles.clear(); urlView.ids.clear();
    }
    if (kind === 'graph') {
      state.profiles.clear(); state.assertionIds.clear(); state.memoryIds.clear();
    } else if (kind === 'memory-created' || linksChanged) {
      for (const id of affected) state.profiles.delete(id);
      if (deleted) state.memoryIds.delete(record.id);
    }
    return { generation:state.generation, affected };
  }
  return { createState, invalidateAfterWrite };

});
