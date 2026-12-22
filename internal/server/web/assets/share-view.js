'use strict';
globalThis.PersonalShares = (() => {
  const page = '/graph/share/';
  const api = '/graph/api/';
  const $ = id => document.getElementById(id);
  const localURL = path => new URL(path, location.origin).href;

  async function request(path, { payload, token } = {}) {
    const headers = { Accept: 'application/json' };
    if (token) headers.Authorization = 'Bearer ' + token;
    if (payload) headers['Content-Type'] = 'application/json';
    const response = await fetch(api + path, {
      method: payload ? 'POST' : 'GET',
      credentials: token ? 'omit' : 'same-origin',
      cache: 'no-store', redirect: 'error', headers,
      body: payload ? JSON.stringify(payload) : undefined,
      signal: AbortSignal.timeout(20000),
    });
    if (response.ok) return response.json();
    if (response.status === 404) throw new Error('Ce lien est indisponible ou a été révoqué.');
    if (response.status === 401) throw new Error('Reconnectez-vous à Personal Memory pour ouvrir l’aperçu ou gérer vos liens.');
    if (response.status === 403) throw new Error('Cette session ne permet pas de créer un partage.');
    if (response.status === 400) throw new Error('Vérifiez les réglages de la vue avant de la partager.');
    throw new Error('Le partage est momentanément indisponible. Réessayez.');
  }

  function previewURL(payload) {
    return page + '#preview=' + encodeURIComponent(JSON.stringify(payload));
  }

  function setupLinkMenus() {
    const menus = document.querySelectorAll('.view-links');
    for (const menu of menus) {
      const trigger = menu.querySelector('.view-links-trigger');
      const expanded = () => trigger.getAttribute('aria-expanded') === 'true';
      function close(restoreFocus = false) {
        if (!expanded()) return;
        trigger.setAttribute('aria-expanded', 'false');
        if (restoreFocus) trigger.focus({ preventScroll:true });
      }
      trigger.addEventListener('click', () => trigger.setAttribute('aria-expanded', String(!expanded())));
      menu.addEventListener('keydown', event => {
        if (event.key !== 'Escape' || !expanded()) return;
        event.preventDefault();
        close(true);
      });
      menu.addEventListener('focusout', event => {
        if (event.relatedTarget && !menu.contains(event.relatedTarget)) close();
      });
      document.addEventListener('click', event => {
        if (!menu.contains(event.target)) close();
        else if (event.target.closest('.view-link-actions button')) close(menu.contains(document.activeElement));
      });
    }
  }

  function familySummary({ policy, filters, scopeDepth, allUnions, partnerBranches, fullPartnerBranches }, personName) {
    if (policy === 'family-v1' || fullPartnerBranches) {
      const partners = allUnions ? 'ses partenaires et anciens partenaires' : 'ses conjoints et partenaires actuels';
      return `Ascendants, descendants et branches des fratries de la personne source et de ${partners}. Conjoints et partenaires de la fratrie de la personne source inclus.`;
    }
    const labels = {
      ancestors: partnerBranches ? 'Ascendants sans limite' : 'Ascendants',
      partners: allUnions ? 'Toutes les unions' : 'Conjoints et partenaires actuels',
      siblings: partnerBranches ? 'Fratries des lignées partagées' : 'Frères et sœurs',
      children: partnerBranches ? 'Descendants sans limite' : 'Descendants',
    };
    const branches = Object.keys(labels).filter(key => filters[key]).map(key => labels[key]);
    if (!branches.length) return 'Personne source seule';
    if (partnerBranches) {
      if (filters.siblings && (filters.ancestors || Object.values(partnerBranches).some(grant => grant.ancestors))) {
        branches.push('Branches descendantes des ascendants et de leur fratrie');
      }
      for (const [id, grant] of Object.entries(partnerBranches)) {
        const name = personName(id);
        if (!name) continue;
        const directions = [grant.ancestors && 'ascendants', grant.children && 'descendants'].filter(Boolean);
        branches.push(`${name} (${directions.join(' et ')} sans limite)`);
      }
      return branches.join(' · ');
    }
    const depth = scopeDepth === 1 ? 'Liens directs' : `Jusqu’à ${scopeDepth} liens depuis la source`;
    return `${branches.join(' · ')} · ${depth}`;
  }

  function giftSummary(settings) {
    const parts = [`${settings.occasion} ${settings.year}`];
    const donors = settings.root ? 1 + (settings.additional_roots?.length || 0) : 0;
    const recipients = settings.included?.length || 0;
    const exclusions = settings.excluded?.length || 0;
    if (donors) parts.push(donors === 1 ? '1 donateur' : `${donors} donateurs`);
    if (recipients) parts.push(recipients === 1 ? '1 destinataire sélectionné' : `${recipients} destinataires sélectionnés`);
    if (exclusions) parts.push(exclusions === 1 ? '1 destinataire exclu' : `${exclusions} destinataires exclus`);
    return parts.join(' · ');
  }

  function setupOwner({ giftScope, familyScope, canShare, text, button }) {
    const dialog = $('share-dialog'), create = $('share-create'), preview = $('share-preview');
    const status = $('share-management-status'), list = $('share-links'), result = $('share-result');
    const close = $('share-close'), link = $('share-url');
    const summary = $('share-summary'), listStatus = $('share-list-status'), retryList = $('share-list-retry');
    let draft, opener, busy = false, listing = 0;

    function setBusy(value) {
      busy = value;
      close.disabled = value;
      preview.inert = value;
      retryList.disabled = value;
      create.disabled = value;
      for (const action of list.querySelectorAll('button')) action.disabled = value;
    }

    async function refresh() {
      const current = ++listing;
      let shares;
      try {
        shares = await request('shares');
      } catch {
        if (current === listing && dialog.open) {
          listStatus.textContent = 'La liste des liens actifs n’a pas pu être actualisée.';
          retryList.hidden = false;
        }
        return;
      }
      if (current !== listing || !dialog.open) return;
      listStatus.textContent = '';
      retryList.hidden = true;
      list.replaceChildren();
      $('share-empty').hidden = shares.length > 0;
      for (const share of shares) {
        const name = text('strong', share.label);
        const created = new Date(share.created_at).toLocaleString('fr-FR', { dateStyle: 'medium', timeStyle: 'short' });
        const meta = text('div', '');
        meta.append(name, text('small', created, 'muted'));
        const view = text('a', 'Aperçu', 'button');
        view.href = previewURL({ id: share.id });
        view.target = '_blank';
        view.rel = 'noopener noreferrer';
        const revoke = button('Révoquer', async () => {
          if (busy) return;
          setBusy(true);
          status.textContent = '';
          let revoked = false;
          try {
            await request('shares/revoke', { payload: { id: share.id } });
            revoked = true;
            if (result.dataset.shareId === share.id) {
              result.hidden = true;
              link.value = '';
            }
            row.remove();
            status.textContent = 'Lien révoqué.';
            await refresh();
          } catch (error) {
            status.textContent = error.message;
          } finally {
            setBusy(false);
            // The removed row held focus and Close is disabled while busy.
            if (revoked && dialog.open) close.focus();
          }
        }, 'danger');
        // The date tells apart links created from the same view.
        revoke.setAttribute('aria-label', `Révoquer le lien · ${share.label} · ${created}`);
        view.setAttribute('aria-label', `Aperçu du lien · ${share.label} · ${created}`);
        const actions = text('div', '', 'share-actions');
        if (share.url) {
          const copy = button('Copier le lien', () => copyLink(share.id, localURL(share.url)));
          copy.setAttribute('aria-label', `Copier le lien · ${share.label} · ${created}`);
          actions.append(copy);
        } else {
          meta.append(text('small', 'Adresse non récupérable : révoquez ce lien et recréez-le pour le copier.', 'muted'));
        }
        actions.append(view, revoke);
        const row = text('li', '');
        row.append(meta, actions);
        list.append(row);
      }
    }

    // Without clipboard access, the address is shown selected for a manual copy.
    async function copyLink(id, url) {
      try {
        await navigator.clipboard.writeText(url);
        status.textContent = 'Lien privé copié.';
      } catch {
        link.value = url;
        result.dataset.shareId = id;
        result.hidden = false;
        link.focus();
        link.select();
        status.textContent = 'Copiez le lien sélectionné.';
      }
    }

    function open(scope, guidance, trigger) {
      if (dialog.open) return;
      const writable = canShare();
      opener = trigger;
      draft = writable ? scope() : null;
      create.hidden = preview.hidden = !draft;
      const hint = $('share-hint');
      hint.textContent = draft ? 'Toute personne disposant du lien pourra consulter cette vue. Les ajouts compris dans ses réglages apparaîtront à l’ouverture.' : guidance;
      hint.hidden = !writable;
      summary.hidden = !draft;
      if (draft) $('share-summary-text').textContent = draft.kind === 'tree'
        ? familySummary(draft.settings)
        : giftSummary(draft.settings);
      if (!preview.hidden) preview.href = previewURL(draft);
      else preview.removeAttribute('href');
      list.replaceChildren();
      $('share-empty').hidden = true;
      status.textContent = listStatus.textContent = '';
      retryList.hidden = true;
      result.hidden = true;
      link.value = '';
      dialog.showModal();
      refresh();
    }

    $('gift-share').addEventListener('click', event => open(giftScope, 'Appliquez les filtres de Cadeaux avec une occasion et une année précises pour partager la vue.', event.currentTarget));
    $('family-share').addEventListener('click', event => open(familyScope, 'Affichez un arbre pour partager la vue.', event.currentTarget));
    close.addEventListener('click', () => dialog.close());
    retryList.addEventListener('click', refresh);
    dialog.addEventListener('cancel', event => { if (busy) event.preventDefault(); });
    dialog.addEventListener('close', () => {
      link.value = '';
      draft = null;
      const focus = opener.getClientRects().length ? opener : opener.closest('.view-links')?.querySelector('.view-links-trigger');
      focus?.focus({ preventScroll:true });
    });
    create.addEventListener('click', async () => {
      if (!draft || busy) return;
      setBusy(true);
      status.textContent = '';
      try {
        const share = await request('shares', { payload: draft });
        link.value = localURL(share.url);
        result.dataset.shareId = share.id;
        result.hidden = false;
        link.focus();
        link.select();
        status.textContent = 'Lien créé.';
        await refresh();
      } catch (error) {
        status.textContent = error.message;
      } finally {
        setBusy(false);
      }
    });
    $('share-copy').addEventListener('click', () => copyLink(result.dataset.shareId, link.value));
  }

  async function openShared(renderers) {
    const loading = $('loading');
    document.body.classList.add('shared-view');
    $('app-home').removeAttribute('href');
    document.querySelector('.skip-link').addEventListener('click', event => {
      event.preventDefault();
      $('main').focus();
    });
    loading.textContent = 'Ouverture de la vue…';
    function hideSharedView() {
      if ($('shared-person').open) $('shared-person').close();
      $('workspace').hidden = $('gifts').hidden = true;
    }
    window.addEventListener('hashchange', () => {
      hideSharedView();
      location.reload();
    });
    window.addEventListener('pagehide', event => {
      if (event.persisted) hideSharedView();
    });
    window.addEventListener('pageshow', event => {
      if (event.persisted) location.reload();
    });
    try {
      const hash = location.hash.slice(1);
      const preview = hash.startsWith('preview=');
      let view;
      if (preview) {
        const payload = JSON.parse(decodeURIComponent(hash.slice(8)));
        view = await request('shares/preview', { payload });
      } else {
        if (!/^[A-Za-z0-9_-]{43}$/.test(hash)) throw new Error('Ce lien est incomplet.');
        view = await request('shared', { token: hash });
      }
      const render = Object.hasOwn(renderers, view.kind) && renderers[view.kind];
      if (!render) throw new Error('Ce type de vue est indisponible.');
      $('share-mode').textContent = preview ? 'Aperçu · Lecture seule' : 'Vue partagée · Lecture seule';
      document.title = view.label + ' | Personal Memory';
      render(view);
      loading.hidden = true;
    } catch (error) {
      $('workspace').hidden = $('gifts').hidden = true;
      loading.textContent = error instanceof SyntaxError ? 'Ce lien est incomplet.' : error.message;
    }
  }

  return { setupLinkMenus, setupOwner, openShared, familySummary, isSharedPage: () => location.pathname === page };
})();
