'use strict';
((root, factory) => {
  if (typeof module !== 'undefined' && module.exports) module.exports = factory();
  else root.PersonalGraphAPI = factory();
})(globalThis, () => {
  function createClient({ fetch, expired, timeout }) {
  async function read(path, parameters = {}, signal) {
    const query = new URLSearchParams(); for (const [key, value] of Object.entries(parameters)) if (value !== '' && value != null) query.set(key, value);
    const response = await fetch(`/graph/api/${path}${query.size ? `?${query}` : ''}`, { credentials: 'same-origin', cache: 'no-store', headers: { Accept: 'application/json' }, signal });
    if (response.status === 401) { expired(); throw new Error('Votre session a expiré. Reconnectez-vous pour continuer.'); }
    if (!response.ok && path==='journal' && response.status===400) {
      const failure=await response.json().catch(()=>({}));
      const reasons={INVALID_DATE:'Date invalide : utilisez AAAA, AAAA-MM ou AAAA-MM-JJ avec une date réelle.',INVALID_QUERY:'Vérifiez les filtres et les dates : la fin de période doit suivre son début.',INVALID_CURSOR:'Les résultats ont changé. Utilisez Actualiser pour reprendre la lecture.'};
      throw new Error(reasons[failure.error] || 'Les filtres du journal sont invalides.');
    }
    if (!response.ok && path === 'journal/tags' && response.status === 400) throw new Error('Recherchez un tag de 60 caractères au maximum.');
    if (!response.ok && path==='exploration' && response.status===400) {const failure=await response.json().catch(()=>({}));const reasons={UNKNOWN_PROPERTY:'Une propriété du filtre n’existe pas.',UNKNOWN_TYPE:'Un type de relation du filtre n’existe pas.',INVALID_PROPERTY:'Une valeur ou une comparaison ne correspond pas au type de la propriété.',INVALID_VALUE:'La valeur est invalide. Les comparaisons numériques sont limitées à ±9 007 199 254 740 991.'};throw new Error(reasons[failure.error]||'Le filtre de relations est invalide.');}
    if (response.status === 404) throw Object.assign(new Error('Cette identité n’est plus disponible. Relancez la recherche.'), { missing:true });
    if (!response.ok) throw new Error('Le service est momentanément indisponible. Réessayez.');
    return response.json();
  }
  async function write(route, payload, current = () => true) {
    const response = await fetch(`/graph/api/write/${route}`, { method:'POST', mode:'cors', credentials:'same-origin', cache:'no-store', headers:{'Content-Type':'application/json', Accept:'application/json'}, body:JSON.stringify(payload), signal:timeout() });
    if (!current()) return null;
    let result;
    try { result = await response.json(); }
    catch { if (response.ok) throw new Error('Réponse non confirmée. Réessayez cet enregistrement sans changer son contenu.'); result = {}; }
    if (!current()) return null;
    if (!response.ok) {
      if (response.status === 401) { expired(); return null; }
      if (response.status === 403 && route === 'relation/properties') throw Object.assign(new Error('Cette session ne permet pas de gérer les propriétés du type. Annulez ce formulaire puis reconnectez-vous depuis « Gérer les propriétés du type ».'), {definitive:true,schemaForbidden:true});
      if (response.status === 403 && route === 'profile' && result.error === 'DELETE_FORBIDDEN') throw Object.assign(new Error('Cette session ne permet pas de supprimer une valeur. Rétablissez les champs vidés, ou reconnectez-vous avec le droit de supprimer.'), {definitive:true});
      if (response.status === 403) throw Object.assign(new Error('Cette session ne permet pas l’édition. Reconnectez-vous avec les droits nécessaires.'), {definitive:true, forbidden:true});
      const errors = { DUPLICATE_TRANSCRIPTION:'Cet acte a déjà une transcription. Corrigez la transcription existante.', INVALID_GIFT:'Vérifiez le donateur, le destinataire, les propriétés et les codonateurs du cadeau.', VERSION_CONFLICT:'Cette information a changé depuis l’ouverture du formulaire. Annulez puis rechargez la page avant de corriger.', ENTITY_CONFLICT:'Une identité a changé. Annulez puis rechargez la page.', ENTITY_MERGED:'Cette identité a été fusionnée. Rechargez la fiche et choisissez sa destination.', IDEMPOTENCY_CONFLICT:'Cette tentative ne correspond plus à la précédente. Annulez et préparez une nouvelle modification.', UNKNOWN_PROPERTY:'Une propriété n’existe pas pour ce type de relation. Rechargez la page pour actualiser les champs.', INVALID_PROPERTY:'Une propriété contient une valeur incompatible avec son type ou les choix autorisés. Vérifiez les propriétés de la relation.', INVALID_VALUE:'La valeur ne correspond pas au type attendu pour cet attribut.', INVALID_DATE:'Une date est invalide : utilisez AAAA, AAAA-MM ou AAAA-MM-JJ avec une date réelle.', INVALID_TAG:'Vérifiez les tags. Un souvenir peut avoir jusqu’à 12 tags de 60 caractères chacun.' };
      throw Object.assign(new Error(errors[result.error] || 'Le serveur a refusé la modification. Vérifiez les champs, les périodes et les types autorisés.'), {definitive:(response.status < 500 && response.status !== 429) || response.status === 501, conflict:response.status === 409, missing:response.status === 404});
    }
    return result;
  }
    return { read, write };
  }
  return { createClient };
});
