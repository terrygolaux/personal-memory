'use strict';
((root, factory) => {
  if (typeof module !== 'undefined' && module.exports) {
    const createApplication = factory(require('./graph-layout.js'), require('./family-model.js'), require('./graph-state.js'), require('./graph-api.js'), require('./graph-editor.js'), require('./family-view.js'));
    module.exports = { createApplication, ...createApplication() };
  } else {
    const createApplication = factory(root.PersonalGraphLayout, root.PersonalFamilyModel, root.PersonalGraphState, root.PersonalGraphAPI, root.PersonalGraphEditor, root.PersonalFamilyView);
    createApplication().boot();
  }
})(globalThis, (layout, familyModelAPI, stateAPI, network, editorAPI, familyViewAPI) => {
  const { segmentHitsBox, segmentsCross, layoutGraph, routeConnection, nodeBounds, layoutBounds, wrapLabel, zoomCamera } = layout;
  const { familyTypes, familyLabels, familyFilters, familyFilterLabel, familyModel, familyBiography, familyCardWidth, familySiblingOffset, familyParentStrokes, familyUnionStrokes, familyDrawnEdges } = familyModelAPI;
  return function createApplication(effects = {}) {
  const store = stateAPI.createState(familyFilters);
  const { state, family, display, searchFlow, v2, urlView, v3, temporal } = store;
  const client = network.createClient({ fetch:(...args) => fetch(...args), expired:() => showLogin(), timeout:() => AbortSignal.timeout(15000) });
  const api = client.read;

  const $ = id => document.getElementById(id);
  const LIMIT = { nodes: 80, edges: 160, entities: 500, items: 1000, search: 200 };
  const CATEGORY_NODE_LIMIT = 24;
  let defaultShared = true;
  const EDGE_PROPERTY_STORAGE = 'personal-memory.graph.edge-properties.v1';
  const kinds = { person: 'Personne', place: 'Lieu', project: 'Projet', device: 'Appareil', organization: 'Organisation', equipment_group: 'Groupe d’équipements', event: 'Événement', activity: 'Activité', anecdote: 'Anecdote', animal: 'Animal', class: 'Classe', equipment: 'Équipement', foyer: 'Foyer', homelab: 'Laboratoire personnel', technology: 'Technologie', voyage: 'Voyage', workout: 'Entraînement', vehicle:'Véhicule', video_game:'Jeu vidéo', game_playthrough:'Partie de jeu vidéo', subscription:'Abonnement', diploma:'Diplôme', certification:'Certification', sport_session:'Session sportive', social_group:'Groupe social' };
  const relationLabels = { A_VEHICULE:'A pour véhicule', A_JOUE_AU_JEU:'A joué à', A_POUR_JEU_FAVORI:'A pour jeu favori', A_RECOMMANDE_JEU:'A recommandé', CREE_CONTENU_SUR_JEU:'Crée du contenu sur', LIVES_IN:'Habite à', LIVED_IN:'A habité à', PARENT_OF:'Parent de', MARRIED_TO:'Marié·e à', WORKS_FOR:'Travaille pour', WORKS_AT:'Travaille chez', WORKED_AT:'A travaillé chez', WORKS_ON:'Travaille sur', MEMBER_OF:'Membre de', OWNS:'Possède', POSSEDE:'Possède', LOCATED_IN:'Se trouve à', PART_OF:'Fait partie de', KNOWS:'Connaît', SIBLING_OF:'Frère ou sœur de', STUDIED_AT:'A étudié à', SCHOOLED_AT:'A étudié à', SCOLARISE_DANS:'Scolarisé·e à', FREQUENTE_CLUB_SPORTIF:'Fréquente le club', MEMBRE_DU_FOYER:'Membre du foyer', A_PARTICIPE_AU_VOYAGE:'A participé au voyage', A_RENCONTRE:'A rencontré', A_COOPTE:'A coopté', CONTIENT_EQUIPEMENT:'Contient l’équipement', RESIDE_A:'Réside à', EMIS_PAR:'Émis par', ABONNEMENT_FOURNI_PAR:'Fourni par', ABONNEMENT_PARRAINE_PAR:'Parrainé par', ACCUEILLE_EVENEMENT:'A accueilli', AIME_PLAT:'Aime le plat', AMI_D_ENFANCE:'Ami·e d’enfance de', APPAREIL_ASSOCIE_A_LOGEMENT:'Associé au logement', ATSEM_DE:'ATSEM de', A_ACCEPTE_PROPOSITION_EMPLOI:'A accepté la proposition', A_AIDE_A_OBTENIR_STAGE:'A aidé à obtenir un stage', A_CONCLU_PACS_AVEC:'A conclu un PACS avec', A_ETE_ABSENT_EVENEMENT:'Absence à l’événement', A_ETE_GARDEE_PAR:'A été gardé·e par', A_EU_LIEU_A:'A eu lieu à', A_OBTENU_TITRE:'A obtenu', A_OUVERT_COMPTE_FINANCIER:'A ouvert le compte', A_POUR_ANIMAL_DE_COMPAGNIE:'A pour animal de compagnie', A_POUR_OBJET_RENOVATION_DE:'Rénove', A_PRIS_CADEAU_POUR:'A pris un cadeau pour', A_REALISE_CROSSFIT:'A réalisé', A_REALISE_PERFORMANCE_A:'A réalisé une performance à', A_REALISE_RESULTAT_CROSSFIT:'A obtenu le résultat', A_RECU_PROPOSITION_EMPLOI:'A reçu la proposition', A_RESIDE_A:'A résidé à', A_SUIVI_FORMATION:'A suivi la formation', A_SUIVI_RECRUTEMENT_AVEC:'A suivi un recrutement avec', CLASSE_DANS_ETABLISSEMENT:'Classe de l’établissement', COMPREND:'Comprend', COMPTE_FINANCIER_AUPRES_DE:'Ouvert auprès de', CONTIENT:'Contient', CONTRIBUE_AU_CADEAU:'Contribue au cadeau', CORRESPOND_A_IDEE_CADEAU:'Correspond à l’idée cadeau', DESTINATION_DU_VOYAGE:'A pour destination', DETIENT_ABONNEMENT:'Détient l’abonnement', DIPLOME_PREPARE_A:'Préparé à', EFFECTUE_STAGE_CHEZ:'Stage chez', ENSEIGNE_DANS:'Enseigne dans', EPARGNE_DESTINEE_A:'Épargne destinée à', EST_AMI_AVEC:'Ami·e avec', EST_DECEDE_DANS_COMMUNE:'Décédé·e à', EST_DIVISION_DE:'Division de', EST_DIVORCE_DE:'Divorcé·e de', EST_FILIALE_DE:'Filiale de', EST_FRERE_OU_SOEUR_DE:'Frère ou sœur de', EST_MARIE_AVEC:'Marié·e avec', EST_MARQUE_DE:'Marque de', EST_NE_DANS_COMMUNE:'Né·e à', EST_NE_DANS_ETABLISSEMENT:'Né·e dans l’établissement', EST_PARENT_DE:'Parent de', EST_PRESTATAIRE_DE:'Prestataire de', EST_SITUE_DANS:'Situé dans', EST_SPECIALISATION_DE:'Spécialisation de', EST_UNE_IDEE_CADEAU_POUR:'Idée cadeau pour', ETAPE_ASSOCIEE_SESSION:'Associée à la session', ETAPE_PREVUE_A_LIEU:'Prévue à', EXERCE_ROLE:'Exerce le rôle', FORMATION_DISPENSEE_PAR:'Dispensée par', FOURNIT_PRESTATION_A:'Fournit une prestation à', FREQUENTE_ETABLISSEMENT:'A fréquenté l’établissement', HOMELAB_REGROUPE_PROJET:'Regroupe le projet', INTERLOCUTEUR_CLIENT_DE:'Interlocuteur client de', JOUE_UNE_PARTIE:'Joue la partie', LIE_A_PROJET:'Lié au projet', LOUE:'Loue', MAITRE_DE_STAGE_DE:'Maître de stage de', MARRAINE_DE:'Marraine de', MEMBRE_DE:'Membre de', ORGANISE:'Organise', PARRAIN_DE:'Parrain de', PARTICIPE_A:'A participé à', PARTIE_DU_JEU:'Partie du jeu', PARTIE_SUR_APPAREIL:'Jouée sur', PORTE_PROJET_PROFESSIONNEL:'Porte le projet', PRATIQUE_ACTIVITE:'Pratique', PREND_EN_CHARGE_VOYAGE:'Prend en charge le voyage', PRESTATAIRE_ASSOCIE_AU_VOYAGE:'Prestataire du voyage', PREVOIT_DEPLACEMENT:'Prévoit le voyage', PROPOSE_ACTIVITE_SPORTIVE:'Propose l’activité', PROPRIETAIRE_DE:'Propriétaire de', RESULTAT_CROSSFIT_PORTE_SUR:'Porte sur', SOUS_TRAITANT_DE:'Sous-traitant de', SUIT_CHAINE_YOUTUBE:'Suit la chaîne', TEMOIN_DE_MARIAGE_DE:'Témoin de mariage de', TRAVAILLE_SUR_PROJET:'Travaille sur le projet', UTILISE:'Utilise', VOYAGE_VISITE_ORGANISATION:'Visite l’organisation' };
  const relationLabel = type => {
    if (type === 'EST_DOCUMENTE_PAR_ACTE') return 'Documenté par';
    if (type === 'CONNAIT') return 'Connaît';
    if (type === 'OCCUPE_POSTE') return 'Occupe un poste';
    if (Object.hasOwn(relationLabels, type)) return relationLabels[type];
    if (!/^[A-Z][A-Z0-9_]*$/.test(type)) return type;
    const words = type.replaceAll('_', ' ').toLocaleLowerCase('fr');
    return words[0].toLocaleUpperCase('fr') + words.slice(1);
  };
  const attributeLabels = {
    animal_birth_date: 'Date de naissance',
    animal_birth_period: 'Mois de naissance',
    animal_birth_period_approximate: 'Mois de naissance approximatif',
    animal_breed: 'Race',
    animal_coat_description: 'Pelage',
    animal_deceased: 'Décédé',
    animal_sex: 'Sexe',
    animal_species: 'Espèce',
    birth_date: 'Date de naissance',
    birth_location_detail: 'Précision sur le lieu de naissance',
    birth_time_local: 'Heure de naissance',
    birth_year_estimate: 'Année de naissance estimée',
    certification_evidence_context: 'Précisions sur la preuve',
    certification_exam_code: 'Code de l’examen',
    certification_expiration_date: 'Date d’expiration',
    certification_issued_date: 'Date de délivrance',
    certification_personal_note_date: 'Date de la note personnelle',
    certification_score_percent: 'Score (%)',
    certification_source_documents: 'Documents sources',
    certification_success_date: 'Date de réussite',
    death_date: 'Date de décès',
    death_time_local: 'Heure du décès',
    civil_record_kind: 'Type d’acte',
    civil_record_reference: 'Référence de l’acte',
    civil_record_scan_url: 'Lien vers le scan',
    civil_record_transcription: 'Transcription intégrale',
    device_capacity_litres: 'Capacité (L)',
    device_color: 'Couleur',
    device_cpu_cores: 'Cœurs du processeur',
    device_evidence_context: 'Précisions sur la preuve',
    device_gpu_cores: 'Cœurs graphiques',
    device_manual_path: 'Emplacement de la notice',
    device_model_reference: 'Référence du modèle',
    device_processor_model: 'Processeur',
    device_purchase_date: 'Date d’achat',
    device_purchase_price_eur: 'Prix d’achat (€)',
    device_ram_gb: 'Mémoire vive (Go)',
    device_screen_size_inches: 'Taille de l’écran (pouces)',
    device_storage_gb: 'Capacité de stockage (Go)',
    device_storage_type: 'Type de stockage',
    diploma_academic_period: 'Année scolaire ou universitaire',
    diploma_attestation_date: 'Date de l’attestation de réussite',
    diploma_evidence_context: 'Précisions sur la preuve',
    diploma_focus: 'Filière ou spécialisation',
    diploma_issuance_date: 'Date de délivrance',
    diploma_jury_minutes_date: 'Date du procès-verbal du jury',
    diploma_mention: 'Mention',
    diploma_obtained_year: 'Année d’obtention',
    diploma_source_documents: 'Documents sources',
    document_source_references: 'Références des documents sources',
    driving_licence_period: 'Période d’obtention du permis',
    employment_probation_confirmed_date: 'Date de fin de période d’essai',
    employment_status: 'Situation professionnelle',
    event_category: 'Catégorie',
    event_contacts: 'Contacts',
    event_date: 'Date de l’événement',
    event_description: 'Description',
    event_followup_url: 'Lien de suivi',
    event_step_listed_price_eur: 'Tarif affiché (€)',
    event_step_listed_price_max_eur: 'Tarif affiché maximal (€)',
    event_step_listed_price_min_eur: 'Tarif affiché minimal (€)',
    event_step_order: 'Rang dans le programme',
    event_step_programme_note: 'Note du programme',
    event_step_start_time_local: 'Heure prévue',
    event_website_url: 'Site web',
    ffn_swimmer_id: 'Identifiant de nageur FFN',
    ffn_swimmer_profile_url: 'Fiche de nageur FFN',
    financial_account_open_date: 'Date d’ouverture',
    formation_duration_hours: 'Durée de la formation (h)',
    formation_modality: 'Modalité',
    game_playthrough_context: 'Précisions sur la partie',
    game_playthrough_difficulty: 'Difficulté',
    game_playthrough_goal: 'Objectif',
    game_playthrough_status: 'Statut de la partie',
    game_playthrough_version: 'Plateforme ou édition',
    gift_idea_category: 'Catégorie',
    gift_idea_description: 'Description',
    gift_idea_origin: 'Origine de l’idée',
    gift_idea_price_eur: 'Prix indicatif (€)',
    gift_idea_status: 'État de l’idée',
    gift_idea_url: 'Lien du produit',
    gift_total_paid_eur: 'Total payé (€)',
    homelab_description: 'Description',
    manual_url: 'Notice',
    nickname: 'Surnom',
    offer_estimated_annual_package_eur: 'Package annuel estimé (€)',
    offer_evidence_context: 'Précisions sur la preuve',
    offer_guaranteed_annual_gross_eur: 'Salaire brut annuel garanti (€)',
    offer_proposed_start_date: 'Date d’entrée proposée',
    offer_received_date: 'Date de réception',
    offer_role: 'Poste proposé',
    offer_signature_confirmation_date: 'Date de confirmation de signature',
    offer_variable_target_annual_gross_eur: 'Variable annuel brut cible (€)',
    organization_description: 'Description',
    place_address: 'Adresse',
    place_description: 'Description',
    place_type: 'Type de lieu',
    place_website_url: 'Site web',
    prestation_montant_total_eur: 'Montant total de la prestation (€)',
    project_description: 'Description du projet',
    project_status: 'État du projet',
    project_url: 'Site du projet',
    project_work_sources: 'Sources des travaux',
    project_work_summary: 'Travaux et réalisations',
    session_format: 'Format de la session',
    session_source_documents: 'Documents sources',
    session_started_at: 'Début de la session',
    session_team_label: 'Équipe',
    sex: 'Sexe',
    sport_best_lap_seconds: 'Meilleur tour (s)',
    sport_classified_count: 'Nombre de classés',
    sport_kart_number: 'Numéro de kart',
    sport_lap_count: 'Nombre de tours',
    sport_ranking: 'Classement',
    subscription_billing_period: 'Périodicité de facturation',
    subscription_download_mbps: 'Débit descendant (Mb/s)',
    subscription_duration_months: 'Durée (mois)',
    subscription_price_eur: 'Prix (€)',
    subscription_service_type: 'Type de service',
    subscription_start_date: 'Date de souscription',
    subscription_upload_mbps: 'Débit montant (Mb/s)',
    swim_performance_seconds: 'Temps réalisé (s)',
    swim_race_distance_m: 'Distance de l’épreuve (m)',
    swim_race_pool_length_m: 'Longueur du bassin (m)',
    swim_race_stroke: 'Type de nage',
    vehicle_delivery_date: 'Date de livraison',
    vehicle_delivery_dealership: 'Concession de livraison',
    vehicle_financing_provider: 'Organisme de financement',
    vehicle_financing_type: 'Type de financement',
    vehicle_first_registration_date: 'Date de première immatriculation',
    vehicle_fiscal_power_cv: 'Puissance fiscale (CV)',
    vehicle_fuel: 'Énergie du véhicule',
    vehicle_history_summary: 'Historique du véhicule',
    vehicle_inspection_summary: 'Contrôle technique',
    vehicle_insurance_summary: 'Assurance',
    vehicle_model_year: 'Année du modèle',
    vehicle_registration: 'Immatriculation',
    vehicle_service_summary: 'Entretien',
    vehicle_version: 'Version',
    vehicle_vin: 'Numéro d’identification (VIN)',
    voyage_end_date: 'Date de fin du voyage',
    voyage_occasion: 'Motif du voyage',
    voyage_period: 'Période du voyage',
    voyage_start_date: 'Date de début du voyage',
    workout_category: 'Catégorie',
    workout_description: 'Description',
    workout_format: 'Format',
  };
  // Valeurs codées dans le graphe et proposées comme choix dans le formulaire d’attribut.
  const attributeChoices = {
    animal_sex: { femelle:'Femelle', 'mâle':'Mâle' },
    sex: { female:'Féminin', male:'Masculin' },
  };
  function attributeLabel(type) {
    if (Object.hasOwn(attributeLabels, type)) return attributeLabels[type];
    return type.replace(/_+/g, ' ').replace(/^./u, letter => letter.toLocaleUpperCase('fr'));
  }
  const assertionPresentations = {
    POSSEDE: {
      properties: [
        { name: 'statut', label: 'Situation', values: { en_cours: 'Possession en cours', terminee: 'Possession terminée', inconnue: 'Situation inconnue' } },
      ],
    },
    A_PRIS_CADEAU_POUR: {
      properties: [
        { name:'cadeau', label:'Cadeau' },
        { name:'statut', label:'Statut', values:{ idea:'Idée', ordered:'Commandé', received:'Reçu', wrapped:'Emballé', gifted:'Offert', delegated:'Géré par un autre' } },
        { name:'occasion', label:'Occasion' },
        { name:'annee', label:'Année', format:String },
        { name:'prix_eur', label:'Prix indicatif', format:value => new Intl.NumberFormat('fr-FR', { style:'currency', currency:'EUR' }).format(value) },
        { name:'details', label:'Détails', multiline:true },
        { name:'url', label:'Lien du produit' },
      ],
    },
    OCCUPE_POSTE: {
      context: { label: 'Poste', kind: 'professional_role' },
      properties: [
        { name: 'validity_status', label: 'Situation', values: { ongoing: 'En poste', former: 'Ancien poste', unknown: 'Situation inconnue' } },
        { name: 'contract_type', label: 'Contrat' },
        { name: 'workload_pct', label: 'Temps de travail', format: value => typeof value === 'number' ? `${new Intl.NumberFormat('fr-FR', { maximumFractionDigits: 20 }).format(value)} %` : String(value) },
      ],
    },
  };
  function assertionPresentation(assertion) { return assertion.kind === 'relation' ? assertionPresentations[assertion.type] : null; }
  function propertyPresentation(type, name, kind = 'relation') {
    const definition = state.schema.find(t => t.category === kind && t.name === type)?.properties?.[name];
    const known = kind === 'relation' ? assertionPresentations[type]?.properties?.find(p => p.name === name) : null;
    return { ...definition, ...known, label:definition?.label || known?.label || name.replace(/_/g, ' ').replace(/^./u, letter => letter.toLocaleUpperCase('fr-FR')) };
  }
  function formatProperty(type, name, value, kind = 'relation') {
    const property = propertyPresentation(type, name, kind);
    return property.values?.[value] ?? (property.format ? property.format(value) : typeof value === 'boolean' ? (value ? 'Oui' : 'Non') : typeof value === 'number' ? new Intl.NumberFormat('fr-FR', { maximumFractionDigits:20 }).format(value) : String(value));
  }
  function validEdgeProperties(choices) {
    return !!choices && typeof choices === 'object' && !Array.isArray(choices) && Object.keys(choices).length <= 1000 && Object.entries(choices).every(([type, names]) => type.length > 0 && type.length <= 160 && Array.isArray(names) && new Set(names).size === names.length && names.every(name => typeof name === 'string' && /^[a-z][a-z0-9_]{0,63}$/.test(name)));
  }
  function storeEdgeProperties() {
    try { localStorage.setItem(EDGE_PROPERTY_STORAGE, JSON.stringify(display.edgeProperties)); }
    catch { notify('Le navigateur refuse la mémorisation des propriétés. Vos choix restent disponibles pour cette session.'); }
  }
  function readEdgeProperties() {
    try { const choices = JSON.parse(localStorage.getItem(EDGE_PROPERTY_STORAGE) || '{}'); if (validEdgeProperties(choices)) display.edgeProperties = choices; } catch { /* Storage may be unavailable. */ }
  }
  function edgePropertyNames(type) { return Object.hasOwn(display.edgeProperties, type) ? display.edgeProperties[type] : []; }
  function copyEdgeProperties(choices) { return Object.fromEntries(Object.entries(choices).map(([type,names]) => [type,[...names]])); }
  function edgePropertyDetails(edge, names = edgePropertyNames(edge.label)) {
    if (edge.shared) return [];
    const assertions = edge.assertions?.length ? edge.assertions : edge.assertion ? [edge.assertion] : [];
    return names.flatMap(name => {
      const values = assertions.map(a => a.properties?.[name]);
      if (values.every(value => value == null || value === '')) return [];
      // Missing values do not establish a common value, nor does formatted text.
      const common = values.every(value => value === values[0]);
      return [{ name, label:propertyPresentation(edge.label, name).label, value:common ? formatProperty(edge.label, name, values[0]) : 'Valeurs multiples' }];
    });
  }
  function relationContextLabel(assertion) {
    const context = assertionPresentation(assertion)?.context, entity = state.entities.get(assertion.context_id);
    return context && (!entity || entity.kind === context.kind) ? context.label : 'Contexte';
  }
  function appendAssertionDetails(container, assertion) {
    if (assertion.context_id) { const context = text('p', `${relationContextLabel(assertion)} : `, 'assertion-detail'); context.append(entityLink(assertion.context_id)); container.append(context); }
    const names = [...new Set([...(assertionPresentation(assertion)?.properties || []).map(p => p.name), ...Object.keys(assertion.properties || {}).sort()])];
    for (const name of names) {
      const value = assertion.properties?.[name], property = propertyPresentation(assertion.type, name, assertion.kind);
      if (value == null || value === '') continue;
      const formatted = formatProperty(assertion.type, name, value, assertion.kind);
      const line = text('p', `${property.label} : `, 'assertion-detail'); line.append(text('strong', formatted)); container.append(line);
    }
  }
  const recordKinds = { event: 'Événement', fact: 'Fait', decision: 'Décision' };
  let noticeTimer;
  let noticeState = null;
  let historyView = null;
  let detailReturn = null;
  const text = (tag, value, className) => { const element = document.createElement(tag); element.textContent = value; if (className) element.className = className; return element; };
  function volumeIndicator(count, maximum) {
    const bar = text('span', '', 'relative-volume');
    bar.setAttribute('aria-hidden', 'true');
    bar.style.setProperty('--volume-width', `${100 * count / maximum}%`);
    return bar;
  }
  kinds.professional_role = 'Rôle professionnel';
  kinds.civil_record = 'Acte d’état civil';
  const kindLabel = kind => Object.hasOwn(kinds, kind) ? kinds[kind] : kind || 'Identité';
  const initial = name => [...(name || '?')][0].toLocaleUpperCase('fr');
  const append = (parent, ...children) => { for (const child of children) if (child) parent.append(child); return parent; };
  function button(label, action, className = 'secondary') { const b = text('button', label, className); b.type = 'button'; b.addEventListener('click', action); return b; }
  const notify = effects.notify || function notify(message, persistent = false) {
    clearTimeout(noticeTimer);
    const options = typeof persistent === 'object' && persistent !== null ? persistent : { persistent };
    const tone = ['info','success','warning','error'].includes(options.tone) ? options.tone : 'info';
    const el = $('notice');
    const symbol = text('span', ({info:'i',success:'✓',warning:'!',error:'×'})[tone], 'notice-symbol');
    symbol.setAttribute('aria-hidden','true');
    const close = button('×', () => { clearTimeout(noticeTimer); noticeState = null; el.hidden = true; }, 'notice-close');
    close.setAttribute('aria-label','Fermer le message');
    el.replaceChildren(text('span',message,'notice-message'),symbol,close);
    el.setAttribute('data-tone',tone);
    el.setAttribute('role',tone === 'error' ? 'alert' : 'status');
    el.setAttribute('aria-live',tone === 'error' ? 'assertive' : 'polite');
    el.hidden = false;
    noticeState = { persistent:!!options.persistent, remaining:Math.min(14000,Math.max(tone === 'success' ? 4500 : 8000,String(message).length * 45)), started:null };
    const pause = () => {
      if (!noticeState || noticeState.persistent || noticeState.started === null) return;
      clearTimeout(noticeTimer);
      noticeState.remaining = Math.max(0,noticeState.remaining - (Date.now() - noticeState.started));
      noticeState.started = null;
    };
    const resume = () => {
      if (!noticeState || noticeState.persistent || noticeState.started !== null || el.matches?.(':hover, :focus-within')) return;
      noticeState.started = Date.now();
      noticeTimer = setTimeout(() => { el.hidden = true; noticeState = null; },noticeState.remaining);
    };
    el.onpointerenter = pause;
    el.onpointerleave = resume;
    close.addEventListener('focus',pause);
    // Focus styles settle after the event; resume in the next task.
    close.addEventListener('blur',() => setTimeout(resume,0));
    resume();
  }
  function showLogin() {
    document.title = 'Personal Memory';
    clearTimeout(noticeTimer); noticeState=null; $('notice').hidden=true; $('notice').replaceChildren();
    globalThis.PersonalJournal?.reset();
    globalThis.PersonalGifts?.reset();
    globalThis.PersonalHome?.hide();
    globalThis.PersonalQuality?.reset();
    dismissEditorDialog();
    lastJournalURL = '';
    workspaceURL = '';
    resetURLReading();
    resetFamily(); $('family-canvas')?.replaceChildren(); $('family-status')?.replaceChildren();
    historyView = null; detailReturn = null; restoreDisplay({shared:true});
    for (const id of ['display-kinds','display-relations','display-edge-properties']) { const list = $(id); list.replaceChildren(); if (list.dataset) delete list.dataset.signature; }
    $('filters').hidden = true; $('toggle-filters').setAttribute('aria-expanded','false');
    clearTimeout(searchFlow.timer); searchFlow.timer = 0; searchFlow.controller?.abort(); searchFlow.controller = null; searchFlow.pending = false; searchFlow.error = null; searchFlow.composing = false; searchFlow.query = null; searchFlow.dates.clear(); state.searchQuery = null;
    setTemporal(null);
    state.selectionRequest++; state.searchRequest++; state.generation++; v3.canWrite = false; v3.canManageSchema = false; v3.open = false; v3.target = null; v3.pending = false; v3.uncertain = false; v3.request++;
    state.entities.clear(); state.profiles.clear(); state.expanded.clear(); state.assertionIds.clear(); state.memoryIds.clear(); state.layoutPositions.clear(); state.root = ''; state.selected = ''; state.searchItems = []; v2.visible.clear(); v2.reveals.clear(); v2.hidden.clear(); v2.pins.clear(); v2.neighborhoods.clear(); v2.history = []; v2.edge = null; $('saved-views').replaceChildren(); drawnData = null; cancelNodeDrag = null; routeCache.clear(); routeVersion='';
    $('workspace').hidden = true; $('logout-form').hidden = true; $('loading').hidden = true; $('login').hidden = false;
    $('results').replaceChildren(); $('graph-world').replaceChildren(); $('graph-list').replaceChildren(); $('detail').replaceChildren(); $('graph-tooltip')?.remove();
    for (const id of ['graph-category-root','graph-category-title','graph-category-list']) $(id).replaceChildren();
    $('graph-category-list').removeAttribute?.('data-signature');
  }
  function setOptions(select, entries, label) {
    const previous = select.value; select.replaceChildren(new Option(label, ''));
    for (const [value, title] of entries) select.add(new Option(title, value));
    select.value = [...select.options].some(o => o.value === previous) ? previous : '';
  }
  const updateTypeOptions = effects.updateTypeOptions || function updateTypeOptions() {
    const values = new Set(state.schema.filter(t => t.category === 'entity').map(t => t.name));
    for (const e of state.entities.values()) values.add(e.kind);
    for (const e of state.searchItems) values.add(e.kind);
    const types = [...values].filter(Boolean).sort((a, b) => kindLabel(a).localeCompare(kindLabel(b), 'fr')).map(k => [k, kindLabel(k)]);
    setOptions($('search-kind'), types, 'Tous les types');
  }
  async function schema() {
    let cursor = ''; let pages = 0;
    do { const page = await api('schema', { cursor, limit: 50 }); state.schema.push(...(page.items || [])); cursor = page.next_cursor || ''; pages++; } while (cursor && pages < 10);
    updateTypeOptions();
    if (state.root && !$('filters').hidden) renderDisplay();
  }
  const foldSearchText = value => value.normalize('NFD').replace(/\p{Mn}/gu, '').toLowerCase();
  function highlightSearchText(element, label, terms) {
    if (!terms.length) {
      element.append(label);
      return element;
    }
    let end = 0;
    for (const match of label.matchAll(/[\p{L}\p{N}\p{Mn}]+/gu)) {
      const word = foldSearchText(match[0]);
      const prefix = terms.find(term => word.startsWith(term));
      const term = prefix || (terms.length === 1 && [...terms[0]].length >= 3 ? terms[0] : '');
      const start = term ? word.indexOf(term) : -1;
      if (start < 0) continue;
      const letters = [...match[0].matchAll(/[\p{L}\p{N}]\p{Mn}*/gu)];
      const first = letters[[...word.slice(0, start)].length];
      const last = letters[[...word.slice(0, start + term.length)].length - 1];
      if (!first || !last) continue;
      const from = match.index + first.index, to = match.index + last.index + last[0].length;
      element.append(label.slice(end, from), text('mark', label.slice(from, to)));
      end = to;
    }
    element.append(label.slice(end));
    return element;
  }
  function searchResult(entity, terms) {
    const b = button('', () => selectEntity(entity.id, { reset: true, entity }), 'result'); b.setAttribute('aria-current', String(state.selected === entity.id));
    const copy = text('span', '', 'result-copy'); append(copy, highlightSearchText(text('strong', ''), entity.name, terms), text('small', `${kindLabel(entity.kind)}${entity.status === 'merged' ? ' · Identité fusionnée' : ''}`));
    if (entity.aliases?.length) {
      const aliases = text('small', 'Alias : ');
      highlightSearchText(aliases, entity.aliases.join(', '), terms);
      copy.append(aliases);
    }
    if (state.searchQuery?.sort?.startsWith('created-')) {
      const stamp = searchFlow.dates.get(entity.id), date = text('small', 'Date de création inconnue');
      if (stamp && Number.isFinite(Date.parse(stamp))) { const time = text('time', new Intl.DateTimeFormat('fr-FR',{dateStyle:'medium',timeStyle:'short'}).format(new Date(stamp))); time.dateTime = stamp; date.textContent = 'Créée le '; date.append(time); }
      copy.append(date);
    }
    const arrow = text('span', '→', 'result-arrow'); arrow.setAttribute('aria-hidden', 'true');
    return append(b, text('span', initial(entity.name), 'initial'), copy, arrow);
  }
  const renderSearch = effects.renderSearch || function renderSearch() {
    const terms = (foldSearchText(state.searchQuery?.q || '').match(/[\p{L}\p{N}]+/gu) || []).sort((a, b) => b.length - a.length);
    $('results').replaceChildren(...state.searchItems.map(entity => searchResult(entity, terms))); $('search-count').textContent = state.searchItems.length ? `${state.searchItems.length}${state.searchCursor ? '+' : ''}` : '';
    renderSearchStatus();
  }
  function renderSearchStatus() {
    $('results').setAttribute('aria-busy', String(searchFlow.pending)); $('results').inert = searchFlow.pending;
    $('search-more').disabled = searchFlow.pending;
    $('search-more').hidden = searchFlow.pending || !!searchFlow.error || !state.searchCursor || state.searchItems.length >= LIMIT.search;
    const status = $('search-status'); status.replaceChildren();
    if (searchFlow.pending) status.textContent = state.searchItems.length ? 'Recherche en cours… Résultats précédents affichés.' : 'Recherche des identités…';
    else if (searchFlow.error) append(status, text('span', searchFlow.error.message + ' '), button('Réessayer', () => search(searchFlow.error.more), 'quiet'));
    else status.textContent = state.searchItems.length ? (state.searchItems.length >= LIMIT.search && state.searchCursor ? 'Affichage limité à 200 identités. Précisez votre recherche.' : state.searchQuery?.sort?.startsWith('created-') ? 'Les dates de création inconnues sont en fin de liste.' : '') : 'Aucune identité trouvée. Essayez un autre nom, alias ou type.';
  }
  function prepareSearch() {
    clearTimeout(searchFlow.timer); searchFlow.timer = 0; state.searchRequest++;
    searchFlow.controller?.abort(); searchFlow.controller = null; searchFlow.error = null; searchFlow.pending = true; renderSearchStatus();
  }
  function scheduleSearch() {
    if (searchFlow.composing) return;
    automaticSearchSort($('search').value.trim());
    prepareSearch(); searchFlow.timer = setTimeout(() => { searchFlow.timer = 0; search(); }, 250);
  }
  function automaticSearchSort(query) {
    $('search-sort-auto').textContent = query ? 'Par défaut · Pertinence' : 'Par défaut · Création récente';
    return query ? 'relevance' : 'created-desc';
  }
  function searchByKind(kind) {
    if (!kind || editingBlocksNavigation()) return;
    const select = $('search-kind');
    if (![...select.options].some(option => option.value === kind)) select.add(new Option(kindLabel(kind), kind));
    select.value = kind; $('search').value = '';
    $('search-panel').querySelector('.search-refinements').open = true;
    setPanel('search', true); search();
    select.focus({ preventScroll: true });
  }
  async function search(more = false) {
    if (more && (searchFlow.pending || searchFlow.timer)) return;
    let query = state.searchQuery;
    if (!more) {
      const q = $('search').value.trim(), sort = $('search-sort').value, automatic = automaticSearchSort(q);
      query = { q, kind: state.view === 'tree' ? 'person' : $('search-kind').value, sort: sort && sort !== 'auto' ? sort : automatic };
    }
    if (!query) return;
    if (searchFlow.controller && JSON.stringify(query) === JSON.stringify(searchFlow.query)) return;
    prepareSearch(); const request = state.searchRequest, controller = new AbortController(); searchFlow.controller = controller; searchFlow.query = query;
    const timeout = setTimeout(() => controller.abort(), 15000);
    try {
      const page = await api('entities', { ...query, cursor: more ? state.searchCursor : '', limit: 20 }, controller.signal); if (request !== state.searchRequest) return;
      const merged = new Map((more ? state.searchItems : []).map(e => [e.id, e])); for (const e of page.items || []) merged.set(e.id, e);
      if (!more) searchFlow.dates.clear(); for (const [id, stamp] of Object.entries(page.creation_dates || {})) searchFlow.dates.set(id, stamp);
      state.searchQuery = query; state.searchItems = [...merged.values()].slice(0, LIMIT.search); state.searchCursor = page.next_cursor || ''; updateTypeOptions(); renderSearch();
    } catch (error) { if (request === state.searchRequest) searchFlow.error = {message: error.name === 'AbortError' ? 'La recherche a pris trop de temps. Réessayez.' : error.message, more}; }
    finally { clearTimeout(timeout); if (request === state.searchRequest) { searchFlow.pending = false; searchFlow.controller = null; renderSearchStatus(); } }
  }
  function rememberEntity(entity) {
    if (!entity?.id) return;
    if (!state.entities.has(entity.id) && state.entities.size >= LIMIT.entities) return;
    state.entities.set(entity.id, { ...state.entities.get(entity.id), ...entity });
  }
  function mergeItems(previous, next, budgetIds) {
    const merged = new Map(previous.map(item => [item.id, item])); let blocked = false;
    for (const item of next || []) { if (!budgetIds.has(item.id) && budgetIds.size >= LIMIT.items) { blocked = true; continue; } budgetIds.add(item.id); merged.set(item.id, item); }
    return { items: [...merged.values()], blocked };
  }
  function mergeProfile(data, section) {
    rememberEntity(data.entity); for (const e of data.related_entities || []) rememberEntity(e);
    for (const m of data.memories?.items || []) for (const e of m.entities || []) rememberEntity(e);
    const previous = state.profiles.get(data.entity.id) || { entity: data.entity, assertions: [], memories: [], assertionCursor: '', memoryCursor: '' };
    const next = { ...previous, entity: data.entity };
    if (section !== 'memories') { const result = mergeItems(previous.assertions, data.assertions?.items, state.assertionIds); next.assertions = result.items; next.assertionBudgetHit = previous.assertionBudgetHit || result.blocked; next.assertionCursor = result.blocked ? previous.assertionCursor : data.assertions?.next_cursor || ''; }
    if (section !== 'assertions') { const result = mergeItems(previous.memories, data.memories?.items, state.memoryIds); next.memories = result.items; next.memoryBudgetHit = previous.memoryBudgetHit || result.blocked; next.memoryCursor = result.blocked ? previous.memoryCursor : data.memories?.next_cursor || ''; }
    state.profiles.set(data.entity.id, next); updateTypeOptions(); return next;
  }
  function resetExploration() {
    resetURLReading();
    resetFamily();
    historyView = null; detailReturn = null;
    state.generation++; state.entities.clear(); state.profiles.clear(); state.expanded.clear(); state.assertionIds.clear(); state.memoryIds.clear(); state.layoutPositions.clear(); state.root = ''; state.selected = ''; state.busy.clear(); v2.visible.clear(); v2.reveals.clear(); v2.hidden.clear(); v2.pins.clear(); v2.neighborhoods.clear(); v2.manualCamera = false;
    state.graphScope = 'auto'; defaultShared = true;
    state.zoom = 1; state.panX = 0; state.panY = 0; restoreDisplay({ shared:true });
  }
  const skeletonDetail = effects.skeletonDetail || function skeletonDetail() { const wrapper = document.createElement('div'); wrapper.setAttribute('role', 'status'); wrapper.setAttribute('aria-label', 'Chargement de la fiche'); append(wrapper, text('div', '', 'skeleton'), text('div', '', 'skeleton'), text('div', '', 'skeleton')); $('detail').replaceChildren(wrapper); }
  function focusSelection(options) {
    if (!options.focus && !options.reset && !(innerWidth <= 700 && !$('detail').hidden)) return;
    if ($('detail').hidden) $('graph').focus({preventScroll:true});
    else { $('detail').scrollTop=0; $('detail').querySelector('h2')?.focus({preventScroll:true}); }
  }
  const selectEntity = effects.selectEntity || async function selectEntity(id, options = {}) {
    if(urlView.restoring){urlView.request++;urlView.restoring=false;}
    if (v3.open) { if (v3.target && state.entities.has(id)) v3.target(state.entities.get(id)); else notify('Terminez ou annulez le formulaire en cours.'); return; }
    if (!options.reset && !state.entities.has(id) && state.entities.size >= LIMIT.entities) { notify('Budget de 500 identités atteint. Choisissez un nouveau point de départ dans la recherche.', true); return; }
    if (options.reset) {
      urlView.blocked=false;urlView.issues=[];checkpoint(); resetExploration();
      if (options.graphScope) { state.graphScope = options.graphScope; defaultShared = false; }
    }
    v2.edge = null; setPanel('detail', Boolean(options.focus) || (innerWidth > 700 && !(options.reset && state.view === 'tree'))); setPanel('search', false);
    if (options.entity) rememberEntity(options.entity);
    state.selected = id; if (!state.root) state.root = id;
    const request = ++state.selectionRequest; const generation = state.generation;
    renderSearch(); renderGraph();
    const isNewProfile = !state.profiles.has(id);
    if (isNewProfile) skeletonDetail();
    try {
      if (isNewProfile) {
        const data = await api(`entities/${encodeURIComponent(id)}`, { limit: 20, graph_limit: 20 });
        if (generation !== state.generation || request !== state.selectionRequest) return;
        mergeProfile(data);
      }
      const rootSelection = (options.reset || id === state.root) && (isNewProfile || state.expanded.has(id));
      const revealRoot = () => {
        if (state.expanded.has(id)) revealConnections(id,null,true);
        renderGraph(); renderDetail(); renderSearch();
      };
      if (rootSelection) revealConnections(id,null,true);
      if ((options.reset || id === state.root) && state.expanded.size === 1) v2.manualCamera = false;
      if (!v2.neighborhoods.has(id)) neighborhood(id).then(summary => { if (summary && generation === state.generation) renderGraph(); }).catch(() => {});
      renderGraph(); renderDetail(); renderSearch();
      focusSelection(options);
      if (rootSelection && !state.busy.has(`${id}:connections`)) {
        state.busy.add(`${id}:connections`); revealRoot();
        try {
          await loadCompleteProfile(id, generation, () => state.expanded.has(id), { onPage: revealRoot, sections:display.properties.length ? (display.shared?['memories']:[]) : ['assertions','memories'] });
        } finally {
          if (generation === state.generation) { state.busy.delete(`${id}:connections`); revealRoot(); }
        }
      }
    } catch (error) {
      if (request !== state.selectionRequest || generation !== state.generation) return;
      if (state.profiles.has(id)) { renderGraph(); renderDetail(); notify(`Chargement incomplet des connexions. Utilisez « Charger la suite » dans la fiche pour réessayer. ${error.message}`, true); return; }
      $('detail').replaceChildren(text('h2', 'Fiche indisponible'), text('p', error.message, 'empty-copy'), button('Réessayer', () => selectEntity(id), 'secondary')); notify(error.message);
    }
  }
  async function loadMore(id, section) {
    const profile = state.profiles.get(id); const key = `${id}:${section}`; if (!profile || state.busy.has(key) || state.busy.has(`${id}:connections`)) return;
    const cursor = section === 'memories' ? profile.memoryCursor : profile.assertionCursor; if (!cursor) return;
    if ((section === 'memories' ? state.memoryIds : state.assertionIds).size >= LIMIT.items) { notify('Budget de lecture atteint. Recommencez une exploration pour charger une autre zone.', true); return; }
    const restoreFocus = $('detail').contains(document.activeElement);
    state.busy.add(key); renderDetail(); const generation = state.generation;
    try {
      const data = await api(`entities/${encodeURIComponent(id)}`, { limit: 20, graph_limit: 20, [section === 'memories' ? 'cursor' : 'graph_cursor']: cursor });
      if (generation !== state.generation) return;
      mergeProfile(data, section);
      if (state.expanded.has(id)) revealConnections(id,null,true);
      renderGraph();
    } catch (error) { if (generation === state.generation) notify(error.message, true); }
    finally { if (generation === state.generation) { const restoreHere = restoreFocus && (document.activeElement === document.body || $('detail').contains(document.activeElement)); state.busy.delete(key); renderDetail(); if (restoreHere && state.selected === id) ($('detail').querySelector(`[data-page-section="${section}"] .more-button`) || $('detail').querySelector(`[data-page-section="${section}"] h3`))?.focus({ preventScroll: true }); } }
  }
  const explicitProvenanceLabel = /^(?:sources?|justificatif|note de provenance)[ \t]*:[ \t]*\S/iu;
  const attributeProvenanceLabels = [
    /^Naissance(?: \d{4}-\d{2}-\d{2})? attestée\b/iu,
    /^Date exacte\s*:\s*naissance\b.*\b(?:registre|acte)\b/iu,
    /^Détail du lieu de naissance,\s*registre\b/iu,
    /^Acte de (?:naissance|mariage|décès)\b/iu,
    /^Sexe documenté dans les actes d[’']état civil\b/iu,
  ];
  function assertionProvenanceNote(assertion) {
    const label = assertion.period_label?.trim();
    if (!label) return '';
    if (explicitProvenanceLabel.test(label)) return label;
    return assertion.kind === 'attribute' && attributeProvenanceLabels.some(pattern => pattern.test(label)) ? label : '';
  }
  function memoryPresentation(body) {
    const sourceLine = /\r?\n[ \t]*sources?[ \t]*:[ \t]*([^\s\r\n][^\r\n]*)(?:\r?\n[ \t]*)*$/iu.exec(body);
    if (sourceLine) {
      const narrative = body.slice(0, sourceLine.index).trimEnd();
      if (narrative) return {body:narrative, note:sourceLine[1].trim()};
    }
    return {body, note:''};
  }
  function period(item, {includeLabel = true, showEmpty = true} = {}) {
    const pieces = [];
    if (includeLabel && item.period_label) pieces.push(item.period_label);
    if (item.occurred_at) pieces.push(`Date : ${item.occurred_at}`);
    if (item.valid_from && item.valid_to) pieces.push(`Du ${item.valid_from} au ${item.valid_to}`);
    else if (item.valid_from) pieces.push(`À partir de ${item.valid_from} · Fin non renseignée`);
    else if (item.valid_to) pieces.push(`Jusqu’au ${item.valid_to} · Début non renseigné`);
    if (!pieces.length && showEmpty) return 'Période non renseignée';
    return pieces.join(' · ');
  }
  function source(sourceData, label = 'Voir la source') {
    if (!sourceData?.original_text) return text('p', 'Source non renseignée', 'detail-note');
    const details = text('details', '', 'source'); append(details, text('summary', label), text('blockquote', sourceData.original_text));
    if (sourceData.client) details.append(text('small', `Origine : ${sourceData.client}`)); return details;
  }
  function provenanceNote(note) {
    if (!note) return null;
    const block = text('div', '', 'provenance-note');
    append(block, text('strong', 'Note de provenance'), text('p', note));
    return block;
  }
  function entityLink(id) {
    if (!id) return text('span', 'Identité non renseignée');
    const entity = state.entities.get(id); return button(entity?.name || 'Identité liée', () => selectEntity(id, { focus: true }), 'entity-link');
  }
  function entryHeading(content, category, record, {label = content.textContent, person = null} = {}) {
    const heading = text('div', '', 'entry-heading');
    const details = button('Détails', () => {
      const detail = $('detail'), scrollTop = detail.scrollTop;
      showHistory(category, record, {
        label: 'Revenir à la fiche',
        person,
        action() {
          renderDetail();
          detail.scrollTop = scrollTop;
          $(details.id)?.focus({preventScroll:true});
        },
      });
    }, 'quiet entry-details');
    details.id = `entry-details-${category}-${record.id}`;
    details.title = 'Détails, sources et historique';
    details.setAttribute('aria-label', `Détails · ${label}`);
    heading.append(content, details);
    return heading;
  }
  function attributeValue(assertion) {
    return assertion.value_display ?? attributeChoices[assertion.type]?.[assertion.value] ?? (typeof assertion.value === 'boolean' ? (assertion.value ? 'Oui' : 'Non') : String(assertion.value ?? ''));
  }
  function attributeContent(assertion) {
    const value = attributeValue(assertion);
    if (assertion.type === 'civil_record_transcription') return civilRecordTranscript(value, 'Acte d’état civil');
    const content = text('p', value);
    if (assertion.type === 'manual_url' && /^https:\/\//iu.test(value) && URL.canParse(value)) {
      const link = text('a', 'Ouvrir la notice', 'document-link');
      link.href = value;
      link.target = '_blank';
      link.rel = 'noopener noreferrer';
      link.setAttribute('aria-label', 'Ouvrir la notice (nouvel onglet)');
      content.replaceChildren(link);
    }
    return content;
  }
  function documentReference(value) {
    // Keep an identifiable citation from the note. Narrative excerpts stay in the disclosure.
    const firstLine = value.trim().split(/\r?\n/, 1)[0]
      .split(/https?:\/\//iu, 1)[0].replace(/^\/(?:[^/]+\/)+/u, '');
    const [opening, following] = firstLine.split(/:\s+|(?<=[.!?])\s+(?=[\p{Lu}«])|\s+\|\s+/u);
    const locator = /(?:\b(?:actes?|registres?|cotes?|vues?|AD\d{2,3}|INSEE|matchID)\b|\.(?:pdf|jpe?g)\b|n°\s*\d)/iu;
    const archivePrefix = /^(?:archives\b|AD\d{2,3}\b)/iu;
    const heading = archivePrefix.test(opening) && !/\d{4}|n°|\bvue\b/iu.test(opening) && locator.test(following ?? '')
      ? `${opening} · ${following}` : opening;
    const candidate = heading.split(/[,;]\s+(?:parents\b|naissance du\b|mention marginale\b|décès en marge\b)/iu, 1)[0]
      .trim().replace(/[\s,:;.]+$/u, '');
    const narrative = /(?:^|[^\p{L}])(?:né(?:e|s|es)?|décédé(?:e|s|es)?|domicilié(?:e|s|es)?|fils|fille|parents|mentionne|désigne)(?!\p{L})/iu;
    if (candidate.length <= 200 && locator.test(candidate) &&
      !narrative.test(candidate.replace(/personnes décédées/giu, ''))) return candidate;
    const references = value.match(/(?:\bacte(?: de (?:naissance|mariage|décès))?\s+)?n°\s*\d+(?:[/-][\da-z]+)?|\bvues?\s+\d+(?:[–-]\d+)?\/\d+|\bcote\s+\d[\d\s]*[a-z]+\s*\d+/giu) || [];
    return [...new Set(references)].slice(0, 3).join(' · ');
  }
  function documentSourceEntry(assertion) {
    const article = text('article', '', 'entry');
    article.append(documentNoteHeading(assertion));
    appendAssertionDetails(article, assertion);
    article.append(documentNote(assertion));
    return article;
  }
  function documentNoteHeading(assertion) {
    const citation = text('p', documentReference(attributeValue(assertion)) || 'Référence dans la note', 'document-citation');
    return entryHeading(citation, 'assertion', assertion);
  }
  function documentNote(assertion, withHeading = false) {
    const value = attributeValue(assertion);
    const note = text('details', '', 'source document-note');
    const transcription = text('blockquote', '');
    let position = 0;
    for (const match of value.matchAll(/https?:\/\/[^\s<>"«»]+/giu)) {
      const url = match[0].replace(/[.,;]+$/u, '');
      if (!URL.canParse(url)) continue;
      const link = text('a', url);
      link.href = url;
      link.target = '_blank';
      link.rel = 'noopener noreferrer';
      transcription.append(value.slice(position, match.index), link);
      position = match.index + url.length;
    }
    transcription.append(value.slice(position));
    const label = withHeading && /^Relevé de décès.*INSEE/iu.test(value) ? 'Note complète · Relevé INSEE' : 'Note complète';
    note.append(text('summary', label));
    if (withHeading) note.append(documentNoteHeading(assertion));
    note.append(transcription);
    return note;
  }
  const civilRecordFields = ['civil_record_kind', 'civil_record_reference', 'civil_record_scan_url', 'civil_record_transcription'];
  let civilRecordsGeneration = -1;
  const civilRecords = new Map();
  function loadCivilRecord(id) {
    if (state.generation !== civilRecordsGeneration) {
      civilRecordsGeneration = state.generation;
      civilRecords.clear();
    }
    if (civilRecords.has(id)) return civilRecords.get(id);
    const generation = state.generation;
    const pending = (async () => {
      const fields = new Map();
      let cursor = '';
      for (let page = 0; page < LIMIT.items / 50; page++) {
        const profile = await api(`entities/${encodeURIComponent(id)}`, {limit:1, graph_limit:50, graph_cursor:cursor});
        if (state.generation !== generation) return null;
        if (profile.entity?.kind !== 'civil_record' || profile.entity.merged_into) return null;
        for (const a of profile.assertions?.items ?? []) {
          if (a.kind === 'attribute' && a.subject_id === id && civilRecordFields.includes(a.type) && !fields.has(a.type)) {
            fields.set(a.type, attributeValue(a));
          }
        }
        cursor = profile.assertions?.next_cursor;
        if (!cursor || fields.size === civilRecordFields.length) break;
      }
      return fields;
    })();
    civilRecords.set(id, pending);
    pending.catch(() => { if (civilRecords.get(id) === pending) civilRecords.delete(id); });
    return pending;
  }
  function civilRecordTranscript(value, title) {
    const disclosure = text('details', '', 'civil-record-transcription');
    const summary = text('summary', 'Lire la transcription');
    summary.setAttribute('aria-label', `Lire la transcription · ${title}`);
    disclosure.append(summary, text('blockquote', value, 'civil-record-text'));
    return disclosure;
  }
  function civilRecordEntry(id, notes) {
    const article = text('article', '', 'entry civil-record');
    const title = text('h4', 'Acte d’état civil', 'civil-record-title');
    const info = text('div', '', 'civil-record-info');
    article.append(title, info, ...notes.map(note => documentNote(note, true)));
    const render = async () => {
      info.replaceChildren(text('p', 'Chargement de l’acte…', 'detail-note'));
      try {
        const fields = await loadCivilRecord(id);
        if (!fields || !article.isConnected) return;
        const kind = fields.get('civil_record_kind');
        title.textContent = kind === 'birth' ? 'Acte de naissance' : kind === 'death' ? 'Acte de décès' : 'Acte d’état civil';
        const reference = fields.get('civil_record_reference') || state.entities.get(id)?.name;
        info.replaceChildren();
        if (reference) info.append(text('p', reference, 'civil-record-reference'));
        const url = fields.get('civil_record_scan_url');
        if (/^https:\/\//iu.test(url ?? '') && URL.canParse(url)) {
          const scan = text('a', 'Ouvrir le scan', 'civil-record-scan');
          scan.href = url;
          scan.target = '_blank';
          scan.rel = 'noopener noreferrer';
          scan.setAttribute('aria-label', `Ouvrir le scan · ${title.textContent} (nouvel onglet)`);
          info.append(scan);
        }
        const transcription = fields.get('civil_record_transcription');
        if (transcription) info.append(civilRecordTranscript(transcription, title.textContent));
      } catch {
        if (article.isConnected) info.replaceChildren(text('p', 'Acte indisponible.', 'detail-note'), button('Réessayer', render, 'secondary'));
      }
    };
    void render();
    return article;
  }
  function appendRelationEndpoints(container, relation) {
    append(container, entityLink(relation.subject_id), text('span', ' → '), entityLink(relation.object_id));
  }
  function appendAssertionMetadata(container, assertion, note, showTimeBadge = false) {
    if (assertion.kind === 'attribute' && assertion.subject_id && assertion.subject_id !== state.selected) {
      const subject = text('p', 'Pour : ');
      subject.append(entityLink(assertion.subject_id));
      container.append(subject);
    }
    appendAssertionDetails(container, assertion);
    const dateLine = period(assertion, {includeLabel:!note, showEmpty:!note && assertion.kind !== 'relation'});
    append(container, dateLine ? text('p', dateLine, 'period') : null, showTimeBadge ? timeBadge(assertion) : null);
  }
  const canCorrectAttribute = assertion => v3.canWrite && state.schema.some(t => t.category === 'attribute' && t.name === assertion.type && t.status !== 'retired');
  /** Ouvre le formulaire de la fiche, après lecture de tous ses attributs. */
  async function openProfileEditor(id, focus = '') {
    if (editingBlocksNavigation()) return;
    const generation = state.generation, selection = state.selectionRequest;
    const current = () => generation === state.generation && selection === state.selectionRequest && !v3.open;
    try {
      await loadCompleteProfile(id, generation, current, { sections:['assertions'] });
      if (current()) editProfile(state.profiles.get(id).entity, { focus });
    } catch (error) { if (current()) notify(error.message, { tone:'error' }); }
  }
  function assertionActions(assertion) {
    if (!v3.canWrite) return null;
    const actions = text('div', '', 'entry-actions');
    if (assertion.kind === 'attribute' && canCorrectAttribute(assertion)) actions.append(button('Corriger', () => openProfileEditor(assertion.subject_id, assertion.id), 'quiet'));
    if (assertion.kind === 'relation') actions.append(button('Corriger', () => editRelation(assertion), 'quiet'), button('Gérer les propriétés du type', () => manageRelationProperties(assertion.type), 'quiet'));
    if (v3.canDelete) {
      let requestKey;
      const remove = button('Supprimer', () => {
        if (editingBlocksNavigation() || !window.confirm('Supprimer définitivement cette assertion et son historique ?')) return;
        requestKey ??= crypto.randomUUID();
        deleteAssertion(assertion, requestKey, remove);
      }, 'quiet');
      actions.append(remove);
    }
    return actions.childElementCount ? actions : null;
  }
  function assertionEntry(assertion, editing = true) {
    const article = text('article', '', 'entry');
    const isAttribute = assertion.kind === 'attribute';
    const label = text('span', isAttribute ? attributeLabel(assertion.type) : relationLabel(assertion.type), 'entry-title');
    label.title = assertion.type;
    if (isAttribute && editing) {
      const summary = text('div', '', 'attribute-summary');
      const labelText = label.textContent;
      append(summary, label, attributeContent(assertion));
      article.append(entryHeading(summary, 'assertion', assertion, {label:labelText}));
      return article;
    }
    article.append(editing ? entryHeading(label, 'assertion', assertion) : label);
    if (isAttribute) article.append(text('p', attributeValue(assertion)));
    else {
      const endpoints = document.createElement('p');
      appendRelationEndpoints(endpoints, assertion);
      article.append(endpoints);
    }
    if (editing) {
      appendAssertionDetails(article, assertion);
      if (['EXERCE_ROLE', 'RESIDE_A'].includes(assertion.type)) {
        const attestation = period(assertion, {includeLabel:!assertionProvenanceNote(assertion), showEmpty:false});
        if (attestation) article.append(text('p', attestation, 'period'));
      }
      append(article, assertionActions(assertion));
    } else {
      const note = assertionProvenanceNote(assertion);
      appendAssertionMetadata(article, assertion, note);
      append(article, provenanceNote(note), source(assertion.source));
      if (assertion.change_source) article.append(source(assertion.change_source, 'Source de la correction'));
    }
    return article;
  }
  async function deleteAssertion(assertion, requestKey, control) {
    control.disabled = true;
    try {
      const result = await client.write('assertion/delete', {request_key:requestKey, id:assertion.id, expected_version:assertion.version});
      if (result === null) return;
      if (result.id !== assertion.id || result.deleted !== true) throw new Error('Suppression non confirmée. Réessayez depuis cette assertion.');
    } catch (error) {
      if (!error.missing && !error.conflict) { notify(error.message, {tone:'warning',persistent:true}); return; }
      if (error.conflict) notify('Cette assertion a changé. Vérifiez sa nouvelle version avant de la supprimer.', {tone:'warning'});
      refreshAfterAssertionDelete();
      return;
    } finally {
      control.disabled = false;
    }
    notify('Assertion supprimée.', {tone:'success'});
    refreshAfterAssertionDelete();
  }
  async function refreshAfterAssertionDelete() {
    const selected = state.selected, { generation } = invalidateAfterWrite();
    skeletonDetail();
    renderGraph();
    try {
      for (const id of new Set([...state.expanded, selected])) {
        if (id) await loadCompleteProfile(id, generation, () => generation === state.generation);
        if (generation !== state.generation) return;
      }
      renderGraph(); renderDetail();
    } catch {
      if (generation === state.generation) $('detail').replaceChildren(button('Actualiser la fiche', () => selectEntity(selected, {focus:true})));
    }
  }
  function tagLinks(tags, person = null) {
    if (!tags?.length) return null;
    const group = text('div', '', 'memory-tags');
    for (const tag of tags) {
      const link = text('a', tag, 'memory-tag');
      const target = journalLinkURL(tag, person);
      link.href = target;
      followLink(link, () => { pushAppURL(target); restoreScreen(); });
      group.append(link);
    }
    return group;
  }
  function appendMemoryMetadata(container, memory, person, showTimeBadge = false) {
    const dateLine = period(memory, {showEmpty:false});
    if (dateLine) container.append(text('p', dateLine, 'period'));
    if (memory.entities?.length) {
      const participants = text('p', 'Avec : ', 'period');
      memory.entities.forEach((entity, index) => {
        if (index) participants.append(text('span', ', '));
        participants.append(entityLink(entity.id));
      });
      container.append(participants);
    }
    append(container, tagLinks(memory.tags, person), showTimeBadge ? timeBadge(memory) : null);
  }
  function memoryEntry(memory, editing = true, person = null) {
    const article = text('article', '', 'entry');
    const label = text('span', recordKinds[memory.kind] || memory.kind, 'entry-title');
    const {body, note} = memoryPresentation(memory.text);
    append(article, editing ? entryHeading(label, 'memory', memory, {person}) : label, text('p', body));
    if (editing) return article;
    appendMemoryMetadata(article, memory, person);
    append(article, provenanceNote(note), source(memory.source));
    if (memory.change_source) article.append(source(memory.change_source, 'Source de la correction'));
    return article;
  }
  function detailSection(title, items, renderer, empty) {
    const section = text('section', '', 'detail-section profile-section');
    const heading = text('h3', title);
    heading.append(text('span', ` (${items.length})`, 'profile-section-count'));
    section.append(heading);
    if (!items.length) section.append(text('p', empty, 'empty-copy'));
    else for (const item of items) section.append(renderer(item));
    return section;
  }
  const renderDetail = effects.renderDetail || function renderDetail() {
    if (v3.open) return;
    if (historyView?.alive()) return;
    historyView = null;
    if (v2.edge) { renderRelation(v2.edge); return; }
    const profile = state.profiles.get(state.selected); if (!profile) return;
    const entity = profile.entity; const intro = text('div', '', 'detail-intro');
    const top = text('div', '', 'detail-topline');
    const type = button(kindLabel(entity.kind), () => searchByKind(entity.kind), 'quiet detail-kind');
    type.title = entity.kind === 'professional_role' ? 'Voir tous les rôles professionnels' : `Voir toutes les identités de type « ${kindLabel(entity.kind)} »`;
    type.setAttribute('aria-label', type.title);
    const typeArrow = text('span', '→'); typeArrow.setAttribute('aria-hidden', 'true'); type.append(typeArrow);
    append(top, type, text('span', entity.status === 'merged' ? 'Identité fusionnée' : 'Identité'));
    if (detailReturn) intro.append(button(detailReturn.label, detailReturn.action, 'detail-return quiet'));
    const heading = text('h2', globalThis.PersonalGifts?.profileTitle(profile) || entity.name); heading.tabIndex = -1; intro.append(heading);
    if (Array.isArray(entity.given_names) && entity.given_names.length) intro.append(text('p', `Prénoms : ${entity.given_names.join(' · ')}`, 'aliases'));
    if (entity.aliases?.length) intro.append(text('p', `Aussi nommé·e : ${entity.aliases.join(', ')}`, 'aliases'));
    if (entity.merged_into) { const redirect = text('p', 'Fusionnée vers : ', 'aliases'); redirect.append(entityLink(entity.merged_into)); intro.append(redirect); }
    const actions = text('div', '', 'detail-actions');
    if (v3.canWrite && !entity.merged_into) actions.append(button('Ajouter une relation', () => editRelation(null, entity), 'secondary'), button('Ajouter un souvenir', () => addMemory(entity), 'secondary'));
    if (v3.canWrite && state.schema.some(type => type.category === 'relation' && type.status !== 'retired')) actions.append(button('Gérer les propriétés des relations', () => manageRelationProperties(state.schema.find(type => type.category === 'relation' && type.status !== 'retired')?.name), 'secondary'));
    const explore = button('Explorer autour de cette identité', () => exploreAround(entity.id), 'secondary');
    explore.disabled = state.busy.has(`${entity.id}:connections`);
    if (explore.disabled) explore.textContent = 'Exploration en cours…';
    actions.append(explore);
    actions.append(button('Voir ce voisinage', () => { setPanel('detail', false); focusNeighborhood(entity.id); }, 'secondary'));
    if (entity.id !== state.root) actions.append(button('Nouveau point de départ', () => selectEntity(entity.id, { reset: true, entity }), 'secondary'));
    actions.append(button('Réorganiser ce voisinage', () => reorganizeNeighborhood(entity.id), 'secondary'));
    if (state.expanded.has(entity.id)) actions.append(button('Replier ce voisinage', () => collapseDevelopment(entity.id), 'secondary'));
    actions.append(button(v2.pins.has(entity.id) ? 'Désépingler' : 'Épingler', () => { checkpoint(); if (v2.pins.has(entity.id)) v2.pins.delete(entity.id); else v2.pins.add(entity.id); renderGraph(); renderDetail(); }, 'secondary'));
    actions.append(button('Masquer', () => { checkpoint(); v2.hidden.add(entity.id); setPanel('detail', false); renderGraph(); }, 'quiet'));
    actions.append(button('Historique et provenance de l’identité', () => showHistory('entity', entity), 'secondary'));
    const primaryActions = text('div', '', 'detail-actions');
    if (v3.canWrite && !entity.merged_into) primaryActions.append(button('Modifier', () => openProfileEditor(entity.id), 'secondary'));
    primaryActions.append(button('Relations par catégorie', () => showConnections(entity.id), 'secondary'));
    if (entity.kind === 'person' && !entity.merged_into) primaryActions.append(button('Voir son arbre', () => {
      if (editingBlocksNavigation()) return;
      syncGraphURL(); openFamily(entity); $('graph-title').focus({preventScroll:true});
    }, 'secondary'));
    const moreActions = text('details', '', 'identity-tools'); moreActions.append(text('summary', 'Ajouter et organiser'), actions);
    intro.append(primaryActions, moreActions);
    const readingContext = text('details', '', 'reading-context'); readingContext.append(text('summary', `${temporalCaption()} · version ${entity.version || 1}`)); intro.append(readingContext);
    top.append(button('Fermer', () => setPanel('detail', false), 'quiet'));
    readingContext.append(text('p', temporal.filter ? 'Sélection par chevauchement des périodes déclarées.' : 'Informations enregistrées, toutes périodes.', 'detail-note'));
    const visibleAssertions = profile.assertions.filter(timeVisible), visibleMemories = profile.memories.filter(timeVisible);
    const attributes = visibleAssertions.filter(a => a.kind === 'attribute' && a.type !== 'document_source_references');
    const documentSources = visibleAssertions.filter(a => a.kind === 'attribute' && a.type === 'document_source_references');
    const relations = visibleAssertions.filter(a => a.kind === 'relation');
    if (temporal.filter) intro.append(text('p', `${temporalCaption()} · ${profile.assertions.length - visibleAssertions.length} assertions et ${profile.memories.length - visibleMemories.length} souvenirs hors sélection dans les pages chargées.`, 'time-badge'));
    const attributesSection = detailSection('Attributs', attributes, assertionEntry, 'Aucun attribut dans les pages chargées.');
    const relationSection = detailSection('Relations explicites', relations, assertionEntry, 'Aucune relation explicite dans les pages chargées.'); relationSection.dataset.pageSection = 'assertions'; relationSection.querySelector('h3').tabIndex = -1;
    if (profile.assertionCursor || profile.assertionBudgetHit) {
      if (state.assertionIds.size >= LIMIT.items || profile.assertionBudgetHit) relationSection.append(text('p', 'Limite de lecture atteinte (1 000 assertions). Recommencez une exploration pour actualiser la fiche.', 'detail-note'));
      else { const more = button((state.busy.has(`${entity.id}:assertions`) || state.busy.has(`${entity.id}:connections`)) ? 'Chargement…' : 'Charger la suite des relations et attributs', () => loadMore(entity.id, 'assertions'), 'secondary more-button'); more.disabled = (state.busy.has(`${entity.id}:assertions`) || state.busy.has(`${entity.id}:connections`)); relationSection.append(more); }
    }
    const memoriesSection = detailSection('Souvenirs', visibleMemories, memory => memoryEntry(memory, true, entity.kind === 'person' ? entity : null), 'Aucun souvenir dans les pages chargées.'); memoriesSection.dataset.pageSection = 'memories'; memoriesSection.querySelector('h3').tabIndex = -1;
    if (profile.memoryCursor || profile.memoryBudgetHit) {
      if (state.memoryIds.size >= LIMIT.items || profile.memoryBudgetHit) memoriesSection.append(text('p', 'Limite de lecture atteinte (1 000 souvenirs). Recommencez une exploration pour actualiser la fiche.', 'detail-note'));
      else { const more = button((state.busy.has(`${entity.id}:memories`) || state.busy.has(`${entity.id}:connections`)) ? 'Chargement…' : 'Charger d’autres souvenirs', () => loadMore(entity.id, 'memories'), 'secondary more-button'); more.disabled = (state.busy.has(`${entity.id}:memories`) || state.busy.has(`${entity.id}:connections`)); memoriesSection.append(more); }
    }
    const partial = Boolean(profile.assertionCursor || profile.memoryCursor || profile.assertionBudgetHit || profile.memoryBudgetHit); (partial ? intro : readingContext).append(text('p', partial ? (profile.assertionBudgetHit || profile.memoryBudgetHit ? 'Fiche partielle : limite de lecture atteinte.' : 'Fiche partielle : d’autres pages sont disponibles.') : 'Toutes les pages de cette fiche sont chargées.', 'detail-note'));
    const sections = [[attributesSection, attributes.length], [relationSection, relations.length], [memoriesSection, visibleMemories.length]];
    const actIds = new Set(relations.filter(a => a.type === 'EST_DOCUMENTE_PAR_ACTE' && a.subject_id === entity.id).map(a => a.object_id));
    const sourceEntries = [
      ...[...actIds].map(id => ({
        render: () => civilRecordEntry(id, documentSources.filter(note => note.context_id === id)),
      })),
      ...documentSources.filter(note => !actIds.has(note.context_id)).map(note => ({
        render: () => documentSourceEntry(note),
      })),
    ];
    if (sourceEntries.length) {
      const documentsSection = detailSection(attributeLabel('document_source_references'), sourceEntries, entry => entry.render());
      documentsSection.classList.add('document-sources');
      sections.splice(1, 0, [documentsSection, sourceEntries.length]);
    }
    if (innerWidth <= 700) sections.sort((a,b) => Number(b[1] > 0) - Number(a[1] > 0));
    $('detail').replaceChildren(top, intro, ...sections.map(([section]) => section), recentSection({...profile, assertions:visibleAssertions, memories:visibleMemories}));
  }
  // Presentation state only. No memory text or source is persisted in the browser.
  const VIEW_STORAGE = 'personal-memory.graph.views.v2';
  const TREE_STORAGE = 'personal-memory.tree.root';
  const TREE_URL = '/graph/?view=tree';
  const EXPLORER_URL = '/graph/?section=explorer';
  const QUALITY_URL = '/graph/?section=quality';
  const URL_LENGTH_NOTICE='Cette exploration dépasse la taille maximale du lien. Repliez des branches pour la partager.';
  const URL_HISTORY_NOTICE='L’adresse n’a pas pu être actualisée.';
  let activeURL = '';
  let workspaceURL = '';
  let lastJournalURL = '';
  let lastTreeRoot = '';
  function showNavigation(section) {
    if (section === 'home') $('app-home').setAttribute('aria-current','page');
    else $('app-home').removeAttribute('aria-current');
    for (const name of ['explorer','journal','tree','gifts']) {
      const link = $('open-' + name);
      if (name === section) link.setAttribute('aria-current','page');
      else link.removeAttribute('aria-current');
    }
  }
  function restoreTreeShortcut() {
    try { lastTreeRoot = localStorage.getItem(TREE_STORAGE) || ''; } catch { /* Storage may be unavailable. */ }
    if (!GraphURL.uuid(lastTreeRoot)) return;
    $('open-tree').href = TREE_URL + '&root=' + lastTreeRoot;
  }
  function rememberTreeRoot(id) {
    if (id === lastTreeRoot) return;
    lastTreeRoot = id;
    try {
      if (id) localStorage.setItem(TREE_STORAGE, id);
      else localStorage.removeItem(TREE_STORAGE);
    } catch { /* Storage may be unavailable. */ }
  }
  function explorationProfile(id) {
    if (!display.properties.length) return state.profiles.get(id);
    const filtered=urlView.profiles.get(id), full=state.profiles.get(id);
    return filtered ? {...filtered,memories:full?.memories||[],memoryCursor:full?.memoryCursor||'',memoryBudgetHit:full?.memoryBudgetHit} : {assertions:[],memories:full?.memories||[],assertionCursor:'pending'};
  }
  function urlSnapshot() {
    const p=snapshotPresentation();
    return {root:p.root,selected:p.selected,expanded:p.expanded,links:[...urlView.exact].filter(([id])=>state.expanded.has(id)).map(([id])=>[id,[...(v2.reveals.get(id)||[])]]),hidden:p.hidden,view:p.view,graphScope:p.graphScope,
      openDetail:urlView.openDetail,filters:{kinds:display.kinds.length?display.kinds:display.kind?[display.kind]:[],relations:display.relations.length?display.relations:display.relation?[display.relation]:[],hiddenKinds:[...display.hiddenKinds],hiddenRelations:[...display.hiddenRelations],shared:display.shared,direction:display.direction,properties:display.properties.map(p=>({...p})),edgeProperties:copyEdgeProperties(display.edgeProperties)},temporal:temporalSnapshot(),family:p.family};
  }
  function urlNavigationKey(view) { return JSON.stringify([view.root,view.selected,view.view,view.graphScope==='auto'?'categories':view.graphScope,[...view.expanded].sort(),view.links,view.hidden,view.family&&[view.family.root,view.family.filters.partners,view.family.generations ?? 2,view.family.allUnions===true,view.family.expandAll,view.family.expanded,view.family.collapsed,[...(view.family.foldedRelatives || [])].sort(),[...(view.family.openedRelatives || [])].sort()]]); }
  function scheduleGraphURL() {
    if(!urlView.enabled||urlView.restoring)return;
    clearTimeout(urlView.timer);urlView.timer=setTimeout(syncGraphURL,0);
  }
  function syncGraphURL() {
    if(!urlView.enabled||urlView.restoring||v2.restoring||$('workspace').hidden)return;
    const tree = state.view === 'tree';
    const name = tree ? $('graph-title').textContent : state.entities.get(state.selected)?.name || 'Graphe';
    document.title = `${name} · Personal Memory`;
    urlView.issues=urlView.issues.filter(message=>message!==URL_LENGTH_NOTICE&&message!==URL_HISTORY_NOTICE);
    $('copy-view-link').disabled=!state.root||!state.profiles.has(state.root)||urlView.blocked;
    $('url-view-warning').hidden=!urlView.issues.length;
    $('url-view-warning-text').textContent=urlView.issues.join(' ');
    refreshExplorationFilters();
    if(urlView.blocked||state.root&&!state.profiles.has(state.root))return;
    const view=urlSnapshot(),search=GraphURL.write(view);
    if(location.pathname.length+search.length>65536){$('copy-view-link').disabled=true;urlView.issues=[URL_LENGTH_NOTICE];$('url-view-warning').hidden=false;$('url-view-warning-text').textContent=urlView.issues[0];return;}
    const target=location.pathname+search;
    if(target!==location.pathname+location.search) {
      const method=urlView.last&&urlNavigationKey(view)!==urlNavigationKey(urlView.last)?'pushState':'replaceState';
      try {history[method]({graphView:1},'',target);}catch {$('copy-view-link').disabled=true;urlView.issues=[URL_HISTORY_NOTICE];$('url-view-warning').hidden=false;$('url-view-warning-text').textContent=urlView.issues[0];return;}
    }
    activeURL=workspaceURL=target;
    if (tree) {
      if (family.people.has(family.root)) {
        $('open-tree').setAttribute('href',target);
        rememberTreeRoot(family.root);
      } else if (!lastTreeRoot) $('open-tree').setAttribute('href',TREE_URL);
    } else $('open-explorer').setAttribute('href',target);
    urlView.last=view;
    if(!$('view-link-fallback').hidden)$('view-link-text').value=location.origin+target;
    updateLoginLink(target);
  }
  function filteredQuery() {
    return {relations:display.relations.length?display.relations:display.relation?[display.relation]:[],hidden_relations:[...display.hiddenRelations].sort(),direction:display.direction,properties:display.properties};
  }
  function refreshExplorationFilters() {
    const signature=JSON.stringify(filteredQuery());
    if(signature!==urlView.signature) {
      const hadFiltered=urlView.profiles.size>0;if(urlView.signature&&!urlView.blocked)urlView.issues=[];urlView.signature=signature;urlView.epoch++;urlView.profiles.clear();urlView.pending.clear();urlView.ids.clear();
      if(hadFiltered&&!display.properties.length){const generation=state.generation;for(const id of state.expanded)loadCompleteProfile(id,generation,()=>state.expanded.has(id),{onPage:()=>{revealConnections(id,null,true);renderGraph();}}).then(()=>{if(generation===state.generation){revealConnections(id,null,true);renderGraph();}}).catch(error=>notify(error.message,true));}
    }
    if(urlView.blocked||!display.properties.length)return;
    for(const id of state.expanded) if(!urlView.profiles.has(id)&&!urlView.pending.has(id))loadFilteredConnections(id);
  }
  async function loadFilteredConnections(id, retry=false) {
    if(urlView.pending.has(id)||urlView.blocked||!display.properties.length)return;
    const epoch=urlView.epoch,generation=state.generation,filter=urlView.signature;
    const alive=()=>epoch===urlView.epoch&&generation===state.generation&&state.expanded.has(id)&&!$('workspace').hidden&&urlView.pending.get(id)===task;
    const task=Promise.resolve().then(async()=>{
      let profile=retry?urlView.profiles.get(id):null,cursor=profile?.assertionCursor==='pending'?'':profile?.assertionCursor||'';
      if(!profile)profile={assertions:[],memories:[],assertionCursor:'pending'};
      delete profile.error;urlView.profiles.set(id,profile);
      try {
        for(let page=0;page<100&&alive();page++) {
          const data=await api('exploration',{id,filter,cursor});if(!alive())return;
          rememberEntity(data.entity);for(const entity of data.related_entities||[])rememberEntity(entity);
          const result=mergeItems(profile.assertions,data.assertions?.items,urlView.ids);
          profile.assertions=result.items;profile.assertionBudgetHit=result.blocked;profile.assertionCursor=data.assertions?.next_cursor||'';
          revealConnections(id,null,true);renderGraph();
          cursor=profile.assertionCursor;if(!cursor||result.blocked||urlView.ids.size>=LIMIT.items)break;
        }
      } catch(error) {if(alive()){profile.error=error.message;urlView.issues=[`Les filtres n’ont pas pu être appliqués entièrement. ${error.message} Les résultats sont partiels.`];renderGraph();}}
      finally {if(epoch===urlView.epoch&&urlView.pending.get(id)===task){urlView.pending.delete(id);renderGraph();}}
    });urlView.pending.set(id,task);return task;
  }
  function resetURLReading() { urlView.epoch++;urlView.profiles.clear();urlView.pending.clear();urlView.ids.clear();urlView.exact.clear();urlView.signature=''; }
  async function restoreGraphURL(search) {
    const parsed=GraphURL.read(search),request=++urlView.request;
    urlView.openDetail=parsed.openDetail;
    $('copy-view-link').disabled=true;urlView.source=search;urlView.restoring=true;clearTimeout(urlView.timer);urlView.issues=parsed.issues;urlView.blocked=parsed.blocked;
    state.selectionRequest++;resetExploration();state.view=parsed.view;setPanel('detail',false);$('detail').replaceChildren();
    showNavigation(parsed.view==='tree'?'tree':'explorer');
    const alive=()=>request===urlView.request&&!$('workspace').hidden;
    try {
      restoreDisplay({...parsed.filters,kind:'',relation:''});
      // Explicit URLs override browser-only property display preferences.
      display.edgeProperties=copyEdgeProperties(parsed.filters.edgeProperties);
      if(parsed.temporal&&!parsed.blocked) {
        try {const filter=await normalizeTemporal(parsed.temporal);if(!alive())return;setTemporal(filter);}
        catch {if(!alive())return;urlView.blocked=true;urlView.issues.push('La période du lien est invalide. Corrigez-la ou effacez les filtres.');}
      } else setTemporal(null);
      if(!parsed.root) {setPanel('search',parsed.view!=='tree');return;}
      const generation=state.generation;
      const ids=[...new Set([parsed.root,...parsed.expanded,parsed.selected,parsed.family?.root].filter(Boolean))];
      for(const id of ids) {
        try {
          if(parsed.filters.properties.length||urlView.blocked) {
            const data=await api(`entities/${encodeURIComponent(id)}`,{limit:20,graph_limit:20});if(!alive())return;mergeProfile(data);
          } else {await loadCompleteProfile(id,generation,alive);if(!alive())return;}
        }catch(error){
          if(!alive())return;
          if(id===parsed.root){
            if (parsed.view==='tree' && error.missing && id===lastTreeRoot) rememberTreeRoot('');
            urlView.issues.push('Le point de départ n’est plus disponible. Choisissez une identité dans la recherche.');
            return;
          }
          urlView.issues.push('Une identité du lien n’est plus disponible.');
        }
      }
      if(!alive())return;
      state.root=parsed.root;state.selected=state.profiles.has(parsed.selected)?parsed.selected:parsed.root;
      state.graphScope=parsed.graphScope;
      defaultShared=parsed.graphScope==='auto'&&!new URLSearchParams(search).has('shared');
      state.expanded=new Set(parsed.expanded.filter(id=>state.profiles.has(id)));v2.hidden=new Set(parsed.hidden);
      urlView.exact=new Map(parsed.links.map(([id,keys])=>[id,new Set(keys)]));
      for(const [id,keys] of urlView.exact) {v2.reveals.set(id,new Set(keys));for(const key of keys)v2.visible.add(key);}
      for(const id of state.expanded)if(!urlView.exact.has(id))revealConnections(id,null,true);
      if(parsed.family) {
        const person=state.entities.get(parsed.family.root);
        if(person?.kind==='person'&&!person.merged_into){Object.assign(family,parsed.family,{expanded:new Set(parsed.family.expanded),collapsed:new Set(parsed.family.collapsed),foldedRelatives:parsed.family.foldedRelatives || [],openedRelatives:parsed.family.openedRelatives || [],allUnions:parsed.family.allUnions===true,generations:parsed.family.generations ?? 2,center:true});family.people.set(person.id,person);}
        else urlView.issues.push('La personne de départ de l’arbre n’est plus disponible.');
      } else if (parsed.view==='tree' && parsed.root===lastTreeRoot) {
        const person=state.entities.get(state.selected);
        if (person?.kind!=='person' || person.merged_into) rememberTreeRoot('');
      }
      setPanel('search',false);setPanel('detail',parsed.openDetail);
    } finally {
      if(request===urlView.request){urlView.restoring=false;urlView.last=urlSnapshot();renderGraph();renderDetail();renderSearch();if(!state.root&&parsed.view!=='tree')setPanel('search',true);else if(parsed.openDetail&&!$('workspace').hidden)focusSelection({focus:true});}
    }
  }
  function followLink(link, action) {
    link.addEventListener('click', event=>{
      if(event.defaultPrevented || event.button!==0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey)return;
      event.preventDefault();
      if(!editingBlocksNavigation())action(event);
    });
  }
  function pushAppURL(target) {
    if(target!==activeURL)history.pushState(null,'',target);
    activeURL=target;
  }
  function updateLoginLink(target) {
    document.querySelector('#login a').href='/graph/auth/login?'+new URLSearchParams({return_to:target});
  }
  function journalLinkURL(tag, person) {
    const parameters = new URLSearchParams({section:'journal'});
    if (tag) parameters.set('tag', tag);
    if (person?.id) parameters.set('entity_id', person.id);
    return `/graph/?${parameters}`;
  }
  function replaceJournalURL(tag, person) {
    const target = journalLinkURL(tag, person);
    if (target !== activeURL) history.replaceState(null, '', target);
    activeURL = lastJournalURL = target;
    updateLoginLink(target);
  }
  function restoreScreen() {
    activeURL=location.pathname+location.search;
    updateLoginLink(activeURL);
    const parameters = new URLSearchParams(location.search);
    if (!$('quality').hidden && parameters.get('section') !== 'quality') { globalThis.PersonalQuality.hide(); $('workspace').hidden=false; }
    if (!location.search) {
      if (urlView.restoring) { urlView.request++; urlView.restoring=false; workspaceURL=''; }
      globalThis.PersonalJournal.show(false);
      if (!$('gifts').hidden) globalThis.PersonalGifts.reset();
      $('workspace').hidden=true;
      showNavigation('home');
      document.title='Accueil · Personal Memory';
      globalThis.PersonalHome.show();
      return;
    }
    if (!$('home').hidden) { globalThis.PersonalHome.hide(); $('workspace').hidden=false; }
    if (parameters.get('section') === 'quality') {
      if (urlView.restoring) { urlView.request++; urlView.restoring=false; workspaceURL=''; }
      globalThis.PersonalJournal.show(false);
      if (!$('gifts').hidden) globalThis.PersonalGifts.reset();
      $('workspace').hidden=true;
      showNavigation('quality');
      document.title='Qualité du graphe · Personal Memory';
      return globalThis.PersonalQuality.show(parameters.get('category'));
    }
    if (parameters.get('section') === 'gifts') {
      if (urlView.restoring) { urlView.request++; urlView.restoring=false; workspaceURL=''; }
      globalThis.PersonalJournal.show(false);
      $('workspace').hidden=true;
      $('open-gifts').setAttribute('href', activeURL);
      showNavigation('gifts');
      document.title='Cadeaux · Personal Memory';
      return globalThis.PersonalGifts.show(parameters);
    }
    if (!$('gifts').hidden) {
      globalThis.PersonalGifts.reset();
      $('workspace').hidden=false;
    }
    const journal = parameters.get('section') === 'journal';
    if (journal) {
      if (urlView.restoring) { urlView.request++; urlView.restoring=false; workspaceURL=''; }
      lastJournalURL = activeURL;
      showNavigation('journal');
      document.title='Journal · Personal Memory';
      const id = parameters.get('entity_id');
      globalThis.PersonalJournal.show(true, parameters.get('tag') || '', GraphURL.uuid(id) ? id : '');
      return;
    }
    globalThis.PersonalJournal.show(false);
    if(urlView.restoring||activeURL!==workspaceURL)return restoreGraphURL(location.search);
    showNavigation(state.view==='tree'?'tree':'explorer');
    urlView.last ??= urlSnapshot();
    scheduleGraphURL();
  }
  function navigateApp(target) {
    if (editingBlocksNavigation()) return;
    pushAppURL(target);
    return restoreScreen();
  }
  const entityURL = id => '/graph/?' + new URLSearchParams({ v:'1', root:id, detail:'1' });
  /** Ouvre la fiche ou les sources d’un signal, avec un retour vers la liste d’origine. */
  async function openQualityItem(item, { history, back }) {
    const returnTo = { label:'Revenir aux signalements', action:() => navigateApp(back) };
    const opened = navigateApp(item.entity_id ? entityURL(item.entity_id) : EXPLORER_URL);
    const request = urlView.request;
    detailReturn = returnTo;
    if (!history && !urlView.restoring) { setPanel('detail',true); renderDetail(); }
    await opened;
    if (!history || request !== urlView.request || $('workspace').hidden) return;
    setPanel('search',false);
    setPanel('detail',true);
    showHistory(item.category, { id:item.id, kind:item.kind, type:item.label, text:item.label }, returnTo);
  }
  /** Corrige une possession sans quitter la liste : une fiche peut contenir des centaines de relations. */
  async function correctQualityItem(item, refresh) {
    const visible = () => !$('quality').hidden && !v3.open;
    try {
      const { current } = await api('history', { category:'assertion', id:item.id, limit:1 });
      const ids = [...new Set([current.subject_id, current.object_id, current.context_id].filter(Boolean))];
      const profiles = await Promise.all(ids.map(id => api(`entities/${encodeURIComponent(id)}`, { limit:1, graph_limit:1 })));
      if (!visible()) return;
      for (const { entity } of profiles) state.entities.set(entity.id, { ...state.entities.get(entity.id), ...entity });
      const dialog = $('fact-editor');
      editRelation(current, null, { dialog, refresh, successMessage:'Relation corrigée.' });
      const label = propertyPresentation(current.type, 'statut').label;
      [...dialog.querySelectorAll('select')].find(field => field.getAttribute('aria-label') === label)?.focus();
    } catch (error) { if (visible()) notify(error.message, { tone:'error' }); }
  }
  /** Saisit la date de naissance d’une personne signalée, sans quitter la liste. */
  function addQualityBirth(item, refresh) {
    addAttribute({ id:item.entity_id, name:item.label, kind:item.kind }, {
      type:'birth_date', note:item.detail && `Année estimée enregistrée : ${item.detail}.`,
      dialog:$('fact-editor'), refresh, successMessage:'Date de naissance ajoutée.',
    });
  }
  function openJournalEntity(entity,target) {
    pushAppURL(target);
    updateLoginLink(target);
    globalThis.PersonalJournal.show(false);
    state.view='graph';
    urlView.openDetail=true;
    urlView.last=null;
    $('open-explorer').setAttribute('href',target);
    return selectEntity(entity.id,{reset:true,focus:true,entity});
  }
  function setupGraphURL() {
    urlView.enabled=true;
    activeURL=location.pathname+location.search;
    updateLoginLink(activeURL);
    for (const link of [$('open-explorer'),$('open-journal'),$('open-tree'),$('open-gifts'),$('app-home')]) followLink(link,async event=>{
      const destination=link;
      if(destination.hasAttribute('aria-current'))return;
      const home=destination.id==='app-home';
      const journal=destination.id==='open-journal';
      const gifts=destination.id==='open-gifts';
      syncGraphURL();
      const target=journal && lastJournalURL || destination.getAttribute('href');
      pushAppURL(target);
      await restoreScreen();
      if (event.detail!==0 || activeURL!==target) return;
      if (gifts) $('gift-title').focus({preventScroll:true});
      else if (home) $('home-title').focus({preventScroll:true});
      else if (!journal) {
        const title=state.view==='tree' && family.root ? $('toggle-search') : $('graph-title');
        ($('exploration').inert ? $('search') : title).focus({preventScroll:true});
      }
    });
    $('new-exploration').addEventListener('click',async event=>{
      if(editingBlocksNavigation() || (!state.root && !family.root))return;
      const menu=event.currentTarget.closest('.workspace-menu');
      if(menu)menu.open=false;
      syncGraphURL();
      const target=state.view==='tree'?TREE_URL:EXPLORER_URL;
      pushAppURL(target);
      await restoreScreen();
      v2.history.length=0; $('undo').disabled=true;
      $('search').value=''; $('search-sort').value='auto';
      if (state.view!=='tree') $('search-kind').value='';
      setPanel('search',true);
      search(); $('search').focus({preventScroll:true});
    });
    window.addEventListener('popstate',()=>{
      if(editingBlocksNavigation()){history.pushState(null,'',activeURL);return;}
      if(!$('app-navigation').hidden)restoreScreen();
      else updateLoginLink(location.pathname+location.search);
    });
    $('copy-view-link').addEventListener('click',async()=>{
      syncGraphURL();if($('copy-view-link').disabled)return;
      try {await navigator.clipboard.writeText(location.href);$('view-link-fallback').hidden=true;notify('Lien de la vue copié.',{tone:'success'});}
      catch {$('view-link-fallback').hidden=false;const box=$('view-link-text');box.value=location.href;box.focus();box.select();notify('Copiez le lien sélectionné.');}
    });
    $('close-view-link').addEventListener('click',()=>{
      $('view-link-fallback').hidden=true;
      const copy=$('copy-view-link');
      (copy.getClientRects().length ? copy : $('graph-view-links').querySelector('.view-links-trigger')).focus();
    });
    $('clear-url-filters').addEventListener('click',()=>{
      if(editingBlocksNavigation())return;
      urlView.blocked=false;urlView.issues=[];restoreDisplay({shared:true,properties:[],kinds:[],relations:[],direction:'both'});setTemporal(null);renderGraph();renderDetail();
    });
    $('retry-url-view').addEventListener('click',()=>{
      if(editingBlocksNavigation())return;
      if(urlView.blocked||!state.root){restoreGraphURL(urlView.source);return;}
      urlView.issues=[];for(const id of state.expanded)loadFilteredConnections(id,true);renderGraph();
    });
  }
  function setupPropertyFilters() {
    $('relation-direction').addEventListener('change',()=>{if(editingBlocksNavigation())return;display.direction=$('relation-direction').value;renderGraph();});
    const type=$('property-filter-type'),property=$('property-filter-name'),op=$('property-filter-op'),value=$('property-filter-value');
    type.addEventListener('change',renderPropertyFilterChoices);
    property.addEventListener('change',()=>{
      const definition=state.schema.find(t=>t.category==='relation'&&t.name===type.value)?.properties?.[property.value];
      value.placeholder=definition?.value_type==='boolean'?'true ou false':definition?.value_type==='number'?'Nombre':definition?.value_type==='date'?'AAAA, AAAA-MM ou AAAA-MM-JJ':'Valeur exacte';
      for(const option of op.options)option.disabled=definition?.value_type!=='number'&&!['eq','ne'].includes(option.value);
      if(op.selectedOptions[0]?.disabled)op.value='eq';
    });
    $('add-property-filter').addEventListener('click',()=>{
      if(editingBlocksNavigation())return;
      if(!type.value||!property.value){notify('Choisissez un type de relation et une propriété.');return;}
      if(display.properties.filter(p=>p.type===type.value).length>=4){notify('Quatre comparaisons au maximum par type de relation.');return;}
      const next={type:type.value,name:property.value,op:op.value,value:value.value};
      display.properties=display.properties.filter(p=>!(p.type===next.type&&p.name===next.name&&p.op===next.op));display.properties.push(next);
      renderGraph();
    });
  }
  function renderPropertyFilterChoices() {
    const type=$('property-filter-type'),property=$('property-filter-name');
    const previous=type.value;
    setOptions(type,state.schema.filter(t=>t.category==='relation'&&Object.keys(t.properties||{}).length).map(t=>[t.name,relationLabel(t.name)]),'Choisir une relation');
    if([...type.options].some(o=>o.value===previous))type.value=previous;
    const definition=state.schema.find(t=>t.category==='relation'&&t.name===type.value);
    setOptions(property,Object.keys(definition?.properties||{}).map(name=>[name,propertyPresentation(type.value,name).label]),'Choisir une propriété');
    $('relation-direction').value=display.direction;
    const list=$('active-property-filters');list.replaceChildren();
    for(const filter of display.properties) {
      const row=text('div','','property-filter-row');row.append(text('span',`${relationLabel(filter.type)} · ${propertyPresentation(filter.type,filter.name).label} ${({eq:'=',ne:'≠',lt:'<',lte:'≤',gt:'>',gte:'≥'})[filter.op]} ${filter.value}`),button('Retirer',()=>{if(editingBlocksNavigation())return;display.properties=display.properties.filter(p=>p!==filter);renderGraph();},'quiet'));list.append(row);
    }
  }

  function snapshotPresentation() {
    return { root: state.root, selected: state.selected, expanded: [...state.expanded], visible: [...v2.visible], reveals:[...v2.reveals].map(([id, keys]) => [id,[...keys]]), hidden: [...v2.hidden], pins: [...v2.pins], positions: [...state.layoutPositions], filters: displaySnapshot(), zoom: state.zoom, panX: state.panX, panY: state.panY, view: state.view, graphScope:state.graphScope, family: family.root ? { root:family.root, filters:{...family.filters}, expandAll:family.expandAll, expanded:[...family.expanded], collapsed:[...family.collapsed], foldedRelatives:[...family.foldedRelatives], openedRelatives:[...family.openedRelatives], colors:family.colors, cardFields:{...family.cardFields}, generations:family.generations, allUnions:family.allUnions, zoom:family.zoom } : null, camera: { center: { ...state.layoutCenter }, baseZoom: state.baseZoom } };
  }
  function checkpoint() {
    if (v2.restoring || !state.root) return;
    v2.history.push({ presentation: snapshotPresentation(), entities: new Map(state.entities), profiles: new Map(state.profiles), assertionIds: new Set(state.assertionIds), memoryIds: new Set(state.memoryIds) });
    if (v2.history.length > 8) v2.history.shift();
    $('undo').disabled = false;
  }
  function applyPresentation(p) {
    family.controller?.abort(); family.epoch++; family.loading=false; family.error='';
    family.cardFields={...p.family?.cardFields};
    family.generations=p.family?.generations ?? 2;
    family.allUnions=p.family?.allUnions===true;
    family.foldedRelatives=[...(p.family?.foldedRelatives || [])];
    family.openedRelatives=[...(p.family?.openedRelatives || [])];
    if (p.family) { family.root=p.family.root; family.filters=familyFilters(p.family); family.expandAll=p.family.expandAll===true; family.expanded=new Set(p.family.expanded); family.collapsed=new Set(p.family.collapsed); family.colors=p.family.colors!==false; family.zoom=p.family.zoom; family.center=true; family.firstFrame=false; family.overview=false; const person=state.entities.get(family.root); if(person)family.people.set(person.id,person); }
    else if(p.view==='tree') { family.root=''; family.expandAll=false; family.center=true; }
    state.root = p.root; state.selected = p.selected; state.expanded = new Set(p.expanded); v2.visible = new Set(p.visible); v2.hidden = new Set(p.hidden); v2.pins = new Set(p.pins); state.layoutPositions = new Map(p.positions); state.zoom = p.zoom; state.panX = p.panX; state.panY = p.panY; state.view = p.view; v2.edge = null; v2.manualCamera = Boolean(p.camera); if (p.camera) { state.layoutCenter = { ...p.camera.center }; state.baseZoom = p.camera.baseZoom; }
    state.graphScope = p.graphScope || 'all'; defaultShared = false;
    urlView.exact=new Map((p.reveals||[]).map(([id,keys])=>[id,new Set(keys)]));
    setTemporal(p.filters.temporal || null);
    v2.reveals = p.reveals ? new Map(p.reveals.map(([id,keys]) => [id,new Set(keys)])) : new Map();
    for (const id of state.expanded) if (!v2.reveals.has(id)) v2.reveals.set(id, connectionKeys(id));
    updateTypeOptions(); restoreDisplay(p.filters);
    $('view-graph').setAttribute('aria-pressed', p.view === 'graph'); $('view-list').setAttribute('aria-pressed', p.view === 'list');
  }
  function undoExploration() {
    if (editingBlocksNavigation()) return;
    const saved = v2.history.pop(); if (!saved) return;
    state.generation++; state.selectionRequest++; state.busy.clear(); state.entities = saved.entities; state.profiles = saved.profiles; state.assertionIds = saved.assertionIds; state.memoryIds = saved.memoryIds;
    applyPresentation(saved.presentation); $('undo').disabled = !v2.history.length; setPanel('detail', true); renderGraph(); renderDetail(); renderSearch(); notify('Disposition précédente restaurée.');
  }
  function syncMobilePanels() {
    if (typeof innerWidth === 'undefined') return;
    const searchPanel = $('search-panel');
    const mobile = innerWidth <= 700, searchOpen = !searchPanel.hidden, detailOpen = !$('detail').hidden;
    if (mobile && searchOpen && state.view === 'tree') {
      searchPanel.setAttribute('role', 'dialog');
      searchPanel.setAttribute('aria-modal', 'true');
    } else {
      searchPanel.removeAttribute('role');
      searchPanel.removeAttribute('aria-modal');
    }
    $('exploration').inert = mobile && (searchOpen || detailOpen);
    const preview = $('selection-preview');
    if (!preview) return;
    const categoryRoot=state.view==='graph' && state.graphScope.startsWith('kind:') && state.selected===state.root;
    preview.hidden = !mobile || searchOpen || detailOpen || !state.selected || state.view === 'tree' || categoryRoot || (state.view === 'graph' && state.graphScope === 'categories');
    preview.classList.toggle('is-root',state.selected===state.root);
    preview.inert = mobile && (searchOpen || detailOpen);
    if (!preview.hidden) {
      const entity = state.entities.get(state.selected);
      const name = text('strong', entity?.name || 'Identité sélectionnée');
      const actions = text('div', '', 'preview-actions');
      append(actions, button('Lire la fiche', () => { setPanel('detail', true); focusSelection({focus:true}); }, 'primary'), button('Relations', () => showConnections(state.selected), 'secondary'));
      preview.replaceChildren(name, actions);
    }
    const detail = $('detail');
    if (mobile && detailOpen) detail.setAttribute('role', 'dialog'); else detail.removeAttribute?.('role');
  }
  function setPanel(name, open) {
    if (name === 'detail' && !open && v3.open) { notify('Terminez ou annulez le formulaire avant de fermer la fiche.'); return; }
    if (name === 'detail' && open && typeof innerWidth !== 'undefined' && innerWidth <= 1200) closeDisplay();
    if (name === 'search' && open && innerWidth <= 1200) { if(editingBlocksNavigation())return; setPanel('detail',false); }
    if (name === 'detail' && open && typeof innerWidth !== 'undefined' && innerWidth <= 700) {
      $('search-panel').hidden = true; $('workspace').classList.toggle('search-closed', true); $('toggle-search').setAttribute('aria-expanded', 'false');
    }
    $('workspace').classList.toggle(`${name}-closed`, !open); $(name === 'search' ? 'search-panel' : 'detail').hidden = !open;
    $(`toggle-${name}`).setAttribute('aria-expanded', String(open));
    if (name==='search' && open && state.searchQuery?.kind!==(state.view==='tree'?'person':$('search-kind').value)) search();
    syncMobilePanels();
    if (!open && $(name === 'search' ? 'search-panel' : 'detail').contains?.(document.activeElement)) {
      const control=$(`toggle-${name}`);
      const target=state.view==='tree' && name==='detail' && !$('family-options').open
        ? $('family-options').querySelector('summary') : control;
      target.focus?.({preventScroll:true});
    }
    if (typeof requestAnimationFrame === 'function') requestAnimationFrame(() => { if (state.root) transformGraph(); });
  }
  function connectionKeys(id) {
    const keys = new Set(), p = explorationProfile(id); if (!p) return keys;
    for (const a of p.assertions) if (a.kind === 'relation' && (a.subject_id === id || a.object_id === id) && v2.visible.has(`a:${a.id}`)) keys.add(`a:${a.id}`);
    for (const m of p.memories) if ((m.entities || []).some(e => e.id === id)) for (const e of m.entities || []) { const key = `m:${[id,e.id].sort().join(':')}`; if (e.id !== id && v2.visible.has(key)) keys.add(key); }
    return keys;
  }
  function revealConnections(id, keys = null, preserveRule = false) {
    const p = explorationProfile(id); if (!p) return;
    if(!preserveRule&&!urlView.restoring)urlView.exact.delete(id);
    state.expanded.add(id);
    for (const a of p.assertions) if (a.kind === 'relation' && (a.subject_id === id || a.object_id === id) && (!keys || keys.has(`relation:${a.type}`))) v2.visible.add(`a:${a.id}`);
    if (!keys || keys.has('shared')) for (const m of p.memories) if ((m.entities || []).some(e => e.id === id)) for (const e of m.entities || []) if (e.id !== id) v2.visible.add(`m:${[id, e.id].sort().join(':')}`);
    const previous = v2.reveals.get(id) || new Set();
    for (const key of connectionKeys(id)) if (!keys || (key.startsWith('m:') ? keys.has('shared') : keys.has(`relation:${p.assertions.find(a => `a:${a.id}` === key)?.type}`))) previous.add(key);
    if(urlView.exact.has(id)){const allowed=urlView.exact.get(id);v2.reveals.set(id,new Set([...previous].filter(key=>allowed.has(key))));}
    else v2.reveals.set(id, previous);
  }
  function collapseDevelopment(id) {
    if (editingBlocksNavigation()) return;
    checkpoint(); state.expanded.delete(id); v2.reveals.delete(id); urlView.exact.delete(id); urlView.profiles.delete(id);urlView.pending.delete(id);
    v2.visible = new Set([...v2.reveals.values()].flatMap(keys => [...keys]));
    renderGraph(); renderDetail(); notify('Voisinage replié. Les autres voisinages explorés restent accessibles.');
  }
  function reorganizeNeighborhood(id) {
    if (editingBlocksNavigation()) return;
    checkpoint(); const data = graphData();
    const neighbors = new Set(data.edges.filter(e => e.from === id || e.to === id).flatMap(e => [e.from,e.to]));
    for (const peer of neighbors) if (peer !== id && peer !== state.root && !v2.pins.has(peer) && !state.expanded.has(peer)) state.layoutPositions.delete(peer);
    renderGraph(); notify('Voisinage réorganisé ; les positions épinglées et les autres développements sont conservés.');
  }
  async function neighborhood(id) {
    const generation = state.generation;
    try { const summary = await api(`entities/${encodeURIComponent(id)}/neighbors`); if (generation !== state.generation) return null; v2.neighborhoods.set(id, summary); return summary; }
    catch (error) { if (generation === state.generation) throw error; return null; }
  }
  async function loadCompleteProfile(id, generation, alive = () => true, options = {}) {
    const sections = options.sections || ['assertions', 'memories'];
    if (!state.profiles.has(id)) { const p = await api(`entities/${encodeURIComponent(id)}`, { limit: 20, graph_limit: 20 }); if (generation !== state.generation || !alive()) return; mergeProfile(p); }
    for (let page = 0; page < 100 && generation === state.generation && alive(); page++) {
      const p = state.profiles.get(id);
      const section = sections.includes('assertions') && p.assertionCursor && !p.assertionBudgetHit && state.assertionIds.size < LIMIT.items ? 'assertions' : sections.includes('memories') && p.memoryCursor && !p.memoryBudgetHit && state.memoryIds.size < LIMIT.items ? 'memories' : null;
      if (!section) return;
      const cursor = section === 'assertions' ? p.assertionCursor : p.memoryCursor;
      const data = await api(`entities/${encodeURIComponent(id)}`, { limit: 20, graph_limit: 20, [section === 'assertions' ? 'graph_cursor' : 'cursor']: cursor });
      if (generation !== state.generation || !alive()) return;
      mergeProfile(data, section); options.onPage?.();
    }
  }
  async function exploreAround(id) {
    if (editingBlocksNavigation() || state.busy.has(`${id}:connections`)) return;
    checkpoint(); const generation = state.generation;
    urlView.exact.delete(id);
    state.expanded.add(id); state.busy.add(`${id}:connections`);
    if (innerWidth <= 1200) { setPanel('detail', false); $('graph').focus({preventScroll:true}); }
    const refresh = () => {
      if (!state.expanded.has(id)) return;
      revealConnections(id,null,true); renderGraph(); renderDetail();
    };
    refresh();
    try {
      await loadCompleteProfile(id, generation, () => state.expanded.has(id), { onPage: refresh, sections:display.properties.length ? (display.shared?['memories']:[]) : ['assertions','memories'] });
      if (generation !== state.generation || !state.expanded.has(id)) return;
      refresh();
    } catch (error) {
      if (generation === state.generation && state.expanded.has(id)) notify(`Exploration incomplète. Réessayez avec « Explorer autour de cette identité » ou chargez la suite dans la fiche. ${error.message}`, true);
    } finally {
      if (generation === state.generation) { state.busy.delete(`${id}:connections`); refresh(); renderGraph(); renderDetail(); }
    }
  }
  function displaySnapshot() {
    return { kinds:[...display.kinds], relations:[...display.relations], direction:display.direction, properties:display.properties.map(p=>({...p})), kind:display.kind, relation:display.relation, hiddenKinds:[...display.hiddenKinds], hiddenRelations:[...display.hiddenRelations], shared:display.shared, edgeProperties:copyEdgeProperties(display.edgeProperties), temporal:temporalSnapshot() };
  }
  function restoreDisplay(filters) {
    display.kinds=filters.kinds||[];display.relations=filters.relations||[];display.direction=filters.direction||'both';display.properties=(filters.properties||[]).map(p=>({...p}));
    display.kind = filters.kind || ''; display.relation = filters.relation || '';
    display.hiddenKinds = new Set(filters.hiddenKinds || []); display.hiddenRelations = new Set(filters.hiddenRelations || []);
    display.shared = filters.shared; $('shared-memories').checked = display.shared;
    if (filters.edgeProperties !== undefined && validEdgeProperties(filters.edgeProperties)) {
      display.edgeProperties = copyEdgeProperties(filters.edgeProperties);
      storeEdgeProperties();
    }
  }
  function displayAllows(group, value) {
    return group === 'kinds' ? (!display.kind || display.kind === value) && (!display.kinds.length || display.kinds.includes(value)) && !display.hiddenKinds.has(value) : (!display.relation || display.relation === value) && (!display.relations.length || display.relations.includes(value)) && !display.hiddenRelations.has(value);
  }
  function displayGroups() {
    const data = graphData(true, true), kinds = new Map(), relations = new Map();
    for (const entity of data.allNodes) kinds.set(entity.kind, (kinds.get(entity.kind) || 0) + 1);
    for (const edge of data.allEdges) if (!edge.shared) relations.set(edge.label, (relations.get(edge.label) || 0) + 1);
    // Keep unchecked choices available even if a branch has since been folded.
    for (const kind of display.kinds) if (!kinds.has(kind)) kinds.set(kind,0);
    for (const type of display.relations) if (!relations.has(type)) relations.set(type,0);
    for (const kind of display.hiddenKinds) if (!kinds.has(kind)) kinds.set(kind, 0);
    for (const type of display.hiddenRelations) if (!relations.has(type)) relations.set(type, 0);
    return { kinds, relations, shared:data.allEdges.filter(edge => edge.shared).length };
  }
  function setDisplayChoice(group, value, checked) {
    if (editingBlocksNavigation()) { renderDisplay(); return; }
    checkpoint();
    const legacy = group === 'kinds' ? 'kind' : 'relation', hidden = group === 'kinds' ? display.hiddenKinds : display.hiddenRelations;
    const include=group==='kinds'?'kinds':'relations';
    if(display[include].length){for(const key of displayGroups()[group].keys())if(!display[include].includes(key))hidden.add(key);display[include]=[];}
    if (display[legacy]) {
      for (const key of displayGroups()[group].keys()) if (key !== display[legacy]) hidden.add(key);
      display[legacy] = '';
    }
    if (checked) hidden.delete(value); else hidden.add(value);
    renderGraph();
  }
  function setDisplayGroup(group, checked) {
    if (editingBlocksNavigation()) return;
    const values = [...displayGroups()[group].keys()];
    if (!values.length || values.every(value => displayAllows(group, value) === checked)) return;
    checkpoint();
    if (group === 'kinds') { display.kinds=[]; display.kind = ''; display.hiddenKinds = new Set(checked ? [] : values); }
    else { display.relations=[]; display.relation = ''; display.hiddenRelations = new Set(checked ? [] : values); }
    renderGraph();
  }
  function renderDisplay() {
    if(urlView.enabled)renderPropertyFilterChoices();
    positionDisplay();
    const groups = displayGroups();
    for (const group of ['kinds','relations']) {
      const container = $(`display-${group}`), label = group === 'kinds' ? kindLabel : relationLabel;
      const entries = [...groups[group]].sort(([a],[b]) => label(a).localeCompare(label(b), 'fr'));
      const signature = JSON.stringify(entries);
      if (container.dataset.signature !== signature) {
        const focused = container.contains(document.activeElement) ? document.activeElement.dataset.value : null;
        container.replaceChildren(); container.dataset.signature = signature;
        for (const [value,count] of entries) {
          const row = text('label', '', 'display-choice'), check = document.createElement('input');
          check.type = 'checkbox'; check.dataset.value = value; check.setAttribute('aria-label', label(value));
          check.addEventListener('change', () => setDisplayChoice(group, value, check.checked));
          append(row, check, text('span', label(value)), text('small', String(count))); container.append(row);
          if (value === focused) check.focus({preventScroll:true});
        }
        if (!entries.length) container.append(text('p', 'Aucun type dans les voisinages explorés.', 'detail-note'));
      }
      for (const check of container.querySelectorAll('input')) check.checked = displayAllows(group, check.dataset.value);
      const selected = entries.filter(([value]) => displayAllows(group, value)).length;
      $(`display-${group}-all`).disabled = selected === entries.length;
      $(`display-${group}-none`).disabled = selected === 0;
    }
    $('shared-memories').checked = display.shared; $('display-shared-count').textContent = String(groups.shared);
    renderEdgePropertyChoices(groups);
    const data = graphData();
    $('display-status').textContent = `${data.totalNodes} identité${data.totalNodes > 1 ? 's' : ''} et ${data.totalEdges} lien${data.totalEdges > 1 ? 's' : ''} correspondent à l’affichage.${data.partial ? ' Chargement partiel : suite disponible dans les fiches.' : ''} Compteurs par type toutes périodes, avant limites d’affichage.`;
  }
  function renderEdgePropertyChoices(groups) {
    const types = [...groups.relations.keys()].sort((a,b) => relationLabel(a).localeCompare(relationLabel(b), 'fr'));
    const edges = graphData(true, true).allEdges;
    const entries = types.map(type => {
      const names = new Set(Object.keys(state.schema.find(t => t.category === 'relation' && t.name === type)?.properties || {}));
      for (const edge of edges) if (!edge.shared && edge.label === type) for (const assertion of edge.assertions || [edge.assertion]) for (const name of Object.keys(assertion?.properties || {})) names.add(name);
      for (const name of edgePropertyNames(type)) names.add(name);
      return [type, [...names].sort((a,b) => propertyPresentation(type,a).label.localeCompare(propertyPresentation(type,b).label,'fr'))];
    }).filter(([,names]) => names.length);
    const select = $('display-property-type'), container = $('display-edge-properties');
    const optionsSignature = JSON.stringify(entries.map(([type]) => type));
    if (select.dataset.signature !== optionsSignature) {
      const previous = select.value; select.replaceChildren(); select.dataset.signature = optionsSignature;
      for (const [type] of entries) select.add(new Option(relationLabel(type), type));
      if (entries.some(([type]) => type === previous)) select.value = previous;
    }
    select.disabled = !entries.length;
    const type = select.value, names = entries.find(([value]) => value === type)?.[1] || [];
    const signature = JSON.stringify([type, names.map(name => [name, propertyPresentation(type,name)])]);
    if (container.dataset.signature !== signature) {
      container.replaceChildren(); container.dataset.signature = signature;
      for (const name of names) {
        const property = propertyPresentation(type,name), row = text('label','','display-choice'), check = document.createElement('input');
        check.type = 'checkbox'; check.dataset.property = name; check.setAttribute('aria-label', property.label);
        if (property.description) row.title = property.description;
        check.addEventListener('change', () => {
          if (editingBlocksNavigation()) { renderDisplay(); return; }
          const selected = edgePropertyNames(type);
          checkpoint();
          display.edgeProperties = Object.fromEntries([...Object.entries(display.edgeProperties).filter(([key]) => key !== type), [type, check.checked ? [...selected, name] : selected.filter(value => value !== name)]]);
          storeEdgeProperties(); renderGraph();
        });
        append(row, check, text('span',property.label)); container.append(row);
      }
      if (!names.length) container.append(text('p','Aucune propriété disponible sur les relations des voisinages explorés.','detail-note'));
    }
    const selected = edgePropertyNames(type);
    for (const check of container.querySelectorAll('input')) check.checked = selected.includes(check.dataset.property);
    $('display-properties-status').textContent = names.length ? `${selected.length} propriété${selected.length > 1 ? 's' : ''} sélectionnée${selected.length > 1 ? 's' : ''} pour ce type de relation.` : '';
  }
  function positionDisplay() {
    const options = document.querySelector('.exploration-options');
    const top = options.getBoundingClientRect().bottom - $('exploration').getBoundingClientRect().top + 8;
    $('filters').style.setProperty('--display-top', `${top}px`);
  }
  function closeDisplay() {
    $('filters').hidden = true; $('toggle-filters').setAttribute('aria-expanded','false');
  }
  function closePeriod() {
    $('period-panel').hidden = true; $('toggle-period').setAttribute('aria-expanded','false');
  }
  function renderRelation(edge) {
    const intro = text('div', '', 'detail-intro'); const top = text('div', '', 'detail-topline'); append(top, text('span', edge.shared ? 'Souvenir partagé' : 'Relation documentée'), button('Fermer', () => setPanel('detail', false), 'quiet'));
    append(intro, top, text('h2', `${edge.shared ? edge.label : relationLabel(edge.label)}${edge.assertions?.length > 1 ? ` · ${edge.assertions.length} relations` : ''}`)); const line = text('p', '', 'relation-endpoints'); append(line, entityLink(edge.from), text('span', edge.shared ? ' ↔ ' : ' → '), entityLink(edge.to)); intro.append(line);
    if (edge.shared) intro.append(text('p', 'Ces identités sont mentionnées dans le même souvenir. Aucune relation factuelle supplémentaire n’est déduite.', 'detail-note'));
    const content = text('section', '', 'detail-section'); content.append(text('h3', edge.shared ? `Souvenirs communs chargés (${edge.memories.length})` : 'Périodes et contexte'));
    if (edge.shared) edge.memories.forEach(m => content.append(memoryEntry(m))); else (edge.assertions || [edge.assertion]).forEach(a => content.append(assertionEntry(a)));
    top.remove();
    $('detail').replaceChildren(...(top ? [top] : []), intro, content);
  }
  function showRelation(edge) { if (v3.open) { notify('Terminez ou annulez le formulaire en cours.'); return; } v2.edge = edge; setPanel('detail', true); renderDetail(); updateGraphDetail(); if (innerWidth < 850) $('detail').scrollIntoView({ block: 'start', behavior: 'instant' }); }
  function spotlight(id, data) {
    const related = new Set([id]); if (id) data.edges.filter(e => e.from === id || e.to === id).forEach(e => { related.add(e.from); related.add(e.to); });
    document.querySelectorAll('.graph-node').forEach(node => node.classList.toggle('dimmed', !!id && !related.has(node.dataset.entity)));
    document.querySelectorAll('.graph-connection').forEach(edge => edge.classList.toggle('dimmed', !!id && edge.dataset.from !== id && edge.dataset.to !== id));
  }
  function readSavedViews() {
    try { const data = JSON.parse(localStorage.getItem(VIEW_STORAGE) || '[]'); v2.saved = Array.isArray(data) ? data.slice(0, 12).filter(v => typeof v.name === 'string' && v.name.length <= 60 && validPresentation(v.presentation)) : []; } catch { v2.saved = []; }
    renderSavedViews();
  }
  function validPresentation(p) {
    const id = x => typeof x === 'string' && /^[0-9a-f-]{36}$/i.test(x);
    for (const key of ['hiddenKinds','hiddenRelations']) if (p?.filters?.[key] !== undefined && (!Array.isArray(p.filters[key]) || p.filters[key].length > 1000 || !p.filters[key].every(value => typeof value === 'string' && value.length > 0 && value.length <= 160))) return false;
    if(p?.filters?.properties!==undefined&&(!Array.isArray(p.filters.properties)||p.filters.properties.length>128||!p.filters.properties.every(p=>p&&typeof p.type==='string'&&/^[A-Za-z][A-Za-z0-9_]{0,63}$/.test(p.type)&&typeof p.name==='string'&&/^[a-z][a-z0-9_]{0,63}$/.test(p.name)&&['eq','ne','lt','lte','gt','gte'].includes(p.op)&&typeof p.value==='string'&&p.value.length<=1024)))return false;
    for(const key of ['kinds','relations'])if(p?.filters?.[key]!==undefined&&(!Array.isArray(p.filters[key])||p.filters[key].length>1000||!p.filters[key].every(v=>typeof v==='string'&&/^[A-Za-z][A-Za-z0-9_]{0,63}$/.test(v))))return false;
    if(p?.filters?.direction!==undefined&&!['both','in','out'].includes(p.filters.direction))return false;
    if (p?.filters?.edgeProperties !== undefined && !validEdgeProperties(p.filters.edgeProperties)) return false;
    if (p?.graphScope !== undefined && (typeof p.graphScope !== 'string' || !/^(auto|all|categories|kind:[A-Za-z][A-Za-z0-9_]{0,63})$/.test(p.graphScope))) return false;
    if (p?.family?.expandAll !== undefined && typeof p.family.expandAll !== 'boolean') return false;
    const openedRelatives=p?.family?.openedRelatives;
    if (openedRelatives!==undefined && (!Array.isArray(openedRelatives) || openedRelatives.length>GraphURL.maxRelativeBranches || !openedRelatives.every(GraphURL.relativeBranch))) return false;
    const foldedRelatives=p?.family?.foldedRelatives;
    if (foldedRelatives!==undefined && (!Array.isArray(foldedRelatives) || foldedRelatives.length>2 || !foldedRelatives.every(key=>['children','siblings'].includes(key)))) return false;
    if (p?.family?.colors !== undefined && typeof p.family.colors !== 'boolean') return false;
    if (p?.family?.allUnions !== undefined && typeof p.family.allUnions !== 'boolean') return false;
    if (p?.family?.generations !== undefined && ![1,2,3].includes(p.family.generations)) return false;
    const cardFields=p?.family?.cardFields;
    if (cardFields!==undefined && (!cardFields || typeof cardFields!=='object' || Array.isArray(cardFields) ||
      !Object.entries(cardFields).every(([key,value])=>['birth','death'].includes(key) ? ['recorded','year','hidden'].includes(value) :
        key==='density' ? value==='compact' : ['birthName','otherGiven','birthPlace','deathPlace'].includes(key) && typeof value==='boolean'))) return false;
    if (p?.family && (!id(p.family.root) || !(p.family.filters ? typeof p.family.filters === 'object' && !Array.isArray(p.family.filters) && ['ancestors','partners','siblings','children'].every(k => typeof p.family.filters[k] === 'boolean') : ['ancestors','relatives'].includes(p.family.mode)) || !Number.isFinite(p.family.zoom) || p.family.zoom <= 0 || p.family.zoom > 1.4 || !['expanded','collapsed'].every(k => Array.isArray(p.family[k]) && p.family[k].length <= 100 && p.family[k].every(id)))) return false;
    if (p?.reveals && (!Array.isArray(p.reveals) || p.reveals.length > 80 || !p.reveals.every(row => Array.isArray(row) && row.length === 2 && id(row[0]) && Array.isArray(row[1]) && row[1].length <= 1200 && row[1].every(key => typeof key === 'string' && key.length < 100)))) return false;
    return !!p && (!p.camera || (p.camera.center && ['x','y'].every(k => Number.isFinite(p.camera.center[k]) && Math.abs(p.camera.center[k]) <= 100000) && Number.isFinite(p.camera.baseZoom) && p.camera.baseZoom > 0 && p.camera.baseZoom <= 1.35)) && id(p.root) && id(p.selected) && Array.isArray(p.expanded) && p.expanded.length <= 80 && p.expanded.every(id) && Array.isArray(p.visible) && p.visible.length <= 1200 && p.visible.every(x => typeof x === 'string' && x.length < 100) && Array.isArray(p.hidden) && p.hidden.length <= 500 && p.hidden.every(id) && Array.isArray(p.pins) && p.pins.length <= 80 && p.pins.every(id) && Array.isArray(p.positions) && p.positions.length <= 500 && p.positions.every(x => Array.isArray(x) && id(x[0]) && x[1] && ['x','y','column','row'].every(k => Number.isFinite(x[1][k]) && Math.abs(x[1][k]) <= 100000)) && p.filters && ['kind','relation'].every(k => typeof p.filters[k] === 'string' && p.filters[k].length <= 160) && typeof p.filters.shared === 'boolean' && (!p.filters.temporal || (typeof p.filters.temporal.from === 'string' && p.filters.temporal.from.length > 0 && p.filters.temporal.from.length <= 32 && typeof p.filters.temporal.to === 'string' && p.filters.temporal.to.length <= 32 && typeof p.filters.temporal.unknown === 'boolean' && typeof p.filters.temporal.start === 'string' && typeof p.filters.temporal.end === 'string' && Number.isFinite(Date.parse(p.filters.temporal.start)) && Date.parse(p.filters.temporal.end) > Date.parse(p.filters.temporal.start))) && ['zoom','panX','panY'].every(k => Number.isFinite(p[k]) && Math.abs(p[k]) < 100000) && p.zoom >= .12 && p.zoom <= 8 && ['graph','list','tree'].includes(p.view);
  }
  function storeViews() { try { localStorage.setItem(VIEW_STORAGE, JSON.stringify(v2.saved)); return true; } catch { notify('Le navigateur refuse l’enregistrement local. La vue reste disponible pour cette session.', true); return false; } }
  function renderSavedViews() {
    const nav = $('saved-views'); nav.replaceChildren(); nav.hidden=!v2.saved.length;
    for (const view of v2.saved) { const group = text('span', '', 'saved-view'); append(group, button(view.name, () => restoreView(view), 'secondary'), button('×', () => { v2.saved = v2.saved.filter(v => v !== view); storeViews(); renderSavedViews(); }, 'quiet')); group.lastChild.setAttribute('aria-label', `Supprimer la vue ${view.name}`); nav.append(group); }
  }
  async function restoreView(view) {
    if (editingBlocksNavigation()) return;
    if (v2.restoring) return; checkpoint(); const selection = state.selectionRequest + 1; v2.restoring = true; notify('Ouverture de la vue et actualisation des données…', true);
    try {
      const normalized = await normalizeTemporal(view.presentation.filters.temporal);
      if (selection !== state.selectionRequest + 1) return;
      await selectEntity(view.presentation.root, { reset: true, graphScope:'all' }); if (selection !== state.selectionRequest) return; const generation = state.generation;
      for (const id of new Set([...view.presentation.expanded, view.presentation.selected])) { await loadCompleteProfile(id, generation, () => selection === state.selectionRequest); if (generation !== state.generation || selection !== state.selectionRequest) return; }
      if(view.presentation.family?.root) { const page=await api(`entities/${encodeURIComponent(view.presentation.family.root)}/family`); if(generation!==state.generation || selection!==state.selectionRequest)return; family.people.set(page.entity.id,page.entity); }
      applyPresentation({...view.presentation, filters:{...view.presentation.filters, temporal:normalized}}); renderGraph(); renderDetail(); renderSearch(); setPanel('search', false); notify(`Vue « ${view.name} » ouverte avec les données actuelles.`);
    } catch (error) { notify(`La vue n’a pas pu être entièrement réouverte. ${error.message}`, true); }
    finally { v2.restoring = false; scheduleGraphURL(); }
  }
  function setupV2() {
    $('toggle-search').addEventListener('click', () => {setPanel('search', $('search-panel').hidden);if(!$('search-panel').hidden)$('search').focus({preventScroll:true});});
    $('toggle-detail').addEventListener('click', () => { if (editingBlocksNavigation()) return; setPanel('detail', $('detail').hidden); if (!$('detail').hidden) focusSelection({focus:true}); });
    $('toggle-filters').addEventListener('click', () => {
      if (editingBlocksNavigation()) return;
      if (!$('filters').hidden) { closeDisplay(); return; }
      $('filters').hidden=false; $('toggle-filters').setAttribute('aria-expanded','true');
      closePeriod();
      if (innerWidth<=1200) setPanel('detail',false);
      renderDisplay(); $('close-filters').focus({preventScroll:true});
    });
    $('close-period').addEventListener('click', () => { closePeriod(); $('toggle-period').focus(); });
    $('close-filters').addEventListener('click', () => { closeDisplay(); $('toggle-filters').focus(); });
    for (const [id,close] of [['period-panel',closePeriod],['filters',closeDisplay]]) {
      $(id).addEventListener('focusout',event=>{
        if (event.relatedTarget?.closest('#graph-stage, #graph-list, #graph-categories, #graph-category-toolbar')) close();
      });
    }
    $('undo').addEventListener('click', undoExploration);
    $('exploration-root').addEventListener('click',()=>selectEntity(state.root,{focus:true}));
    $('toggle-period').addEventListener('click',()=>{if(editingBlocksNavigation())return;const open=$('period-panel').hidden;$('period-panel').hidden=!open;$('toggle-period').setAttribute('aria-expanded',String(open));if(open){closeDisplay();if(innerWidth<=700)setPanel('detail',false);$('time-from').focus();}});
    document.querySelectorAll('.workspace-menu-items button:not(#new-exploration)').forEach(b=>b.addEventListener('click',()=>{const menu=b.closest('.workspace-menu');if(!menu)return;menu.open=false;menu.querySelector('summary').focus({preventScroll:true});}));
    $('reorganize').addEventListener('click', () => { if(editingBlocksNavigation())return;checkpoint(); state.layoutPositions = new Map([...state.layoutPositions].filter(([id]) => v2.pins.has(id))); v2.manualCamera = false; state.zoom = 1; state.panX = state.panY = 0; renderGraph(); });
    $('save-view').addEventListener('click', () => { $('save-view-form').hidden = false; $('view-name').value = state.entities.get(state.root)?.name?.slice(0, 60) || ''; $('view-name').focus(); });
    $('cancel-save').addEventListener('click', () => { $('save-view-form').hidden = true; });
    $('save-view-form').addEventListener('submit', event => { event.preventDefault(); if (!state.root) return; const name = $('view-name').value.trim(); if (!name) return; const presentation = snapshotPresentation(); const displayedKeys = new Set(graphData(true, true).allEdges.flatMap(e => e.sourceKeys)); presentation.visible = presentation.visible.filter(key => displayedKeys.has(key)).slice(0, 1200); presentation.pins = presentation.pins.slice(0, 80); presentation.reveals = presentation.reveals.map(([id,keys])=>[id,keys.filter(key=>presentation.visible.includes(key))]); if (!validPresentation(presentation)) { notify('Cette exploration dépasse les limites d’une vue enregistrée. Recommencez depuis un point de départ plus précis.'); return; } v2.saved = [{ name, presentation }, ...v2.saved.filter(v => v.name !== name)].slice(0, 12); const persisted = storeViews(); renderSavedViews(); $('save-view-form').hidden = true; if (persisted) notify('Vue enregistrée dans ce navigateur.'); });
    document.querySelectorAll('[data-kind]').forEach(b => b.addEventListener('click', () => { const kind = b.dataset.kind === 'device' && state.schema.some(t => t.category === 'entity' && t.name === 'equipment_group') ? 'equipment_group' : b.dataset.kind; searchByKind(kind); }));
  }

  function bundleConnections(edges) {
    const bundles = new Map();
    for (const edge of edges) {
      const key = edge.shared ? edge.id : JSON.stringify([edge.from, edge.to, edge.label]);
      if (!bundles.has(key)) bundles.set(key, { ...edge, assertions: [], sourceKeys: [] });
      const bundle = bundles.get(key); bundle.sourceKeys.push(edge.shared ? edge.id : `a:${edge.id}`); if (edge.assertion) bundle.assertions.push(edge.assertion);
    }
    return [...bundles.values()];
  }
  function timeMatch(record, filter) {
    if (!filter) return 'all';
    const start = record.time_start ? Date.parse(record.time_start) : null;
    const end = record.time_end ? Date.parse(record.time_end) : null;
    if (start === null && end === null) return filter.unknown ? 'unknown' : 'out';
    if ((start !== null && !Number.isFinite(start)) || (end !== null && !Number.isFinite(end))) return filter.unknown ? 'unknown' : 'out';
    if ((end !== null && end <= Date.parse(filter.start)) || (start !== null && start >= Date.parse(filter.end))) return 'out';
    const dates = [record.occurred_at, record.valid_from, record.valid_to].filter(Boolean);
    if (dates.some(d => d.length < 10)) return 'partial';
    if (start === null || end === null) return 'incomplete';
    return 'match';
  }
  function timeVisible(record) { return timeMatch(record, temporal.filter) !== 'out'; }
  function timeBadge(record) {
    const state = timeMatch(record, temporal.filter);
    const labels = { unknown:'Période non renseignée · compatibilité indéterminée', partial:'Date partielle · correspondance possible', incomplete:'Borne manquante · période incomplète', match:'Compatible avec la période sélectionnée' };
    return labels[state] ? text('p', labels[state], 'time-badge') : null;
  }
  function temporalCaption() {
    const f = temporal.filter;
    return f ? `${f.to ? `Du ${f.from} au ${f.to}` : `Période : ${f.from}`} · ${f.unknown ? 'périodes non renseignées incluses' : 'périodes non renseignées masquées'}` : 'Toutes périodes';
  }
  function updatePeriodControl() {
    const control=$('toggle-period'); if(!control)return;
    control.textContent=temporalCaption();control.title=temporalCaption();control.setAttribute('data-active',String(!!temporal.filter));
  }
  function temporalSnapshot() { return temporal.filter ? {...temporal.filter} : null; }
  const setTemporal = effects.setTemporal || function setTemporal(filter) {
    temporal.request++; temporal.pending = false; temporal.filter = filter ? {...filter} : null;
    $('time-from').value = filter?.from || ''; $('time-to').value = filter?.to || ''; $('time-unknown').checked = filter?.unknown ?? true;
    $('time-apply').disabled = false; $('time-status').textContent = temporalCaption(); updatePeriodControl();
  }
  async function normalizeTemporal(raw) {
    if (!raw) return null;
    if (!raw.from) throw new Error('Date nécessaire');
    const bounds = await api('period', {from:raw.from,to:raw.to || ''});
    return {from:raw.from,to:raw.to || '',unknown:raw.unknown !== false,...bounds};
  }
  function dismissTemporalHistory() {
    if (historyView?.alive()) state.selectionRequest++;
    historyView = null; v2.edge = null;
  }
  function setupTemporal() {
    $('time-form').addEventListener('submit', async event => {
      event.preventDefault(); if (editingBlocksNavigation() || v2.restoring || temporal.pending) return;
      const request = ++temporal.request, generation = state.generation;
      temporal.pending = true; $('time-apply').disabled = true; $('time-status').textContent = 'Vérification de la période…';
      try {
        const filter = await normalizeTemporal({from:$('time-from').value.trim(),to:$('time-to').value.trim(),unknown:$('time-unknown').checked});
        if (request !== temporal.request || generation !== state.generation) return;
        checkpoint(); setTemporal(filter); dismissTemporalHistory(); v2.manualCamera=false; state.zoom=1; state.panX=state.panY=0; $('period-panel').hidden=true;$('toggle-period').setAttribute('aria-expanded','false');$('toggle-period').focus?.({preventScroll:true});renderGraph(); renderDetail();
      } catch { if (request === temporal.request) $('time-status').textContent = 'Période refusée : utilisez une date réelle entre 0001 et 2200, avec une fin postérieure ou égale au début. Le filtre précédent reste appliqué.'; }
      finally { if (request === temporal.request) { temporal.pending = false; $('time-apply').disabled = false; if (generation !== state.generation) $('time-status').textContent = temporalCaption(); updatePeriodControl(); } }
    });
    $('time-clear').addEventListener('click', () => { if (editingBlocksNavigation() || v2.restoring) return; checkpoint(); setTemporal(null); dismissTemporalHistory(); v2.manualCamera=false; state.zoom=1; state.panX=state.panY=0; renderGraph(); renderDetail(); });
  }
  function historyChanges(category, before, after) {
    if (!after) return [];
    const fields = category === 'entity' ? [['name','Nom'],['given_names','Prénoms'],['family_name','Nom de famille à l’état civil'],['aliases','Alias'],['kind','Type'],['status','État'],['merged_into','Destination de fusion']] : category === 'memory' ? [['text','Texte'],['occurred_at','Date'],['valid_from','Début'],['valid_to','Fin'],['status','État'],['entities','Identités liées']] : [['type','Type'],['subject_id','De'],['object_id','Vers'],['context_id','Contexte'],['value','Valeur'],['period_label','Période'],['valid_from','Début'],['valid_to','Fin'],['status','État']];
    const normalized = (key, value) => key === 'entities' ? (value || []).map(e => [e.id, e.role]).sort((a,b) => a[0].localeCompare(b[0])) : key === 'aliases' ? [...(value || [])].sort() : value ?? '';
    const label = (key, value) => {
      if (key === 'entities') return (value || []).map(e => `${e.name || 'Identité'} (${e.role || 'rôle inconnu'})`).join(', ') || 'aucune';
      if (Array.isArray(value)) return value.join(', ') || 'aucun';
      if (key.endsWith('_id') || key === 'merged_into') return value ? state.entities.get(value)?.name || 'Identité liée' : 'aucun';
      if (key === 'status') return ({ active: 'enregistré', merged: 'fusionné' })[value] || value || 'non renseigné';
      if (key === 'kind') return kindLabel(value);
      if (typeof value === 'object' && value !== null) return JSON.stringify(value);
      return value === false ? 'Non' : value === true ? 'Oui' : String(value ?? '') || 'non renseigné';
    };
    const read = (record, key) => key === 'value' && record.value_display != null ? record.value_display : record[key];
    return fields.filter(([key]) => JSON.stringify(normalized(key,read(before,key))) !== JSON.stringify(normalized(key,read(after,key)))).map(([key,title]) => `${title} : ${label(key,read(before,key))} → ${label(key,read(after,key))}`);
  }
  function recordedDate(value) {
    const date = new Date(value);
    if (!value || !Number.isFinite(date.getTime())) return 'Date non renseignée';
    return new Intl.DateTimeFormat('fr-FR', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'Europe/Paris' }).format(date);
  }
  function recentRecords(profile) {
    return [...profile.assertions.map(record => ({ category:'assertion',record })), ...profile.memories.map(record => ({ category:'memory',record }))]
      .filter(({record}) => record.version > 1 && Number.isFinite(Date.parse(record.updated_at)))
      .sort((a,b) => Date.parse(b.record.updated_at) - Date.parse(a.record.updated_at)).slice(0,5);
  }
  function recentSection(profile) {
    const section = text('section', '', 'detail-section recent-changes'); section.append(text('h3', 'Modifications récentes'));
    const changes = recentRecords(profile);
    if (profile.entity.version > 1) section.append(button(`Identité · version ${profile.entity.version} · voir les corrections`, () => showHistory('entity', profile.entity), 'history-link'));
    for (const {category,record} of changes) {
      const row = button('', () => showHistory(category, record), 'history-link');
      const label = category === 'assertion'
        ? record.kind === 'attribute' ? attributeLabel(record.type) : record.type
        : recordKinds[record.kind];
      append(row,text('span', `${label} · version ${record.version}`),text('small',recordedDate(record.updated_at))); section.append(row);
    }
    if (!changes.length && profile.entity.version <= 1) section.append(text('p', 'Aucune correction dans les informations chargées.', 'empty-copy'));
    section.append(text('p', 'Corrections de cette fiche, parmi les pages chargées. Les dates décrivent l’enregistrement, pas la période de validité des faits.', 'detail-note'));
    return section;
  }
  function showHistory(category, current, returnTo=null) {
    if (v3.open) { notify('Terminez ou annulez le formulaire avant de consulter l’historique.'); return; }
    const request = ++state.selectionRequest, generation = state.generation, editor = v3.request;
    const alive = () => request === state.selectionRequest && generation === state.generation && editor === v3.request && !v3.open;
    historyView = { alive };
    const panel = text('section', '', 'history-panel'); const top = text('div', '', 'detail-topline');
    const title = category === 'entity' ? 'Historique de l’identité' : category === 'memory' ? 'Historique du souvenir' : 'Historique de la relation ou de l’attribut';
    const topLabel = text('span', 'Versions et sources');
    append(top,topLabel,button(returnTo?.label || 'Revenir à la fiche', () => { state.selectionRequest++; historyView=null; if(returnTo)returnTo.action();else renderDetail(); }, 'quiet')); panel.append(top);
    const heading = text('h2',title); heading.tabIndex = -1;
    const subtitle = text('p', '', 'history-subtitle');
    const recordDetails = text('div', '', 'record-details');
    panel.append(heading, subtitle, recordDetails);
    const metadata = text('p', '', 'detail-note'); panel.append(metadata);
    const provenance = text('section', '', 'detail-section current-provenance');
    const describeCurrent = () => {
      const memory = category === 'memory' ? memoryPresentation(current.text) : null;
      const isAssertion = category === 'assertion';
      const isAttribute = isAssertion && current.kind === 'attribute';
      const note = memory ? memory.note : isAssertion ? assertionProvenanceNote(current) : '';
      topLabel.textContent = isAssertion || memory ? 'Détails' : 'Versions et sources';
      heading.textContent = isAssertion && current.type
        ? (isAttribute ? attributeLabel(current.type) : relationLabel(current.type))
        : (memory && recordKinds[current.kind]) || title;
      if (isAttribute) subtitle.textContent = attributeValue(current);
      else if (category === 'entity') subtitle.textContent = current.name;
      else if (memory) subtitle.textContent = memory.body;
      else {
        subtitle.replaceChildren();
        if (current.subject_id && current.object_id) appendRelationEndpoints(subtitle, current);
      }
      recordDetails.replaceChildren();
      if (isAssertion) {
        appendAssertionMetadata(recordDetails, current, note, true);
        if (isAttribute) append(recordDetails, assertionActions(current));
      }
      if (memory) appendMemoryMetadata(recordDetails, current, returnTo?.person, true);
      recordDetails.hidden = !recordDetails.childElementCount;
      metadata.textContent = `Version actuelle : ${current.version || 1}. Les anciennes versions restent consultables ; aucune restauration n’est effectuée ici.`;
      const recorded = source(current.source, 'Déclaration enregistrée'); if (current.source?.original_text) recorded.open = true;
      provenance.replaceChildren(text('h3', 'Provenance de la version actuelle'));
      append(provenance, provenanceNote(note), recorded);
      if (current.change_source) { const correction = source(current.change_source, 'Justification de la dernière correction'); correction.open = true; provenance.append(correction); }
    }; describeCurrent();
    const list = text('div','','history-list'), status = text('p','','detail-note'); status.setAttribute('role','status');
    const more = button('Charger les versions précédentes', () => load(cursor), 'secondary more-button'); more.hidden = true;
    append(panel,provenance,list,status,more); $('detail').replaceChildren(panel); $('detail').scrollTop = 0; heading.focus({preventScroll:true});
    const entries = new Map(); let cursor = 0, pending = false;
    function draw() {
      const open = new Set([...list.querySelectorAll('.history-entry[open]')].map(row => Number(row.dataset.version)));
      const expanded = new Set([...list.querySelectorAll('.history-entry:has(.historical-state[open])')].map(row => Number(row.dataset.version)));
      const scroll = $('detail').scrollTop, first = !list.children.length;
      list.replaceChildren(); let next = current;
      for (const entry of [...entries.values()].sort((a,b) => b.version-a.version)) {
        const old = entry.payload; const row = text('details','','history-entry'); row.dataset.version = entry.version; if (open.has(entry.version)) row.open = true;
        const summary = text('summary',''); append(summary,text('strong',`Version ${entry.version} → ${entry.version+1}`),text('span',recordedDate(entry.changed_at),'period')); row.append(summary);
        const changes = historyChanges(category,old,next);
        for (const change of changes) row.append(text('p',change,'history-change'));
        if (!changes.length) row.append(text('p','Source ou métadonnées mises à jour.', 'detail-note'));
        row.append(source(entry.correction_source, 'Justification de cette modification'));
        const previous = text('details','','historical-state'); previous.append(text('summary',`Voir la version ${entry.version} complète`));
        if (category === 'entity') {
          append(previous,text('p',old.name),text('p',`Alias : ${(old.aliases || []).join(', ') || 'aucun'}`),text('p',`Type : ${kindLabel(old.kind)} · État : ${old.status === 'merged' ? 'fusionné' : 'enregistré'}`));
          if (old.merged_into) previous.append(text('p',`Fusionnée vers : ${state.entities.get(old.merged_into)?.name || 'Identité liée'}`));
          previous.append(source(old.source,'Source de cette version'));
        } else if (category === 'assertion') previous.append(assertionEntry(old,false));
        else previous.append(memoryEntry(old,false));
        if (expanded.has(entry.version)) previous.open = true; row.append(previous); list.append(row); next = old;
      }
      if (first) list.querySelector('details')?.setAttribute('open','');
      $('detail').scrollTop = scroll;
    }
    async function load(before) {
      if (pending || !alive()) return; pending = true; more.disabled = true; status.textContent = 'Chargement des versions…';
      try {
        const page = await api('history',{category,id:current.id,before_version:before || '',limit:5}); if (!alive()) return;
        if (before && page.current && page.current.version !== current.version) { cursor = 0; entries.clear(); list.replaceChildren(); throw new Error('Cette information a changé pendant la lecture. Réessayez pour actualiser l’historique.'); }
        if (!before && page.current) { current = page.current; describeCurrent(); }
        for (const item of page.items || []) entries.set(item.version,item);
        cursor = page.next_before_version || 0; draw();
        const capped = entries.size >= 100 && cursor;
        more.hidden = !cursor || !!capped; more.textContent = 'Charger les versions précédentes';
        status.textContent = capped ? '100 versions affichées. L’historique plus ancien reste conservé.' : !entries.size ? 'Aucune version précédente conservée.' : cursor ? `${entries.size} versions précédentes chargées. D’autres sont disponibles.` : 'Toutes les versions précédentes conservées sont chargées.';
      } catch (error) {
        if (!alive()) return; status.textContent = error.message; more.hidden = false; more.textContent = 'Réessayer';
      } finally { if (alive()) { pending = false; more.disabled = false; } }
    }
    load(0);
  }

  // A connection is a directed, explicit assertion. Co-mentions are not relations.
  function connectionRows(anchor, assertions, entities, {kind = '', type = '', query = ''} = {}) {
    const rows = new Map(), needle = query.trim().toLocaleLowerCase('fr');
    for (const assertion of assertions) {
      if (assertion.kind !== 'relation' || ![assertion.subject_id, assertion.object_id].includes(anchor)) continue;
      const other = assertion.subject_id === anchor ? assertion.object_id : assertion.subject_id;
      const entity = entities.get(other);
      if (!entity || (kind && entity.kind !== kind) || (type && assertion.type !== type)) continue;
      if (needle && ![entity.name, ...(entity.aliases || [])].some(value => value.toLocaleLowerCase('fr').includes(needle))) continue;
      if (!rows.has(other)) rows.set(other, {entity, assertions:[]});
      const row = rows.get(other);
      if (!row.assertions.some(a => a.id === assertion.id)) row.assertions.push(assertion);
    }
    return [...rows.values()].sort((a,b) => a.entity.name.localeCompare(b.entity.name, 'fr') || a.entity.id.localeCompare(b.entity.id));
  }
  const categoryLabels = {
    person:'Personnes', vehicle:'Véhicules', video_game:'Jeux vidéo', game_playthrough:'Parties de jeux vidéo', place:'Lieux',
    device:'Appareils', organization:'Organisations', project:'Projets', event:'Événements', animal:'Animaux', voyage:'Voyages',
    subscription:'Abonnements', equipment_group:'Groupes d’équipements', activity:'Activités', anecdote:'Anecdotes',
    class:'Classes', equipment:'Équipements', foyer:'Foyers', homelab:'Laboratoires personnels', technology:'Technologies',
    workout:'Entraînements', diploma:'Diplômes', certification:'Certifications', sport_session:'Sessions sportives',
    social_group:'Groupes sociaux', professional_role:'Rôles professionnels',
  };
  const categoryLabel = kind => Object.hasOwn(categoryLabels, kind) ? categoryLabels[kind] : kindLabel(kind);
  const categoryIcons = {
    person:'user-round', place:'map-pin', organization:'building-2', project:'briefcase-business',
    professional_role:'briefcase-business', device:'monitor', equipment:'monitor', equipment_group:'monitor',
    homelab:'monitor', technology:'monitor', foyer:'house', event:'calendar-days',
    vehicle:'car-front', video_game:'gamepad-2', game_playthrough:'gamepad-2', animal:'paw-print',
  };
  function showConnections(id, saved = {kind:'',type:'',query:'',scroll:0}) {
    if (editingBlocksNavigation()) return;
    const request = ++state.selectionRequest, generation = state.generation;
    const alive = () => request === state.selectionRequest && generation === state.generation && !v3.open;
    historyView = {alive}; v2.edge = null; setPanel('detail', true);
    const panel = text('section', '', 'connections-panel'), top = text('div', '', 'detail-topline');
    const returnToProfile = () => { state.selectionRequest++; historyView = null; detailReturn = null; selectEntity(id, {focus:true}); };
    append(top, text('span', 'Relations explicites'), button('Revenir à la fiche', returnToProfile, 'quiet'));
    const heading = text('h2', `Relations de ${state.entities.get(id)?.name || 'cette identité'}`); heading.tabIndex = -1;
    const help = text('p', `Liens directs entrants et sortants · ${temporalCaption()}. Les mentions communes dans un souvenir sont consultables dans la fiche.`, 'detail-note');
    const filters = text('div', '', 'connection-filters');
    const field = (title, controlId, tag = 'select') => { const label = text('label', title), control = document.createElement(tag); control.id = controlId; label.htmlFor = controlId; label.append(control); filters.append(label); return control; };
    const category = field('Catégorie liée', 'connection-kind'), relation = field('Nature du lien', 'connection-type'), query = field('Rechercher dans ces relations', 'connection-query', 'input'); query.type = 'search'; query.value = saved.query;
    const searchOptions = text('details', '', 'connection-search'); searchOptions.append(text('summary', 'Rechercher par nom'), query.closest('label')); filters.append(searchOptions);
    const reset = button('Effacer les filtres', () => { saved.kind = saved.type = saved.query = ''; query.value = ''; draw(); }, 'quiet'); filters.append(reset);
    const status = text('p', '', 'connection-status'); status.setAttribute('role', 'status');
    const list = text('div', '', 'connection-results'), progress = text('p', 'Chargement des relations…', 'detail-note'); progress.setAttribute('role', 'status');
    const retry = button('Charger la suite des relations', () => load(), 'secondary more-button');
    append(panel, top, heading, help, filters, status, list, progress, retry); $('detail').replaceChildren(panel); $('detail').scrollTop = 0; heading.focus({preventScroll:true});
    let pending = false;
    function draw() {
      if (!alive()) return;
      const profile = state.profiles.get(id), assertions = (profile?.assertions || []).filter(timeVisible);
      const all = connectionRows(id, assertions, state.entities);
      category.replaceChildren(new Option('Toutes catégories', ''));
      const groups = new Map(); for (const row of all) groups.set(row.entity.kind, (groups.get(row.entity.kind) || 0) + 1);
      for (const [kind, count] of [...groups].sort((a,b)=>kindLabel(a[0]).localeCompare(kindLabel(b[0]),'fr'))) category.add(new Option(`${categoryLabel(kind)} (${count})`,kind));
      // Retain a chosen filter even if a refresh or period yields no matches.
      if (saved.kind && !groups.has(saved.kind)) category.add(new Option(`${categoryLabel(saved.kind)} (0)`,saved.kind));
      category.value = saved.kind;
      const kinds = connectionRows(id, assertions, state.entities, {kind:saved.kind}), types = new Map();
      for (const row of kinds) for (const a of row.assertions) { if (!types.has(a.type)) types.set(a.type,new Set()); types.get(a.type).add(row.entity.id); }
      relation.replaceChildren(new Option('Tous les liens',''));
      for (const [type, ids] of [...types].sort((a,b)=>relationLabel(a[0]).localeCompare(relationLabel(b[0]),'fr'))) relation.add(new Option(`${relationLabel(type)} (${ids.size})`,type));
      if (saved.type && !types.has(saved.type)) relation.add(new Option(`${relationLabel(saved.type)} (0)`,saved.type));
      relation.value = saved.type;
      const rows = connectionRows(id, assertions, state.entities, saved), count = rows.reduce((sum,row)=>sum+row.assertions.length,0);
      const partial = !profile || profile.assertionCursor || profile.assertionBudgetHit || state.entities.size >= LIMIT.entities;
      status.textContent = `${rows.length} identité${rows.length !== 1 ? 's' : ''} · ${count} relation${count !== 1 ? 's' : ''}${partial ? ' · Résultats partiels' : ''}`;
      reset.hidden = !saved.kind && !saved.type && !saved.query;
      list.replaceChildren();
      for (const row of rows) {
        const article = text('article', '', 'connection-result'); article.append(text('h3', row.entity.name));
        for (const a of row.assertions) {
          const subject = state.entities.get(a.subject_id)?.name || 'Identité', object = state.entities.get(a.object_id)?.name || 'Identité';
          const line = text('p', `${subject} → ${relationLabel(a.type)} → ${object}`); line.title = a.type;
          article.append(line); appendAssertionDetails(article, a); article.append(text('p', period(a), 'period'));
        }
        article.append(button('Voir la fiche', () => {
          saved.scroll = $('detail').scrollTop;
          detailReturn = {label:`Revenir aux relations de ${state.entities.get(id)?.name || 'cette identité'}`, action:()=>showConnections(id,saved)};
          selectEntity(row.entity.id, {focus:true});
        }, 'secondary')); list.append(article);
      }
      if (!rows.length) list.append(text('p', pending ? 'Lecture des relations en cours…' : partial ? 'Aucune correspondance dans les pages chargées. Chargez la suite pour poursuivre la recherche.' : 'Aucune relation ne correspond. Essayez une autre catégorie ou effacez les filtres.', 'empty-copy'));
      retry.hidden = pending || !profile?.assertionCursor || !!profile.assertionBudgetHit || state.assertionIds.size >= LIMIT.items;
      if (!pending) progress.textContent = partial ? 'Lecture limitée : cette liste ne garantit pas que toutes les relations soient affichées. Les limites et pages restantes restent indiquées dans la fiche.' : 'Toutes les pages des relations directes sont chargées.';
    }
    async function load() {
      if (pending || !alive()) return;
      pending = true; progress.textContent = 'Chargement des relations…'; retry.hidden = true;
      try { await loadCompleteProfile(id, generation, alive, {sections:['assertions'],onPage:draw}); }
      catch { if (alive()) progress.textContent = 'Chargement interrompu. Les résultats déjà lus restent disponibles.'; }
      finally { if (alive()) { const failed = progress.textContent.startsWith('Chargement interrompu'); pending = false; draw(); if (failed) { progress.textContent = 'Chargement interrompu. Réessayez pour lire les pages restantes.'; retry.hidden = false; retry.textContent = 'Réessayer'; } } }
    }
    category.addEventListener('change',()=>{saved.kind=category.value;saved.type='';saved.scroll=0;draw();});
    relation.addEventListener('change',()=>{saved.type=relation.value;saved.scroll=0;draw();});
    query.addEventListener('input',()=>{saved.query=query.value;saved.scroll=0;draw();});
    draw(); $('detail').scrollTop = saved.scroll; load();
  }
  function graphData(ignoreTemporal = false, ignoreDisplay = false) {
    const nodeIds = new Set(state.root ? [state.root] : []); if (state.selected) nodeIds.add(state.selected);
    const edges = new Map(); let partial = false; const timeHidden = new Set();
    for (const id of state.expanded) {
      const p = explorationProfile(id); if (!p) continue; nodeIds.add(id); partial ||= Boolean(p.assertionCursor || p.assertionBudgetHit || ((ignoreDisplay || display.shared) && (p.memoryCursor || p.memoryBudgetHit)));
      if (!ignoreTemporal && temporal.filter) {
        for (const key of connectionKeys(id)) {
          if (key.startsWith('a:') && p.assertions.some(a => `a:${a.id}` === key && !timeVisible(a))) timeHidden.add(key);
          if (key.startsWith('m:') && !p.memories.some(m => timeVisible(m) && (m.entities || []).some(e => `m:${[id,e.id].sort().join(':')}` === key))) timeHidden.add(key);
        }
      }
      for (const a of p.assertions) if (a.kind === 'relation' && (ignoreTemporal || timeVisible(a)) && (a.subject_id === id || a.object_id === id) && v2.visible.has(`a:${a.id}`) && (!v2.reveals.has(id) || v2.reveals.get(id).has(`a:${a.id}`))) { nodeIds.add(a.subject_id); nodeIds.add(a.object_id); edges.set(`a:${a.id}`, { id: a.id, from: a.subject_id, to: a.object_id, label: a.type, shared: false, period: period(a), assertion: a }); }
      for (const m of p.memories) {
        if ((!ignoreTemporal && !timeVisible(m)) || !(m.entities || []).some(e => e.id === id)) continue;
        for (const e of m.entities || []) if (e.id !== id) { const pair = [id, e.id].sort(); const key = `m:${pair.join(':')}`; if (!v2.visible.has(key) || (v2.reveals.has(id) && !v2.reveals.get(id).has(key))) continue; nodeIds.add(e.id); if (!edges.has(key)) edges.set(key, { id: key, from: pair[0], to: pair[1], label: 'Souvenir partagé', shared: true, period: period(m), memories: [] }); const edge = edges.get(key); if (!edge.memories.some(item => item.id === m.id)) edge.memories.push(m); }
      }
    }
    const chosenEdges = bundleConnections(edges.values());
    let allEdges = chosenEdges.filter(e => !urlView.blocked && (ignoreDisplay || display.direction==='both' || (display.direction==='out'?state.expanded.has(e.from):state.expanded.has(e.to)))).filter(e => ignoreDisplay || (e.shared ? display.shared : displayAllows('relations', e.label)));
    let nodes = [...nodeIds].map(id => state.entities.get(id)).filter(Boolean).filter(e => ignoreDisplay || (!v2.hidden.has(e.id) && (displayAllows('kinds', e.kind) || e.id === state.root)));
    const filteredIds = new Set(nodes.map(e => e.id)); allEdges = allEdges.filter(e => filteredIds.has(e.from) && filteredIds.has(e.to));
    if ((!ignoreDisplay && (display.relation || display.relations.length || display.properties.length || display.direction!=='both' || display.hiddenRelations.size || !display.shared)) || (!ignoreTemporal && temporal.filter)) { const connected = new Set(allEdges.flatMap(e => [e.from, e.to])); nodes = nodes.filter(e => e.id === state.root || e.id === state.selected || connected.has(e.id)); }
    nodes.sort((a, b) => a.id === state.root ? -1 : b.id === state.root ? 1 : a.id === state.selected ? -1 : b.id === state.selected ? 1 : a.name.localeCompare(b.name, 'fr'));
    const eligibleKeys = new Set(allEdges.flatMap(e => e.sourceKeys));
    const filteredConnections = chosenEdges.flatMap(e => e.sourceKeys).filter(key => !eligibleKeys.has(key)).length;
    return limitGraph(nodes, allEdges, graphNodeLimit(), { partial, hasShared: chosenEdges.some(edge=>edge.shared), filteredConnections: filteredConnections + timeHidden.size });
  }
  function graphNodeLimit(desktop = LIMIT.nodes) {
    return typeof innerWidth !== 'undefined' && innerWidth <= 700 && state.view === 'graph' ? 12 : desktop;
  }
  function limitGraph(allNodes, allEdges, limit, {partial, hasShared, filteredConnections}) {
    const nodes = allNodes.slice(0, limit), visible = new Set(nodes.map(e => e.id));
    const edges = allEdges.filter(e => visible.has(e.from) && visible.has(e.to)).slice(0, LIMIT.edges);
    return { nodes, allNodes, allEdges, edges, totalNodes:allNodes.length, totalEdges:allEdges.length, partial, hasShared, filteredConnections };
  }
  function categoryGraph(data, kind) {
    const nodes = data.allNodes.filter(entity => entity.id === state.root || entity.kind === kind);
    const ids = new Set(nodes.map(entity => entity.id));
    return limitGraph(nodes, data.allEdges.filter(edge => ids.has(edge.from) && ids.has(edge.to)), graphNodeLimit(CATEGORY_NODE_LIMIT), data);
  }
  function renderCategoryOverview(root, nodes) {
    const counts = new Map();
    for (const entity of nodes) if (entity.id !== state.root) counts.set(entity.kind, (counts.get(entity.kind) || 0) + 1);
    const categories = [...counts].sort(([a],[b]) => categoryLabel(a).localeCompare(categoryLabel(b), 'fr'));
    const list = $('graph-category-list'), signature = JSON.stringify([state.root, categories]);
    const origin = $('graph-category-root');
    origin.textContent = root?.name || 'Point de départ';
    origin.setAttribute('aria-label', root ? `Voir la fiche de ${root.name}` : 'Voir la fiche du point de départ');
    $('graph-category-empty').hidden = categories.length > 0;
    $('graph-category-all').hidden = categories.length === 0;
    if (list.dataset.signature !== signature) {
      const focused = list.contains(document.activeElement) ? document.activeElement.dataset.kind : '';
      const maximum = Math.max(1, ...counts.values());
      list.replaceChildren(...categories.map(([kind, count]) => {
        const item = text('li', '');
        const choice = button('', () => changeGraphScope(`kind:${kind}`));
        choice.dataset.kind = kind;
        const icon = Object.hasOwn(categoryIcons, kind) ? categoryIcons[kind] : 'layers';
        choice.append(
          uiIcon(icon, 'graph-category-icon'),
          text('span', categoryLabel(kind), 'graph-category-name'),
          text('span', String(count), 'graph-category-count'),
          volumeIndicator(count, maximum),
          uiIcon('chevron-right', 'graph-category-next'),
        );
        choice.setAttribute('aria-label', `${categoryLabel(kind)} · ${count} identité${count === 1 ? '' : 's'}`);
        item.append(choice);
        return item;
      }));
      list.dataset.signature = signature;
      if (focused) (categoryButton(focused) || origin).focus({preventScroll:true});
    }
    return categories.length;
  }
  function categoryButton(kind) {
    return [...$('graph-category-list').querySelectorAll('button')].find(button => button.dataset.kind === kind);
  }
  function changeGraphScope(scope) {
    if (editingBlocksNavigation()) return;
    const previous = state.graphScope;
    checkpoint();
    state.graphScope = scope;
    v2.manualCamera = false;
    renderGraph();
    if (scope === 'categories') {
      (categoryButton(previous.slice(5)) || $('graph-category-root')).focus();
    } else if (scope.startsWith('kind:')) $('graph-category-title').focus({preventScroll:true});
    else $('graph').focus({preventScroll:true});
  }
  const svgNS = 'http://www.w3.org/2000/svg';
  function svgElement(tag, attrs = {}, value) { const element = document.createElementNS(svgNS, tag); for (const [key, val] of Object.entries(attrs)) element.setAttribute(key, val); if (value != null) element.textContent = value; return element; }
  function uiIcon(name, className) {
    const icon = svgElement('svg', {class:`ui-icon ${className}`, 'aria-hidden':'true', focusable:'false'});
    icon.append(svgElement('use', {href:`#icon-${name}`}));
    return icon;
  }
  // Cached positions are anchors. Only new identities participate in placement.
  let labelContext;
  function measureLabel(value) {
    if (!labelContext) { labelContext = document.createElement('canvas').getContext('2d'); if (labelContext) labelContext.font = `550 19px ${getComputedStyle(document.body).fontFamily}`; }
    return labelContext ? labelContext.measureText(value).width : Array.from(value).length * 11;
  }
  function graphTooltip(entity) {
    let tooltip = $('graph-tooltip');
    if (!tooltip) { tooltip = text('div', '', 'graph-tooltip'); tooltip.id = 'graph-tooltip'; $('graph-stage').append(tooltip); }
    tooltip.replaceChildren(text('strong', entity.name), text('span', kindLabel(entity.kind)));
    tooltip.hidden = false;
  }
  function hideGraphTooltip() { const tooltip = $('graph-tooltip'); if (tooltip) tooltip.hidden = true; }
  let drawnData = null, cancelNodeDrag = null, routeVersion = '', graphRender = 0, hoveredEdge = '';
  const routeCache = new Map();
  function drawConnections(data, positions, incident = null) {
    const world=$('graph-world'); world.querySelectorAll('.graph-connection').forEach(e=>{if(!incident||e.dataset.from===incident||e.dataset.to===incident)e.remove();});
    world.querySelectorAll('.graph-label').forEach(e=>{if(!incident||e.dataset.from===incident||e.dataset.to===incident)e.remove();});
    const version=data.nodes.map(n=>`${n.id}:${positions.get(n.id)?.x}:${positions.get(n.id)?.y}`).join('|');
    if(version!==routeVersion){routeVersion=version;routeCache.clear();}
    const pairs=new Map();
    for(const edge of data.edges) {const key=[edge.from,edge.to].sort().join(':');if(!pairs.has(key))pairs.set(key,[]);pairs.get(key).push(edge);}
    const fragment=document.createDocumentFragment(),labelFragment=document.createDocumentFragment();
    for(const edge of data.edges) {
      if(incident && edge.from!==incident && edge.to!==incident)continue;
      const from=positions.get(edge.from),to=positions.get(edge.to);if(!from||!to)continue;
      const pair=pairs.get([edge.from,edge.to].sort().join(':')),slot=pair.indexOf(edge)-(pair.length-1)/2;
      const obstacles=data.nodes.filter(n=>n.id!==edge.from&&n.id!==edge.to).map(n=>positions.get(n.id)).filter(Boolean);
      const cacheKey=`${edge.from}:${edge.to}:${slot}`;
      if(!routeCache.has(cacheKey))routeCache.set(cacheKey,routeConnection(from,to,slot,obstacles,edge.from.localeCompare(edge.to)<=0?1:-1));
      const geometry=routeCache.get(cacheKey);
      const label=edge.shared?edge.label:relationLabel(edge.label),description=`${state.entities.get(edge.from)?.name} ${edge.shared?'↔':'→'} ${state.entities.get(edge.to)?.name} : ${label}`;
      const properties=edgePropertyDetails(edge),propertyCopy=properties.map(p=>`${p.label} : ${p.value}`).join(' · ');
      const connection=svgElement('g',{class:'graph-connection',tabindex:'0',role:'button','aria-label':`${description}${propertyCopy?`. ${propertyCopy}`:''}. Voir la relation et sa période.`});connection.dataset.from=edge.from;connection.dataset.to=edge.to;connection.dataset.edge=edge.id;
      const path=svgElement('path',{d:geometry.d,class:`graph-edge${edge.shared?' shared':''}`});if(!edge.shared)path.setAttribute('marker-end','url(#arrow)');path.append(svgElement('title',{},`${description} · ${edge.period} · ${edge.label}${propertyCopy?` · ${propertyCopy}`:''}`));
      append(connection,path,svgElement('path',{d:geometry.d,class:'edge-hit'}));
      connection.addEventListener('pointerenter',()=>{hoveredEdge=edge.id;updateGraphDetail();});
      connection.addEventListener('pointerleave',()=>{if(hoveredEdge===edge.id){hoveredEdge='';updateGraphDetail();}});
      const labelGroup=svgElement('g',{class:'graph-label','pointer-events':'none'});labelGroup.dataset.from=edge.from;labelGroup.dataset.to=edge.to;labelGroup.dataset.edge=edge.id;labelGroup.dataset.type=edge.label;
      const labelNode=svgElement('text',{x:geometry.label.x,y:geometry.label.y-8,'data-x':geometry.label.x,'data-y':geometry.label.y,'text-anchor':'middle',class:'edge-label'},`${label}${edge.assertions?.length>1?` ×${edge.assertions.length}`:''}`);labelGroup.append(labelNode);labelFragment.append(labelGroup);
      for(const property of properties) {
        const copy=`${property.label} : ${property.value}`;
        const propertyNode=svgElement('text',{'text-anchor':'middle',class:'edge-properties'},wrapLabel(copy,value=>measureLabel(value)*12/19,260,1)[0]);
        propertyNode.dataset.property=property.name;
        propertyNode.append(svgElement('title',{},copy));labelGroup.append(propertyNode);
      }
      connection.addEventListener('focus',updateGraphDetail);
      connection.addEventListener('blur',()=>queueMicrotask(updateGraphDetail));
      connection.addEventListener('click',event=>{event.stopPropagation();showRelation(edge);});
      connection.addEventListener('keydown',event=>{if(event.key==='Enter'||event.key===' '){event.preventDefault();showRelation(edge);}});
      fragment.append(connection);
    }
    world.append(fragment,labelFragment);
  }
  function drawGraph(data) {
    cancelNodeDrag?.();
    const render = ++graphRender;
    const world = $('graph-world'); world.replaceChildren(); hoveredEdge=''; hideGraphTooltip();
    state.layoutPositions = layoutGraph(data.nodes, data.edges, state.layoutPositions, state.root);
    const positions = state.layoutPositions, generation = state.generation;
    drawnData = data;
    if (!v2.manualCamera) fitCamera(data, false);
    for (const entity of data.nodes) {
      const p = positions.get(entity.id); if (!p) continue;
      const node = svgElement('g', { class: `graph-node${entity.id === state.selected ? ' selected' : ''}`, transform: `translate(${p.x} ${p.y})`, tabindex: '0', role: 'button', 'aria-label': `${entity.name}, ${kindLabel(entity.kind)}${entity.id === state.root ? ', point de départ' : ''}`, 'aria-pressed': String(entity.id === state.selected) });
      node.dataset.entity = entity.id; node.dataset.kind = entity.kind;
      append(node, svgElement('rect', {x:-34,y:-34,width:68,height:116,rx:8,class:'node-hit'}), svgElement('circle', { r: entity.id === state.root ? 28 : 23 }), svgElement('text', { 'text-anchor': 'middle', y: 6, class: 'node-initial' }, initial(entity.name)), svgElement('title', {}, entity.name));
      const labelLines = wrapLabel(entity.name, measureLabel, 168, 2);
      labelLines.forEach((line, index) => node.append(svgElement('text', { 'text-anchor': 'middle', y: 46 + index * 22, class: 'node-name' }, line)));
      if (data.nodes.length <= 8) node.append(svgElement('text', { 'text-anchor': 'middle', y: labelLines.length > 1 ? 85 : 66, class: 'node-kind' }, wrapLabel(kindLabel(entity.kind), measureLabel, 168, 1)[0]));
      const summary = v2.neighborhoods.get(entity.id);
      const neighbors = new Set(data.edges.filter(edge => edge.from === entity.id || edge.to === entity.id).map(edge => edge.from === entity.id ? edge.to : edge.from));
      const remaining = summary ? Math.max(0, summary.total_neighbors - neighbors.size) : 0;
      if (remaining > 0 && !state.expanded.has(entity.id)) {
        const badge = svgElement('g', { class: 'node-expand-badge', role: 'button', tabindex: '0', 'aria-label': `${remaining} voisins non visibles de ${entity.name}, toutes périodes. Explorer autour de cette identité.` });
        append(badge, svgElement('rect', {x:23,y:-71,width:44,height:44,class:'badge-hit',fill:'transparent',stroke:'none'}), svgElement('rect', { x: 26, y: -61, width: 38, height: 23, rx: 10 }), svgElement('text', { x: 45, y: -45, 'text-anchor': 'middle', class: 'node-count' }, `+${remaining}`));
        badge.addEventListener('pointerdown', event => event.stopPropagation()); badge.addEventListener('click', event => { event.stopPropagation(); exploreAround(entity.id); }); badge.addEventListener('keydown', event => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); event.stopPropagation(); exploreAround(entity.id); } }); node.append(badge);
      }
      if (v2.pins.has(entity.id)) node.append(svgElement('text', { x: 26, y: -22, class: 'node-pin' }, '⌖'));
      node.addEventListener('pointerenter', () => { graphTooltip(entity); spotlight(entity.id, data); }); node.addEventListener('focus', () => { graphTooltip(entity); spotlight(entity.id, data); });
      node.addEventListener('pointerleave', () => { if (document.activeElement !== node) hideGraphTooltip(); spotlight(null, data); }); node.addEventListener('blur', () => { hideGraphTooltip(); spotlight(null, data); });
      let moving = null, moved = false;
      node.addEventListener('pointerdown', event => { if (event.button !== 0 || event.pointerType === 'touch') return; event.stopPropagation(); const matrix = world.getScreenCTM(); if (!matrix) return; const point = new DOMPoint(event.clientX, event.clientY).matrixTransform(matrix.inverse()); moving = { point, inverse: matrix.inverse(), original: { ...p }, x: p.x, y: p.y }; moved = false; cancelNodeDrag=()=>{if(dragFrame)cancelAnimationFrame(dragFrame);moving=null;moved=true;node.setAttribute('transform',`translate(${p.x} ${p.y})`);drawConnections(data,positions,entity.id);cancelNodeDrag=null;}; node.setPointerCapture(event.pointerId); });
      let dragFrame = 0;
      node.addEventListener('pointermove', event => { if (!moving || render!==graphRender) return; const point = new DOMPoint(event.clientX, event.clientY).matrixTransform(moving.inverse); const dx = point.x - moving.point.x, dy = point.y - moving.point.y; if (Math.hypot(dx, dy) > 4) moved = true; if (moved) { moving.x = moving.original.x + dx; moving.y = moving.original.y + dy; node.setAttribute('transform', `translate(${moving.x} ${moving.y})`); if (!dragFrame) dragFrame=requestAnimationFrame(()=>{dragFrame=0;if(!moving || generation!==state.generation || render!==graphRender)return;const preview=new Map(positions);preview.set(entity.id,{...moving.original,x:moving.x,y:moving.y});drawConnections(data,preview,entity.id);updateGraphDetail();}); } });
      node.addEventListener('pointerup', () => { if(render!==graphRender)return;cancelNodeDrag=null;if(dragFrame)cancelAnimationFrame(dragFrame);dragFrame=0;if (moving && moved) { checkpoint(); state.layoutPositions.set(entity.id, { ...moving.original, x: moving.x, y: moving.y }); v2.manualCamera = true; renderGraph(); } moving = null; });
      node.addEventListener('pointercancel', () => { if(render!==graphRender)return;cancelNodeDrag=null;if(dragFrame)cancelAnimationFrame(dragFrame);moving = null; renderGraph(); });
      node.addEventListener('click', event => { event.stopPropagation(); if (!moved) selectEntity(entity.id); }); node.addEventListener('keydown', event => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); selectEntity(entity.id, { focus: true }); } }); world.append(node);
    }
    drawConnections(data, positions);
    transformGraph();
  }
  function canvasViewport() {
    const rect = $('graph').getBoundingClientRect();
    const width=Math.max(1,rect.width || 900),height=Math.max(1,rect.height || 640);
    let usableHeight=height;
    if (innerWidth<=700 && !$('detail').hidden) usableHeight=Math.max(80,Math.min(height,$('detail').getBoundingClientRect().top-rect.top-12));
    $('graph').setAttribute('viewBox',`0 0 ${width} ${height}`);
    return {width,height,usableHeight};
  }
  function fitCamera(data, overview) {
    const viewport=canvasViewport(),bounds=layoutBounds(data.nodes,state.layoutPositions);
    if(overview) for(const path of $('graph-world').querySelectorAll('.graph-edge')) {const box=path.getBBox();bounds.left=Math.min(bounds.left,box.x);bounds.right=Math.max(bounds.right,box.x+box.width);bounds.top=Math.min(bounds.top,box.y);bounds.bottom=Math.max(bounds.bottom,box.y+box.height);}
    const fits=box=>Math.min(1.2,Math.max(1,viewport.width-36)/(box.right-box.left),Math.max(1,viewport.usableHeight-32)/(box.bottom-box.top));
    let frame=bounds, scale=fits(bounds);
    if (!overview && scale<.78) {
      const anchor=data.nodes.find(node=>node.id===state.selected) || data.nodes.find(node=>node.id===state.root);
      if (anchor) {
        const origin=state.layoutPositions.get(anchor.id);
        const distance=node=>{const p=state.layoutPositions.get(node.id);return Math.hypot(p.x-origin.x,p.y-origin.y);};
        const neighbors=data.nodes.filter(node=>node!==anchor).sort((a,b)=>distance(a)-distance(b));
        const visible=[anchor];
        for (const node of neighbors) {
          const candidate=[...visible,node];
          if (fits(layoutBounds(candidate,state.layoutPositions))>=.78) visible.push(node);
        }
        frame=layoutBounds(visible,state.layoutPositions);scale=.78;
        if (visible.length===1 && viewport.width<=420) {
          for (const neighbor of neighbors) {
            const candidate=layoutBounds([anchor,neighbor],state.layoutPositions);
            if (fits(candidate)>=.7) { frame=candidate; scale=fits(candidate); break; }
          }
        }
      }
    }
    state.layoutCenter={x:(frame.left+frame.right)/2,y:(frame.top+frame.bottom)/2};
    state.baseZoom=Math.max(.08,scale);state.zoom=1;state.panX=state.panY=0;v2.manualCamera=true;
  }
  function focusNeighborhood(id=state.selected) {
    if(!state.root)return;
    if(state.view!=='graph')setView('graph');
    if (state.graphScope === 'categories' || (state.graphScope.startsWith('kind:') && !drawnData?.nodes.some(entity => entity.id === id))) {
      const entity = state.entities.get(id);
      if (id === state.root || !entity) { changeGraphScope('all'); } else { changeGraphScope(`kind:${entity.kind}`); }
    }
    const center=state.layoutPositions.get(id);if(!center)return;
    state.layoutCenter={x:center.x,y:center.y+20};state.baseZoom=1;state.zoom=1;state.panX=state.panY=0;v2.manualCamera=true;
    transformGraph();$('graph').focus({preventScroll:true});
  }
  function zoomAt(factor, point=null) {
    const viewport=canvasViewport(),origin={x:viewport.width/2,y:viewport.usableHeight/2};
    Object.assign(state,zoomCamera(state,factor,point||origin,origin));v2.manualCamera=true;transformGraph();
  }
  function updateGraphDetail() {
    if(!drawnData)return;
    const scale=state.zoom*state.baseZoom,boxes=[];
    for(const node of $('graph-world').querySelectorAll('.graph-node')) {
      const selected=node.dataset.entity===state.selected;
      node.querySelectorAll('.node-name').forEach(label=>{label.toggleAttribute('hidden',scale<.7&&!selected);label.style.fontSize=selected&&scale<.7?`${14/scale}px`:'';});
      node.querySelectorAll('.node-kind').forEach(label=>{label.toggleAttribute('hidden',scale<.9);});
      const hit=node.querySelector('.node-hit');if(hit) {const size=Math.max(68,44/scale);hit.setAttribute('x',String(-size/2));hit.setAttribute('width',String(size));hit.setAttribute('height',String(Math.max(116,size)));}
    }
    for (const badge of $('graph-world').querySelectorAll('.node-expand-badge')) { const size = 44 / scale; const hit = badge.querySelector('.badge-hit'); if (hit) { hit.setAttribute('x', String(45-size/2)); hit.setAttribute('y', String(-49-size/2)); hit.setAttribute('width', String(size)); hit.setAttribute('height', String(size)); } badge.toggleAttribute('hidden', scale < .55); }
    const focused=document.activeElement?.closest?.('.graph-connection')?.dataset.edge;
    const selected=label=>label.dataset.edge===focused||label.dataset.edge===v2.edge?.id||label.dataset.edge===hoveredEdge;
    const priority=label=>Number(selected(label))*2+Number(label.dataset.from===state.selected||label.dataset.to===state.selected);
    const labels=[...$('graph-world').querySelectorAll('.graph-label')].sort((a,b)=>priority(b)-priority(a));
    const typeCounts=new Map();
    for (const label of labels) typeCounts.set(label.dataset.type,(typeCounts.get(label.dataset.type)||0)+1);
    for(const connection of labels) {
      const label=connection.querySelector('.edge-label'),near=connection.dataset.from===state.selected||connection.dataset.to===state.selected;
      const properties=[...connection.querySelectorAll('.edge-properties')],showProperties=properties.length>0,fontScale=Math.min(scale,1);
      const repeated=typeCounts.get(connection.dataset.type)>4;
      let show=selected(connection)||(scale>=.7 && (near || scale>=1.25) && (!repeated || showProperties));
      if(show) {
        const baseX=Number(label.getAttribute('data-x')),baseY=Number(label.getAttribute('data-y'));
        const propertyWidth=showProperties?Math.max(...properties.map(property=>measureLabel(property.firstChild?.textContent||'')*12/19)):0,width=Math.max(measureLabel(label.textContent)*14/19,propertyWidth)/fontScale;
        const propertyHeight=showProperties?properties.length*18:0;
        show=false;
        const offsets=[[0,-8],[0,-44],[0,36],[0,48],[-112,-8],[112,-8],[-112,-44],[112,-44]];
        offsets.push(...[-60,28,104,-84,120,-108].flatMap(dy=>[0,-112,112].map(dx=>[dx,dy])));
        if(showProperties) {
          const side=width*fontScale/2+100;
          offsets.push(...[-8,-propertyHeight-40,propertyHeight+40].flatMap(dy=>[-side,side,0].map(dx=>[dx,dy])));
        }
        for(const [dx,dy] of offsets) {
          const x=baseX+dx/fontScale,y=baseY+dy/fontScale,box={left:x-width/2-4,right:x+width/2+4,top:y-16/fontScale,bottom:y+(propertyHeight+4)/fontScale};
          if(boxes.some(b=>box.left<b.right&&box.right>b.left&&box.top<b.bottom&&box.bottom>b.top))continue;
          if(drawnData.nodes.some(entity=>{const p=state.layoutPositions.get(entity.id);if(!p)return false;const b=nodeBounds(p);return box.left<b.right&&box.right>b.left&&box.top<b.bottom&&box.bottom>b.top;}))continue;
          boxes.push(box);label.setAttribute('x',String(x));label.setAttribute('y',String(y));properties.forEach((property,index)=>{property.setAttribute('x',String(x));property.setAttribute('y',String(y+(index+1)*18/fontScale));});show=true;break;
        }
      }
      label.toggleAttribute('hidden',!show);label.style.fontSize=`${14/fontScale}px`;
      for(const property of properties){property.toggleAttribute('hidden',!show||!showProperties);property.style.fontSize=`${12/fontScale}px`;}
    }
  }
  function transformGraph(updateDetail = true) {
    const viewport=canvasViewport();
    $('graph-world').setAttribute('transform', `translate(${viewport.width/2 + state.panX} ${viewport.usableHeight/2 + state.panY}) scale(${state.zoom * state.baseZoom}) translate(${-state.layoutCenter.x} ${-state.layoutCenter.y})`);
    if (updateDetail) updateGraphDetail();
  }
  function graphList(data) {
    const fragment = document.createDocumentFragment();
    for (const entity of data.nodes) {
      const row = text('div', '', 'graph-list-row'); const copy = text('div', '', 'row-copy'); const linked = data.edges.filter(e => e.from === entity.id || e.to === entity.id);
      append(copy, text('strong', entity.name), text('small', `${kindLabel(entity.kind)}${entity.id === state.root ? ' · Point de départ' : ''}`));
      if (linked.length) { const summary = text('details', '', 'list-connections'); summary.append(text('summary', `${linked.length} lien${linked.length > 1 ? 's' : ''}`)); for (const e of linked) {
        const row=text('p', `${state.entities.get(e.from)?.name || 'Identité liée'} ${e.shared ? '↔ Souvenir partagé ↔' : `→ ${relationLabel(e.label)} →`} ${state.entities.get(e.to)?.name || 'Identité liée'}`);
        for(const property of edgePropertyDetails(e))row.append(text('small',`${property.label} : ${property.value}`));
        summary.append(row);
      } copy.append(summary); }
      const b = button('Voir la fiche', () => selectEntity(entity.id, { focus: true }), 'secondary'); b.setAttribute('aria-label', `Voir la fiche de ${entity.name}`); append(row, text('span', initial(entity.name), 'initial'), copy, b); fragment.append(row);
    }
    if (!data.nodes.length) fragment.append(text('p', 'Aucune identité ne correspond aux filtres. Réinitialisez-les pour reprendre l’exploration.', 'empty-copy'));
    $('graph-list').replaceChildren(fragment);
  }
  // Family data and presentation deliberately have their own budgets and camera.
  const renderGraph = effects.renderGraph || function renderGraph() {
    scheduleGraphURL();
    if (!temporal.pending) $('time-status').textContent = temporalCaption(); updatePeriodControl();
    const isTree = state.view === 'tree';
    $('family-share').hidden = !isTree;
    if (!$('workspace').hidden) showNavigation(isTree?'tree':'explorer');
    $('new-exploration').disabled=!state.root && !family.root;
    const newExplorationLabel=isTree?'Nouvel arbre':'Nouvelle exploration';
    $('new-exploration-label').textContent=newExplorationLabel;
    $('new-exploration').title=newExplorationLabel;
    $('new-exploration').setAttribute('aria-label',newExplorationLabel);
    $('exploration-root').hidden = isTree || !state.root || state.selected === state.root;
    $('view-switch').hidden = isTree;
    const changedSearchScope = $('search-kind').hidden !== isTree;
    $('search-kind-label').hidden = $('search-kind').hidden = isTree;
    $('preset-place').hidden = $('preset-equipment').hidden = isTree;
    $('workspace-tools').querySelector('.workspace-menu').hidden = isTree;
    if (changedSearchScope) {
      $('search-title').textContent = isTree ? 'Choisir une personne' : 'Votre graphe';
      $('search-panel').setAttribute('aria-label', isTree ? 'Choisir une personne' : 'Rechercher une identité');
      $('search').placeholder = isTree ? 'Nom d’une personne' : 'Une personne, un lieu…';
      if (!$('search-panel').hidden) search();
    }
    $('view-graph').setAttribute('aria-pressed',String(state.view==='graph'));$('view-list').setAttribute('aria-pressed',String(state.view==='list'));
    $('workspace').classList.toggle('family-layout',isTree);
    if(!isTree)syncFamilyToolbar();
    $('family-tree').hidden = !isTree;
    if (isTree || changedSearchScope) syncMobilePanels();
    document.querySelector?.('.exploration-options')?.classList.toggle('family-inactive', isTree);
    if (isTree) {
      $('graph-categories').hidden = true; $('graph-category-toolbar').hidden = true;
      $('graph-stage').hidden = true; $('graph-list').hidden = true; $('graph-empty').hidden = true; $('graph-footer').hidden = true; $('filters').hidden = true; $('period-panel').hidden = true;
      $('save-view').disabled = !state.root;
      if (!family.root) { const person = state.entities.get(state.selected); if (person?.kind === 'person' && !person.merged_into) { family.root = person.id; family.people.set(person.id, person); } }
      renderFamily();
      if (family.root && !family.loading && !family.error && currentFamilyModel().nodes.some(n=>!n.cycle && !family.profiles.get(n.id)?.complete)) loadFamily();
      return;
    }
    $('graph-subtitle').hidden = false;
    const hasRoot = Boolean(state.root); $('graph-empty').hidden = hasRoot; $('filters').hidden = !hasRoot || $('toggle-filters').getAttribute('aria-expanded') !== 'true'; $('save-view').disabled = !hasRoot; $('graph-footer').hidden = !hasRoot;
    const isGraph = hasRoot && state.view === 'graph';
    $('graph-list').hidden = !hasRoot || state.view !== 'list';
    let listData = hasRoot ? graphData() : null;
    if (isGraph && state.graphScope === 'auto' && listData.totalNodes > CATEGORY_NODE_LIMIT) {
      state.graphScope = 'categories';
      // Keep a useful overview when shared memories are the only connections.
      if (defaultShared && display.shared && listData.allEdges.some(edge => !edge.shared)) {
        display.shared = false;
        $('shared-memories').checked = false;
        listData = graphData();
      }
    }
    const overview = isGraph && state.graphScope === 'categories';
    $('graph-stage').hidden = !isGraph || overview;
    $('graph-categories').hidden = !overview;
    syncMobilePanels();
    const activeFilters = display.properties.length+display.kinds.length+display.relations.length+Number(display.direction!=='both')+Number(Boolean(display.kind)) + Number(Boolean(display.relation)) + display.hiddenKinds.size + display.hiddenRelations.size + Number(!display.shared && Boolean(listData?.hasShared));
    $('toggle-filters').textContent = activeFilters ? `Affichage (${activeFilters})` : 'Affichage';
    if (!hasRoot) {
      $('graph-title').textContent='Choisir un point de départ';
      $('graph-subtitle').textContent='Recherchez une identité pour découvrir ses connexions.';
      $('graph-category-toolbar').hidden = true; return;
    }
    const root = state.entities.get(state.root); $('graph-title').textContent = root?.name || 'Exploration';
    const kind = isGraph && state.graphScope.startsWith('kind:') ? state.graphScope.slice(5) : '';
    const data = kind ? categoryGraph(listData, kind) : listData;
    const loading = [...state.busy].some(key => key.endsWith(':assertions') || key.endsWith(':memories') || key.endsWith(':connections'));
    $('graph-subtitle').textContent = `${state.expanded.size} identité${state.expanded.size > 1 ? 's' : ''} explorée${state.expanded.size > 1 ? 's' : ''} · ${loading ? 'Chargement des connexions…' : data.partial ? 'Exploration partielle · Suite et limites dans les fiches' : 'Voisinages directs disponibles'}`;
    $('graph-count').textContent = `${data.nodes.length} identité${data.nodes.length > 1 ? 's' : ''} · ${data.edges.length} lien${data.edges.length > 1 ? 's' : ''}`;
    const omittedNodes = data.totalNodes - data.nodes.length, omittedEdges = data.totalEdges - data.edges.length; const budget = $('budget-message');
    $('graph-footer').classList.toggle('category-overview', overview);
    $('graph-category-toolbar').hidden = !kind && !(isGraph && state.graphScope === 'all' && data.totalNodes > 1);
    $('graph-category-title').hidden = !kind;
    $('graph-category-title').textContent = kind ? categoryLabel(kind) : '';
    $('graph-category-relations').hidden = !kind || (!(omittedNodes || omittedEdges) || !data.allEdges.some(edge => !edge.shared && (edge.from === state.root || edge.to === state.root)));
    if (overview) {
      const categories = renderCategoryOverview(root, data.allNodes);
      const neighbors = data.totalNodes - Number(data.allNodes.some(entity => entity.id === state.root));
      $('graph-count').textContent = `${neighbors} identité${neighbors === 1 ? '' : 's'} · ${categories} catégorie${categories === 1 ? '' : 's'}${data.partial ? ' · Partiel' : ''}`;
    } else if (kind) {
      const total=data.allNodes.filter(entity=>entity.id!==state.root).length;
      const visible=data.nodes.filter(entity=>entity.id!==state.root).length;
      $('graph-count').textContent=visible===total ? `${total} ${total===1?'identité liée':'identités liées'}` : `${visible} sur ${total} identités liées affichées`;
    } else if (innerWidth <= 700 && isGraph && omittedNodes) $('graph-count').textContent = `${data.nodes.length} sur ${data.totalNodes} identités affichées`;
    else if(omittedNodes || omittedEdges) $('graph-count').textContent += ` · Vue limitée (${omittedNodes} identités, ${omittedEdges} liens omis)`;
    else if(data.partial) $('graph-count').textContent += ' · Partiel';
    const messages = [];
    if (!overview) {
      if (data.nodes.length > CATEGORY_NODE_LIMIT) messages.push('Cadrez le réseau pour vous repérer ou centrez la sélection pour lire ses liens.');
      if (omittedNodes || omittedEdges) messages.push(`Vue limitée : ${omittedNodes} identité(s) et ${omittedEdges} lien(s) non affichés.${kind ? '' : ' Centrez une autre identité pour explorer sa zone.'}`);
    }
    if (data.filteredConnections) messages.push(`${data.filteredConnections} connexion(s) masquée(s) par les choix d’affichage, la période ou les identités cachées.`);
    if (!$('filters').hidden) renderDisplay();
    if (state.entities.size >= LIMIT.entities) messages.push('Budget de l’exploration atteint (500 identités). Choisissez un nouveau point de départ.');
    budget.textContent = messages.join(' '); budget.hidden = !messages.length;
    if (overview) {
      cancelNodeDrag?.(); drawnData = null; $('graph-world').replaceChildren(); hideGraphTooltip();
    } else drawGraph(data);
    graphList(listData);
  }
  function setView(view) { if (editingBlocksNavigation()) return; if(urlView.restoring){urlView.request++;urlView.restoring=false;} if(view!=='tree' && family.loading) { family.controller?.abort(); family.epoch++; family.loading=false; } state.view = view; renderGraph(); }
  async function logout(event) {
    event.preventDefault();
    if (globalThis.PersonalJournal?.isEditing()) { editingBlocksNavigation(); return; }
    if (v3.pending || v3.uncertain) { notify('Attendez la confirmation de l’enregistrement, ou réessayez la même tentative, avant de vous déconnecter.', true); return; }
    const submit = event.currentTarget.querySelector('button[type="submit"]');
    if (submit.disabled) return;
    const label = submit.textContent;
    submit.disabled = true;
    submit.textContent = 'Déconnexion…';
    try {
      // CORS mode preserves Origin with Referrer-Policy: no-referrer; the server
      // still requires the exact origin before revoking its HttpOnly session.
      const response = await fetch('/graph/auth/logout', { method: 'POST', mode: 'cors', credentials: 'same-origin', cache: 'no-store', redirect: 'follow' });
      if (!response.ok) throw new Error('LOGOUT_UNCONFIRMED');
      showLogin();
      location.replace('/graph/');
    } catch {
      submit.disabled = false;
      submit.textContent = label;
      notify('La déconnexion n’a pas été confirmée. Réessayez.',{tone:'error',persistent:true});
    }
  }
  function setupInteractions() {
    const searchInput = $('search'), searchResults = $('results'), searchPanel = $('search-panel');
    $('search-close').addEventListener('click', () => setPanel('search', false));
    function moveSearchFocus(event) {
      if (event.defaultPrevented || event.isComposing || searchFlow.composing || searchFlow.pending || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
      if (!['ArrowDown', 'ArrowUp'].includes(event.key)) return;
      const rows = searchResults.children;
      if (!rows.length) return;
      const index = Array.prototype.indexOf.call(rows, event.target);
      const next = event.target === searchInput ? rows[event.key === 'ArrowDown' ? 0 : rows.length - 1]
        : event.key === 'ArrowDown' ? rows[Math.min(index + 1, rows.length - 1)] : rows[index - 1] || searchInput;
      event.preventDefault();
      next.focus();
    }
    searchInput.addEventListener('keydown', moveSearchFocus);
    searchResults.addEventListener('keydown', moveSearchFocus);
    $('search-form').addEventListener('submit', event => { event.preventDefault(); if (!searchFlow.composing) search(); }); $('search-kind').addEventListener('change', () => search()); $('search-more').addEventListener('click', () => search(true));
    $('search-sort').addEventListener('change', () => search()); $('search').addEventListener('input', scheduleSearch);
    $('search').addEventListener('compositionstart', () => { searchFlow.composing = true; prepareSearch(); }); $('search').addEventListener('compositionend', () => { searchFlow.composing = false; scheduleSearch(); });
    $('view-graph').addEventListener('click', () => setView('graph')); $('view-list').addEventListener('click', () => setView('list'));
    $('graph-read-list').addEventListener('click', () => { setView('list'); $('view-list').focus(); });
    for (const group of ['kinds','relations']) {
      $(`display-${group}-all`).addEventListener('click', () => setDisplayGroup(group, true));
      $(`display-${group}-none`).addEventListener('click', () => setDisplayGroup(group, false));
    }
    $('display-property-type').addEventListener('change', () => renderDisplay());
    $('shared-memories').addEventListener('change', () => { if (editingBlocksNavigation()) { $('shared-memories').checked = display.shared; return; } checkpoint(); defaultShared = false; display.shared = $('shared-memories').checked; renderGraph(); });
    $('reset-filters').addEventListener('click', () => { if (editingBlocksNavigation()) return; checkpoint();urlView.blocked=false;urlView.issues=[]; defaultShared = false; restoreDisplay({shared:true}); v2.hidden.clear(); renderGraph(); });
    $('graph-category-root').addEventListener('click', () => selectEntity(state.root, {focus:true}));
    $('graph-category-all').addEventListener('click', () => changeGraphScope('all'));
    $('graph-category-back').addEventListener('click', () => changeGraphScope('categories'));
    $('graph-category-relations').addEventListener('click', () => showConnections(state.root, {kind:state.graphScope.slice(5),type:'',query:'',scroll:0}));
    $('zoom-in').addEventListener('click', () => zoomAt(1.2)); $('zoom-out').addEventListener('click', () => zoomAt(1/1.2));
    $('zoom-focus').addEventListener('click', () => focusNeighborhood());
    $('zoom-reset').addEventListener('click', () => { if(drawnData)fitCamera(drawnData,true);transformGraph(); });
    const graph = $('graph'); graph.setAttribute('tabindex', '0'); graph.setAttribute('aria-description', 'Flèches pour déplacer la vue, plus et moins pour zoomer. Utilisez la vue Liste pour parcourir toutes les identités affichées.');
    graph.addEventListener('keydown', event => { if (event.target !== graph) return; const moves = { ArrowLeft: [30, 0], ArrowRight: [-30, 0], ArrowUp: [0, 30], ArrowDown: [0, -30] }; if (moves[event.key]) { event.preventDefault(); state.panX += moves[event.key][0]; state.panY += moves[event.key][1]; transformGraph(false); } else if (event.key === '+' || event.key === '=') $('zoom-in').click(); else if (event.key === '-') $('zoom-out').click(); });
    graph.addEventListener('focusin', event => {
      const target = event.target;
      if (!target.matches('.graph-node:focus-visible, .node-expand-badge:focus-visible, .graph-connection:focus-visible')) return;
      const frame = graph.getBoundingClientRect();
      const {usableHeight} = canvasViewport();
      const path = target.querySelector('.graph-edge');
      const shape = target.querySelector('circle, .badge-hit') || target;
      const bounds = shape.getBoundingClientRect();
      const point = path ? path.getPointAtLength(path.getTotalLength()/2).matrixTransform(path.getScreenCTM())
        : {x:bounds.left+bounds.width/2,y:bounds.top+bounds.height/2};
      const inset = 24;
      const x = Math.max(frame.left+inset,Math.min(frame.right-inset,point.x));
      const y = Math.max(frame.top+inset,Math.min(frame.top+usableHeight-inset,point.y));
      if (x===point.x && y===point.y) return;
      state.panX+=x-point.x; state.panY+=y-point.y;
      v2.manualCamera=true; transformGraph(false);
    });
    const pointers=new Map();let drag=null,pinch=null,pinchEndedAt=0,panEndedAt=0;
    const touchPoint=event=>{const rect=graph.getBoundingClientRect();return {x:event.clientX-rect.left,y:event.clientY-rect.top};};
    graph.addEventListener('wheel',event=>{event.preventDefault();zoomAt(Math.exp(-Math.max(-120,Math.min(120,event.deltaY))*.004),touchPoint(event));},{passive:false});
    // Capture phase sees a second finger even when the first is on a node.
    graph.addEventListener('pointerdown',event=>{
      if(event.pointerType==='touch')pointers.set(event.pointerId,touchPoint(event));
      if(pointers.size===2){const [a,b]=[...pointers.values()];pinch={distance:Math.hypot(b.x-a.x,b.y-a.y),center:{x:(a.x+b.x)/2,y:(a.y+b.y)/2}};drag=null;cancelNodeDrag?.();event.stopPropagation();for(const pointer of pointers.keys())graph.setPointerCapture(pointer);return;}
      if(event.button!==0 || event.target.closest('.node-expand-badge') || (event.pointerType!=='touch' && event.target.closest('.graph-node, .graph-connection')))return;
      drag={id:event.pointerId,x:event.clientX,y:event.clientY,panX:state.panX,panY:state.panY,moved:false};if(event.pointerType!=='touch')graph.setPointerCapture(event.pointerId);
    },true);
    graph.addEventListener('pointermove',event=>{
      if(pointers.has(event.pointerId))pointers.set(event.pointerId,touchPoint(event));
      if(pinch&&pointers.size>=2){const [a,b]=[...pointers.values()],distance=Math.hypot(b.x-a.x,b.y-a.y),center={x:(a.x+b.x)/2,y:(a.y+b.y)/2};if(pinch.distance>0)zoomAt(distance/pinch.distance,pinch.center);state.panX+=center.x-pinch.center.x;state.panY+=center.y-pinch.center.y;pinch={distance,center};transformGraph(false);event.stopPropagation();return;}
      if(!drag||event.pointerId!==drag.id)return;if(!drag.moved && Math.hypot(event.clientX-drag.x,event.clientY-drag.y)<6)return;drag.moved=true;graph.setPointerCapture(event.pointerId);graph.classList.add('dragging');state.panX=drag.panX+event.clientX-drag.x;state.panY=drag.panY+event.clientY-drag.y;v2.manualCamera=true;transformGraph(false);
    },true);
    const endDrag=event=>{if(drag?.moved)panEndedAt=Date.now();if(pinch)pinchEndedAt=Date.now();pointers.delete(event.pointerId);if(pointers.size<2)pinch=null;drag=null;graph.classList.remove('dragging');};graph.addEventListener('pointerup',endDrag);graph.addEventListener('pointercancel',endDrag);
    graph.addEventListener('click',event=>{if(Date.now()-Math.max(pinchEndedAt,panEndedAt)<250){event.preventDefault();event.stopImmediatePropagation();}},true);
    graph.addEventListener('keydown',event=>{if(event.key==='Escape' && $('period-panel').hidden && $('filters').hidden){setPanel('detail',false);graph.focus({preventScroll:true});}});
    if(typeof ResizeObserver!=='undefined'){let frame=0;const observer=new ResizeObserver(()=>{cancelAnimationFrame(frame);frame=requestAnimationFrame(()=>{$('workspace').style.setProperty('--workspace-bar-height',`${document.querySelector('.workspace-bar').getBoundingClientRect().height}px`);if(state.root&&state.view==='graph')transformGraph();if(!$('filters').hidden)positionDisplay();});});observer.observe($('graph-stage'));observer.observe(document.querySelector('.workspace-bar'));}
    document.addEventListener?.('keydown', event => {
      if (event.defaultPrevented || event.isComposing || $('workspace').hidden || event.target.closest?.('dialog[open]')) return;
      if (event.key === '/' && !event.altKey && !event.ctrlKey && !event.metaKey && !$('workspace').hidden &&
          !event.target.closest?.('input, textarea, select, [contenteditable], [role="textbox"], dialog[open], [aria-modal="true"]') && !editingBlocksNavigation()) {
        event.preventDefault();
        setPanel('search', true);
        searchInput.focus({preventScroll:true});
        return;
      }
      if (event.key === 'Escape' && !searchFlow.composing && !searchPanel.hidden && searchPanel.contains(event.target)) {
        event.preventDefault();
        if (!editingBlocksNavigation()) setPanel('search', false);
        return;
      }
      if (event.key === 'Escape' && !$('filters').hidden) { event.preventDefault(); $('close-filters').click(); return; }
      if (event.key === 'Escape' && !$('period-panel').hidden) { event.preventDefault(); $('close-period').click(); return; }
      if (innerWidth > 700) return;
      const panel = !$('search-panel').hidden ? $('search-panel') : !$('detail').hidden ? $('detail') : null;
      if (!panel) return;
      if (event.key === 'Escape') { event.preventDefault(); if (!editingBlocksNavigation()) setPanel(panel.id === 'detail' ? 'detail' : 'search', false); }
      if (event.key !== 'Tab') return;
      const items = [...panel.querySelectorAll('button,input,select,textarea,summary,a[href],[tabindex="0"]')].filter(e => !e.disabled && !e.closest('[hidden],[inert]') && e.getClientRects().length);
      const first = items[0], last = items.at(-1);
      if (first && (event.shiftKey && (document.activeElement === first || !panel.contains(document.activeElement)))) { event.preventDefault(); last.focus(); }
      else if (first && !event.shiftKey && (document.activeElement === last || !panel.contains(document.activeElement))) { event.preventDefault(); first.focus(); }
    });
    if (typeof window !== 'undefined') {
      const syncVisibleViewport = () => {
        document.documentElement.style.setProperty('--visible-height', `${window.visualViewport?.height || innerHeight}px`);
        document.documentElement.style.setProperty('--visible-top', `${window.visualViewport?.offsetTop || 0}px`);
      };
      const resizeMobile = () => { syncVisibleViewport(); syncMobilePanels(); globalThis.PersonalJournal?.syncEditorViewport?.(); };
      window.addEventListener('beforeunload', event => { if (v3.open || globalThis.PersonalJournal?.isEditing()) { event.preventDefault(); event.returnValue = ''; } });
      window.addEventListener('resize', resizeMobile); window.visualViewport?.addEventListener('resize', resizeMobile); resizeMobile();
      window.visualViewport?.addEventListener('scroll',syncVisibleViewport);
    }
    $('logout-form').addEventListener('submit', logout);
  }
  function invalidateAfterWrite(options) {
    if (!options || options.kind === 'graph') { clearTimeout(searchFlow.timer); searchFlow.timer = 0; }
    const result = stateAPI.invalidateAfterWrite(store, options);
    historyView = null; $('undo').disabled = true;
    if (!options || options.kind === 'graph') globalThis.PersonalJournal?.invalidate();
    renderSearchStatus();
    return result;
  }
  function journalMemoryRevised(record, linksChanged=false) {
    if(linksChanged) return journalMemoryCreated(record,'memory-links-revised');
    invalidateAfterWrite({kind:'memory-revised', record});
    renderGraph(); renderDetail();
  }
  async function journalMemoryCreated(record, kind='memory-created') {
    const { generation, affected } = invalidateAfterWrite({kind, record});
    const deleted = kind === 'memory-deleted';
    if (deleted) {
      if (affected.includes(state.selected)) skeletonDetail();
      renderGraph();
    }
    try {
      for(const id of affected) {await loadCompleteProfile(id,generation,()=>generation===state.generation);if(generation!==state.generation)return;revealConnections(id,new Set(['shared']),kind!=='memory-created');}
      if(generation===state.generation){renderGraph();renderDetail();}
    } catch {
      if(generation!==state.generation)return;
      if(affected.includes(state.selected) && !state.profiles.has(state.selected)) $('detail').replaceChildren(text('h2',deleted?'Souvenir supprimé':'Souvenir enregistré'),text('p','Actualisez cette fiche pour relire les souvenirs.'),button('Actualiser la fiche',()=>selectEntity(state.selected,{focus:true})));
      notify('Actualisez l’explorateur pour relire les connexions de la fiche.',{tone:'warning',persistent:true});
    }
  }
  function familyShareScope() {
    if (!family.root || family.loading || family.error || !family.people.has(family.root)) return null;
    const {root, colors, cardFields} = family;
    return { kind:'tree', settings:{policy:'family-v1', root, colors, cardFields:{...cardFields}} };
  }

  function showSharedFamily({ settings, data }) {
    family.shared = true;
    Object.assign(family, settings, {
      expanded:new Set(settings.expanded), collapsed:new Set(settings.collapsed),
      foldedRelatives:settings.foldedRelatives || [], openedRelatives:settings.openedRelatives || [],
      people:new Map(Object.entries(data.people)), places:new Map(Object.entries(data.places || {})), birthPrecedes:data.birth_precedes || {},
    });
    family.profiles = new Map([...family.people.keys()].map(id => [id, {items:[], complete:true}]));
    family.profiles.get(family.root).items = data.facts;
    family.sharedSource = settings.root;
    family.sharedSourceFilters = { ...settings.filters };
    family.sharedSummary = settings.scopeDepth || settings.partnerBranches
      ? globalThis.PersonalShares.familySummary(settings, id => family.people.get(id)?.name)
      : '';
    state.view = 'tree';
    $('workspace').classList.add('family-layout','search-closed','detail-closed');
    for (const id of ['workspace-bar','search-panel','view-switch','graph-empty','family-card-fields','family-options-actions']) $(id).hidden = true;
    $('workspace').hidden = $('family-tree').hidden = false;
    setupFamily();
    renderFamily();
  }

  async function boot() {
    const shares = globalThis.PersonalShares;
    if (shares?.isSharedPage()) {
      return shares.openShared({
        gifts: ({settings, data}) => globalThis.PersonalGifts.showShared({propertyPresentation, formatProperty}, settings, data),
        tree: showSharedFamily,
      });
    }
    setupGraphURL(); setupPropertyFilters(); setupInteractions(); setupV2(); setupTemporal(); setupFamily(); setPanel('detail',false); $('quality-review').addEventListener('click',event=>{
      if (editingBlocksNavigation()) return;
      event.currentTarget.closest('.workspace-menu').open=false;
      syncGraphURL();
      navigateApp(QUALITY_URL);
    });
    try { const session = await api('session'); if (!session.authenticated) { showLogin(); return; } $('loading').hidden = true; $('workspace').hidden = false; $('logout-form').hidden = false; v3.canWrite = session.can_write === true; v3.canDelete = session.can_delete === true; v3.canManageSchema = session.can_manage_schema === true; document.querySelector('.readonly').textContent = v3.canWrite ? 'Édition autorisée' : 'Lecture seule'; readSavedViews(); readEdgeProperties();
      globalThis.PersonalJournal.setup({ api, text, button, volumeIndicator, source, period, recordKinds, notify, editField, memoryEntities, memoryTags, tagSuggestions, tagLinks, replaceJournalURL, memoryFields, canWrite: () => v3.canWrite, canDelete: session.can_delete === true, write:client.write, memoryDeleted:record=>journalMemoryCreated(record,'memory-deleted'), memoryRevised:journalMemoryRevised, memoryCreated:journalMemoryCreated, canNavigate: () => !editingBlocksNavigation(), followLink, openEntity:openJournalEntity, expired: showLogin });
      globalThis.PersonalGifts.setup({ api, GraphURL, notify, propertyPresentation, formatProperty, entityPicker, addGift, editGift, setGiftProperty, canWrite:() => v3.canWrite, navigate:navigateApp });
      globalThis.PersonalQuality.setup({ api, text, button, kindLabel, recordKinds, followLink, entityURL, navigate:navigateApp, open:openQualityItem, correct:correctQualityItem, addBirth:addQualityBirth, canWrite:() => v3.canWrite, typeLabel:(kind, type) => kind === 'attribute' ? attributeLabel(type) : relationLabel(type) });
      globalThis.PersonalHome.setup({ api, text, button, kindLabel, followLink, icon:uiIcon, savedViews:() => v2.saved,
        navigate:navigateApp,
        async searchExplorer(query) {
          if (editingBlocksNavigation()) return;
          pushAppURL(EXPLORER_URL); await restoreScreen();
          $('search').value = query; $('search-kind').value = ''; $('search-sort').value = 'auto';
          setPanel('search', true); search(); $('search').focus({preventScroll:true});
        },
        async openView(view) {
          if (editingBlocksNavigation()) return;
          pushAppURL(EXPLORER_URL); await restoreScreen(); return restoreView(view);
        } });
      shares?.setupLinkMenus();
      shares?.setupOwner({giftScope:globalThis.PersonalGifts.shareScope, familyScope:familyShareScope, canShare:() => v3.canWrite, text, button});
      restoreTreeShortcut();
      await Promise.allSettled([schema().catch(error => notify(`Les types n’ont pas pu être chargés. ${error.message}`)), search()]);
      await restoreScreen();
    } catch (error) {
      if (!$('login').hidden) return;
      const loading=$('loading');
      const unavailable=error?.message==='Le service est momentanément indisponible. Réessayez.';
      loading.hidden=false;
      loading.replaceChildren(text('p', unavailable ? 'Votre espace n’a pas pu être ouvert. Le service est momentanément indisponible.' : 'Votre espace n’a pas pu être ouvert.'), button('Réessayer', () => location.reload(), 'secondary'));
    }
  }
  const { editingBlocksNavigation, closeEditor, dismissEditorDialog, editField, entityPicker, startEditor, editProfile, editRelation, addAttribute, addGift, editGift, setGiftProperty, manageRelationProperties, memoryEntities, memoryTags, tagSuggestions, memoryFields, addMemory } = editorAPI.createEditor({
    v3, notify, setPanel, renderDetail, text, $, append, button, kindLabel, rememberEntity, api,
    state, temporal, v2, loadCompleteProfile, revealConnections, renderGraph,
    search, neighborhood, recordKinds, period, relationLabel, relationContextLabel, propertyPresentation, formatProperty, attributeLabel, attributeValue, attributeChoices,
    schemaChanged(definition) { const index=state.schema.findIndex(type=>type.category===definition.category && type.name===definition.name);if(index<0)state.schema.push(definition);else state.schema.splice(index,1,definition);updateTypeOptions(); },
    write:client.write, invalidateAfterWrite:() => invalidateAfterWrite().generation,
  }, globalThis);
  const { resetFamily, familyAssertions, currentFamilyModel, openFamily, loadFamily, renderFamily, syncFamilyToolbar, setupFamily } = familyViewAPI.createFamilyView({
    family, state, familyFilters, familyModel, familyBiography, familyFilterLabel, familyLabels, familySiblingOffset, familyParentStrokes, familyUnionStrokes, familyDrawnEdges,
    familyTypes, familyCardWidth, api, $, svgElement, text, append, button, editingBlocksNavigation,
    setPanel, setView, scheduleGraphURL, rememberEntity, selectEntity, notify,
  }, globalThis);
  return { boot, state, family, display, searchFlow, v2, urlView, v3, temporal,
    search, renderSearch, showLogin, selectEntity, loadMore, exploreAround, graphData, resetExploration,
    collapseDevelopment, setDisplayChoice, setDisplayGroup, displaySnapshot, applyPresentation,
    snapshotPresentation, undoExploration, revealConnections,
    startEditor, editRelation, restoreView, logout, loadCompleteProfile,
    dismissTemporalHistory, setupTemporal, journalMemoryRevised, journalMemoryCreated, invalidateAfterWrite,
    layoutGraph, connectionRows, layoutBounds, nodeBounds, wrapLabel, setupInteractions,
    validPresentation, bundleConnections, historyChanges, recentRecords, timeMatch,
    routeConnection, zoomCamera, segmentHitsBox, familyModel, familyBiography,
    edgePropertyDetails, validEdgeProperties };
  };
});
