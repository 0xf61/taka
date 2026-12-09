(() => {
  const validViews = ['fleet', 'networks', 'images', 'contexts', 'settings'];
  function viewFromHash() {
    const h = (location.hash || '').replace(/^#/, '');
    return validViews.includes(h) ? h : 'fleet';
  }

  const state = {
    view: viewFromHash(),
    ctx: '',
    ctxSeq: 0,
    viewSeq: 0,
    ctxAbort: null,
    viewErr: false,
    contexts: [],
    containers: [],
    networks: [],
    images: [],
    imageUpdates: {},
    checkingImages: false,
    pullingImages: {},
    streamingPulls: {},
    pullProgress: null,
    pullJobs: [],
    pullPollTimer: null,
    lastFleetKey: '',
    lastNetworksKey: '',
    tunnels: [],
    presets: ['pwnbox', 'kali', 'arch', 'alpine'],
    settings: null,
    selectedIdx: 0,
    inspectedId: '',
    filter: '',
    authRequired: true,
    sse: null,
    sseTimer: null,
    lastFocus: null,
    inspTimer: null,
    passthroughEnv: (() => {
      try {
        const raw = localStorage.getItem('taka.passthroughEnv');
        return raw ? JSON.parse(raw) : null;
      } catch (_) { return null; }
    })(),
  };

  function savePassthroughEnv(list) {
    state.passthroughEnv = Array.from(new Set(list)).sort();
    try { localStorage.setItem('taka.passthroughEnv', JSON.stringify(state.passthroughEnv)); } catch (_) {}
  }

  function ensureDefaultPassthroughEnv(keys) {
    if (state.passthroughEnv !== null) return;
    const defaults = (keys || []).filter((k) => k.startsWith('IZ_'));
    savePassthroughEnv(defaults);
  }

  const $ = (id) => document.getElementById(id);

  function el(tag, attrs = {}, children = []) {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) {
      if (k === 'class') node.className = v;
      else if (k === 'text') node.textContent = v;
      else if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
      else if (v === false || v === null || v === undefined) continue;
      else if (v === true) node.setAttribute(k, '');
      else node.setAttribute(k, v);
    }
    for (const ch of children) {
      if (typeof ch === 'string') node.appendChild(document.createTextNode(ch));
      else if (ch) node.appendChild(ch);
    }
    return node;
  }

  function toast(msg) {
    const t = $('toast');
    t.textContent = msg;
    t.classList.remove('hidden');
    clearTimeout(toast._timer);
    toast._timer = setTimeout(() => t.classList.add('hidden'), 2600);
  }

  function ctxQuery() {
    return state.ctx ? `?ctx=${encodeURIComponent(state.ctx)}` : '';
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({}, opts.headers || {});
    if (opts.method && opts.method !== 'GET') {
      headers['X-Taka-Requested-With'] = '1';
      const isRawBody = opts.body instanceof Blob || opts.body instanceof ArrayBuffer || ArrayBuffer.isView(opts.body) || opts.body instanceof FormData;
      if (opts.body && typeof opts.body !== 'string' && !isRawBody) {
        headers['Content-Type'] = 'application/json';
        opts.body = JSON.stringify(opts.body);
      }
    }
    const res = await fetch(path, Object.assign({}, opts, { headers }));
    if (res.status === 401) {
      showLogin();
      throw new Error('Unauthorized');
    }
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return data;
  }

  function showLogin() {
    $('app').classList.add('hidden');
    $('login-screen').classList.remove('hidden');
    $('login-secret').focus();
  }

  function showApp() {
    $('login-screen').classList.add('hidden');
    $('app').classList.remove('hidden');
    if (state.authRequired) $('btn-logout').classList.remove('hidden');
  }

  async function boot() {
    applyViewChrome(state.view);
    const health = await fetch('/api/health').then((r) => r.json());
    $('ver-badge').textContent = health.version || 'dev';
    state.authRequired = !!health.auth_required;
    if (health.auth_required && !health.authenticated) {
      showLogin();
      return;
    }
    showApp();
    await loadContexts();
    probeContexts(true);
    await refreshAll();
    if (state.passthroughEnv === null) {
      api(`/api/settings${ctxQuery()}`).then((s) => ensureDefaultPassthroughEnv(s.host_env_keys)).catch(() => {});
    }
    connectSSE();
  }

  let lastProbeAt = 0;
  async function probeContexts(force = false) {
    const now = Date.now();
    if (!force && now - lastProbeAt < 5000) return;
    lastProbeAt = now;
    try {
      const data = await api('/api/contexts?probe=1');
      if (Array.isArray(data.contexts)) {
        state.contexts = data.contexts;
        renderContextPills();
        if (state.view === 'contexts') renderContexts();
      }
    } catch (_) {}
  }

  async function loadContexts() {
    const prevByName = new Map(state.contexts.map((c) => [c.name, c]));
    const data = await api('/api/contexts');
    state.contexts = (data.contexts || []).map((c) => {
      const prev = prevByName.get(c.name);
      return prev && typeof prev.online === 'boolean'
        ? Object.assign({}, c, { online: prev.online, api_version: prev.api_version, error: prev.error })
        : c;
    });
    if (!state.ctx) state.ctx = data.active || '';
    renderContextPills();
  }

  function closeCtxMenu() {
    const m = $('ctx-menu');
    const p = $('daemon-pill');
    if (m) m.classList.add('hidden');
    if (p) p.setAttribute('aria-expanded', 'false');
  }

  async function selectContext(name) {
    state.ctx = name;
    state.ctxSeq += 1;
    state.viewSeq += 1;
    state.viewErr = false;
    const seq = state.ctxSeq;
    if (state.ctxAbort) {
      state.ctxAbort.abort();
    }
    state.ctxAbort = new AbortController();
    if (state.sse) {
      state.sse.close();
      state.sse = null;
    }
    clearTimeout(state.sseTimer);
    clearTimeout(state.pullPollTimer);
    state.selectedIdx = 0;
    state.containers = [];
    state.networks = [];
    state.images = [];
    state.imageUpdates = {};
    state.pullingImages = {};
    state.streamingPulls = {};
    state.pullProgress = null;
    state.pullJobs = [];
    state.checkingImages = false;
    state.settings = null;
    closeInspector();
    closeCtxMenu();
    $('view-container').replaceChildren(el('div', { class: 'card muted', text: `Connecting to ${name}…` }));
    const pill = $('daemon-pill');
    if (pill) {
      pill.textContent = `${name || 'context'} · connecting… ▾`;
      pill.className = 'pill pill-btn';
    }
    state.lastFleetKey = '';
    state.lastNetworksKey = '';
    renderContextPills();
    if (state.view === 'contexts') renderContexts();
    if (name && name !== 'env') {
      api('/api/contexts/active', { method: 'POST', body: { name } }).catch(() => {});
    }
    await refreshAll();
    if (seq !== state.ctxSeq) return;
    connectSSE();
  }

  function statusDotClass(c) {
    if (c.online === true) return 'state-dot running';
    if (c.online === false) return 'state-dot exited';
    return 'state-dot';
  }

  function buildContextPill(c) {
    return el('button', {
      type: 'button',
      class: `ctx-pill ${c.name === state.ctx ? 'active' : ''}`,
      title: c.error || c.host || '',
      onclick: () => selectContext(c.name),
    }, [
      el('span', { style: 'display:flex;align-items:center;min-width:0' }, [
        el('span', { class: statusDotClass(c) }),
        el('span', { text: c.name }),
      ]),
      el('span', { class: 'ctx-tag', text: c.online && c.api_version ? `API ${c.api_version}` : c.transport }),
    ]);
  }

  function renderContextPills() {
    for (const id of ['ctx-pills', 'ctx-menu']) {
      const box = $(id);
      if (!box) continue;
      box.replaceChildren(...state.contexts.map(buildContextPill));
    }
  }

  function connectSSE() {
    if (state.sse) state.sse.close();
    const src = new EventSource(`/api/events${ctxQuery()}`);
    src.onmessage = () => {
      clearTimeout(state.sseTimer);
      state.sseTimer = setTimeout(() => refreshCurrentView(), 400);
    };
    src.onerror = async () => {
      try {
        const h = await fetch('/api/health').then((r) => r.json());
        if (h.auth_required && !h.authenticated) {
          src.close();
          state.sse = null;
          showLogin();
        }
      } catch (_) {}
    };
    state.sse = src;
  }

  function applyDaemonSettings(s) {
    const pill = $('daemon-pill');
    state.settings = s;
    if (!pill || !s) return;
    if (s.daemon_ok) {
      pill.textContent = `${s.context.name} · API ${s.api_version || 'ok'} ▾`;
      pill.className = 'pill pill-btn ok';
      if (!state.viewErr) $('banner-err').classList.add('hidden');
    } else {
      pill.textContent = `${s.context.name} · offline ▾`;
      pill.className = 'pill pill-btn err';
    }
  }

  async function refreshAll() {
    if (state.view === 'settings') {
      await refreshCurrentView();
      return;
    }
    await Promise.all([refreshCurrentView(), checkDaemon()]);
  }

  async function checkDaemon() {
    const pill = $('daemon-pill');
    const seq = state.ctxSeq;
    const signal = state.ctxAbort ? state.ctxAbort.signal : undefined;
    try {
      const s = await api(`/api/settings${ctxQuery()}`, { signal });
      if (seq !== state.ctxSeq) return;
      applyDaemonSettings(s);
    } catch (e) {
      if (seq !== state.ctxSeq || (e && e.name === 'AbortError')) return;
      pill.textContent = `${state.ctx || 'context'} · error ▾`;
      pill.className = 'pill pill-btn err';
    }
  }

  function renderOfflineState(msg) {
    state.lastFleetKey = '';
    state.lastNetworksKey = '';
    const ctxButtons = state.contexts.map((c) => el('button', {
      class: `btn sm ${c.name === state.ctx ? 'primary' : ''}`,
      text: `${c.name} (${c.transport})`,
      onclick: () => selectContext(c.name),
    }));
    $('view-container').replaceChildren(el('div', { class: 'card offline-card' }, [
      el('h3', { text: `Context unreachable · ${state.ctx || 'default'}` }),
      el('div', { class: 'muted mono', text: msg }),
      ctxButtons.length ? el('div', { class: 'offline-ctxs' }, ctxButtons) : null,
    ]));
  }

  function renderCurrentView() {
    if (state.view === 'fleet') renderFleet(true);
    else if (state.view === 'networks') renderNetworks();
    else if (state.view === 'images') renderImages();
    else if (state.view === 'contexts') renderContexts();
    else if (state.view === 'settings') renderSettings();
  }

  async function refreshCurrentView() {
    const seq = state.ctxSeq;
    const vseq = state.viewSeq;
    const view = state.view;
    const signal = state.ctxAbort ? state.ctxAbort.signal : undefined;
    const stale = () => seq !== state.ctxSeq || vseq !== state.viewSeq || view !== state.view;
    try {
      if (view === 'fleet') {
        const [res, tuns] = await Promise.all([
          api(`/api/containers${ctxQuery()}`, { signal }),
          api('/api/tunnels', { signal }).catch(() => []),
        ]);
        if (stale()) return;
        state.containers = Array.isArray(res) ? res : [];
        state.tunnels = Array.isArray(tuns) ? tuns : [];
        state.viewErr = false;
        renderFleet(true);
        syncTunnelLists();
      } else if (view === 'networks') {
        const res = await api(`/api/networks${ctxQuery()}`, { signal });
        if (stale()) return;
        state.networks = Array.isArray(res) ? res : [];
        state.viewErr = false;
        renderNetworks();
      } else if (view === 'images') {
        const [res, pullsRes] = await Promise.all([
          api(`/api/images${ctxQuery()}`, { signal }),
          api(`/api/images/pull${ctxQuery()}`, { signal }).catch(() => null),
        ]);
        if (stale()) return;
        state.images = (res && res.images) || [];
        state.presets = (res && res.presets) || state.presets;
        applyPullJobs((pullsRes && pullsRes.jobs) || [], true);
        state.viewErr = false;
        renderImages();
        if (Object.keys(state.imageUpdates).length === 0 && !state.checkingImages) {
          checkImageUpdates(null, true);
        }
      } else if (view === 'contexts') {
        await loadContexts();
        if (stale()) return;
        state.viewErr = false;
        renderContexts();
      } else if (view === 'settings') {
        const res = await api(`/api/settings${ctxQuery()}`, { signal });
        if (stale()) return;
        applyDaemonSettings(res);
        state.viewErr = false;
        renderSettings();
      }
      $('banner-err').classList.add('hidden');
    } catch (e) {
      if (stale() || (e && e.name === 'AbortError')) return;
      if (e.message !== 'Unauthorized') {
        state.viewErr = true;
        if (view === 'fleet') state.containers = [];
        else if (view === 'networks') state.networks = [];
        else if (view === 'images') state.images = [];
        $('banner-err').textContent = e.message;
        $('banner-err').classList.remove('hidden');
        renderOfflineState(e.message);
      }
    }
  }

  function filteredItems(list, fields) {
    const q = state.filter.trim().toLowerCase();
    if (!q) return list;
    return list.filter((it) => fields(it).toLowerCase().includes(q));
  }

  function formatImageLabel(c) {
    const raw = (c && c.image) || '';
    if (!raw) return '';
    if (raw.startsWith('sha256:')) return c.managed ? 'taka (old)' : 'untagged';
    return raw.replace(/@sha256:[0-9a-f]+$/i, '');
  }

  const PORT_SERVICES = {
    22: 'SSH',
    80: 'HTTP',
    443: 'HTTPS',
    1080: 'SOCKS',
    1337: 'Tuxee',
    3306: 'MySQL',
    5432: 'Postgres',
    6379: 'Redis',
    7474: 'Neo4j',
    7687: 'Bolt',
    9050: 'Tor',
  };

  function formatPortLabel(pub, priv) {
    const svc = PORT_SERVICES[priv];
    if (svc) return `:${pub} ${svc}`;
    return pub !== priv ? `:${pub}→${priv}` : `:${pub}`;
  }

  function renderFleet(preserveScroll = false) {
    const viewEl = $('view-container');
    const prevScroll = preserveScroll ? viewEl.scrollTop : 0;
    const items = filteredItems(state.containers, (c) => `${c.name} ${c.image} ${c.state} ${(c.networks || []).join(' ')}`);
    clampSelection(items.length);
    const fleetKey = JSON.stringify([
      state.selectedIdx,
      state.filter,
      items.map((c) => [c.id, c.name, c.image, c.state, c.status, c.networks, c.ports]),
      (state.tunnels || []).filter((t) => t.active).map((t) => [t.id, t.container_id, t.listen_addr, t.target_port]),
    ]);
    if (fleetKey === state.lastFleetKey && viewEl.firstChild && (viewEl.firstChild.className === 'table-wrap' || items.length === 0)) {
      return;
    }
    state.lastFleetKey = fleetKey;
    const tbody = el('tbody');
    for (let i = 0; i < items.length; i++) {
      const c = items[i];
      const running = c.state === 'running';
      const customNets = (c.networks || []).filter((n) => n !== 'bridge');
      const visibleNets = customNets.length ? customNets : ((c.networks || []).length > 1 ? c.networks : []);
      const netChips = visibleNets.map((n) => el('span', { class: 'chip', text: n }));
      const portChips = (c.ports || [])
        .filter((p) => p.public_port > 0)
        .map((p) => {
          const lbl = formatPortLabel(p.public_port, p.private_port);
          return p.url
            ? el('a', { class: 'chip', href: p.url, target: '_blank', rel: 'noopener', text: lbl, onclick: (e) => e.stopPropagation() })
            : el('span', { class: 'chip', text: lbl });
        });
      const tunChips = (state.tunnels || [])
        .filter((t) => t.container_id === c.id && t.active)
        .map((t) => {
          const svc = PORT_SERVICES[t.target_port];
          const lbl = svc ? `⇄ ${t.listen_addr} ${svc}` : (t.local_port !== t.target_port ? `⇄ ${t.listen_addr}→:${t.target_port}` : `⇄ ${t.listen_addr}`);
          return el('a', {
            class: 'chip tun-chip',
            href: `http://${t.listen_addr}`,
            target: '_blank',
            rel: 'noopener',
            text: lbl,
            onclick: (e) => e.stopPropagation(),
          });
        });
      const metaChips = [...netChips, ...portChips, ...tunChips];
      const acts = el('div', { class: 'actions' }, [
        el('button', { class: 'btn sm', text: 'Info', onclick: (e) => { e.stopPropagation(); openInspector(c); } }),
        el('button', { class: 'btn sm', text: running ? 'Stop' : 'Start', onclick: (e) => { e.stopPropagation(); toggleContainer(c, e.currentTarget); } }),
        el('button', { class: 'btn sm', text: 'Net', onclick: (e) => { e.stopPropagation(); openWireModal(c); } }),
        el('button', { class: 'btn sm danger', text: '✕', onclick: (e) => { e.stopPropagation(); confirmRemove('container', c.id, c.name); } }),
      ]);
      const imgLabel = formatImageLabel(c);
      const tr = el('tr', {
        class: `row ${i === state.selectedIdx ? 'selected' : ''}`,
        onclick: () => {
          state.selectedIdx = i;
          renderFleet(true);
          if (running) openTerminalModal(c);
          else openInspector(c);
        },
      }, [
        el('td', {}, [el('span', { class: `state-dot ${c.state}` }), el('strong', { text: c.name || c.short_id })]),
        el('td', { class: `mono img-col${c.image && c.image.startsWith('sha256:') ? ' muted' : ''}`, title: c.image, text: imgLabel }),
        el('td', {}, metaChips),
        el('td', { class: 'muted', text: c.status || c.state }),
        el('td', {}, [acts]),
      ]);
      tbody.appendChild(tr);
    }
    const tbl = el('table', {}, [
      el('thead', {}, [el('tr', {}, [
        el('th', { text: 'Name' }), el('th', { text: 'Image' }), el('th', { text: 'Networks' }), el('th', { text: 'Status' }), el('th', { text: '' }),
      ])]),
      tbody,
    ]);
    $('view-container').replaceChildren(items.length ? el('div', { class: 'table-wrap' }, [tbl]) : el('div', { class: 'card muted', text: 'No vessels in this context. Press n to launch one.' }));
    if (preserveScroll) viewEl.scrollTop = prevScroll;
    else scrollSelectedIntoView();
  }

  function isBuiltinNetwork(n) {
    return Boolean(n && (n.name === 'bridge' || n.name === 'host' || n.name === 'none'));
  }

  function renderNetworks() {
    const viewEl = $('view-container');
    const items = filteredItems(state.networks, (n) => `${n.name} ${n.driver} ${n.subnet || ''}`);
    clampSelection(items.length);
    const netKey = JSON.stringify([
      state.selectedIdx,
      state.filter,
      items.map((n) => [n.id, n.name, n.driver, n.subnet, n.internal, Object.keys(n.containers || {}).sort()]),
    ]);
    if (netKey === state.lastNetworksKey && viewEl.firstChild && viewEl.firstChild.className && viewEl.firstChild.className.includes('table-wrap')) {
      return;
    }
    state.lastNetworksKey = netKey;
    const tbody = el('tbody');
    for (let i = 0; i < items.length; i++) {
      const n = items[i];
      const count = Object.keys(n.containers || {}).length;
      const builtin = isBuiltinNetwork(n);
      const tr = el('tr', {
        class: `row ${i === state.selectedIdx ? 'selected' : ''}`,
        onclick: () => {
          state.selectedIdx = i;
          renderNetworks();
          openNetworkWireModal(n);
        },
      }, [
        el('td', {}, [el('strong', { text: n.name })]),
        el('td', { class: 'mono', text: n.driver }),
        el('td', { class: 'mono', text: n.subnet || 'auto' }),
        el('td', { text: n.internal ? 'internal' : 'external' }),
        el('td', { class: 'mono', text: String(count) }),
        el('td', {}, [el('div', { class: 'actions' }, [
          el('button', { class: 'btn sm', text: 'Wire', onclick: (e) => { e.stopPropagation(); openNetworkWireModal(n); } }),
          builtin ? null : el('button', { class: 'btn sm danger', text: '✕', onclick: (e) => { e.stopPropagation(); confirmRemove('network', n.id, n.name); } }),
        ].filter(Boolean))]),
      ]);
      tbody.appendChild(tr);
    }
    const tbl = el('table', {}, [
      el('thead', {}, [el('tr', {}, [
        el('th', { text: 'Name' }), el('th', { text: 'Driver' }), el('th', { text: 'Subnet' }), el('th', { text: 'Scope' }), el('th', { text: 'Vessels' }), el('th', { text: '' }),
      ])]),
      tbody,
    ]);
    $('view-container').replaceChildren(el('div', { class: 'table-wrap compact-mobile' }, [tbl]));
    scrollSelectedIntoView();
  }

  function scrollSelectedIntoView() {
    const sel = $('view-container').querySelector('tr.row.selected');
    if (sel) sel.scrollIntoView({ block: 'nearest' });
  }

  function imageUpdateBadge(key) {
    const upd = state.imageUpdates[key];
    if (!upd) return null;
    if (upd.status === 'up_to_date') {
      return el('span', { class: 'pill ok', style: 'font-size:11px;padding:1px 6px', text: 'Up to date' });
    }
    if (upd.status === 'update_available') {
      return el('span', { class: 'badge', style: 'font-size:11px;padding:2px 6px', text: 'Update available' });
    }
    if (upd.status === 'not_pulled') {
      return el('span', { class: 'mono muted', style: 'font-size:11px', text: 'Not pulled' });
    }
    if (upd.status === 'local_only') {
      return el('span', { class: 'mono muted', style: 'font-size:11px', text: 'Local' });
    }
    if (upd.status === 'error') {
      return el('span', { class: 'pill err', style: 'font-size:11px;padding:1px 6px', title: upd.error || 'Check failed', text: 'Check failed' });
    }
    return null;
  }

  function collectCheckTargets() {
    const set = new Set();
    for (const p of state.presets) set.add(`ghcr.io/0xf61/taka:${p}`);
    for (const img of state.images) {
      for (const t of (img.tags || [])) {
        if (t && t !== '<none>' && t !== '<none>:<none>' && !t.endsWith(':<none>') && !t.endsWith(':local')) {
          set.add(t);
        }
      }
    }
    return Array.from(set);
  }

  async function checkImageUpdates(targets, silent = false) {
    if (state.checkingImages) return;
    const seq = state.ctxSeq;
    const signal = state.ctxAbort ? state.ctxAbort.signal : undefined;
    const list = targets && targets.length ? targets : collectCheckTargets();
    state.checkingImages = true;
    if (state.view === 'images') renderImages();
    try {
      const res = await api(`/api/images/check${ctxQuery()}`, {
        method: 'POST',
        signal,
        body: { targets: list },
      });
      if (seq !== state.ctxSeq) return;
      const results = (res && res.results) || [];
      let updates = 0;
      let errors = 0;
      for (const r of results) {
        if (r.image) state.imageUpdates[r.image] = r;
        if (r.preset) state.imageUpdates[r.preset] = r;
        if (r.status === 'update_available') updates++;
        else if (r.status === 'error') errors++;
      }
      if (!silent) {
        if (updates > 0) {
          toast(`${updates} image update${updates === 1 ? '' : 's'} available`);
        } else if (errors > 0) {
          toast(`${errors} image check${errors === 1 ? '' : 's'} failed`);
        } else {
          toast('All checked images are up to date');
        }
      }
    } catch (e) {
      if (seq !== state.ctxSeq || (e && e.name === 'AbortError')) return;
      if (!silent) toast(e.message);
    } finally {
      if (seq === state.ctxSeq) {
        state.checkingImages = false;
        if (state.view === 'images') renderImages();
      }
    }
  }

  function applyPullJobs(jobs, skipRefresh = false) {
    state.pullJobs = Array.isArray(jobs) ? jobs : [];
    const runningSet = new Set();
    let activeJob = null;
    let stateChanged = false;
    for (const j of state.pullJobs) {
      if (j.running) {
        runningSet.add(j.image);
        if (!activeJob) activeJob = j;
      } else if (state.pullingImages[j.image] && !state.streamingPulls[j.image]) {
        delete state.pullingImages[j.image];
        stateChanged = true;
        if (j.error) toast(j.error);
        else toast(j.updated ? `Updated ${j.image}` : `${j.image} is already up to date`);
        if (!skipRefresh) {
          refreshCurrentView();
          checkImageUpdates([j.image], true);
        }
      }
    }
    for (const k of Object.keys(state.pullingImages)) {
      if (!runningSet.has(k) && !state.streamingPulls[k]) {
        delete state.pullingImages[k];
        stateChanged = true;
      }
    }
    for (const img of runningSet) {
      if (!state.pullingImages[img]) stateChanged = true;
      state.pullingImages[img] = true;
    }
    if (activeJob && !state.streamingPulls[activeJob.image]) {
      state.pullProgress = { target: activeJob.image, line: activeJob.line || 'Pulling in background...' };
    } else if (!activeJob && Object.keys(state.pullingImages).length === 0) {
      if (state.pullProgress) stateChanged = true;
      state.pullProgress = null;
    }
    clearTimeout(state.pullPollTimer);
    if (activeJob && !state.streamingPulls[activeJob.image]) {
      state.pullPollTimer = setTimeout(pollPullJobs, 900);
    }
    return stateChanged;
  }

  async function pollPullJobs() {
    if (state.view !== 'images') return;
    const seq = state.ctxSeq;
    const signal = state.ctxAbort ? state.ctxAbort.signal : undefined;
    try {
      const res = await api(`/api/images/pull${ctxQuery()}`, { signal });
      if (seq !== state.ctxSeq) return;
      const changed = applyPullJobs((res && res.jobs) || [], false);
      updatePullProgressBox();
      if (changed && state.view === 'images') renderImages();
    } catch (e) {
      if (seq !== state.ctxSeq || (e && e.name === 'AbortError')) return;
      if (Object.keys(state.pullingImages).length > 0) {
        state.pullPollTimer = setTimeout(pollPullJobs, 1500);
      }
    }
  }

  function updatePullProgressBox() {
    const box = $('pull-progress-box');
    const p = state.pullProgress;
    if (!box) return;
    if (!p) {
      box.classList.add('hidden');
      return;
    }
    box.classList.remove('hidden');
    const title = box.querySelector('[data-pull-title]');
    const line = box.querySelector('[data-pull-line]');
    if (title) title.textContent = `Pulling ${p.target}...`;
    if (line) line.textContent = p.line || 'Connecting to Docker daemon...';
  }

  async function pullImage(target) {
    if (!target || state.pullingImages[target]) return;
    const seq = state.ctxSeq;
    const signal = state.ctxAbort ? state.ctxAbort.signal : undefined;
    state.pullingImages[target] = true;
    state.streamingPulls[target] = true;
    state.pullProgress = { target, line: 'Starting docker pull...' };
    if (state.view === 'images') renderImages();
    try {
      const resp = await fetch(`/api/images/pull${ctxQuery()}`, {
        method: 'POST',
        signal,
        headers: {
          'Content-Type': 'application/json',
          'X-Taka-Requested-With': '1',
        },
        body: JSON.stringify({ target }),
      });
      if (!resp.ok) {
        let msg = `HTTP ${resp.status}`;
        try {
          const errJson = await resp.json();
          if (errJson && errJson.error) msg = errJson.error;
        } catch (_) {}
        throw new Error(msg);
      }

      let pulledRef = target;
      let updated = false;
      let gotResult = false;
      let streamErr = '';
      if (resp.body && resp.body.getReader) {
        const reader = resp.body.getReader();
        const dec = new TextDecoder();
        let buf = '';
        while (true) {
          const { value, done } = await reader.read();
          if (done) break;
          buf += dec.decode(value, { stream: true });
          let idx;
          while ((idx = buf.indexOf('\n')) >= 0) {
            const raw = buf.slice(0, idx).trim();
            buf = buf.slice(idx + 1);
            if (!raw) continue;
            try {
              const ev = JSON.parse(raw);
              if (seq !== state.ctxSeq) break;
              if (ev.line) {
                state.pullProgress = { target, line: ev.line };
                updatePullProgressBox();
              }
              if (ev.error) streamErr = ev.error;
              if (ev.ok) {
                gotResult = true;
                if (ev.image) pulledRef = ev.image;
                if (typeof ev.updated === 'boolean') updated = ev.updated;
              }
            } catch (_) {}
          }
        }
      } else {
        const res = await resp.json();
        gotResult = Boolean(res && res.ok);
        if (res && res.image) pulledRef = res.image;
        if (res && typeof res.updated === 'boolean') updated = res.updated;
      }
      if (seq !== state.ctxSeq) return;
      if (streamErr) throw new Error(streamErr);
      if (!gotResult) throw new Error('Pull stream ended unexpectedly');

      toast(updated ? `Updated ${pulledRef}` : `${pulledRef} is already up to date`);
      await refreshCurrentView();
      if (seq !== state.ctxSeq) return;
      const chk = await api(`/api/images/check${ctxQuery()}`, {
        method: 'POST',
        signal,
        body: { targets: [pulledRef] },
      });
      if (seq !== state.ctxSeq) return;
      for (const r of ((chk && chk.results) || [])) {
        if (r.image) state.imageUpdates[r.image] = r;
        if (r.preset) state.imageUpdates[r.preset] = r;
      }
    } catch (e) {
      if (seq === state.ctxSeq && !(e && e.name === 'AbortError')) {
        toast(e.message);
      }
    } finally {
      if (seq === state.ctxSeq) {
        delete state.pullingImages[target];
        delete state.streamingPulls[target];
        if (Object.keys(state.pullingImages).length === 0) {
          state.pullProgress = null;
        }
        if (state.view === 'images') renderImages();
      }
    }
  }

  async function pullAllUpdates() {
    const seq = state.ctxSeq;
    const seen = new Set();
    const targets = [];
    for (const r of Object.values(state.imageUpdates)) {
      if (r && r.status === 'update_available' && r.image && !seen.has(r.image)) {
        seen.add(r.image);
        targets.push(r.image);
      }
    }
    for (const t of targets) {
      if (seq !== state.ctxSeq) break;
      await pullImage(t);
    }
  }

  function renderImages() {
    clampSelection(state.presets.length);
    const outdatedCount = new Set(
      Object.values(state.imageUpdates)
        .filter((r) => r && r.status === 'update_available' && r.image)
        .map((r) => r.image)
    ).size;
    const anyPulling = Object.keys(state.pullingImages).length > 0;

    const toolbar = el('div', { style: 'display:flex;align-items:center;justify-content:space-between;gap:8px;margin-bottom:10px;flex-wrap:wrap' }, [
      el('div', { class: 'muted', style: 'font-size:12px', text: 'Check registry digests for preset and tagged images' }),
      el('div', { style: 'display:flex;gap:8px;align-items:center' }, [
        outdatedCount > 0 ? el('button', {
          class: 'btn sm primary',
          disabled: anyPulling,
          text: anyPulling ? 'Pulling...' : `Pull updates (${outdatedCount})`,
          onclick: () => pullAllUpdates(),
        }) : null,
        el('button', {
          class: 'btn sm',
          disabled: state.checkingImages,
          text: state.checkingImages ? 'Checking...' : 'Check updates',
          onclick: () => checkImageUpdates(),
        }),
      ].filter(Boolean)),
    ]);

    const progressBox = el('div', {
      id: 'pull-progress-box',
      class: `card${state.pullProgress ? '' : ' hidden'}`,
      style: 'margin-bottom:10px;border-color:var(--sea);padding:10px 12px',
    }, [
      el('div', { style: 'display:flex;align-items:center;justify-content:space-between;gap:8px' }, [
        el('strong', { 'data-pull-title': '', style: 'font-size:12px;color:var(--sea)', text: state.pullProgress ? `Pulling ${state.pullProgress.target}...` : '' }),
        el('span', { class: 'pill', style: 'font-size:11px;padding:1px 6px', text: 'docker pull' }),
      ]),
      el('div', { 'data-pull-line': '', class: 'mono muted', style: 'font-size:12px;margin-top:4px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis', text: state.pullProgress ? state.pullProgress.line : '' }),
    ]);

    const cards = state.presets.map((p, i) => {
      const fullRef = `ghcr.io/0xf61/taka:${p}`;
      const upd = state.imageUpdates[p] || state.imageUpdates[fullRef];
      const pulling = Boolean(state.pullingImages[p] || state.pullingImages[fullRef]);
      const hasUpdate = upd && upd.status === 'update_available';
      return el('div', {
        class: `card ${i === state.selectedIdx ? 'selected' : ''}`,
        style: i === state.selectedIdx ? 'border-color: var(--sea)' : '',
      }, [
        el('div', { style: 'display:flex;align-items:center;justify-content:space-between;gap:6px' }, [
          el('h3', { text: p }),
          imageUpdateBadge(p) || imageUpdateBadge(fullRef),
        ].filter(Boolean)),
        el('div', { class: 'mono muted', text: fullRef }),
        el('div', { style: 'margin-top:8px;display:flex;gap:6px;flex-wrap:wrap' }, [
          el('button', { class: 'btn sm primary', text: `Launch ${p}`, onclick: () => openLaunchModal(p) }),
          el('button', {
            class: `btn sm ${hasUpdate ? '' : 'ghost'}`,
            style: hasUpdate ? 'border-color:var(--amber);color:var(--amber)' : '',
            disabled: pulling,
            text: pulling ? 'Pulling...' : (hasUpdate ? 'Update' : 'Pull'),
            onclick: () => pullImage(fullRef),
          }),
        ]),
      ]);
    });

    const items = filteredItems(state.images, (img) => `${(img.tags || []).join(' ')} ${img.id}`);
    const tbody = el('tbody');
    for (const img of items) {
      const tags = (img.tags && img.tags.length) ? img.tags : ['<none>'];
      const primaryTag = tags.find((t) => t && t !== '<none>' && t !== '<none>:<none>') || '';
      const isLocalOnly = primaryTag.endsWith(':local');
      const upd = primaryTag ? state.imageUpdates[primaryTag] : null;
      const pulling = Boolean(primaryTag && state.pullingImages[primaryTag]);
      const hasUpdate = upd && upd.status === 'update_available';
      const statusCell = upd
        ? imageUpdateBadge(primaryTag)
        : el('span', { class: 'mono muted', style: 'font-size:11px', text: isLocalOnly ? 'Local' : '—' });

      const actionBtn = primaryTag && !isLocalOnly
        ? el('button', {
            class: `btn sm ${hasUpdate ? '' : 'ghost'}`,
            style: hasUpdate ? 'border-color:var(--amber);color:var(--amber)' : '',
            disabled: pulling,
            text: pulling ? 'Pulling...' : (hasUpdate ? 'Update' : 'Pull'),
            onclick: () => pullImage(primaryTag),
          })
        : null;

      tbody.appendChild(el('tr', {}, [
        el('td', { class: 'mono', text: tags.join(', ') }),
        el('td', { class: 'mono muted', text: img.id }),
        el('td', { class: 'mono', text: fmtBytes(img.size) }),
        el('td', {}, [statusCell].filter(Boolean)),
        el('td', { style: 'text-align:right' }, actionBtn ? [actionBtn] : []),
      ]));
    }
    const tbl = el('table', { style: 'margin-top:12px' }, [
      el('thead', {}, [el('tr', {}, [
        el('th', { text: 'Tag' }),
        el('th', { text: 'ID' }),
        el('th', { text: 'Size' }),
        el('th', { text: 'Status' }),
        el('th', { text: '' }),
      ])]),
      tbody,
    ]);
    $('view-container').replaceChildren(
      toolbar,
      progressBox,
      el('div', { class: 'grid-cards' }, cards),
      el('div', { class: 'table-wrap compact-mobile' }, [tbl])
    );
  }

  function renderContexts() {
    clampSelection(state.contexts.length);
    const tbody = el('tbody');
    for (let i = 0; i < state.contexts.length; i++) {
      const c = state.contexts[i];
      tbody.appendChild(el('tr', {
        class: `row ${i === state.selectedIdx ? 'selected' : ''}`,
        onclick: () => { state.selectedIdx = i; renderContexts(); },
      }, [
        el('td', {}, [el('span', { class: statusDotClass(c) }), el('strong', { text: c.name })]),
        el('td', { class: 'mono', text: c.transport }),
        el('td', { class: 'mono muted', text: c.host || 'default' }),
        el('td', {}, [el('button', {
          class: `btn sm ${c.name === state.ctx ? 'primary' : ''}`,
          text: c.name === state.ctx ? 'Selected' : 'Select',
          onclick: (e) => {
            e.stopPropagation();
            selectContext(c.name);
          },
        })]),
      ]));
    }
    $('view-container').replaceChildren(el('div', { class: 'table-wrap compact-mobile' }, [el('table', {}, [
      el('thead', {}, [el('tr', {}, [el('th', { text: 'Context' }), el('th', { text: 'Transport' }), el('th', { text: 'Endpoint' }), el('th', { text: '' })])]),
      tbody,
    ])]));
    scrollSelectedIntoView();
  }

  function renderSettings() {
    const s = state.settings || {};
    const keys = s.host_env_keys || [];
    ensureDefaultPassthroughEnv(keys);
    const selected = new Set(state.passthroughEnv || []);

    const card = el('div', { class: 'card' }, [
      el('h3', { text: 'Bridge Telemetry' }),
      el('div', { class: 'mono', text: `Version: ${s.version || '-'} (${s.commit || '-'})` }),
      el('div', { class: 'mono', text: `Bind: ${s.bind || '-'}` }),
      el('div', { class: 'mono', text: `Auth required: ${s.auth}` }),
      el('div', { class: 'mono', text: `Active context: ${s.context ? s.context.name : '-'} (${s.context ? s.context.host : '-'})` }),
      state.authRequired ? el('div', { style: 'margin-top:10px' }, [
        el('button', { class: 'btn danger sm', text: 'Logout', onclick: () => $('btn-logout').click() }),
      ]) : null,
    ]);

    const prefixCounts = new Map();
    for (const k of keys) {
      const idx = k.indexOf('_');
      if (idx > 0) {
        const p = k.slice(0, idx + 1);
        prefixCounts.set(p, (prefixCounts.get(p) || 0) + 1);
      }
    }
    const prefixes = [...prefixCounts.entries()]
      .filter(([p, cnt]) => cnt >= 2 || p === 'IZ_')
      .map(([p]) => p)
      .sort((a, b) => (a === 'IZ_' ? -1 : b === 'IZ_' ? 1 : a.localeCompare(b)));

    const prefixBtns = prefixes.map((p) => {
      const matching = keys.filter((k) => k.startsWith(p));
      const allOn = matching.length > 0 && matching.every((k) => selected.has(k));
      return el('button', {
        class: `btn sm ${allOn ? 'primary' : ''}`,
        text: `${p}* (${matching.length})`,
        onclick: () => {
          const next = new Set(state.passthroughEnv || []);
          if (allOn) matching.forEach((k) => next.delete(k));
          else matching.forEach((k) => next.add(k));
          savePassthroughEnv([...next]);
          renderSettings();
        },
      });
    });

    const envFilter = el('input', { placeholder: 'Filter host env names (e.g. IZ_)', style: 'margin:8px 0' });
    const envListBox = el('div', { style: 'max-height:220px;overflow:auto;display:grid;gap:4px' });
    const drawEnvList = () => {
      const q = envFilter.value.trim().toLowerCase();
      const filtered = keys.filter((k) => !q || k.toLowerCase().includes(q));
      envListBox.replaceChildren(...filtered.map((k) => {
        const cb = el('input', { type: 'checkbox' });
        cb.checked = selected.has(k);
        cb.addEventListener('change', () => {
          const next = new Set(state.passthroughEnv);
          if (cb.checked) next.add(k); else next.delete(k);
          savePassthroughEnv([...next]);
        });
        return el('label', { class: 'row-inline mono', style: 'padding:2px 0' }, [cb, el('span', { text: k })]);
      }));
    };
    envFilter.addEventListener('input', drawEnvList);
    drawEnvList();

    const envCard = el('div', { class: 'card', style: 'margin-top:12px' }, [
      el('h3', { text: 'Host Env Passthrough (Names Only)' }),
      el('div', { class: 'muted', style: 'margin-bottom:8px', text: 'Passes selected env vars from the host shell on container launch. Values are never read or saved.' }),
      prefixBtns.length ? el('div', { class: 'actions', style: 'justify-content:flex-start;flex-wrap:wrap;margin-bottom:6px' }, prefixBtns) : null,
      envFilter,
      envListBox,
    ]);

    $('view-container').replaceChildren(card, envCard);
  }

  function closeInspector() {
    if (state.inspTimer) { clearInterval(state.inspTimer); state.inspTimer = null; }
    $('inspector').classList.add('hidden');
    state.inspectedId = '';
  }

  function renderStatsCard(stats) {
    const cpu = Math.max(0, stats.cpu_percent || 0);
    const memPct = Math.max(0, Math.min(100, stats.mem_percent || 0));
    const fillClass = (pct) => (pct >= 85 ? 'stat-fill crit' : pct >= 60 ? 'stat-fill warn' : 'stat-fill');
    return el('div', { class: 'card' }, [
      el('h3', { text: 'Resources' }),
      el('div', { class: 'stat-grid' }, [
        el('div', { class: 'stat-tile' }, [
          el('div', { class: 'stat-lbl', text: 'CPU' }),
          el('div', { class: 'stat-val', text: `${cpu.toFixed(1)}%` }),
          el('div', { class: 'stat-bar' }, [el('div', { class: fillClass(cpu), style: `width:${Math.min(100, cpu).toFixed(1)}%` })]),
        ]),
        el('div', { class: 'stat-tile' }, [
          el('div', { class: 'stat-lbl', text: 'Memory' }),
          el('div', { class: 'stat-val', text: fmtBytes(stats.mem_used) }),
          el('div', { class: 'stat-sub', text: `${memPct.toFixed(1)}%${stats.mem_limit ? ` / ${fmtBytes(stats.mem_limit)}` : ''}` }),
          el('div', { class: 'stat-bar' }, [el('div', { class: fillClass(memPct), style: `width:${memPct.toFixed(1)}%` })]),
        ]),
        el('div', { class: 'stat-tile' }, [
          el('div', { class: 'stat-lbl', text: 'PIDs' }),
          el('div', { class: 'stat-val', text: String(stats.pids || 0) }),
          el('div', { class: 'stat-sub', text: 'processes' }),
        ]),
        el('div', { class: 'stat-tile' }, [
          el('div', { class: 'stat-lbl', text: 'Network I/O' }),
          el('div', { class: 'stat-val', style: 'font-size:13px', text: `↓ ${fmtBytes(stats.net_rx_bytes)}` }),
          el('div', { class: 'stat-sub', text: `↑ ${fmtBytes(stats.net_tx_bytes)}` }),
        ]),
      ]),
    ]);
  }

  async function openInspector(c) {
    if (state.inspTimer) { clearInterval(state.inspTimer); state.inspTimer = null; }
    state.inspectedId = c.id;
    $('inspector').classList.remove('hidden');
    $('insp-title').textContent = c.name || c.short_id;
    $('insp-sub').textContent = `${formatImageLabel(c) || c.short_id} · ${c.state}`;

    const shCmd = `taka sh ${c.name || c.short_id}`;
    const exportUrl = `/api/containers/${encodeURIComponent(c.id)}/export${ctxQuery()}`;
    const importInput = el('input', { type: 'file', accept: '.tar,.tar.gz,.tgz,application/gzip,application/x-tar', class: 'hidden' });
    importInput.addEventListener('change', async () => {
      const file = importInput.files && importInput.files[0];
      if (!file) return;
      try {
        toast(`Importing ${file.name}…`);
        await api(`/api/containers/${encodeURIComponent(c.id)}/import${ctxQuery()}`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/octet-stream' },
          body: file,
        });
        toast(`Imported ${file.name} into ${c.name}`);
      } catch (err) {
        toast(err.message);
      } finally {
        importInput.value = '';
      }
    });
    const shellCard = el('div', { class: 'card' }, [
      el('h3', { text: 'Shell & Backup' }),
      el('div', { class: 'actions', style: 'justify-content:flex-start;flex-wrap:wrap' }, [
        c.state === 'running' ? el('button', { class: 'btn sm primary', text: 'Terminal (tmux)', onclick: () => openTerminalModal(c) }) : null,
        c.tuxee_url ? el('a', { class: 'btn sm', href: c.tuxee_url, target: '_blank', rel: 'noopener', text: 'Open Tuxee (root / pwnbox)' }) : null,
        el('button', {
          class: 'btn sm',
          text: shCmd,
          title: 'Copy command',
          onclick: () => {
            if (navigator.clipboard) navigator.clipboard.writeText(shCmd).then(() => toast(`Copied: ${shCmd}`)).catch(() => toast(shCmd));
            else toast(shCmd);
          },
        }),
        el('button', {
          type: 'button',
          class: 'btn sm',
          text: 'Export Diff (.tar.gz)',
          title: 'Exports /root, /home, /workspace changes',
          onclick: async (e) => {
            const btn = e.currentTarget;
            btn.disabled = true;
            btn.textContent = 'Exporting…';
            try {
              const resp = await fetch(exportUrl);
              if (!resp.ok) {
                const errJson = await resp.json().catch(() => ({}));
                throw new Error(errJson.error || `HTTP ${resp.status}`);
              }
              const blob = await resp.blob();
              const url = URL.createObjectURL(blob);
              const a = document.createElement('a');
              a.href = url;
              a.download = `${c.name || c.short_id}-diff.tar.gz`;
              document.body.appendChild(a);
              a.click();
              a.remove();
              URL.revokeObjectURL(url);
            } catch (err) {
              toast(err.message || 'Nothing to export');
            } finally {
              btn.disabled = false;
              btn.textContent = 'Export Diff (.tar.gz)';
            }
          },
        }),
        el('button', { class: 'btn sm', text: 'Import (.tar.gz)', onclick: () => importInput.click() }),
        importInput,
      ]),
    ]);
    const statsSlot = el('div', { class: 'card muted', text: c.state === 'running' ? 'Loading stats…' : 'Container stopped' });
    const netSlot = el('div', { class: 'card muted', text: 'Loading networks…' });
    const logsSlot = el('div');
    const diffPre = el('pre', { class: 'logs', text: 'Expand to load backup diff…' });
    const diffTitle = el('span', { text: 'Backup Diff' });
    const diffDetails = el('details', { class: 'card' }, [
      el('summary', {}, [diffTitle, el('span', { class: 'muted', text: 'toggle' })]),
      diffPre,
    ]);
    let diffLoaded = false;
    let diffLoading = false;
    diffDetails.addEventListener('toggle', async () => {
      if (!diffDetails.open || diffLoaded || diffLoading) return;
      diffLoading = true;
      diffPre.textContent = 'Loading diff…';
      try {
        const diff = await api(`/api/containers/${encodeURIComponent(c.id)}/diff${ctxQuery()}`);
        if (state.inspectedId !== c.id || !diffPre.isConnected) return;
        const paths = (diff && diff.paths) || [];
        diffLoaded = true;
        diffTitle.textContent = `Backup Diff (${paths.length})`;
        diffPre.textContent = paths.length ? paths.join('\n') : '(no changes under /root, /home, /workspace)';
      } catch (err) {
        if (state.inspectedId !== c.id || !diffPre.isConnected) return;
        diffPre.textContent = err.message;
      } finally {
        diffLoading = false;
      }
    });

    const tunnelsSlot = c.state === 'running' ? buildTunnelCard(c) : null;
    $('insp-body').replaceChildren(...[shellCard, c.state === 'running' ? statsSlot : null, netSlot, tunnelsSlot, logsSlot, diffDetails].filter(Boolean));

    let currentStatsEl = statsSlot;
    if (c.state === 'running') {
      api(`/api/containers/${encodeURIComponent(c.id)}/stats${ctxQuery()}`).then((stats) => {
        if (state.inspectedId !== c.id || !currentStatsEl.isConnected) return;
        const nextCard = renderStatsCard(stats);
        currentStatsEl.replaceWith(nextCard);
        currentStatsEl = nextCard;
        state.inspTimer = setInterval(async () => {
          if (state.inspectedId !== c.id || $('inspector').classList.contains('hidden')) {
            clearInterval(state.inspTimer);
            state.inspTimer = null;
            return;
          }
          try {
            const fresh = await api(`/api/containers/${encodeURIComponent(c.id)}/stats${ctxQuery()}`);
            if (state.inspectedId !== c.id || !currentStatsEl.isConnected) return;
            const upd = renderStatsCard(fresh);
            currentStatsEl.replaceWith(upd);
            currentStatsEl = upd;
          } catch (_) {}
        }, 3000);
      }).catch(() => { if (currentStatsEl.isConnected) currentStatsEl.remove(); });
    }

    api(`/api/containers/${encodeURIComponent(c.id)}${ctxQuery()}`).then((detail) => {
      if (state.inspectedId !== c.id || !netSlot.isConnected) return;
      const ipNodes = Object.entries(detail.ips || {}).map(([net, ip]) => el('div', { class: 'mono', text: `${net}: ${ip || '-'}` }));
      netSlot.replaceWith(el('div', { class: 'card' }, [
        el('h3', { text: 'Networks & IPs' }),
        ...(ipNodes.length ? ipNodes : [el('div', { class: 'muted', text: 'none' })]),
        el('div', { style: 'margin-top:6px' }, [
          el('button', { class: 'btn sm', text: 'Wire Networks (w)', onclick: () => openWireModal(detail) }),
        ]),
      ]));
    }).catch((e) => { if (netSlot.isConnected) netSlot.textContent = e.message; });

    api(`/api/containers/${encodeURIComponent(c.id)}/logs?tail=120${state.ctx ? '&ctx=' + encodeURIComponent(state.ctx) : ''}`).then((logs) => {
      if (state.inspectedId !== c.id || !logsSlot.isConnected) return;
      const rawLines = logs.lines || [];
      const logText = stripAnsi(rawLines.join('\n')) || '(no logs)';
      const logsDetails = el('details', { class: 'card' }, [
        el('summary', {}, [
          el('span', { text: `Logs (${rawLines.length} lines)` }),
          el('span', { class: 'muted', text: 'toggle' }),
        ]),
        el('pre', { class: 'logs', text: logText }),
      ]);
      if (!c.tuxee_url && rawLines.length > 0) logsDetails.setAttribute('open', 'open');
      logsSlot.replaceWith(logsDetails);
    }).catch(() => { if (logsSlot.isConnected) logsSlot.remove(); });
  }

  function syncTunnelLists(containerId) {
    document.querySelectorAll('.tunnel-list').forEach((node) => {
      if ((!containerId || node.dataset.containerId === containerId) && typeof node._draw === 'function') {
        node._draw();
      }
    });
  }

  function buildTunnelCard(c, onDone) {
    const tunList = el('div', { class: 'tunnel-list', style: 'display:grid;gap:6px;margin-top:8px' });
    const mappedPorts = (c.ports || []).filter((p) => p.private_port > 0);
    const defaultPort = mappedPorts.length ? String(mappedPorts[0].public_port || mappedPorts[0].private_port) : '1080';
    const localIn = el('input', { type: 'number', min: '1', max: '65535', placeholder: 'Local (auto)', style: 'width:110px' });
    const portIn = el('input', { type: 'number', min: '1', max: '65535', value: defaultPort, placeholder: 'Target (e.g. 1080)', style: 'width:120px' });
    const fwdBtn = el('button', { type: 'button', class: 'btn sm primary', text: 'Forward' });
    const drawTunnels = () => {
      const mine = (state.tunnels || []).filter((t) => t.container_id === c.id && t.active);
      if (!mine.length) {
        tunList.replaceChildren(el('div', { class: 'muted', text: 'No active tunnels' }));
        return;
      }
      tunList.replaceChildren(...mine.map((t) => el('div', { class: 'row-inline', style: 'justify-content:space-between;padding:4px 0;border-top:1px solid var(--border)' }, [
        el('span', { class: 'mono', style: 'display:flex;align-items:center' }, [
          el('span', { class: 'state-dot running' }),
          el('span', { text: `${t.listen_addr} → :${t.target_port} (${t.mode})` }),
        ]),
        el('button', {
          class: 'btn sm danger',
          text: 'Kill',
          onclick: async () => {
            try {
              await api(`/api/tunnels/${encodeURIComponent(t.id)}`, { method: 'DELETE' });
              state.tunnels = (state.tunnels || []).filter((x) => x.id !== t.id);
              syncTunnelLists(c.id);
              renderFleet(true);
              toast(`Tunnel :${t.local_port} killed`);
            } catch (err) { toast(err.message); }
          },
        }),
      ])));
    };
    const startForward = async (targetPort, localPort) => {
      const p = parseInt(targetPort, 10);
      if (!p || p < 1 || p > 65535) return toast('Invalid target port');
      const lp = localPort ? parseInt(localPort, 10) : 0;
      if (localPort && (!lp || lp < 1 || lp > 65535)) return toast('Invalid local port');
      fwdBtn.disabled = true;
      try {
        const body = { container_id: c.id, target_port: p };
        if (lp > 0) body.local_port = lp;
        const tun = await api(`/api/tunnels${ctxQuery()}`, {
          method: 'POST',
          body,
        });
        state.tunnels = [...(state.tunnels || []), tun];
        syncTunnelLists(c.id);
        renderFleet(true);
        toast(`Tunnel ready: ${tun.listen_addr} (${tun.mode})`);
      } catch (err) {
        toast(err.message);
      } finally {
        fwdBtn.disabled = false;
      }
    };
    fwdBtn.addEventListener('click', () => startForward(portIn.value, localIn.value.trim()));
    portIn.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); startForward(portIn.value, localIn.value.trim()); } });
    localIn.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); startForward(portIn.value, localIn.value.trim()); } });
    tunList.dataset.containerId = c.id;
    tunList._draw = drawTunnels;
    drawTunnels();
    const quickBtns = mappedPorts.slice(0, 4).map((p) => {
      const lp = p.public_port || p.private_port;
      const lbl = formatPortLabel(lp, p.private_port);
      return el('button', { type: 'button', class: 'btn sm', text: lbl, onclick: () => { portIn.value = String(lp); startForward(lp, localIn.value.trim()); } });
    });
    if (!mappedPorts.some((p) => (p.public_port || p.private_port) === 1080)) {
      quickBtns.push(el('button', { type: 'button', class: 'btn sm', text: '1080 (SOCKS)', onclick: () => { portIn.value = '1080'; startForward(1080, localIn.value.trim()); } }));
    }
    return el('div', { class: 'card' }, [
      el('div', { class: 'row-inline', style: 'justify-content:space-between;margin-bottom:8px' }, [
        el('h3', { style: 'margin:0', text: `Port Tunnels · ${c.name || c.short_id}` }),
        onDone ? el('button', { type: 'button', class: 'btn sm', text: 'Done', onclick: onDone }) : null,
      ]),
      el('div', { class: 'row-inline', style: 'flex-wrap:wrap;margin-bottom:8px' }, quickBtns),
      el('div', { class: 'row-inline', style: 'flex-wrap:wrap' }, [localIn, portIn, fwdBtn]),
      tunList,
    ]);
  }

  function openPortForwardModal(c) {
    const card = buildTunnelCard(c, closeModal);
    openModal(card, card.querySelector('button:not(:first-child)') || card.querySelector('input'));
  }

  function stripAnsi(s) {
    return s.replace(/\x1b\[[0-9;]*[a-zA-Z]/g, '');
  }

  async function toggleContainer(c, btn) {
    const action = c.state === 'running' ? 'stop' : 'start';
    if (btn) {
      btn.disabled = true;
      btn.textContent = action === 'stop' ? 'Stopping…' : 'Starting…';
    }
    try {
      await api(`/api/containers/${encodeURIComponent(c.id)}/${action}${ctxQuery()}`, { method: 'POST' });
      toast(`${c.name}: ${action}ed`);
      await refreshCurrentView();
      if (state.inspectedId === c.id) {
        const updated = state.containers.find((x) => x.id === c.id);
        if (updated) openInspector(updated);
      }
    } catch (e) {
      toast(e.message);
      if (btn && btn.isConnected) {
        btn.disabled = false;
        btn.textContent = c.state === 'running' ? 'Stop' : 'Start';
      }
    }
  }

  function openLaunchModal(defaultPreset = 'pwnbox') {
    let chosen = defaultPreset;
    const pills = state.presets.map((p) => el('button', {
      type: 'button',
      class: `preset-pill ${p === chosen ? 'active' : ''}`,
      text: p,
      onclick: (e) => {
        chosen = p;
        e.currentTarget.parentElement.querySelectorAll('.preset-pill').forEach((b) => b.classList.toggle('active', b.textContent === p));
      },
    }));
    const nameIn = el('input', { placeholder: 'e.g. client-a (optional)' });
    const workIn = el('input', { placeholder: 'Host workdir -> /workspace (optional)' });
    const vpnCb = el('input', { type: 'checkbox', checked: 'checked' });
    const selectedEnv = state.passthroughEnv || [];
    const envCb = selectedEnv.length ? el('input', { type: 'checkbox', checked: 'checked' }) : null;
    const errBox = el('div', { class: 'err hidden', style: 'margin-top:8px' });
    const submitBtn = el('button', { type: 'submit', class: 'btn primary', text: 'Launch' });
    const form = el('form', {
      onsubmit: async (e) => {
        e.preventDefault();
        errBox.classList.add('hidden');
        submitBtn.disabled = true;
        submitBtn.textContent = 'Launching…';
        try {
          const res = await api(`/api/containers${ctxQuery()}`, {
            method: 'POST',
            body: {
              preset: chosen,
              name: nameIn.value.trim(),
              workdir: workIn.value.trim(),
              vpn: vpnCb.checked,
              env: envCb && envCb.checked ? selectedEnv : [],
            },
          });
          closeModal();
          toast(`Launched ${chosen}${res.port ? ` (Tuxee :${res.port})` : ''}`);
          await refreshCurrentView();
        } catch (err) {
          submitBtn.disabled = false;
          submitBtn.textContent = 'Launch';
          errBox.textContent = err.message;
          errBox.classList.remove('hidden');
        }
      },
    }, [
      el('h2', { text: 'Launch Taka Vessel' }),
      el('div', { class: 'field' }, [el('label', { text: 'PRESET' }), el('div', { class: 'preset-pills' }, pills)]),
      el('div', { class: 'field' }, [el('label', { text: 'NAME / HOSTNAME' }), nameIn]),
      el('div', { class: 'field' }, [el('label', { text: 'WORKDIR MOUNT' }), workIn]),
      el('label', { class: 'row-inline' }, [vpnCb, el('span', { text: 'Enable VPN TUN + NET_ADMIN' })]),
      envCb ? el('label', { class: 'row-inline' }, [envCb, el('span', { text: `Pass host env (${selectedEnv.length} selected in Settings)` })]) : null,
      errBox,
      el('div', { class: 'actions', style: 'margin-top:8px' }, [
        el('button', { type: 'button', class: 'btn', text: 'Cancel', onclick: closeModal }),
        submitBtn,
      ]),
    ]);
    openModal(form, nameIn);
  }

  function openNewNetworkModal() {
    const nameIn = el('input', { placeholder: 'e.g. lab-internal', required: 'required' });
    const subIn = el('input', { placeholder: 'Subnet e.g. 10.77.0.0/24 (optional)' });
    const intCb = el('input', { type: 'checkbox' });
    const errBox = el('div', { class: 'err hidden', style: 'margin-top:8px' });
    const submitBtn = el('button', { type: 'submit', class: 'btn primary', text: 'Create' });
    const form = el('form', {
      onsubmit: async (e) => {
        e.preventDefault();
        errBox.classList.add('hidden');
        submitBtn.disabled = true;
        submitBtn.textContent = 'Creating…';
        try {
          await api(`/api/networks${ctxQuery()}`, {
            method: 'POST',
            body: { name: nameIn.value.trim(), subnet: subIn.value.trim(), internal: intCb.checked },
          });
          closeModal();
          toast(`Network ${nameIn.value.trim()} created`);
          await refreshCurrentView();
        } catch (err) {
          submitBtn.disabled = false;
          submitBtn.textContent = 'Create';
          errBox.textContent = err.message;
          errBox.classList.remove('hidden');
        }
      },
    }, [
      el('h2', { text: 'Create Docker Network' }),
      el('div', { class: 'field' }, [el('label', { text: 'NAME' }), nameIn]),
      el('div', { class: 'field' }, [el('label', { text: 'SUBNET (CIDR)' }), subIn]),
      el('label', { class: 'row-inline' }, [intCb, el('span', { text: 'Internal only (no outbound)' })]),
      errBox,
      el('div', { class: 'actions', style: 'margin-top:8px' }, [
        el('button', { type: 'button', class: 'btn', text: 'Cancel', onclick: closeModal }),
        submitBtn,
      ]),
    ]);
    openModal(form, nameIn);
  }

  async function openNetworkWireModal(n) {
    const closeBtn = el('button', { class: 'btn', text: 'Close (Esc)', onclick: closeModal });
    const listBox = el('div', { style: 'max-height:260px;overflow:auto;margin:8px 0' }, [el('div', { class: 'muted', text: 'Loading containers…' })]);
    openModal(el('div', {}, [
      el('h2', { text: `Wire Containers · ${n.name}` }),
      listBox,
      el('div', { class: 'actions' }, [closeBtn]),
    ]), closeBtn);
    try {
      const containers = await api(`/api/containers${ctxQuery()}`);
      const attached = new Set(Object.keys(n.containers || {}));
      const isAttached = (c) => attached.has(c.id) || (c.networks || []).includes(n.name);
      const renderRows = () => {
        if (!containers.length) {
          listBox.replaceChildren(el('div', { class: 'muted', text: 'No containers in this context.' }));
          return;
        }
        listBox.replaceChildren(...containers.map((c) => {
          const on = isAttached(c);
          return el('div', { class: 'row-inline', style: 'justify-content:space-between;padding:4px 0;border-bottom:1px solid var(--border)' }, [
            el('span', { class: 'mono', text: `${c.name || c.short_id} (${c.state})` }),
            el('button', {
              class: `btn sm ${on ? 'danger' : 'primary'}`,
              text: on ? 'Disconnect' : 'Connect',
              onclick: async (e) => {
                const btn = e.currentTarget;
                btn.disabled = true;
                try {
                  const op = on ? 'disconnect' : 'connect';
                  await api(`/api/networks/${encodeURIComponent(n.id)}/${op}${ctxQuery()}`, { method: 'POST', body: { container: c.id } });
                  if (on) {
                    attached.delete(c.id);
                    c.networks = (c.networks || []).filter((x) => x !== n.name);
                  } else {
                    attached.add(c.id);
                    c.networks = [...(c.networks || []), n.name];
                  }
                  renderRows();
                  toast(`${c.name || c.short_id} ${op}ed ${n.name}`);
                  await refreshCurrentView();
                } catch (err) {
                  btn.disabled = false;
                  toast(err.message);
                }
              },
            }),
          ]);
        }));
      };
      renderRows();
    } catch (err) {
      listBox.replaceChildren(el('div', { class: 'err', text: err.message }));
    }
  }

  async function openWireModal(c) {
    const closeBtn = el('button', { class: 'btn', text: 'Close (Esc)', onclick: closeModal });
    const listBox = el('div', { style: 'max-height:260px;overflow:auto;margin:8px 0' }, [el('div', { class: 'muted', text: 'Loading networks…' })]);
    openModal(el('div', {}, [
      el('h2', { text: `Wire Networks · ${c.name}` }),
      listBox,
      el('div', { class: 'actions' }, [closeBtn]),
    ]), closeBtn);
    try {
      const nets = await api(`/api/networks${ctxQuery()}`);
      const attached = new Set(c.networks || []);
      const renderRows = () => {
        listBox.replaceChildren(...nets.map((n) => {
          const on = attached.has(n.name);
          return el('div', { class: 'row-inline', style: 'justify-content:space-between;padding:4px 0;border-bottom:1px solid var(--border)' }, [
            el('span', { class: 'mono', text: `${n.name} (${n.subnet || n.driver})` }),
            el('button', {
              class: `btn sm ${on ? 'danger' : 'primary'}`,
              text: on ? 'Disconnect' : 'Connect',
              onclick: async () => {
                try {
                  const op = on ? 'disconnect' : 'connect';
                  await api(`/api/networks/${encodeURIComponent(n.id)}/${op}${ctxQuery()}`, { method: 'POST', body: { container: c.id } });
                  if (on) attached.delete(n.name); else attached.add(n.name);
                  renderRows();
                  toast(`${c.name} ${op}ed ${n.name}`);
                  await refreshCurrentView();
                  if (state.inspectedId === c.id) openInspector(c);
                } catch (err) { toast(err.message); }
              },
            }),
          ]);
        }));
      };
      renderRows();
    } catch (err) {
      listBox.replaceChildren(el('div', { class: 'err', text: err.message }));
    }
  }

  function confirmRemove(kind, id, name) {
    const errBox = el('div', { class: 'err hidden', style: 'margin-top:8px' });
    const delBtn = el('button', { id: 'confirm-del-btn', class: 'btn danger', text: 'Remove' });
    const go = async () => {
      errBox.classList.add('hidden');
      delBtn.disabled = true;
      delBtn.textContent = 'Removing…';
      try {
        const path = kind === 'container'
          ? `/api/containers/${encodeURIComponent(id)}?force=1${state.ctx ? '&ctx=' + encodeURIComponent(state.ctx) : ''}`
          : `/api/networks/${encodeURIComponent(id)}${ctxQuery()}`;
        await api(path, { method: 'DELETE' });
        closeModal();
        toast(`Removed ${name}`);
        if (state.inspectedId === id) { $('inspector').classList.add('hidden'); state.inspectedId = ''; }
        await refreshCurrentView();
      } catch (err) {
        delBtn.disabled = false;
        delBtn.textContent = 'Remove';
        errBox.textContent = err.message;
        errBox.classList.remove('hidden');
      }
    };
    delBtn.addEventListener('click', go);
    const cancelBtn = el('button', { class: 'btn', text: 'Cancel', onclick: closeModal });
    const box = el('div', {}, [
      el('h2', { text: `Remove ${kind}?` }),
      el('p', { class: 'mono', text: name }),
      errBox,
      el('div', { class: 'actions' }, [
        cancelBtn,
        delBtn,
      ]),
    ]);
    openModal(box, cancelBtn);
  }

  let activeTermCleanup = null;
  function openTerminalModal(c) {
    if (typeof window.Terminal !== 'function') {
      toast('xterm.js failed to load');
      return;
    }
    const termBox = el('div', { class: 'term-box' });
    const closeBtn = el('button', { class: 'btn sm', text: 'Close (⌃⇧Q)', onclick: closeModal });
    const modal = $('modal-box');
    modal.classList.add('modal-term');

    const term = new window.Terminal({
      cursorBlink: true,
      fontSize: 13,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
      theme: { background: '#050a0d', foreground: '#e6eff5', cursor: '#2dd4bf' },
    });
    const fitAddon = window.FitAddon && window.FitAddon.FitAddon ? new window.FitAddon.FitAddon() : null;
    if (fitAddon) term.loadAddon(fitAddon);

    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const fwdDrawer = el('div', { class: 'hidden', style: 'margin-bottom:6px' });
    const toggleFwdDrawer = () => {
      const opening = fwdDrawer.classList.contains('hidden');
      if (opening) {
        const card = buildTunnelCard(c, () => { fwdDrawer.classList.add('hidden'); term.focus(); });
        fwdDrawer.replaceChildren(card);
        fwdDrawer.classList.remove('hidden');
        const inp = card.querySelector('input');
        if (inp) inp.focus();
      } else {
        fwdDrawer.classList.add('hidden');
        term.focus();
      }
    };

    const sendKey = (seq) => {
      if (ws && ws.readyState === WebSocket.OPEN) ws.send(seq);
      term.focus();
    };
    const keyBar = el('div', { class: 'term-keys' }, [
      el('button', { type: 'button', class: 'btn sm', text: 'Esc', onclick: () => sendKey('\x1b') }),
      el('button', { type: 'button', class: 'btn sm', text: 'Tab', onclick: () => sendKey('\t') }),
      el('button', { type: 'button', class: 'btn sm', text: 'Ctrl+B', onclick: () => sendKey('\x02') }),
      el('button', { type: 'button', class: 'btn sm', text: 'Ctrl+Space', onclick: () => sendKey('\x00') }),
      el('button', { type: 'button', class: 'btn sm', text: 'Ctrl+C', onclick: () => sendKey('\x03') }),
      el('button', { type: 'button', class: 'btn sm', text: 'Ctrl+D', onclick: () => sendKey('\x04') }),
      el('button', { type: 'button', class: 'btn sm primary', text: 'Fwd (⌥P / ⌃⇧P)', onclick: toggleFwdDrawer }),
    ]);

    openModal(el('div', { style: 'display:contents' }, [
      el('div', { class: 'row-inline', style: 'justify-content:space-between' }, [
        el('div', { class: 'row-inline' }, [
          el('strong', { text: c.name || c.short_id }),
          el('span', { class: 'badge', text: 'asciinema · tmux' }),
        ]),
        closeBtn,
      ]),
      el('div', { style: 'display:flex;flex-direction:column;min-height:0;height:100%;overflow:hidden' }, [
        fwdDrawer,
        el('div', { style: 'flex:1;min-height:0;overflow:hidden' }, [termBox]),
      ]),
      keyBar,
    ]));

    term.open(termBox);
    if (fitAddon) fitAddon.fit();
    const qs = `${ctxQuery() ? ctxQuery() + '&' : '?'}cols=${term.cols || 80}&rows=${term.rows || 24}`;
    const ws = new WebSocket(`${proto}//${location.host}/api/containers/${encodeURIComponent(c.id)}/term${qs}`);
    ws.binaryType = 'arraybuffer';

    const sendSize = () => {
      if (fitAddon) fitAddon.fit();
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      }
    };

    const onTermKey = (e) => {
      if ((e.altKey && e.code === 'KeyP') || ((e.ctrlKey || e.metaKey) && e.shiftKey && e.code === 'KeyP')) {
        e.preventDefault();
        e.stopPropagation();
        toggleFwdDrawer();
      }
    };
    document.addEventListener('keydown', onTermKey, true);

    ws.onopen = () => { sendSize(); term.focus(); };
    ws.onmessage = (ev) => {
      if (typeof ev.data === 'string') term.write(ev.data);
      else term.write(new Uint8Array(ev.data));
    };
    ws.onclose = () => term.write('\r\n\x1b[33m[session closed]\x1b[0m\r\n');
    term.onData((d) => { if (ws.readyState === WebSocket.OPEN) ws.send(d); });

    let fitRaf = 0;
    const scheduleFit = () => {
      if (fitRaf) cancelAnimationFrame(fitRaf);
      fitRaf = requestAnimationFrame(sendSize);
    };
    const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(scheduleFit) : null;
    if (ro) ro.observe(termBox);

    const onResize = () => scheduleFit();
    window.addEventListener('resize', onResize);
    activeTermCleanup = () => {
      if (fitRaf) cancelAnimationFrame(fitRaf);
      if (ro) ro.disconnect();
      document.removeEventListener('keydown', onTermKey, true);
      window.removeEventListener('resize', onResize);
      if (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING) ws.close();
      term.dispose();
      modal.classList.remove('modal-term');
    };
  }

  let shortcutsOverlay = null;
  function closeShortcutsModal() {
    if (shortcutsOverlay) {
      shortcutsOverlay.remove();
      shortcutsOverlay = null;
    }
  }

  function openShortcutsModal() {
    if (shortcutsOverlay) return closeShortcutsModal();
    const rows = [
      ['j / k / ↑ / ↓', 'Move selection'],
      ['Enter', 'Open Terminal (or Info if stopped)'],
      ['i / t', 'Open Info / Open Terminal'],
      ['f', 'Port Forward (1080 SOCKS / custom)'],
      ['⌥P / ⌃⇧P / ⌘⇧P', 'Port Forward inside Terminal'],
      ['⌃⇧Q', 'Close Terminal'],
      ['e', 'Export Diff (.tar.gz)'],
      ['n', 'New vessel / network'], ['s', 'Start / Stop container'],
      ['w', 'Wire container networks'], ['x', 'Remove selected'],
      ['/', 'Focus filter'], ['1 – 5', 'Switch deck view'],
      ['? / ⌃⇧?', 'Toggle this shortcuts help'],
      ['Esc', 'Close modal / drawer'],
    ].map(([k, d]) => el('div', { class: 'row-inline', style: 'justify-content:space-between' }, [
      el('code', { class: 'chip', text: k }), el('span', { class: 'muted', text: d }),
    ]));
    const closeBtn = el('button', { class: 'btn', text: 'Close (Esc)', onclick: closeShortcutsModal });
    const box = el('div', { class: 'modal' }, [
      el('h2', { text: 'Bridge Chart (Shortcuts)' }),
      el('div', { style: 'display:grid;gap:6px;margin:10px 0' }, rows),
      el('div', { class: 'actions' }, [closeBtn]),
    ]);
    shortcutsOverlay = el('div', {
      class: 'modal-backdrop',
      style: 'z-index:45',
      onclick: (e) => { if (e.target === shortcutsOverlay) closeShortcutsModal(); },
    }, [box]);
    document.body.appendChild(shortcutsOverlay);
    closeBtn.focus();
  }

  function openModal(node, focusTarget) {
    state.lastFocus = document.activeElement;
    $('modal-box').replaceChildren(node);
    $('modal-backdrop').classList.remove('hidden');
    if (focusTarget) focusTarget.focus();
  }
  function closeModal() {
    if (activeTermCleanup) { activeTermCleanup(); activeTermCleanup = null; }
    $('modal-backdrop').classList.add('hidden');
    $('modal-box').classList.remove('modal-term');
    $('modal-box').replaceChildren();
    if (state.lastFocus && typeof state.lastFocus.focus === 'function') state.lastFocus.focus();
    state.lastFocus = null;
  }

  function applyViewChrome(v) {
    const titles = { fleet: 'Fleet', networks: 'Networks', images: 'Images', contexts: 'Contexts', settings: 'Settings' };
    $('view-title').textContent = titles[v] || v;
    document.querySelectorAll('.nav-item, .mobile-nav-item').forEach((b) => b.classList.toggle('active', b.dataset.view === v));
  }

  function switchView(v) {
    state.view = v;
    state.viewSeq += 1;
    state.viewErr = false;
    state.selectedIdx = 0;
    state.lastFleetKey = '';
    state.lastNetworksKey = '';
    if (location.hash !== `#${v}`) {
      history.replaceState(null, '', `#${v}`);
    }
    const titles = { fleet: 'Fleet', networks: 'Networks', images: 'Images', contexts: 'Contexts', settings: 'Settings' };
    applyViewChrome(v);
    $('view-container').replaceChildren(el('div', { class: 'card muted', text: `Loading ${titles[v] || v}…` }));
    closeCtxMenu();
    refreshCurrentView();
  }

  window.addEventListener('hashchange', () => {
    const v = viewFromHash();
    if (v !== state.view) switchView(v);
  });

  function clampSelection(len) {
    if (len <= 0) state.selectedIdx = 0;
    else if (state.selectedIdx >= len) state.selectedIdx = len - 1;
  }

  function fmtBytes(n) {
    if (!n) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB'];
    let i = 0;
    while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
    return `${n.toFixed(i ? 1 : 0)} ${units[i]}`;
  }

  $('login-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    $('login-err').classList.add('hidden');
    try {
      await api('/api/login', { method: 'POST', body: { secret: $('login-secret').value } });
      $('login-secret').value = '';
      await boot();
    } catch (err) {
      $('login-err').textContent = err.message;
      $('login-err').classList.remove('hidden');
    }
  });

  $('btn-logout').addEventListener('click', async () => {
    if (state.sse) { state.sse.close(); state.sse = null; }
    await api('/api/logout', { method: 'POST' });
    showLogin();
  });

  document.querySelectorAll('.nav-item, .mobile-nav-item').forEach((b) => b.addEventListener('click', () => switchView(b.dataset.view)));
  $('daemon-pill').addEventListener('click', (e) => {
    e.stopPropagation();
    const m = $('ctx-menu');
    const closed = m.classList.toggle('hidden');
    $('daemon-pill').setAttribute('aria-expanded', String(!closed));
    if (!closed) probeContexts();
  });
  document.addEventListener('click', (e) => {
    if (!e.target.closest('.ctx-dropdown')) closeCtxMenu();
  });
  $('search-input').addEventListener('input', (e) => { state.filter = e.target.value; renderCurrentView(); });
  $('btn-refresh').addEventListener('click', refreshAll);
  $('btn-help').addEventListener('click', openShortcutsModal);
  $('insp-close').addEventListener('click', closeInspector);
  $('modal-backdrop').addEventListener('click', (e) => { if (e.target === $('modal-backdrop')) closeModal(); });
  $('btn-new').addEventListener('click', () => {
    if (state.view === 'networks') openNewNetworkModal();
    else openLaunchModal();
  });

  document.addEventListener('keydown', (e) => {
    if (!$('login-screen').classList.contains('hidden')) return;
    if ((e.ctrlKey || e.metaKey) && e.shiftKey && (e.key === '?' || e.code === 'Slash')) {
      e.preventDefault();
      e.stopPropagation();
      openShortcutsModal();
      return;
    }
    if (e.ctrlKey && e.shiftKey && e.code === 'KeyQ' && activeTermCleanup) {
      e.preventDefault();
      e.stopPropagation();
      closeModal();
      return;
    }
    if (e.key === 'Escape' && shortcutsOverlay) {
      e.preventDefault();
      e.stopPropagation();
      closeShortcutsModal();
      return;
    }
    if (e.metaKey || e.ctrlKey || e.altKey) return;

    if (e.key === 'Escape') {
      if (activeTermCleanup) return;
      if (!$('ctx-menu').classList.contains('hidden')) return closeCtxMenu();
      if (!$('modal-backdrop').classList.contains('hidden')) return closeModal();
      if (!$('inspector').classList.contains('hidden')) { closeInspector(); return; }
      if (document.activeElement === $('search-input')) { $('search-input').value = ''; state.filter = ''; $('search-input').blur(); refreshCurrentView(); }
      return;
    }
    if (!$('modal-backdrop').classList.contains('hidden')) {
      if (e.key === 'Tab') trapModalTab(e);
      return;
    }
    const tag = (document.activeElement && document.activeElement.tagName) || '';
    if (tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA') return;
    if (e.key === 'Enter' && (tag === 'BUTTON' || tag === 'A')) return;

    const views = { '1': 'fleet', '2': 'networks', '3': 'images', '4': 'contexts', '5': 'settings' };
    if (views[e.key]) return switchView(views[e.key]);
    if (e.key === '/') { e.preventDefault(); $('search-input').focus(); return; }
    if (e.key === '?') { e.preventDefault(); openShortcutsModal(); return; }
    if (e.key === 'n') { e.preventDefault(); $('btn-new').click(); return; }

    if (state.view === 'fleet') {
      const items = filteredItems(state.containers, (c) => `${c.name} ${c.image} ${c.state} ${(c.networks || []).join(' ')}`);
      if (!items.length) return;
      const sel = items[state.selectedIdx];
      if (e.key === 'j' || e.key === 'ArrowDown') { state.selectedIdx = Math.min(items.length - 1, state.selectedIdx + 1); renderFleet(); }
      else if (e.key === 'k' || e.key === 'ArrowUp') { state.selectedIdx = Math.max(0, state.selectedIdx - 1); renderFleet(); }
      else if (e.key === 'Enter') { if (sel.state === 'running') openTerminalModal(sel); else openInspector(sel); }
      else if (e.key === 'i') openInspector(sel);
      else if (e.key === 't' && sel.state === 'running') openTerminalModal(sel);
      else if (e.key === 'f' && sel.state === 'running') openPortForwardModal(sel);
      else if (e.key === 'e') window.location.href = `/api/containers/${encodeURIComponent(sel.id)}/export${ctxQuery()}`;
      else if (e.key === 's') toggleContainer(sel);
      else if (e.key === 'w') openWireModal(sel);
      else if (e.key === 'x') confirmRemove('container', sel.id, sel.name);
    } else if (state.view === 'networks') {
      const items = filteredItems(state.networks, (n) => `${n.name} ${n.driver} ${n.subnet || ''}`);
      if (!items.length) return;
      if (e.key === 'j' || e.key === 'ArrowDown') { state.selectedIdx = Math.min(items.length - 1, state.selectedIdx + 1); renderNetworks(); }
      else if (e.key === 'k' || e.key === 'ArrowUp') { state.selectedIdx = Math.max(0, state.selectedIdx - 1); renderNetworks(); }
      else if (e.key === 'x') {
        const net = items[state.selectedIdx];
        if (!isBuiltinNetwork(net)) confirmRemove('network', net.id, net.name);
      }
    } else if (state.view === 'contexts' && state.contexts.length) {
      if (e.key === 'j' || e.key === 'ArrowDown') { state.selectedIdx = Math.min(state.contexts.length - 1, state.selectedIdx + 1); renderContexts(); }
      else if (e.key === 'k' || e.key === 'ArrowUp') { state.selectedIdx = Math.max(0, state.selectedIdx - 1); renderContexts(); }
      else if (e.key === 'Enter') {
        const c = state.contexts[state.selectedIdx];
        selectContext(c.name);
      }
    } else if (state.view === 'images' && state.presets.length) {
      if (e.key === 'j' || e.key === 'ArrowDown') { state.selectedIdx = Math.min(state.presets.length - 1, state.selectedIdx + 1); renderImages(); }
      else if (e.key === 'k' || e.key === 'ArrowUp') { state.selectedIdx = Math.max(0, state.selectedIdx - 1); renderImages(); }
      else if (e.key === 'Enter') openLaunchModal(state.presets[state.selectedIdx]);
    }
  });

  function trapModalTab(e) {
    const focusables = $('modal-box').querySelectorAll('button, input, select, a[href]');
    if (!focusables.length) return;
    const first = focusables[0], last = focusables[focusables.length - 1];
    if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  }

  (() => {
    const viewOrder = ['fleet', 'networks', 'images', 'contexts', 'settings'];
    let sx = 0, sy = 0, tracking = false;
    document.addEventListener('touchstart', (e) => {
      if (e.touches.length !== 1) { tracking = false; return; }
      const t = e.touches[0];
      sx = t.clientX;
      sy = t.clientY;
      tracking = true;
    }, { passive: true });
    document.addEventListener('touchend', (e) => {
      if (!tracking || !e.changedTouches.length) return;
      tracking = false;
      if (!$('login-screen').classList.contains('hidden')) return;
      if (!$('modal-backdrop').classList.contains('hidden')) return;
      const t = e.changedTouches[0];
      const dx = t.clientX - sx;
      const dy = t.clientY - sy;
      if (Math.abs(dx) < 64 || Math.abs(dx) < Math.abs(dy) * 1.5) return;
      if (!$('inspector').classList.contains('hidden')) {
        if (dx > 64) closeInspector();
        return;
      }
      const idx = viewOrder.indexOf(state.view);
      if (idx < 0) return;
      const next = dx < 0 ? idx + 1 : idx - 1;
      if (next >= 0 && next < viewOrder.length) switchView(viewOrder[next]);
    }, { passive: true });
  })();

  boot();
})();
