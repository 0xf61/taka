(() => {
  const state = {
    view: 'fleet',
    ctx: '',
    contexts: [],
    containers: [],
    networks: [],
    images: [],
    presets: ['pwnbox', 'kali', 'arch', 'alpine'],
    settings: null,
    selectedIdx: 0,
    inspectedId: '',
    filter: '',
    authRequired: true,
    sse: null,
    sseTimer: null,
    lastFocus: null,
  };

  const $ = (id) => document.getElementById(id);

  function el(tag, attrs = {}, children = []) {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) {
      if (k === 'class') node.className = v;
      else if (k === 'text') node.textContent = v;
      else if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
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
      if (opts.body && typeof opts.body !== 'string') {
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
    const health = await fetch('/api/health').then((r) => r.json());
    $('ver-badge').textContent = health.version || 'dev';
    state.authRequired = !!health.auth_required;
    if (health.auth_required && !health.authenticated) {
      showLogin();
      return;
    }
    showApp();
    await loadContexts();
    await refreshAll();
    connectSSE();
  }

  async function loadContexts() {
    const data = await api('/api/contexts');
    state.contexts = data.contexts || [];
    if (!state.ctx) state.ctx = data.active || '';
    renderContextPills();
  }

  function renderContextPills() {
    const box = $('ctx-pills');
    box.replaceChildren();
    for (const c of state.contexts) {
      const btn = el('button', {
        class: `ctx-pill ${c.name === state.ctx ? 'active' : ''}`,
        onclick: async () => {
          state.ctx = c.name;
          state.inspectedId = '';
          $('inspector').classList.add('hidden');
          renderContextPills();
          await refreshAll();
          connectSSE();
        },
      }, [
        el('span', { text: c.name }),
        el('span', { class: 'ctx-tag', text: c.transport }),
      ]);
      box.appendChild(btn);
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

  async function refreshAll() {
    await Promise.all([refreshCurrentView(), checkDaemon()]);
  }

  async function checkDaemon() {
    const pill = $('daemon-pill');
    try {
      const s = await api(`/api/settings${ctxQuery()}`);
      state.settings = s;
      if (s.daemon_ok) {
        pill.textContent = `${s.context.name} · API ${s.api_version || 'ok'}`;
        pill.className = 'pill ok';
        $('banner-err').classList.add('hidden');
      } else {
        pill.textContent = `${s.context.name} · offline`;
        pill.className = 'pill err';
      }
    } catch (e) {
      pill.textContent = 'error';
      pill.className = 'pill err';
    }
  }

  async function refreshCurrentView() {
    try {
      if (state.view === 'fleet') {
        state.containers = await api(`/api/containers${ctxQuery()}`);
        renderFleet();
      } else if (state.view === 'networks') {
        state.networks = await api(`/api/networks${ctxQuery()}`);
        renderNetworks();
      } else if (state.view === 'images') {
        const res = await api(`/api/images${ctxQuery()}`);
        state.images = res.images || [];
        state.presets = res.presets || state.presets;
        renderImages();
      } else if (state.view === 'contexts') {
        await loadContexts();
        renderContexts();
      } else if (state.view === 'settings') {
        state.settings = await api(`/api/settings${ctxQuery()}`);
        renderSettings();
      }
      $('banner-err').classList.add('hidden');
    } catch (e) {
      if (e.message !== 'Unauthorized') {
        $('banner-err').textContent = e.message;
        $('banner-err').classList.remove('hidden');
      }
    }
  }

  function filteredItems(list, fields) {
    const q = state.filter.trim().toLowerCase();
    if (!q) return list;
    return list.filter((it) => fields(it).toLowerCase().includes(q));
  }

  function renderFleet() {
    const items = filteredItems(state.containers, (c) => `${c.name} ${c.image} ${c.state} ${(c.networks || []).join(' ')}`);
    clampSelection(items.length);
    const tbody = el('tbody');
    for (let i = 0; i < items.length; i++) {
      const c = items[i];
      const running = c.state === 'running';
      const nets = (c.networks || []).map((n) => el('span', { class: 'chip', text: n }));
      const acts = el('div', { class: 'actions' }, [
        c.tuxee_url ? el('a', { class: 'btn sm primary', href: c.tuxee_url, target: '_blank', rel: 'noopener', text: 'Tuxee', onclick: (e) => e.stopPropagation() }) : null,
        el('button', { class: 'btn sm', text: running ? 'Stop' : 'Start', onclick: (e) => { e.stopPropagation(); toggleContainer(c); } }),
        el('button', { class: 'btn sm', text: 'Net', onclick: (e) => { e.stopPropagation(); openWireModal(c); } }),
        el('button', { class: 'btn sm danger', text: '✕', onclick: (e) => { e.stopPropagation(); confirmRemove('container', c.id, c.name); } }),
      ]);
      const tr = el('tr', {
        class: `row ${i === state.selectedIdx ? 'selected' : ''}`,
        onclick: () => { state.selectedIdx = i; renderFleet(); openInspector(c); },
      }, [
        el('td', {}, [el('span', { class: `state-dot ${c.state}` }), el('strong', { text: c.name || c.short_id })]),
        el('td', { class: 'mono img-col', title: c.image, text: c.image }),
        el('td', {}, nets),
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
    $('view-container').replaceChildren(items.length ? tbl : el('div', { class: 'card muted', text: 'No vessels in this context. Press n to launch one.' }));
    scrollSelectedIntoView();
  }

  function renderNetworks() {
    const items = filteredItems(state.networks, (n) => `${n.name} ${n.driver} ${n.subnet || ''}`);
    clampSelection(items.length);
    const tbody = el('tbody');
    for (let i = 0; i < items.length; i++) {
      const n = items[i];
      const count = Object.keys(n.containers || {}).length;
      const tr = el('tr', {
        class: `row ${i === state.selectedIdx ? 'selected' : ''}`,
        onclick: () => { state.selectedIdx = i; renderNetworks(); },
      }, [
        el('td', {}, [el('strong', { text: n.name })]),
        el('td', { class: 'mono', text: n.driver }),
        el('td', { class: 'mono', text: n.subnet || 'auto' }),
        el('td', { text: n.internal ? 'internal' : 'external' }),
        el('td', { class: 'mono', text: String(count) }),
        el('td', {}, [el('div', { class: 'actions' }, [
          el('button', { class: 'btn sm danger', text: '✕', onclick: (e) => { e.stopPropagation(); confirmRemove('network', n.id, n.name); } }),
        ])]),
      ]);
      tbody.appendChild(tr);
    }
    const tbl = el('table', {}, [
      el('thead', {}, [el('tr', {}, [
        el('th', { text: 'Name' }), el('th', { text: 'Driver' }), el('th', { text: 'Subnet' }), el('th', { text: 'Scope' }), el('th', { text: 'Vessels' }), el('th', { text: '' }),
      ])]),
      tbody,
    ]);
    $('view-container').replaceChildren(tbl);
    scrollSelectedIntoView();
  }

  function scrollSelectedIntoView() {
    const sel = $('view-container').querySelector('tr.row.selected');
    if (sel) sel.scrollIntoView({ block: 'nearest' });
  }

  function renderImages() {
    clampSelection(state.presets.length);
    const cards = state.presets.map((p, i) => el('div', {
      class: `card ${i === state.selectedIdx ? 'selected' : ''}`,
      style: i === state.selectedIdx ? 'border-color: var(--sea)' : '',
    }, [
      el('h3', { text: p }),
      el('div', { class: 'mono muted', text: `ghcr.io/0xf61/taka:${p}` }),
      el('div', { style: 'margin-top:8px' }, [
        el('button', { class: 'btn sm primary', text: `Launch ${p}`, onclick: () => openLaunchModal(p) }),
      ]),
    ]));
    const items = filteredItems(state.images, (img) => `${(img.tags || []).join(' ')} ${img.id}`);
    const tbody = el('tbody');
    for (const img of items) {
      tbody.appendChild(el('tr', {}, [
        el('td', { class: 'mono', text: (img.tags || ['<none>']).join(', ') }),
        el('td', { class: 'mono muted', text: img.id }),
        el('td', { class: 'mono', text: fmtBytes(img.size) }),
      ]));
    }
    const tbl = el('table', { style: 'margin-top:12px' }, [
      el('thead', {}, [el('tr', {}, [el('th', { text: 'Tag' }), el('th', { text: 'ID' }), el('th', { text: 'Size' })])]),
      tbody,
    ]);
    $('view-container').replaceChildren(el('div', { class: 'grid-cards' }, cards), tbl);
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
        el('td', {}, [el('strong', { text: c.name })]),
        el('td', { class: 'mono', text: c.transport }),
        el('td', { class: 'mono muted', text: c.host || 'default' }),
        el('td', {}, [el('button', {
          class: `btn sm ${c.name === state.ctx ? 'primary' : ''}`,
          text: c.name === state.ctx ? 'Selected' : 'Select',
          onclick: async (e) => {
            e.stopPropagation();
            state.ctx = c.name;
            state.inspectedId = '';
            $('inspector').classList.add('hidden');
            renderContextPills();
            renderContexts();
            await refreshAll();
            connectSSE();
          },
        })]),
      ]));
    }
    $('view-container').replaceChildren(el('table', {}, [
      el('thead', {}, [el('tr', {}, [el('th', { text: 'Context' }), el('th', { text: 'Transport' }), el('th', { text: 'Endpoint' }), el('th', { text: '' })])]),
      tbody,
    ]));
    scrollSelectedIntoView();
  }

  function renderSettings() {
    const s = state.settings || {};
    const card = el('div', { class: 'card' }, [
      el('h3', { text: 'Bridge Telemetry' }),
      el('div', { class: 'mono', text: `Version: ${s.version || '-'} (${s.commit || '-'})` }),
      el('div', { class: 'mono', text: `Bind: ${s.bind || '-'}` }),
      el('div', { class: 'mono', text: `Auth required: ${s.auth}` }),
      el('div', { class: 'mono', text: `Active context: ${s.context ? s.context.name : '-'} (${s.context ? s.context.host : '-'})` }),
    ]);
    $('view-container').replaceChildren(card);
  }

  async function openInspector(c) {
    state.inspectedId = c.id;
    $('inspector').classList.remove('hidden');
    $('insp-title').textContent = c.name || c.short_id;
    $('insp-sub').textContent = `${c.image} · ${c.state}`;
    $('insp-body').replaceChildren(el('div', { class: 'muted', text: 'Loading…' }));

    try {
      const [detail, logs, stats] = await Promise.all([
        api(`/api/containers/${encodeURIComponent(c.id)}${ctxQuery()}`),
        api(`/api/containers/${encodeURIComponent(c.id)}/logs?tail=120${state.ctx ? '&ctx=' + encodeURIComponent(state.ctx) : ''}`),
        c.state === 'running' ? api(`/api/containers/${encodeURIComponent(c.id)}/stats${ctxQuery()}`).catch(() => null) : Promise.resolve(null),
      ]);
      if (state.inspectedId !== c.id) return;
      const cards = [];
      if (stats) {
        cards.push(el('div', { class: 'card' }, [
          el('h3', { text: 'Resources' }),
          el('div', { class: 'mono', text: `CPU: ${stats.cpu_percent.toFixed(1)}% · RAM: ${fmtBytes(stats.mem_used)} (${stats.mem_percent.toFixed(1)}%) · PIDs: ${stats.pids}` }),
          el('div', { class: 'mono muted', text: `Net RX: ${fmtBytes(stats.net_rx_bytes)} · TX: ${fmtBytes(stats.net_tx_bytes)}` }),
        ]));
      }
      const ipNodes = Object.entries(detail.ips || {}).map(([net, ip]) => el('div', { class: 'mono', text: `${net}: ${ip || '-'}` }));
      cards.push(el('div', { class: 'card' }, [
        el('h3', { text: 'Networks & IPs' }),
        ...(ipNodes.length ? ipNodes : [el('div', { class: 'muted', text: 'none' })]),
        el('div', { style: 'margin-top:6px' }, [
          el('button', { class: 'btn sm', text: 'Wire Networks (w)', onclick: () => openWireModal(detail) }),
        ]),
      ]));
      const logText = stripAnsi((logs.lines || []).join('\n')) || '(no logs)';
      const logBox = el('pre', { class: 'logs', text: logText });
      cards.push(el('div', { class: 'card' }, [el('h3', { text: 'Logs (tail 120)' }), logBox]));
      $('insp-body').replaceChildren(...cards);
    } catch (e) {
      $('insp-body').replaceChildren(el('div', { class: 'err', text: e.message }));
    }
  }

  function stripAnsi(s) {
    return s.replace(/\x1b\[[0-9;]*[a-zA-Z]/g, '');
  }

  async function toggleContainer(c) {
    try {
      const action = c.state === 'running' ? 'stop' : 'start';
      await api(`/api/containers/${encodeURIComponent(c.id)}/${action}${ctxQuery()}`, { method: 'POST' });
      toast(`${c.name}: ${action}ed`);
      await refreshCurrentView();
      if (state.inspectedId === c.id) {
        const updated = state.containers.find((x) => x.id === c.id);
        if (updated) openInspector(updated);
      }
    } catch (e) {
      toast(e.message);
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
    const submitBtn = el('button', { type: 'submit', class: 'btn primary', text: 'Launch' });
    const form = el('form', {
      onsubmit: async (e) => {
        e.preventDefault();
        submitBtn.disabled = true;
        try {
          const res = await api(`/api/containers${ctxQuery()}`, {
            method: 'POST',
            body: { preset: chosen, name: nameIn.value.trim(), workdir: workIn.value.trim(), vpn: vpnCb.checked },
          });
          closeModal();
          toast(`Launched ${chosen}${res.port ? ` (Tuxee :${res.port})` : ''}`);
          await refreshCurrentView();
        } catch (err) {
          submitBtn.disabled = false;
          toast(err.message);
        }
      },
    }, [
      el('h2', { text: 'Launch Taka Vessel' }),
      el('div', { class: 'field' }, [el('label', { text: 'PRESET' }), el('div', { class: 'preset-pills' }, pills)]),
      el('div', { class: 'field' }, [el('label', { text: 'NAME / HOSTNAME' }), nameIn]),
      el('div', { class: 'field' }, [el('label', { text: 'WORKDIR MOUNT' }), workIn]),
      el('label', { class: 'row-inline' }, [vpnCb, el('span', { text: 'Enable VPN TUN + NET_ADMIN' })]),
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
    const submitBtn = el('button', { type: 'submit', class: 'btn primary', text: 'Create' });
    const form = el('form', {
      onsubmit: async (e) => {
        e.preventDefault();
        submitBtn.disabled = true;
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
          toast(err.message);
        }
      },
    }, [
      el('h2', { text: 'Create Docker Network' }),
      el('div', { class: 'field' }, [el('label', { text: 'NAME' }), nameIn]),
      el('div', { class: 'field' }, [el('label', { text: 'SUBNET (CIDR)' }), subIn]),
      el('label', { class: 'row-inline' }, [intCb, el('span', { text: 'Internal only (no outbound)' })]),
      el('div', { class: 'actions', style: 'margin-top:8px' }, [
        el('button', { type: 'button', class: 'btn', text: 'Cancel', onclick: closeModal }),
        submitBtn,
      ]),
    ]);
    openModal(form, nameIn);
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
    const go = async () => {
      try {
        const path = kind === 'container'
          ? `/api/containers/${encodeURIComponent(id)}?force=1${state.ctx ? '&ctx=' + encodeURIComponent(state.ctx) : ''}`
          : `/api/networks/${encodeURIComponent(id)}${ctxQuery()}`;
        await api(path, { method: 'DELETE' });
        closeModal();
        toast(`Removed ${name}`);
        if (state.inspectedId === id) { $('inspector').classList.add('hidden'); state.inspectedId = ''; }
        await refreshCurrentView();
      } catch (err) { toast(err.message); }
    };
    const cancelBtn = el('button', { class: 'btn', text: 'Cancel', onclick: closeModal });
    const box = el('div', {}, [
      el('h2', { text: `Remove ${kind}?` }),
      el('p', { class: 'mono', text: name }),
      el('div', { class: 'actions' }, [
        cancelBtn,
        el('button', { id: 'confirm-del-btn', class: 'btn danger', text: 'Remove', onclick: go }),
      ]),
    ]);
    openModal(box, cancelBtn);
  }

  function openShortcutsModal() {
    const rows = [
      ['j / k / ↑ / ↓', 'Move selection'], ['Enter', 'Inspect / Select / Launch'],
      ['n', 'New vessel / network'], ['s', 'Start / Stop container'],
      ['w', 'Wire container networks'], ['x', 'Remove selected'],
      ['/', 'Focus filter'], ['1 – 5', 'Switch deck view'], ['Esc', 'Close modal / drawer'],
    ].map(([k, d]) => el('div', { class: 'row-inline', style: 'justify-content:space-between' }, [
      el('code', { class: 'chip', text: k }), el('span', { class: 'muted', text: d }),
    ]));
    const closeBtn = el('button', { class: 'btn', text: 'Close (Esc)', onclick: closeModal });
    openModal(el('div', {}, [
      el('h2', { text: 'Bridge Chart (Shortcuts)' }),
      el('div', { style: 'display:grid;gap:6px;margin:10px 0' }, rows),
      el('div', { class: 'actions' }, [closeBtn]),
    ]), closeBtn);
  }

  function openModal(node, focusTarget) {
    state.lastFocus = document.activeElement;
    $('modal-box').replaceChildren(node);
    $('modal-backdrop').classList.remove('hidden');
    if (focusTarget) focusTarget.focus();
  }
  function closeModal() {
    $('modal-backdrop').classList.add('hidden');
    $('modal-box').replaceChildren();
    if (state.lastFocus && typeof state.lastFocus.focus === 'function') state.lastFocus.focus();
    state.lastFocus = null;
  }

  function switchView(v) {
    state.view = v;
    state.selectedIdx = 0;
    const titles = { fleet: 'Fleet', networks: 'Networks', images: 'Images', contexts: 'Contexts', settings: 'Settings' };
    $('view-title').textContent = titles[v] || v;
    document.querySelectorAll('.nav-item').forEach((b) => b.classList.toggle('active', b.dataset.view === v));
    refreshCurrentView();
  }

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

  document.querySelectorAll('.nav-item').forEach((b) => b.addEventListener('click', () => switchView(b.dataset.view)));
  $('search-input').addEventListener('input', (e) => { state.filter = e.target.value; refreshCurrentView(); });
  $('btn-refresh').addEventListener('click', refreshAll);
  $('btn-help').addEventListener('click', openShortcutsModal);
  $('insp-close').addEventListener('click', () => { $('inspector').classList.add('hidden'); state.inspectedId = ''; });
  $('modal-backdrop').addEventListener('click', (e) => { if (e.target === $('modal-backdrop')) closeModal(); });
  $('btn-new').addEventListener('click', () => {
    if (state.view === 'networks') openNewNetworkModal();
    else openLaunchModal();
  });

  document.addEventListener('keydown', (e) => {
    if (!$('login-screen').classList.contains('hidden')) return;
    if (e.metaKey || e.ctrlKey || e.altKey) return;

    if (e.key === 'Escape') {
      if (!$('modal-backdrop').classList.contains('hidden')) return closeModal();
      if (!$('inspector').classList.contains('hidden')) { $('inspector').classList.add('hidden'); state.inspectedId = ''; return; }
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
      if (e.key === 'j' || e.key === 'ArrowDown') { state.selectedIdx = Math.min(items.length - 1, state.selectedIdx + 1); renderFleet(); }
      else if (e.key === 'k' || e.key === 'ArrowUp') { state.selectedIdx = Math.max(0, state.selectedIdx - 1); renderFleet(); }
      else if (e.key === 'Enter') openInspector(items[state.selectedIdx]);
      else if (e.key === 's') toggleContainer(items[state.selectedIdx]);
      else if (e.key === 'w') openWireModal(items[state.selectedIdx]);
      else if (e.key === 'x') confirmRemove('container', items[state.selectedIdx].id, items[state.selectedIdx].name);
    } else if (state.view === 'networks') {
      const items = filteredItems(state.networks, (n) => `${n.name} ${n.driver} ${n.subnet || ''}`);
      if (!items.length) return;
      if (e.key === 'j' || e.key === 'ArrowDown') { state.selectedIdx = Math.min(items.length - 1, state.selectedIdx + 1); renderNetworks(); }
      else if (e.key === 'k' || e.key === 'ArrowUp') { state.selectedIdx = Math.max(0, state.selectedIdx - 1); renderNetworks(); }
      else if (e.key === 'x') confirmRemove('network', items[state.selectedIdx].id, items[state.selectedIdx].name);
    } else if (state.view === 'contexts' && state.contexts.length) {
      if (e.key === 'j' || e.key === 'ArrowDown') { state.selectedIdx = Math.min(state.contexts.length - 1, state.selectedIdx + 1); renderContexts(); }
      else if (e.key === 'k' || e.key === 'ArrowUp') { state.selectedIdx = Math.max(0, state.selectedIdx - 1); renderContexts(); }
      else if (e.key === 'Enter') {
        const c = state.contexts[state.selectedIdx];
        state.ctx = c.name; state.inspectedId = ''; $('inspector').classList.add('hidden');
        renderContextPills(); renderContexts(); refreshAll(); connectSSE();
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

  boot();
})();
