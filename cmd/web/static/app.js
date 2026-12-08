(() => {
  'use strict';

  const PAGES = ['pipeline', 'whatif', 'network', 'scale', 'design'];

  const PRESENTER_BEATS = [
    {
      title: '1. Pre-Merger & Prefix Normalization',
      cue: 'Show single NFC + prefix normalizer ("TP Hồ Chí Minh" / "Q.1" → LOCAL) and exact integer half-up rounding.',
      page: 'pipeline',
      presetId: 'order-0002',
      stage: 2,
    },
    {
      title: '2. Merger Day & Backward Compat (AC-06/07)',
      cue: 'Legacy Bình Dương → HCM address after 2025-07-01 maps to SAME_PROVINCE (36k → 26k), identical to 2-tier order-0008.',
      page: 'pipeline',
      presetId: 'order-0007',
      stage: 2,
    },
    {
      title: '3. Dijkstra Indirect Beat (AC-10)',
      cue: 'From 2025-09-01, memoized Dijkstra finds 2-hop 110km via Bình Dương beating the 120km direct road.',
      page: 'network',
      presetId: 'order-0020',
      stage: 4,
    },
    {
      title: '4. Cross-Merger Hub Rollover (AC-05/06)',
      cue: 'Order 17 slips from 06-30 → 07-01: keeps pre-merger price while shifting from retired Bình Dương (20kg) to HCM (150kg).',
      page: 'network',
      presetId: 'order-0016 and 0017',
      stage: 6,
    },
    {
      title: '5. Live Rule Agility (What-If Lab)',
      cue: 'Toggle Temporal Date Shift (06-30 vs 07-01 vs 09-08) or slide Diesel to 24,000 VND (15% cap) in dry-run mode.',
      page: 'whatif',
      presetId: 'order-0001',
    },
    {
      title: '6. Live Vietnam Fuel Prices (fuelsync)',
      cue: 'Startup component checks latest effective_from in fuel-prices.json; if stale, fetches public Petrolimex tbody (3s timeout, atomic write, silent fallback). Shifted to Today to show today’s live board!',
      page: 'whatif',
      presetId: 'order-0001',
      action: 'liveFuelToday',
    },
    {
      title: '7. Messy Addresses via Gemini / Vertex AI (ADR-16)',
      cue: 'LLM at the edge, deterministic Go at the core: Vertex AI ADC auto-discovery & OAuth2 refresh turns noisy Vietnamese text into structured fields, then hands off to the exact Go pricing engine.',
      page: 'pipeline',
      action: 'openMessyDrawer',
    },
    {
      title: '8. 1M Benchmark (5.10s) & 20M Scale',
      cue: 'Run 50k–100k orders live on the exact CLI hot path (196k ops/s via 64-day dayBlock), then walk through the 20M Kafka hub-partition design.',
      page: 'scale',
    },
    {
      title: '9. Trade-Offs, Working with AI & TDD',
      cue: 'Highlight ADR trade-offs, Gemini Flash subagents, 2 real AI bugs caught (Xã prefix & firstAvailable), Red→Green→Refactor commits, and live-change seams.',
      page: 'design',
    },
  ];

  const MESSY_EXAMPLES = [
    {
      date: '2025-06-30',
      weight: 1500,
      from: '230 Dai lo Binh Duong, P. Phu Cuong, TDM, BD (goi truoc khi giao)',
      to: '45 Le Loi, gan cho Ben Thanh, Ben Nghe, Q1, SG',
    },
    {
      date: '2025-07-07',
      weight: 1500,
      from: 'so 12, Phu Cuong, Thu Dau Mot, Binh Duong',
      to: 'cho Ben Nghe, Q.1, TPHCM',
    },
    {
      date: '2025-09-08',
      weight: 1000,
      from: 'P. Tan Phu, TP Dong Xoai, BP',
      to: 'Tran Bien, Bien Hoa, Dong Nai',
    },
    {
      date: '2025-09-08',
      weight: 1500,
      from: 'pho co Minh An, Hoi An, QNam',
      to: 'Hai Chau 1, quan Hai Chau, DN',
    },
  ];

  const state = {
    activePage: 'pipeline',
    presets: [],
    graph: null,
    metadata: null,
    engineState: { cache_size: 0, hub_snapshots: [] },
    activePreset: null,
    batchResults: [],
    activeBatchIdx: 0,
    currentResult: null,   // Active committed/baseline result on Pipeline & Road/Hubs
    whatIfResult: null,    // Dry-run sandbox result on What-If Lab
    selectedStage: 1,
    showPipeline: false,
    debounceTimer: null,
    presenterOpen: false,
    presenterIdx: 0,
    lastMessyParse: null,
    messyOrderSeq: 1,
  };

  const $ = (id) => document.getElementById(id);

  function esc(str) {
    if (str === null || str === undefined) return '';
    return String(str)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function fmtNum(n) {
    if (n === null || n === undefined || Number.isNaN(n)) return '—';
    return Number(n).toLocaleString('en-US');
  }

  function fmtVND(n) {
    if (n === null || n === undefined) return '—';
    return `${fmtNum(n)} VND`;
  }

  function fmtKg(g) {
    if (g === null || g === undefined) return '—';
    const kg = g / 1000;
    return Number.isInteger(kg) ? `${kg} kg` : `${kg.toFixed(1)} kg`;
  }

  function normKey(s) {
    return (s || '').trim().toLowerCase();
  }

  function categoryDotClass(cat) {
    switch (cat) {
      case 'Merger Day': return 'cat-merger';
      case 'Dijkstra': return 'cat-dijkstra';
      case 'Rejection': return 'cat-reject';
      case 'Dispatch': return 'cat-dispatch';
      case 'Idempotency': return 'cat-dup';
      default: return 'cat-pre';
    }
  }

  function categoryBadgeClass(cat) {
    switch (cat) {
      case 'Merger Day': return 'badge-amber';
      case 'Dijkstra': return 'badge-cyan';
      case 'Rejection': return 'badge-rose';
      case 'Dispatch': return 'badge-emerald';
      case 'Idempotency': return 'badge-violet';
      default: return '';
    }
  }

  async function apiFetch(url, opts = {}) {
    const res = await fetch(url, {
      headers: { 'Content-Type': 'application/json' },
      ...opts,
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return data;
  }

  // --- Theme Management ---
  function isLightTheme() {
    return document.documentElement.dataset.theme === 'light';
  }

  function applyTheme(theme) {
    const isLight = theme === 'light';
    document.documentElement.dataset.theme = isLight ? 'light' : 'dark';
    try { localStorage.setItem('mdw-theme', isLight ? 'light' : 'dark'); } catch (_) {}

    const btn = $('btnThemeToggle');
    const sun = $('iconSun');
    const moon = $('iconMoon');
    const label = $('themeToggleLabel');
    if (btn && sun && moon && label) {
      sun.classList.toggle('hidden', isLight);
      moon.classList.toggle('hidden', !isLight);
      label.textContent = isLight ? 'Dark' : 'Light';
      btn.title = isLight ? 'Switch to Dark Mode' : 'Switch to Light Mode';
    }

    if (state.graph) renderRoadMap();
  }

  function initTheme() {
    let initial = 'dark';
    try {
      const saved = localStorage.getItem('mdw-theme');
      if (saved === 'light' || saved === 'dark') initial = saved;
    } catch (_) {}
    applyTheme(initial);
  }

  // --- Page Navigation ---
  function switchPage(page, updateHash = true) {
    if (!PAGES.includes(page)) page = 'pipeline';
    state.activePage = page;

    document.querySelectorAll('.nav-tab').forEach((btn) => {
      const isActive = btn.dataset.page === page;
      btn.classList.toggle('active', isActive);
      btn.setAttribute('aria-selected', isActive ? 'true' : 'false');
    });

    $('pagePipeline').classList.toggle('hidden', page !== 'pipeline');
    $('pageWhatIf').classList.toggle('hidden', page !== 'whatif');
    $('pageNetwork').classList.toggle('hidden', page !== 'network');
    $('pageScale').classList.toggle('hidden', page !== 'scale');
    $('pageDesign').classList.toggle('hidden', page !== 'design');

    if (updateHash && window.location.hash !== `#${page}`) {
      history.replaceState(null, '', `#${page}`);
    }

    if (page === 'whatif') {
      renderWhatIfView();
    } else if (page === 'network') {
      renderRoadMap();
      renderHubMonitor();
    }
  }

  // --- Guided Presenter Mode ---
  function renderPresenterDock() {
    const dock = $('presenterDock');
    const toggleBtn = $('btnPresenterToggle');
    if (!dock) return;

    dock.classList.toggle('hidden', !state.presenterOpen);
    document.body.classList.toggle('presenter-active', state.presenterOpen);
    if (toggleBtn) toggleBtn.classList.toggle('active', state.presenterOpen);
    if (!state.presenterOpen) return;

    const beat = PRESENTER_BEATS[state.presenterIdx];
    $('presenterStepBadge').textContent = `Beat ${state.presenterIdx + 1} / ${PRESENTER_BEATS.length}`;
    $('presenterTitle').textContent = beat.title;
    $('presenterCue').textContent = beat.cue;
    $('btnPresenterPrev').disabled = state.presenterIdx === 0;
    $('btnPresenterNext').disabled = state.presenterIdx === PRESENTER_BEATS.length - 1;

    const dots = $('presenterDots');
    dots.innerHTML = PRESENTER_BEATS.map((b, i) => `
      <button type="button" class="presenter-dot ${i === state.presenterIdx ? 'active' : ''}" data-beat-idx="${i}" title="${esc(b.title)}" aria-label="${esc(b.title)}"></button>
    `).join('');
    dots.querySelectorAll('.presenter-dot').forEach((btn) => {
      btn.addEventListener('click', () => goToPresenterBeat(Number(btn.dataset.beatIdx)));
    });
  }

  async function goToPresenterBeat(idx) {
    if (idx < 0 || idx >= PRESENTER_BEATS.length) return;
    state.presenterIdx = idx;
    renderPresenterDock();

    closeOrderDrawer();
    closeMessyDrawer();

    const beat = PRESENTER_BEATS[idx];
    switchPage(beat.page);
    if (beat.presetId && state.presets.some((p) => p.id === beat.presetId)) {
      await runPreset(beat.presetId);
      if (beat.stage) {
        state.selectedStage = beat.stage;
        renderPipelineGraph();
        renderStageInspector();
      }
      if (beat.page === 'whatif') {
        renderWhatIfView();
      } else if (beat.page === 'network') {
        renderRoadMap();
        renderHubMonitor();
      }
    }

    if (beat.action === 'liveFuelToday') {
      const chk = $('chkDateOverride');
      const inp = $('inpOvDate');
      if (chk && inp) {
        chk.checked = true;
        inp.value = todayISO();
        triggerSandboxUpdate();
      }
      renderFuelBoardStatus();
    } else if (beat.action === 'openMessyDrawer') {
      if (state.metadata?.llm?.configured) {
        const ex = MESSY_EXAMPLES[0];
        if (ex) {
          $('inpMessyDate').value = ex.date;
          $('inpMessyWeight').value = ex.weight;
          $('inpMessyFrom').value = ex.from;
          $('inpMessyTo').value = ex.to;
        }
        openMessyDrawer();
      }
    }
  }

  function togglePresenterMode(forceOpen) {
    const next = typeof forceOpen === 'boolean' ? forceOpen : !state.presenterOpen;
    state.presenterOpen = next;
    renderPresenterDock();
    if (next) {
      goToPresenterBeat(state.presenterIdx);
    }
  }

  // --- Custom Order & Messy Address Slide-Over Drawers ---
  function openOrderDrawer() {
    $('orderDrawerBackdrop').classList.remove('hidden');
  }
  function closeOrderDrawer() {
    $('orderDrawerBackdrop').classList.add('hidden');
  }
  function openMessyDrawer() {
    if (!state.metadata?.llm?.configured) return;
    $('messyDrawerBackdrop').classList.remove('hidden');
  }
  function closeMessyDrawer() {
    $('messyDrawerBackdrop').classList.add('hidden');
  }

  function updateLLMButtonState() {
    const llm = state.metadata?.llm;
    const btn = $('btnOpenMessyDrawer');
    const badge = $('messyProviderBadge');
    if (!btn) return;

    const configured = Boolean(llm && llm.configured);
    btn.disabled = !configured;
    btn.classList.toggle('btn-llm-disabled', !configured);
    btn.classList.toggle('btn-llm-active', configured);
    btn.title = configured
      ? `Parse messy Vietnamese addresses with ${llm.label}`
      : 'LLM disabled — configure Vertex AI ADC or set GEMINI_API_KEY to enable';
    if (badge && llm?.label) {
      badge.textContent = llm.label;
    }
  }

  // --- Initialization ---
  async function init() {
    initTheme();
    bindUIEvents();

    const hashPage = window.location.hash.replace('#', '');
    if (PAGES.includes(hashPage)) switchPage(hashPage, false);

    try {
      const [presets, graph, metadata, engineState] = await Promise.all([
        apiFetch('/api/presets'),
        apiFetch('/api/graph'),
        apiFetch('/api/metadata'),
        apiFetch('/api/state'),
      ]);
      state.presets = presets;
      state.graph = graph;
      state.metadata = metadata;
      state.engineState = engineState;

      populatePresets();
      populateMetadataControls();
      updateEngineStateUI();
      renderRoadMap();
      renderHubMonitor();

      if (presets.length > 0) {
        await runPreset(presets[0].id);
      }
    } catch (err) {
      console.error('Init failed:', err);
      $('outcomeCard').innerHTML = `<div class="outcome-empty accent-rose">Failed to connect to Go engine backend: ${esc(err.message)}</div>`;
    }
  }

  // --- Populate Selects & 5 Spotlight Chips ---
  function populatePresets() {
    const fillSelect = (sel) => {
      sel.innerHTML = '';
      const groups = {};
      state.presets.forEach((p) => {
        if (!groups[p.category]) groups[p.category] = [];
        groups[p.category].push(p);
      });
      Object.entries(groups).forEach(([cat, items]) => {
        const og = document.createElement('optgroup');
        og.label = cat;
        items.forEach((p) => {
          const opt = document.createElement('option');
          opt.value = p.id;
          opt.textContent = `${p.name} — ${p.title}`;
          og.appendChild(opt);
        });
        sel.appendChild(og);
      });
    };

    fillSelect($('presetSelect'));
    fillSelect($('whatIfPresetSelect'));

    // Just 5 curated spotlight story buttons to keep the Pipeline toolbar calm
    const spotlights = [
      { id: 'order-0001', label: 'Pre-Merger' },
      { id: 'order-0007', label: 'Merger Shift' },
      { id: 'order-0020', label: 'Indirect 110km' },
      { id: 'order-0016 and 0017', label: 'Hub Rollover' },
      { id: 'order-0022', label: 'No Route' },
    ];

    const chips = $('spotlightChips');
    chips.innerHTML = '';
    spotlights.forEach(({ id, label }) => {
      const p = state.presets.find((x) => x.id === id);
      if (!p) return;
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'preset-chip';
      btn.dataset.presetId = p.id;
      btn.title = p.description;
      btn.innerHTML = `<span class="chip-dot ${categoryDotClass(p.category)}"></span>${esc(label)}`;
      btn.addEventListener('click', () => runPreset(p.id));
      chips.appendChild(btn);
    });
  }

  function populateMetadataControls() {
    if (!state.metadata) return;

    const buildAddrOptions = (selectEl) => {
      selectEl.innerHTML = '<option value="">Quick-fill catalog…</option>';
      const ogOld = document.createElement('optgroup');
      ogOld.label = 'Old 3-Tier (Pre-Merger / Legacy)';
      const ogNew = document.createElement('optgroup');
      ogNew.label = 'New 2-Tier (Post-Merger ≥ 07-01)';

      const seenNew = new Set();
      state.metadata.mapping_rows.forEach((row) => {
        const optOld = document.createElement('option');
        optOld.value = JSON.stringify({ province: row.old_province, district: row.old_district, ward: row.old_ward });
        optOld.textContent = `${row.old_ward}, ${row.old_district}, ${row.old_province}`;
        ogOld.appendChild(optOld);

        const newKey = `${row.new_province}|${row.new_ward}`;
        if (!seenNew.has(newKey)) {
          seenNew.add(newKey);
          const optNew = document.createElement('option');
          optNew.value = JSON.stringify({ province: row.new_province, district: '', ward: row.new_ward });
          optNew.textContent = `${row.new_ward}, ${row.new_province} (2-tier)`;
          ogNew.appendChild(optNew);
        }
      });

      selectEl.appendChild(ogOld);
      selectEl.appendChild(ogNew);
    };

    buildAddrOptions($('quickFromAddr'));
    buildAddrOptions($('quickToAddr'));

    const selHub = $('selBlockedHub');
    selHub.innerHTML = '<option value="">None (All Hubs Operational)</option>';
    (state.metadata.all_hubs || []).forEach((hub) => {
      const opt = document.createElement('option');
      opt.value = hub;
      opt.textContent = `Block Hub: ${hub} (0 kg)`;
      selHub.appendChild(opt);
    });

    updateLLMButtonState();
    renderFuelBoardStatus();
  }

  function todayISO() {
    const now = new Date();
    const y = now.getFullYear();
    const m = String(now.getMonth() + 1).padStart(2, '0');
    const d = String(now.getDate()).padStart(2, '0');
    return `${y}-${m}-${d}`;
  }

  function renderFuelBoardStatus(note) {
    const el = $('fuelBoardStatus');
    if (!el) return;
    const boards = state.metadata?.fuel_boards || [];
    if (boards.length === 0) {
      el.textContent = note || 'No fuel boards loaded';
      return;
    }
    const latest = boards[boards.length - 1];
    const isToday = latest.effective_from === todayISO();
    el.innerHTML = `<span class="${isToday ? 'accent-emerald' : ''}">${isToday ? 'LIVE' : 'BOARD'} ${esc(latest.effective_from)}</span> · P ${fmtNum(latest.petrol)} / D ${fmtNum(latest.diesel)}${note ? ` · ${esc(note)}` : ''}`;
  }

  // --- Event Binding ---
  function bindUIEvents() {
    // Top Page Tabs
    document.querySelectorAll('.nav-tab').forEach((btn) => {
      btn.addEventListener('click', () => switchPage(btn.dataset.page));
    });

    // Keyboard shortcuts 1-5, P (Presenter Mode), and [/] or arrows for crisp live presentation switching
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        closeOrderDrawer();
        closeMessyDrawer();
        return;
      }
      const tag = (e.target && e.target.tagName) || '';
      if (tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA' || e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.key === '1') switchPage('pipeline');
      else if (e.key === '2') switchPage('whatif');
      else if (e.key === '3') switchPage('network');
      else if (e.key === '4') switchPage('scale');
      else if (e.key === '5') switchPage('design');
      else if (e.key === 'p' || e.key === 'P') togglePresenterMode();
      else if (state.presenterOpen && (e.key === ']' || e.key === 'ArrowRight')) {
        e.preventDefault();
        goToPresenterBeat(state.presenterIdx + 1);
      } else if (state.presenterOpen && (e.key === '[' || e.key === 'ArrowLeft')) {
        e.preventDefault();
        goToPresenterBeat(state.presenterIdx - 1);
      }
    });

    // Presenter Mode buttons
    $('btnPresenterToggle')?.addEventListener('click', () => togglePresenterMode());
    $('btnPresenterClose')?.addEventListener('click', () => togglePresenterMode(false));
    $('btnPresenterPrev')?.addEventListener('click', () => goToPresenterBeat(state.presenterIdx - 1));
    $('btnPresenterNext')?.addEventListener('click', () => goToPresenterBeat(state.presenterIdx + 1));

    // Theme toggle
    $('btnThemeToggle')?.addEventListener('click', () => {
      applyTheme(isLightTheme() ? 'dark' : 'light');
    });

    // Global Reset State
    $('btnResetState').addEventListener('click', async () => {
      const res = await apiFetch('/api/reset', { method: 'POST' });
      state.engineState = res.state;
      updateEngineStateUI();
      renderHubMonitor();
    });

    // Preset selectors (Pipeline & What-If Lab)
    $('presetSelect').addEventListener('change', (e) => {
      if (e.target.value) runPreset(e.target.value);
    });
    $('whatIfPresetSelect').addEventListener('change', async (e) => {
      if (e.target.value) {
        await runPreset(e.target.value, { keepOverrides: true });
        triggerSandboxUpdate();
      }
    });

    // Drawer open / close
    $('btnOpenDrawer').addEventListener('click', openOrderDrawer);
    $('btnCloseDrawer').addEventListener('click', closeOrderDrawer);
    $('orderDrawerBackdrop').addEventListener('click', (e) => {
      if (e.target === $('orderDrawerBackdrop')) closeOrderDrawer();
    });

    // Messy Address (LLM) Drawer
    $('btnOpenMessyDrawer')?.addEventListener('click', openMessyDrawer);
    $('btnCloseMessyDrawer')?.addEventListener('click', closeMessyDrawer);
    $('messyDrawerBackdrop')?.addEventListener('click', (e) => {
      if (e.target === $('messyDrawerBackdrop')) closeMessyDrawer();
    });
    document.querySelectorAll('.messy-preset-btn').forEach((btn) => {
      btn.addEventListener('click', () => {
        const ex = MESSY_EXAMPLES[Number(btn.dataset.messyIdx)];
        if (!ex) return;
        $('inpMessyDate').value = ex.date;
        $('inpMessyWeight').value = ex.weight;
        $('inpMessyFrom').value = ex.from;
        $('inpMessyTo').value = ex.to;
      });
    });
    $('messyForm')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      await runMessyAddressParse({ autoQuote: false });
    });
    $('btnMessyParseAndQuote')?.addEventListener('click', async () => {
      await runMessyAddressParse({ autoQuote: true });
    });

    // Custom Order Form
    $('orderForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      await executeCustomOrder({ resetBefore: false });
      closeOrderDrawer();
      switchPage('pipeline');
    });

    $('btnNextId').addEventListener('click', () => {
      const cur = $('inpOrderId').value.trim();
      const m = cur.match(/^(.*?)(\d+)$/);
      if (m) {
        $('inpOrderId').value = m[1] + String(Number(m[2]) + 1).padStart(m[2].length, '0');
      } else {
        $('inpOrderId').value = `order-${Date.now().toString().slice(-4)}`;
      }
    });

    document.querySelectorAll('[data-set-date]').forEach((btn) => {
      btn.addEventListener('click', () => {
        $('inpDate').value = btn.dataset.setDate === 'today' ? todayISO() : btn.dataset.setDate;
      });
    });

    ['inpWeight', 'inpL', 'inpW', 'inpH'].forEach((id) => {
      $(id).addEventListener('input', updateVolumetricPreview);
    });

    $('quickFromAddr').addEventListener('change', (e) => {
      if (!e.target.value) return;
      const a = JSON.parse(e.target.value);
      $('inpFromProv').value = a.province || '';
      $('inpFromDist').value = a.district || '';
      $('inpFromWard').value = a.ward || '';
      e.target.value = '';
    });
    $('quickToAddr').addEventListener('change', (e) => {
      if (!e.target.value) return;
      const a = JSON.parse(e.target.value);
      $('inpToProv').value = a.province || '';
      $('inpToDist').value = a.district || '';
      $('inpToWard').value = a.ward || '';
      e.target.value = '';
    });

    $('btnTestDuplicate').addEventListener('click', async () => {
      await executeCustomOrder({ resetBefore: false });
      closeOrderDrawer();
      switchPage('pipeline');
    });

    $('btnResetAndRun').addEventListener('click', async () => {
      await executeCustomOrder({ resetBefore: true });
      closeOrderDrawer();
      switchPage('pipeline');
    });

    // Copy JSON (output & input)
    $('btnCopyJson').addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
      navigator.clipboard?.writeText($('rawJsonOutput').textContent);
      const btn = $('btnCopyJson');
      btn.textContent = 'Copied!';
      setTimeout(() => { btn.textContent = 'Copy JSON'; }, 1200);
    });
    $('btnCopyInputJson')?.addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
      navigator.clipboard?.writeText($('rawInputJson').textContent);
      const btn = $('btnCopyInputJson');
      btn.textContent = 'Copied!';
      setTimeout(() => { btn.textContent = 'Copy JSON'; }, 1200);
    });

    // Pipeline Show / Hide Toggle (default hidden for clean Order -> Quote view)
    $('chkShowPipeline')?.addEventListener('change', (e) => {
      setPipelineVisibility(Boolean(e.target.checked));
    });
    setPipelineVisibility(state.showPipeline);

    // Page 2: What-If Lab Controls
    document.querySelectorAll('[data-ov-date]').forEach((btn) => {
      btn.addEventListener('click', () => {
        $('chkDateOverride').checked = true;
        $('inpOvDate').value = btn.dataset.ovDate === 'today' ? todayISO() : btn.dataset.ovDate;
        triggerSandboxUpdate();
      });
    });

    $('btnFuelSync')?.addEventListener('click', async () => {
      const btn = $('btnFuelSync');
      btn.disabled = true;
      btn.textContent = 'Syncing…';
      try {
        const res = await apiFetch('/api/fuel-sync', { method: 'POST' });
        if (res.fuel_boards && state.metadata) {
          state.metadata.fuel_boards = res.fuel_boards;
        }
        renderFuelBoardStatus(res.updated ? 'synced' : (res.fallback ? 'fallback' : 'up to date'));
        if (state.whatIfResult) triggerSandboxUpdate();
      } catch (err) {
        renderFuelBoardStatus('fallback');
      } finally {
        btn.disabled = false;
        btn.textContent = 'Sync Fuel';
      }
    });

    const sandboxInputs = [
      'chkDateOverride', 'inpOvDate',
      'chkDieselOverride', 'rngDiesel',
      'chkPetrolOverride', 'rngPetrol',
      'chkBikeMaxOverride', 'rngBikeMax',
      'chkExtraDayOverride', 'rngExtraDay',
      'chkCapOverride', 'rngCap',
      'selBlockedHub',
    ];
    sandboxInputs.forEach((id) => {
      const el = $(id);
      const evt = el.type === 'range' ? 'input' : 'change';
      el.addEventListener(evt, () => {
        if (id === 'rngDiesel') $('chkDieselOverride').checked = true;
        if (id === 'rngPetrol') $('chkPetrolOverride').checked = true;
        if (id === 'rngBikeMax') $('chkBikeMaxOverride').checked = true;
        if (id === 'rngExtraDay') $('chkExtraDayOverride').checked = true;
        if (id === 'rngCap') $('chkCapOverride').checked = true;
        if (id === 'inpOvDate') $('chkDateOverride').checked = true;
        triggerSandboxUpdate();
      });
    });

    $('btnResetOverrides').addEventListener('click', () => clearSandboxOverrides(true));

    // Page 3: Quick Road & Hub Scenario Buttons
    document.querySelectorAll('[data-map-preset]').forEach((btn) => {
      btn.addEventListener('click', async () => {
        await runPreset(btn.dataset.mapPreset);
        document.querySelectorAll('[data-map-preset]').forEach((b) => b.classList.toggle('active', b === btn));
      });
    });
    document.querySelectorAll('[data-hub-preset]').forEach((btn) => {
      btn.addEventListener('click', async () => {
        await runPreset(btn.dataset.hubPreset);
        document.querySelectorAll('[data-hub-preset]').forEach((b) => b.classList.toggle('active', b === btn));
      });
    });

    // Page 4: Live Benchmark Runner
    $('btnRunBenchmark').addEventListener('click', runLiveBenchmark);
  }

  // --- Form & Sandbox Helpers ---
  function readOrderFromForm() {
    const ord = {
      order_id: $('inpOrderId').value.trim() || 'custom-0001',
      created_at: $('inpDate').value,
      weight_g: $('inpWeight').value === '' ? null : Number($('inpWeight').value),
      from: {
        province: $('inpFromProv').value.trim(),
        district: $('inpFromDist').value.trim() || null,
        ward: $('inpFromWard').value.trim() || null,
      },
      to: {
        province: $('inpToProv').value.trim(),
        district: $('inpToDist').value.trim() || null,
        ward: $('inpToWard').value.trim() || null,
      },
    };
    const l = $('inpL').value.trim();
    const w = $('inpW').value.trim();
    const h = $('inpH').value.trim();
    if (l !== '' || w !== '' || h !== '') {
      ord.length_cm = l === '' ? null : Number(l);
      ord.width_cm = w === '' ? null : Number(w);
      ord.height_cm = h === '' ? null : Number(h);
    }
    return ord;
  }

  function populateOrderForm(ord) {
    if (!ord) return;
    $('inpOrderId').value = ord.order_id || '';
    $('inpDate').value = ord.created_at || '2025-06-30';
    $('inpWeight').value = ord.weight_g ?? '';
    $('inpL').value = ord.length_cm ?? '';
    $('inpW').value = ord.width_cm ?? '';
    $('inpH').value = ord.height_cm ?? '';
    $('inpFromProv').value = ord.from?.province || '';
    $('inpFromDist').value = ord.from?.district || '';
    $('inpFromWard').value = ord.from?.ward || '';
    $('inpToProv').value = ord.to?.province || '';
    $('inpToDist').value = ord.to?.district || '';
    $('inpToWard').value = ord.to?.ward || '';
    updateVolumetricPreview();
  }

  function updateVolumetricPreview() {
    const w = Number($('inpWeight').value);
    const l = Number($('inpL').value);
    const wi = Number($('inpW').value);
    const h = Number($('inpH').value);
    const el = $('volPreview');
    if (l > 0 && wi > 0 && h > 0) {
      const volG = Math.ceil((l * wi * h) / 5);
      el.innerHTML = volG > w
        ? `<span class="accent-amber">Volumetric ceil(${l}×${wi}×${h}/5) = <strong>${fmtNum(volG)} g</strong> overrides actual ${fmtNum(w)} g</span>`
        : `Volumetric = ${fmtNum(volG)} g (actual ${fmtNum(w)} g is higher)`;
    } else {
      el.textContent = '';
    }
  }

  function getSandboxOverrides() {
    const ov = {};
    let count = 0;

    if ($('chkDateOverride').checked && $('inpOvDate').value) {
      ov.date_override = $('inpOvDate').value;
      count++;
    }
    if ($('chkDieselOverride').checked) {
      ov.diesel_price_override = Number($('rngDiesel').value);
      count++;
    }
    if ($('chkPetrolOverride').checked) {
      ov.petrol_price_override = Number($('rngPetrol').value);
      count++;
    }
    if ($('chkBikeMaxOverride').checked) {
      ov.motorbike_max_km = Number($('rngBikeMax').value);
      count++;
    }
    if ($('chkExtraDayOverride').checked) {
      ov.extra_day_km = Number($('rngExtraDay').value);
      count++;
    }
    if ($('chkCapOverride').checked) {
      ov.hub_capacity_override_kg = Number($('rngCap').value);
      count++;
    }
    if ($('selBlockedHub').value) {
      ov.blocked_hub = $('selBlockedHub').value;
      count++;
    }

    updateSandboxLabels(count);
    if (count === 0) return null;
    ov.dry_run = true;
    return ov;
  }

  function updateSandboxLabels(count) {
    $('lblDateOverride').textContent = $('chkDateOverride').checked ? $('inpOvDate').value : 'Off';

    const diesel = Number($('rngDiesel').value);
    $('lblDieselVal').textContent = `${fmtNum(diesel)} VND`;
    const dSteps = Math.max(0, Math.floor((diesel - 18000) / 1000));
    const dPct = Math.min(dSteps * 3, 15);
    $('lblDieselSteps').textContent = `+${dSteps} step${dSteps === 1 ? '' : 's'} (${dPct}%${dSteps * 3 > 15 ? ' CAP' : ''})`;

    const petrol = Number($('rngPetrol').value);
    $('lblPetrolVal').textContent = `${fmtNum(petrol)} VND`;
    const pSteps = Math.max(0, Math.floor((petrol - 20000) / 1000));
    const pPct = Math.min(pSteps * 3, 15);
    $('lblPetrolSteps').textContent = `+${pSteps} step${pSteps === 1 ? '' : 's'} (${pPct}%${pSteps * 3 > 15 ? ' CAP' : ''})`;

    $('lblBikeMaxVal').textContent = `${$('rngBikeMax').value} km`;
    $('lblExtraDayVal').textContent = `${$('rngExtraDay').value} km`;
    $('lblCapVal').textContent = `${$('rngCap').value} kg`;

    $('navOverrideDot').classList.toggle('hidden', count === 0);
  }

  function clearSandboxOverrides(reRender = true) {
    $('chkDateOverride').checked = false;
    $('chkDieselOverride').checked = false;
    $('chkPetrolOverride').checked = false;
    $('chkBikeMaxOverride').checked = false;
    $('chkExtraDayOverride').checked = false;
    $('chkCapOverride').checked = false;
    $('selBlockedHub').value = '';
    updateSandboxLabels(0);
    state.whatIfResult = null;
    if (reRender) renderWhatIfView();
  }

  function triggerSandboxUpdate() {
    const ov = getSandboxOverrides();
    if (!ov) {
      state.whatIfResult = null;
      renderWhatIfView();
      return;
    }
    clearTimeout(state.debounceTimer);
    state.debounceTimer = setTimeout(async () => {
      if (!state.currentResult) return;
      try {
        const res = await apiFetch('/api/quote', {
          method: 'POST',
          body: JSON.stringify({
            order: state.currentResult.order,
            overrides: ov,
          }),
        });
        state.whatIfResult = {
          order: res.order,
          quote: res.quote,
          trace: res.trace,
          baseline_quote: res.baseline_quote,
        };
        renderWhatIfView();
      } catch (err) {
        console.error('What-If preview error:', err);
      }
    }, 60);
  }

  // --- Execution Flows ---
  async function runPreset(presetId, { keepOverrides = false } = {}) {
    const preset = state.presets.find((p) => p.id === presetId);
    if (!preset) return;

    if (!keepOverrides) clearSandboxOverrides(false);
    state.activePreset = preset;

    $('presetSelect').value = preset.id;
    $('whatIfPresetSelect').value = preset.id;
    document.querySelectorAll('#spotlightChips .preset-chip').forEach((c) => {
      c.classList.toggle('active', c.dataset.presetId === preset.id);
    });

    $('presetInfoBar').classList.remove('hidden');
    $('presetCatBadge').className = `badge ${categoryBadgeClass(preset.category)}`;
    $('presetCatBadge').textContent = preset.category;
    $('presetDesc').textContent = preset.description;

    try {
      const res = await apiFetch('/api/quote-batch', {
        method: 'POST',
        body: JSON.stringify({
          orders: preset.orders,
          reset_before: true,
        }),
      });

      state.engineState = res.state;
      state.batchResults = res.results;
      state.activeBatchIdx = res.results.length - 1;
      state.currentResult = res.results[state.activeBatchIdx];

      renderVerificationBadge(preset, res.results);
      renderSequenceStepper();

      populateOrderForm(state.currentResult.order);
      state.selectedStage = preset.focus_stage || (state.currentResult.trace.failed_stage || 1);

      updateEngineStateUI();
      renderAllViews();
    } catch (err) {
      console.error(err);
    }
  }

  async function executeCustomOrder({ resetBefore = false } = {}) {
    const order = readOrderFromForm();
    try {
      const res = await apiFetch('/api/quote', {
        method: 'POST',
        body: JSON.stringify({ order, reset_before: resetBefore }),
      });

      state.engineState = res.state;
      state.currentResult = {
        order: res.order,
        quote: res.quote,
        trace: res.trace,
      };
      state.batchResults = [];
      state.whatIfResult = null;
      $('sequenceStepper').classList.add('hidden');
      $('presetVerifyBadge').classList.add('hidden');
      $('presetInfoBar').classList.remove('hidden');
      $('presetCatBadge').className = 'badge';
      $('presetCatBadge').textContent = 'Custom';
      $('presetDesc').textContent = `Custom order ${order.order_id} (${order.from.province} → ${order.to.province})`;

      if (res.trace.failed_stage > 0) state.selectedStage = res.trace.failed_stage;
      else if (res.quote.duplicate) state.selectedStage = 1;

      updateEngineStateUI();
      renderAllViews();
    } catch (err) {
      console.error('Custom order error:', err);
    }
  }

  function renderVerificationBadge(preset, results) {
    const vb = $('presetVerifyBadge');
    if (!preset.expected || preset.expected.length !== results.length) {
      vb.classList.add('hidden');
      return;
    }
    const allMatch = results.every((r, i) => JSON.stringify(r.quote) === JSON.stringify(preset.expected[i]));
    vb.classList.remove('hidden', 'warn');
    vb.textContent = allMatch ? `✓ Official Match (${results.length}/${results.length})` : 'Differs from snapshot';
    if (!allMatch) vb.classList.add('warn');
  }

  function renderSequenceStepper() {
    const el = $('sequenceStepper');
    if (state.batchResults.length <= 1) {
      el.classList.add('hidden');
      el.innerHTML = '';
      return;
    }
    el.classList.remove('hidden');
    let html = `<span class="seq-label">Sequence:</span>`;
    state.batchResults.forEach((item, idx) => {
      const q = item.quote;
      const tr = item.trace;
      let sub = q.status.toUpperCase();
      if (q.duplicate) sub = 'DUPLICATE HIT';
      else if (q.pickup_date && tr.stage6?.hub_shifted_across_merger) sub = `${q.pickup_date} · HUB SHIFT`;
      else if (q.pickup_date && tr.stage6?.rollover_days > 0) sub = `${q.pickup_date} (+${tr.stage6.rollover_days}d)`;
      else if (q.pickup_date) sub = q.pickup_date;

      html += `
        <button type="button" class="seq-step-btn ${idx === state.activeBatchIdx ? 'active' : ''}" data-seq-idx="${idx}">
          <span class="mono">#${idx + 1} ${esc(q.order_id)}</span>
          <span class="badge ${q.duplicate ? 'badge-violet' : (tr.stage6?.rollover_days > 0 ? 'badge-amber' : 'badge-emerald')}">${esc(sub)}</span>
        </button>`;
    });
    el.innerHTML = html;

    el.querySelectorAll('[data-seq-idx]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const idx = Number(btn.dataset.seqIdx);
        state.activeBatchIdx = idx;
        state.currentResult = state.batchResults[idx];
        populateOrderForm(state.currentResult.order);
        if (state.currentResult.quote.duplicate) state.selectedStage = 1;
        else if (state.currentResult.trace.failed_stage > 0) state.selectedStage = state.currentResult.trace.failed_stage;
        renderSequenceStepper();
        renderAllViews();
      });
    });
  }

  function updateEngineStateUI() {
    $('cacheCount').textContent = fmtNum(state.engineState.cache_size || 0);
    $('hubDaysCount').textContent = fmtNum((state.engineState.hub_snapshots || []).length);
  }

  function setPipelineVisibility(show) {
    state.showPipeline = Boolean(show);
    const chk = $('chkShowPipeline');
    const sec = $('pipelineTraceSection');
    const lbl = $('lblShowPipeline');
    const hint = $('pipelineToggleHint');
    if (chk) chk.checked = state.showPipeline;
    if (sec) sec.classList.toggle('hidden', !state.showPipeline);
    if (lbl) lbl.textContent = state.showPipeline ? 'Hide Pipeline' : 'Show Pipeline';
    if (hint) {
      hint.textContent = state.showPipeline
        ? 'Showing all 6 stages & detailed inspector'
        : 'Hidden for a clean Order → Quote view';
    }
  }

  function renderAllViews() {
    if (!state.currentResult) return;
    const { trace } = state.currentResult;
    $('latencyBadge').textContent = `${trace.duration_us < 1 ? trace.duration_us.toFixed(2) : trace.duration_us.toFixed(1)} µs`;

    renderOrderSummaryCard();
    renderOutcomeCard();
    renderPipelineGraph();
    renderStageInspector();
    renderWhatIfView();
    renderRoadMap();
    renderHubMonitor();
    if ($('rawInputJson')) {
      $('rawInputJson').textContent = JSON.stringify(state.currentResult.order, null, 2);
    }
    $('rawJsonOutput').textContent = JSON.stringify(state.currentResult.quote, null, 2);
  }

  // --- Page 1: Clean Order (As-Is) Card & Quote Output Card ---
  function renderOrderSummaryCard() {
    const el = $('orderSummaryCard');
    if (!el || !state.currentResult) return;
    const o = state.currentResult.order;

    const fmtSubAddr = (a) => {
      if (!a) return '—';
      const parts = [];
      if (a.ward) parts.push(a.ward);
      if (a.district) parts.push(a.district);
      else parts.push('(no district · 2-tier)');
      return parts.join(', ');
    };

    const hasDims = o.length_cm != null || o.width_cm != null || o.height_cm != null;
    const dimsStr = hasDims
      ? `${o.length_cm ?? '—'} × ${o.width_cm ?? '—'} × ${o.height_cm ?? '—'} cm`
      : 'None (actual weight only)';

    el.innerHTML = `
      <div class="card-eyebrow-row">
        <span class="section-eyebrow">ORDER INPUT (AS-IS)</span>
        <div class="outcome-status-wrap">
          <span class="badge">${esc(o.order_id)}</span>
          <span class="badge badge-cyan">${esc(o.created_at)}</span>
        </div>
      </div>

      <div class="order-route-cards">
        <div class="order-addr-box">
          <div class="order-addr-label"><span class="dot dot-origin"></span> Origin (From)</div>
          <div class="order-addr-prov">${esc(o.from?.province || '—')}</div>
          <div class="order-addr-sub">${esc(fmtSubAddr(o.from))}</div>
        </div>
        <div class="order-addr-box">
          <div class="order-addr-label"><span class="dot dot-dest"></span> Destination (To)</div>
          <div class="order-addr-prov">${esc(o.to?.province || '—')}</div>
          <div class="order-addr-sub">${esc(fmtSubAddr(o.to))}</div>
        </div>
      </div>

      <div class="order-parcel-strip">
        <span>Weight <strong>${o.weight_g != null ? `${fmtNum(o.weight_g)} g` : '—'}</strong></span>
        <span>Dimensions <strong>${esc(dimsStr)}</strong></span>
      </div>
    `;
  }

  function renderOutcomeCard() {
    const { quote: q, trace: tr } = state.currentResult;
    const card = $('outcomeCard');

    let statusClass = 'status-quoted';
    let pillClass = 'quoted';
    let statusText = 'QUOTED';
    if (q.duplicate) {
      statusClass = 'status-duplicate';
      pillClass = 'duplicate';
      statusText = 'DUPLICATE HIT';
    } else if (q.status === 'rejected') {
      statusClass = 'status-rejected';
      pillClass = 'rejected';
      statusText = `REJECTED · ${q.reason || 'ERROR'}`;
    }

    card.className = `outcome-card quote-summary-card ${statusClass}`;
    const rightHero = q.status === 'quoted'
      ? `<div class="outcome-price">${fmtNum(q.total)} <small>VND</small></div>`
      : `<div class="outcome-price accent-rose">${esc(q.reason)}</div>`;

    const vehicleStr = tr.stage4?.vehicle ? tr.stage4.vehicle : '—';
    const distStr = q.distance_km != null ? `${fmtNum(q.distance_km)} km` : '—';
    const datesStr = q.pickup_date ? `${q.pickup_date} → ${q.promised_date}` : '—';

    const bodyHtml = q.status === 'rejected'
      ? `
        <div class="order-parcel-strip">
          <span>Rejected at <strong>Stage ${tr.failed_stage || '—'}</strong></span>
          <span>Reason <strong class="accent-rose">${esc(q.reason)}</strong></span>
        </div>
      `
      : `
        <div class="quote-metrics-grid">
          <div class="kv-item"><div class="kv-k">Lane</div><div class="kv-v accent-cyan">${esc(q.lane || '—')}</div></div>
          <div class="kv-item"><div class="kv-k">Vehicle</div><div class="kv-v">${esc(vehicleStr)}</div></div>
          <div class="kv-item"><div class="kv-k">Chargeable Weight</div><div class="kv-v">${q.chargeable_g != null ? `${fmtNum(q.chargeable_g)} g` : '—'}</div></div>
          <div class="kv-item"><div class="kv-k">Base + Surcharge</div><div class="kv-v">${fmtNum(q.base)} + ${fmtNum(q.surcharge)}</div></div>
          <div class="kv-item"><div class="kv-k">Road Distance</div><div class="kv-v">${esc(distStr)}</div></div>
          <div class="kv-item"><div class="kv-k">Pickup → Promised</div><div class="kv-v">${esc(datesStr)}</div></div>
        </div>
      `;

    card.innerHTML = `
      <div class="card-eyebrow-row">
        <span class="section-eyebrow">ENGINE QUOTE</span>
        <span class="status-pill ${pillClass}">${esc(statusText)}</span>
      </div>
      <div class="outcome-top">
        <div class="outcome-status-wrap">
          <span class="mono" style="font-weight:700;">${esc(q.order_id)}</span>
          ${q.duplicate ? '<span class="badge badge-violet">CACHED · NO CAPACITY DEDUCTED</span>' : ''}
        </div>
        ${rightHero}
      </div>
      ${bodyHtml}
    `;
  }

  function renderPipelineGraph() {
    const { trace: tr } = state.currentResult;
    const s1 = tr.stage1, s2 = tr.stage2, s3 = tr.stage3, s4 = tr.stage4, s5 = tr.stage5, s6 = tr.stage6;

    // Max 1 highlight badge + 1 status pill per card to eliminate visual clutter
    const stages = [
      {
        num: 1,
        name: 'Ingest & Deduplication',
        status: s1.status,
        callout: s1.cache_hit ? { text: 'CACHE HIT', cls: 'badge-violet' } : null,
        reason: s1.rejection_reason,
        summary: s1.cache_hit
          ? `Idempotent hit for <code>${esc(s1.order_id)}</code> — bypassed Stages 2–6`
          : s1.status === 'failed'
            ? `Failed AC-04 check: <span class="accent-rose mono">${esc(s1.rejection_reason)}</span>`
            : `Passed AC-04 validation · Date <code>${esc(s1.effective_date)}</code>`,
      },
      {
        num: 2,
        name: 'Temporal Address Resolution',
        status: s2.status,
        callout: s2.status !== 'skipped'
          ? { text: s2.post_merger ? 'POST-MERGER' : 'PRE-MERGER', cls: s2.post_merger ? 'badge-amber' : 'badge-cyan' }
          : null,
        reason: s2.rejection_reason,
        summary: s2.status === 'skipped'
          ? 'Skipped'
          : s2.status === 'failed'
            ? `Address lookup failed: <span class="accent-rose mono">${esc(s2.rejection_reason)}</span>`
            : `<code>${esc(s2.from.resolved_province)}</code> → <code>${esc(s2.to.resolved_province)}</code>${(s2.from.prefix_stripped || s2.to.prefix_stripped) ? ' · prefixes normalized' : ''}`,
      },
      {
        num: 3,
        name: 'Lane & Policy Classifier',
        status: s3.status,
        callout: s3.lane ? { text: s3.lane, cls: 'badge-cyan' } : null,
        summary: s3.status === 'skipped'
          ? 'Skipped'
          : `${esc(s3.comparison_rule)}${s3.distance_rule_active ? ' · Dijkstra ON' : ''}`,
      },
      {
        num: 4,
        name: 'Vehicle & Dijkstra Routing',
        status: s4.status,
        callout: s4.indirect_beat
          ? { text: 'INDIRECT BEAT', cls: 'badge-cyan' }
          : (s4.vehicle ? { text: s4.vehicle.toUpperCase(), cls: s4.vehicle === 'motorbike' ? 'badge-emerald' : 'badge-amber' } : null),
        reason: s4.rejection_reason,
        summary: s4.status === 'skipped'
          ? 'Skipped'
          : s4.status === 'failed'
            ? `<span class="accent-rose">No road path: ${esc(s4.from_depot)} ✕ ${esc(s4.to_depot)}</span>`
            : s4.mode === 'dijkstra'
              ? `<code>${esc((s4.path_nodes || []).join(' → '))}</code> · <strong>${fmtNum(s4.distance_km)} km</strong>${s4.extra_days > 0 ? ` (+${s4.extra_days}d)` : ''}`
              : esc(s4.vehicle_reason),
      },
      {
        num: 5,
        name: 'Pricing & 3 Roundings',
        status: s5.status,
        callout: s5.volumetric_override
          ? { text: 'VOLUMETRIC', cls: 'badge-amber' }
          : (s5.status === 'passed' ? { text: fmtVND(s5.total), cls: 'badge-emerald' } : null),
        summary: s5.status === 'skipped'
          ? 'Skipped'
          : `<code>${fmtNum(s5.chargeable_weight_g)}g</code> · Base ${fmtNum(s5.base_fee)} + ${s5.applied_pct}% ${esc(s5.fuel_type)} (${fmtNum(s5.surcharge)}) → <strong>${fmtVND(s5.total)}</strong>`,
      },
      {
        num: 6,
        name: 'Hub Capacity & Dispatch',
        status: s6.status,
        callout: s6.hub_shifted_across_merger
          ? { text: 'HUB SHIFT', cls: 'badge-amber' }
          : (s6.rollover_days > 0 ? { text: `+${s6.rollover_days}d ROLLOVER`, cls: 'badge-amber' } : null),
        reason: s6.rejection_reason,
        summary: s6.status === 'skipped'
          ? 'Skipped'
          : s6.status === 'failed'
            ? `<span class="accent-rose">${esc(s6.order_hub)} daily cap (${fmtKg(s6.order_date_daily_cap_g)}) exceeded</span>`
            : `Hub <code>${esc(s6.final_hub)}</code> (${fmtKg(s6.remaining_after_g)} left) · <code>${esc(s6.pickup_date)} → ${esc(s6.promised_date)}</code>`,
      },
    ];

    const container = $('pipelineGraph');
    let html = '';
    stages.forEach((st, idx) => {
      if (idx > 0) {
        const prev = stages[idx - 1];
        const connCls = prev.status === 'passed' ? (st.status === 'failed' ? 'failed' : 'active') : 'skipped';
        html += `<div class="stage-connector ${connCls}"></div>`;
      }
      const statusBadge = st.status === 'passed'
        ? ''
        : (st.status === 'failed'
          ? `<span class="badge badge-rose">${esc(st.reason || 'FAIL')}</span>`
          : st.status === 'cached_duplicate'
            ? ''
            : `<span class="badge">SKIP</span>`);
      const calloutHtml = st.callout ? `<span class="badge ${st.callout.cls}">${esc(st.callout.text)}</span>` : '';

      html += `
        <div class="stage-node st-${esc(st.status)} ${state.selectedStage === st.num ? 'selected' : ''}" data-stage-num="${st.num}">
          <div class="stage-head">
            <div class="stage-title-wrap">
              <span class="stage-num">${st.num}</span>
              <span class="stage-name">${esc(st.name)}</span>
            </div>
            <div class="stage-badges">${calloutHtml}${statusBadge}</div>
          </div>
          <div class="stage-summary">${st.summary}</div>
        </div>
      `;
    });

    container.innerHTML = html;
    container.querySelectorAll('[data-stage-num]').forEach((node) => {
      node.addEventListener('click', () => {
        state.selectedStage = Number(node.dataset.stageNum);
        container.querySelectorAll('.stage-node').forEach((n) => {
          n.classList.toggle('selected', Number(n.dataset.stageNum) === state.selectedStage);
        });
        renderStageInspector();
      });
    });
  }

  // --- Page 1 Right: Stage Inspector ---
  function renderStageInspector() {
    const el = $('inspectorContent');
    if (!state.currentResult) return;
    const { trace: tr } = state.currentResult;
    const n = state.selectedStage;

    if (n === 1) {
      const s = tr.stage1;
      el.innerHTML = `
        <div class="insp-header">
          <div>
            <div class="insp-title">Stage 1 · Ingest &amp; Deduplication</div>
            <div class="insp-sub">Idempotency cache + 5-step AC-04 validation</div>
          </div>
          <span class="badge ${s.status === 'passed' ? 'badge-emerald' : s.status === 'cached_duplicate' ? 'badge-violet' : 'badge-rose'}">${esc(s.status.toUpperCase())}</span>
        </div>

        <div class="insp-card">
          <div class="insp-card-title">Ingestion Telemetry</div>
          <div class="kv-grid">
            <div class="kv-item"><div class="kv-k">Order ID</div><div class="kv-v">${esc(s.order_id)}</div></div>
            <div class="kv-item"><div class="kv-k">Payload SHA256</div><div class="kv-v">${esc(s.payload_hash)}</div></div>
            <div class="kv-item"><div class="kv-k">Effective Date</div><div class="kv-v">${esc(s.effective_date)}</div></div>
            <div class="kv-item"><div class="kv-k">Dedupe Cache</div><div class="kv-v">${s.cache_hit ? 'HIT (duplicate: true)' : `MISS (${s.cache_size_before} → ${s.cache_size_after})`}</div></div>
          </div>
        </div>

        <div class="insp-card">
          <div class="insp-card-title">Validation Checks (AC-04 Priority Order)</div>
          <div class="check-list">
            ${(s.validations || []).map((v) => `
              <div class="check-row ${esc(v.status)}">
                <span class="check-icon ${v.status === 'passed' ? 'accent-emerald' : v.status === 'failed' ? 'accent-rose' : 'muted'}">
                  ${v.status === 'passed' ? '✓' : v.status === 'failed' ? '✕' : '–'}
                </span>
                <div class="check-body">
                  <div class="check-code">${esc(v.code)} · ${esc(v.label)}</div>
                  <div class="check-detail">${esc(v.detail)}</div>
                </div>
              </div>
            `).join('')}
          </div>
        </div>
      `;
      return;
    }

    if (n === 2) {
      const s = tr.stage2;
      if (s.status === 'skipped') { el.innerHTML = skippedInspector(2, 'Temporal Address Resolution'); return; }
      const renderSide = (label, d) => `
        <div class="insp-card">
          <div class="insp-card-title">${esc(label)} · ${esc(d.input_format.replace(/_/g, ' '))}</div>
          <div class="addr-diff-card">
            <div class="kv-k">Raw Input</div>
            <div class="mono">${esc([d.raw_ward, d.raw_district, d.raw_province].filter(Boolean).join(', '))}</div>
            <div class="kv-k" style="margin-top:4px;">Normalized (Unicode NFC + Prefix Strip) ${d.prefix_stripped ? '<span class="badge badge-cyan">STRIPPED</span>' : ''}</div>
            <div class="mono accent-cyan">${esc([d.norm_ward, d.norm_district, d.norm_province].filter(Boolean).join(' | '))}</div>
            ${d.mapping_key ? `<div class="kv-k" style="margin-top:4px;">Lookup Key (mapping.csv)</div><div class="mono">${esc(d.mapping_key)}</div>` : ''}
            ${d.error
              ? `<div class="accent-rose mono" style="margin-top:6px;">✕ ${esc(d.error)}</div>`
              : `
                <div class="kv-grid" style="margin-top:6px;">
                  <div class="kv-item"><div class="kv-k">Resolved Province</div><div class="kv-v">${esc(d.resolved_province)}</div></div>
                  <div class="kv-item"><div class="kv-k">Resolved Ward / Dist</div><div class="kv-v">${esc(d.resolved_ward || d.resolved_district || '—')}</div></div>
                  <div class="kv-item"><div class="kv-k">Region</div><div class="kv-v">${esc(d.region)}</div></div>
                  <div class="kv-item"><div class="kv-k">Road Depot (Old Prov)</div><div class="kv-v accent-amber">${esc(d.depot)}</div></div>
                </div>
              `}
          </div>
        </div>
      `;
      el.innerHTML = `
        <div class="insp-header">
          <div>
            <div class="insp-title">Stage 2 · Temporal Address Resolution</div>
            <div class="insp-sub">${esc(s.era_label)} · Cutoff ${esc(s.merger_date)}</div>
          </div>
          <span class="badge ${s.post_merger ? 'badge-amber' : 'badge-cyan'}">${s.post_merger ? 'POST-MERGER' : 'PRE-MERGER'}</span>
        </div>
        ${renderSide('Origin (From)', s.from)}
        ${s.to && s.to.raw_province ? renderSide('Destination (To)', s.to) : ''}
      `;
      return;
    }

    if (n === 3) {
      const s = tr.stage3;
      if (s.status === 'skipped') { el.innerHTML = skippedInspector(3, 'Lane & Policy Classifier'); return; }
      el.innerHTML = `
        <div class="insp-header">
          <div>
            <div class="insp-title">Stage 3 · Lane &amp; Policy Date-Gating</div>
            <div class="insp-sub">AC-01 Lane classification + AC-10 Distance rule gate</div>
          </div>
          <span class="badge badge-cyan">${esc(s.lane)}</span>
        </div>
        <div class="insp-card">
          <div class="insp-card-title">Lane Decision</div>
          <div class="formula-box">${esc(s.comparison_rule)}</div>
          <div class="kv-grid">
            <div class="kv-item"><div class="kv-k">Assigned Lane</div><div class="kv-v accent-cyan">${esc(s.lane)}</div></div>
            <div class="kv-item"><div class="kv-k">Base Transit Days</div><div class="kv-v">${tr.stage5?.lane_config?.transit_days ?? '—'} day(s)</div></div>
          </div>
        </div>
        <div class="insp-card">
          <div class="insp-card-title">Temporal Policy Gates</div>
          <div class="check-list">
            <div class="check-row passed">
              <span class="check-icon accent-emerald">✓</span>
              <div class="check-body"><div class="check-code">2025-06-28 · Fuel Price Board</div><div class="check-detail">Order date ${esc(tr.stage1.effective_date)}</div></div>
            </div>
            <div class="check-row ${tr.stage2.post_merger ? 'passed' : 'skipped'}">
              <span class="check-icon ${tr.stage2.post_merger ? 'accent-amber' : 'muted'}">${tr.stage2.post_merger ? '★' : '–'}</span>
              <div class="check-body"><div class="check-code">2025-07-01 · Merger Day (${tr.stage2.post_merger ? 'ACTIVE' : 'INACTIVE'})</div><div class="check-detail">${tr.stage2.post_merger ? '63→34 mapping active; LOCAL compares Ward' : '63 provinces intact; LOCAL compares District'}</div></div>
            </div>
            <div class="check-row ${s.distance_rule_active ? 'passed' : 'skipped'}">
              <span class="check-icon ${s.distance_rule_active ? 'accent-cyan' : 'muted'}">${s.distance_rule_active ? '★' : '–'}</span>
              <div class="check-body"><div class="check-code">${esc(s.roads_effective_date)} · Distance Routing (${s.distance_rule_active ? 'ACTIVE' : 'INACTIVE'})</div><div class="check-detail">${esc(s.policy_mode)}</div></div>
            </div>
          </div>
        </div>
      `;
      return;
    }

    if (n === 4) {
      const s = tr.stage4;
      if (s.status === 'skipped') { el.innerHTML = skippedInspector(4, 'Vehicle & Dijkstra Routing'); return; }
      el.innerHTML = `
        <div class="insp-header">
          <div>
            <div class="insp-title">Stage 4 · Vehicle &amp; Dijkstra Routing</div>
            <div class="insp-sub">${s.mode === 'dijkstra' ? 'Min-heap shortest path on road network' : 'Pre-September lane-based vehicle policy'}</div>
          </div>
          <button type="button" id="btnJumpMap" class="btn btn-ghost btn-xs">View on Road Map →</button>
        </div>
        <div class="insp-card">
          <div class="insp-card-title">Routing Decision</div>
          <div class="formula-box">${esc(s.vehicle_reason)}</div>
          <div class="kv-grid">
            <div class="kv-item"><div class="kv-k">Origin Depot</div><div class="kv-v">${esc(s.from_depot)}</div></div>
            <div class="kv-item"><div class="kv-k">Dest Depot</div><div class="kv-v">${esc(s.to_depot)}</div></div>
            <div class="kv-item"><div class="kv-k">Vehicle</div><div class="kv-v accent-emerald">${esc(s.vehicle || '—')}</div></div>
            <div class="kv-item"><div class="kv-k">Shortest Distance</div><div class="kv-v accent-cyan">${s.distance_km != null ? `${fmtNum(s.distance_km)} km` : (s.mode === 'dijkstra' ? 'NO ROUTE' : 'N/A')}</div></div>
            <div class="kv-item"><div class="kv-k">Motorbike Cutoff</div><div class="kv-v">≤ ${fmtNum(s.motorbike_max_km)} km</div></div>
            <div class="kv-item"><div class="kv-k">Extra Transit Days</div><div class="kv-v">+${s.extra_days}d (floor(km / ${fmtNum(s.extra_day_km)}))</div></div>
          </div>
        </div>
        ${s.indirect_beat ? `
          <div class="insp-card" style="border-color: var(--cyan-border); background: var(--cyan-bg);">
            <div class="insp-card-title accent-cyan">★ Dijkstra Beat the Direct Road</div>
            <div style="font-size:12.5px;">Direct <strong>${esc(s.from_depot)} → ${esc(s.to_depot)}</strong> is <span class="mono accent-rose">${fmtNum(s.direct_distance_km)} km</span>, while the ${s.path_hops.length}-hop path is <span class="mono accent-cyan">${fmtNum(s.distance_km)} km</span> (saves ${fmtNum(s.direct_distance_km - s.distance_km)} km).</div>
          </div>
        ` : ''}
        ${s.path_hops && s.path_hops.length > 0 ? `
          <div class="insp-card">
            <div class="insp-card-title">Shortest Path Hops (${s.path_hops.length})</div>
            <table class="hop-table">
              <thead><tr><th>Hop</th><th>From</th><th>To</th><th>Distance</th></tr></thead>
              <tbody>
                ${s.path_hops.map((h, i) => `
                  <tr><td class="mono muted">#${i + 1}</td><td>${esc(h.from)}</td><td>${esc(h.to)}</td><td class="mono accent-cyan">${fmtNum(h.km)} km</td></tr>
                `).join('')}
              </tbody>
            </table>
          </div>
        ` : ''}
      `;
      $('btnJumpMap')?.addEventListener('click', () => switchPage('network'));
      return;
    }

    if (n === 5) {
      const s = tr.stage5;
      if (s.status === 'skipped') { el.innerHTML = skippedInspector(5, 'Pricing & 3 Roundings'); return; }
      el.innerHTML = `
        <div class="insp-header">
          <div>
            <div class="insp-title">Stage 5 · Pricing &amp; Fuel Surcharge</div>
            <div class="insp-sub">Chargeable weight, tiered blocks &amp; 3 discrete roundings</div>
          </div>
          <span class="badge badge-emerald">${fmtVND(s.total)}</span>
        </div>
        <div class="insp-card">
          <div class="insp-card-title">Weight &amp; Base Fee</div>
          <div class="kv-grid">
            <div class="kv-item"><div class="kv-k">Actual Weight</div><div class="kv-v">${fmtNum(s.actual_weight_g)} g</div></div>
            <div class="kv-item"><div class="kv-k">Volumetric Weight</div><div class="kv-v ${s.volumetric_override ? 'accent-amber' : ''}">${s.has_dimensions ? `${fmtNum(s.volumetric_weight_g)} g` : 'N/A'}</div></div>
            <div class="kv-item"><div class="kv-k">Chargeable Weight</div><div class="kv-v accent-emerald">${fmtNum(s.chargeable_weight_g)} g</div></div>
            <div class="kv-item"><div class="kv-k">Base Fee</div><div class="kv-v">${fmtVND(s.base_fee)}</div></div>
          </div>
          <div class="formula-box">${esc(s.base_fee_formula)}</div>
        </div>
        <div class="insp-card">
          <div class="insp-card-title">Stepped Fuel Surcharge (${esc(s.fuel_type.toUpperCase())})</div>
          <div class="kv-grid">
            <div class="kv-item"><div class="kv-k">Fuel Price (Board ${esc(s.fuel_board_date)})</div><div class="kv-v">${fmtVND(s.fuel_price)}</div></div>
            <div class="kv-item"><div class="kv-k">Reference Price</div><div class="kv-v">${fmtVND(s.ref_price)}</div></div>
            <div class="kv-item"><div class="kv-k">Steps (/${fmtNum(s.step_size)} VND)</div><div class="kv-v">${s.steps} step(s) → ${s.applied_pct}%${s.capped ? ' (CAP)' : ''}</div></div>
            <div class="kv-item"><div class="kv-k">Surcharge</div><div class="kv-v accent-amber">${fmtVND(s.surcharge)}</div></div>
          </div>
          <div class="formula-box">${esc(s.surcharge_formula)}</div>
        </div>
        <div class="insp-card">
          <div class="insp-card-title">The 3 Discrete Roundings</div>
          ${(s.roundings || []).map((r) => `
            <div class="rounding-row">
              <div class="rounding-top">
                <span class="rounding-name">#${r.step} · ${esc(r.name)}</span>
                <span class="badge ${r.applied ? 'badge-emerald' : ''}">${r.applied ? 'APPLIED' : 'NO-OP'}</span>
              </div>
              <div class="rounding-expr">${esc(r.raw_expr)}</div>
              <div class="rounding-res">→ ${esc(r.result_value)}</div>
            </div>
          `).join('')}
        </div>
      `;
      return;
    }

    if (n === 6) {
      const s = tr.stage6;
      if (s.status === 'skipped') { el.innerHTML = skippedInspector(6, 'Hub Capacity & Dispatch'); return; }
      el.innerHTML = `
        <div class="insp-header">
          <div>
            <div class="insp-title">Stage 6 · Hub Capacity &amp; Dispatch</div>
            <div class="insp-sub">${esc(s.hub_type)} · O(1) firstAvailable frontier</div>
          </div>
          <button type="button" id="btnJumpHubs" class="btn btn-ghost btn-xs">Open Hub Monitor →</button>
        </div>
        <div class="insp-card">
          <div class="insp-card-title">Hub Allocation &amp; SLA</div>
          <div class="kv-grid">
            <div class="kv-item"><div class="kv-k">Order-Date Hub</div><div class="kv-v">${esc(s.order_hub)} (${fmtKg(s.order_date_daily_cap_g)})</div></div>
            <div class="kv-item"><div class="kv-k">Pickup Hub</div><div class="kv-v ${s.hub_shifted_across_merger ? 'accent-amber' : 'accent-emerald'}">${esc(s.final_hub)} (${fmtKg(s.final_hub_daily_cap_g)})</div></div>
            <div class="kv-item"><div class="kv-k">Pickup Date</div><div class="kv-v">${esc(s.pickup_date || 'REJECTED')}</div></div>
            <div class="kv-item"><div class="kv-k">Promised Date</div><div class="kv-v">${esc(s.promised_date || '—')} (${s.transit_days}+${s.extra_days}d)</div></div>
          </div>
          ${s.hub_shifted_across_merger ? `
            <div class="formula-box merger-callout">
              ★ Rollover crossed Merger Day (2025-07-01): Hub shifted from ${esc(s.order_hub)} (${fmtKg(s.order_date_daily_cap_g)}) → ${esc(s.final_hub)} (${fmtKg(s.final_hub_daily_cap_g)})!
            </div>
          ` : ''}
        </div>
        <div class="insp-card">
          <div class="insp-card-title">Day-by-Day Calendar Search</div>
          <div class="check-list">
            ${(s.checked_days || []).map((d) => `
              <div class="check-row ${d.selected ? 'passed' : d.fast_forwarded ? 'skipped' : 'failed'}">
                <span class="check-icon ${d.selected ? 'accent-emerald' : d.fast_forwarded ? 'accent-cyan' : 'accent-amber'}">
                  ${d.selected ? '✓' : d.fast_forwarded ? '⏩' : '↷'}
                </span>
                <div class="check-body">
                  <div class="check-code">${esc(d.date)} · ${esc(d.hub)} (Cap ${fmtKg(d.daily_cap_g)})</div>
                  <div class="check-detail">${esc(d.note)}</div>
                  ${!d.fast_forwarded ? `<div class="check-detail mono">Remaining: ${fmtKg(d.remaining_before_g)} → ${fmtKg(d.remaining_after_g)}</div>` : ''}
                </div>
              </div>
            `).join('')}
          </div>
        </div>
      `;
      $('btnJumpHubs')?.addEventListener('click', () => switchPage('network'));
    }
  }

  function skippedInspector(num, title) {
    return `
      <div class="insp-header">
        <div><div class="insp-title">Stage ${num} · ${esc(title)}</div><div class="insp-sub">Did not execute for this order</div></div>
        <span class="badge">SKIPPED</span>
      </div>
      <div class="empty-hint">Pipeline terminated before Stage ${num}.</div>
    `;
  }

  // --- Page 2: What-If Lab Side-by-Side Comparison ---
  function renderWhatIfView() {
    const compareCard = $('whatIfCompareCard');
    const impactCard = $('whatIfStageImpact');
    if (!state.currentResult) return;

    const base = state.currentResult;
    const bq = base.quote;
    const btr = base.trace;

    const ov = state.whatIfResult;
    const hasOv = Boolean(ov && ov.trace?.active_overrides?.length);
    const wq = hasOv ? ov.quote : bq;
    const wtr = hasOv ? ov.trace : btr;

    const fmtStatus = (q) => q.status === 'rejected' ? `REJECTED (${q.reason})` : (q.duplicate ? 'DUPLICATE' : 'QUOTED');
    const rows = [
      { label: 'Status', a: fmtStatus(bq), b: fmtStatus(wq), changed: fmtStatus(bq) !== fmtStatus(wq) },
      { label: 'Effective Date', a: btr.stage1.effective_date, b: wtr.stage1.effective_date, changed: btr.stage1.effective_date !== wtr.stage1.effective_date },
      { label: 'Lane', a: bq.lane || '—', b: wq.lane || '—', changed: bq.lane !== wq.lane },
      { label: 'Vehicle', a: btr.stage4?.vehicle || '—', b: wtr.stage4?.vehicle || '—', changed: btr.stage4?.vehicle !== wtr.stage4?.vehicle },
      { label: 'Road Distance', a: bq.distance_km != null ? `${fmtNum(bq.distance_km)} km` : '—', b: wq.distance_km != null ? `${fmtNum(wq.distance_km)} km` : '—', changed: bq.distance_km !== wq.distance_km },
      { label: 'Base Fee', a: fmtVND(bq.base), b: fmtVND(wq.base), changed: bq.base !== wq.base },
      { label: 'Fuel Surcharge', a: fmtVND(bq.surcharge), b: fmtVND(wq.surcharge), changed: bq.surcharge !== wq.surcharge },
      { label: 'Pickup → Promised', a: bq.pickup_date ? `${bq.pickup_date} → ${bq.promised_date}` : '—', b: wq.pickup_date ? `${wq.pickup_date} → ${wq.promised_date}` : '—', changed: bq.pickup_date !== wq.pickup_date || bq.promised_date !== wq.promised_date },
    ];

    let totalDeltaHtml = '';
    if (hasOv && bq.total != null && wq.total != null && bq.total !== wq.total) {
      const d = wq.total - bq.total;
      totalDeltaHtml = `<span class="delta-pill ${d > 0 ? 'up' : 'down'}">${d > 0 ? '+' : ''}${fmtNum(d)} VND</span>`;
    } else if (hasOv && bq.status !== wq.status) {
      totalDeltaHtml = `<span class="delta-pill changed">STATUS CHANGED</span>`;
    }

    compareCard.innerHTML = `
      <div class="compare-banner">
        <div>
          <div class="insp-title">Baseline vs. What-If · <span class="mono">${esc(bq.order_id)}</span></div>
          <div class="insp-sub">${hasOv ? `Active rules: ${esc(wtr.active_overrides.join(' · '))}` : 'Toggle any rule on the left to preview live impact.'}</div>
        </div>
        ${hasOv ? `<span class="badge badge-amber">${wtr.active_overrides.length} RULE${wtr.active_overrides.length > 1 ? 'S' : ''} ACTIVE</span>` : `<span class="badge">BASELINE ONLY</span>`}
      </div>

      <table class="compare-table">
        <thead>
          <tr>
            <th>Attribute</th>
            <th>Baseline Engine</th>
            <th>With Rule Changes</th>
            <th>Delta</th>
          </tr>
        </thead>
        <tbody>
          ${rows.map((r) => `
            <tr class="${hasOv && r.changed ? 'row-changed' : ''}">
              <td class="muted">${esc(r.label)}</td>
              <td class="mono">${esc(r.a)}</td>
              <td class="mono ${hasOv && r.changed ? 'accent-amber' : ''}">${hasOv ? esc(r.b) : '<span class="muted">—</span>'}</td>
              <td>${hasOv && r.changed ? '<span class="delta-pill changed">CHANGED</span>' : '<span class="muted">—</span>'}</td>
            </tr>
          `).join('')}
          <tr class="row-total ${hasOv && bq.total !== wq.total ? 'row-changed' : ''}">
            <td>Total Quote</td>
            <td class="mono">${fmtVND(bq.total)}</td>
            <td class="mono ${hasOv && bq.total !== wq.total ? 'accent-amber' : ''}">${hasOv ? (wq.total != null ? fmtVND(wq.total) : esc(wq.reason)) : '<span class="muted">—</span>'}</td>
            <td>${totalDeltaHtml || '<span class="muted">—</span>'}</td>
          </tr>
        </tbody>
      </table>
    `;

    // Stage Impact Summary
    if (!hasOv) {
      impactCard.innerHTML = `
        <div class="insp-title" style="margin-bottom:4px;">Suggested Live Rule Demos</div>
        <div class="insp-sub" style="margin-bottom:10px;">Great 10-second experiments during the evaluator Q&amp;A:</div>
        <ul class="arch-list">
          <li><strong>Merger Day Price Drop:</strong> Load <code>order-0001</code>, click <code>07-01 Merger</code> → watches total drop from <code>36,000</code> to <code>26,000 VND</code>.</li>
          <li><strong>Vehicle Threshold Flip:</strong> Load <code>order-0019</code> (70 km Truck), slide <strong>Motorbike Max Distance</strong> to <code>80 km</code> → flips to Motorbike (petrol).</li>
          <li><strong>Fuel Cap Demonstration:</strong> Slide <strong>Diesel Price</strong> to <code>24,000 VND</code> → hits the <code>15%</code> surcharge cap automatically.</li>
          <li><strong>Hub Outage Simulation:</strong> Select <code>Đông Nam Bộ</code> under <strong>Simulate Hub Outage</strong> → instant <code>TOO_HEAVY</code> rejection.</li>
        </ul>
      `;
      return;
    }

    const impacts = [];
    if (btr.stage1.status !== wtr.stage1.status || btr.stage1.effective_date !== wtr.stage1.effective_date) {
      impacts.push({ stage: 1, title: 'Ingest & Validation', text: `Date ${btr.stage1.effective_date} → ${wtr.stage1.effective_date} (${wtr.stage1.status})` });
    }
    if (btr.stage2.post_merger !== wtr.stage2.post_merger || btr.stage2.status !== wtr.stage2.status) {
      impacts.push({ stage: 2, title: 'Address Resolution', text: `${btr.stage2.era_label || '—'} → ${wtr.stage2.era_label || wtr.stage2.rejection_reason}` });
    }
    if (btr.stage3.lane !== wtr.stage3.lane || btr.stage3.distance_rule_active !== wtr.stage3.distance_rule_active) {
      impacts.push({ stage: 3, title: 'Lane & Policy Gate', text: `Lane ${btr.stage3.lane || '—'} → ${wtr.stage3.lane || '—'} · Distance rule ${wtr.stage3.distance_rule_active ? 'ON' : 'OFF'}` });
    }
    if (btr.stage4.vehicle !== wtr.stage4.vehicle || btr.stage4.extra_days !== wtr.stage4.extra_days || btr.stage4.status !== wtr.stage4.status) {
      impacts.push({ stage: 4, title: 'Vehicle & Routing', text: `${btr.stage4.vehicle || '—'} → ${wtr.stage4.vehicle || wtr.stage4.rejection_reason} (+${wtr.stage4.extra_days} extra days)` });
    }
    if (btr.stage5.total !== wtr.stage5.total || btr.stage5.surcharge !== wtr.stage5.surcharge) {
      impacts.push({ stage: 5, title: 'Pricing & Fuel', text: `${wtr.stage5.fuel_type || 'fuel'} @ ${fmtVND(wtr.stage5.fuel_price)} (${wtr.stage5.applied_pct}%) → Total ${fmtVND(wtr.stage5.total)}` });
    }
    if (btr.stage6.status !== wtr.stage6.status || btr.stage6.pickup_date !== wtr.stage6.pickup_date || btr.stage6.promised_date !== wtr.stage6.promised_date) {
      impacts.push({ stage: 6, title: 'Hub Dispatch', text: wtr.stage6.status === 'failed' ? `Rejected (${wtr.stage6.rejection_reason}) at ${wtr.stage6.order_hub}` : `${wtr.stage6.final_hub}: ${wtr.stage6.pickup_date} → ${wtr.stage6.promised_date}` });
    }

    impactCard.innerHTML = `
      <div class="insp-title" style="margin-bottom:8px;">Affected Pipeline Stages (${impacts.length})</div>
      ${impacts.length === 0
        ? '<div class="empty-hint">Active overrides did not alter any stage output for this specific order.</div>'
        : `<div class="check-list">
            ${impacts.map((im) => `
              <div class="check-row passed" style="border-left-color: var(--amber);">
                <span class="check-icon accent-amber">S${im.stage}</span>
                <div class="check-body">
                  <div class="check-code">${esc(im.title)}</div>
                  <div class="check-detail">${esc(im.text)}</div>
                </div>
              </div>
            `).join('')}
          </div>`}
    `;
  }

  // --- Page 3: Geographically Accurate Vietnam SVG Map + Southeast Metro Inset ---
  const VN_MAINLAND_COORDS = [
    // Northern China Border (West -> East)
    [102.14, 22.40], [102.52, 22.72], [103.32, 22.78], [104.05, 22.52],
    [104.58, 22.90], [105.32, 23.38], [105.78, 23.02], [106.55, 22.92],
    [106.78, 22.42], [107.12, 21.85], [107.88, 21.56],
    // East Coastline (North -> South along Bien Dong)
    [107.62, 21.18], [107.05, 20.95], [106.76, 20.76], [106.55, 20.22],
    [105.95, 19.95], [105.84, 19.45], [105.68, 18.85], [106.35, 18.12],
    [106.66, 17.50], [107.25, 16.90], [107.72, 16.46], [108.26, 16.12],
    [108.45, 15.72], [108.85, 15.25], [109.14, 14.55], [109.25, 13.78],
    [109.45, 12.88], [109.26, 12.22], [109.20, 11.65], [108.78, 11.18],
    [107.88, 10.68], [107.12, 10.36], [106.82, 10.42], [106.72, 10.02],
    [106.42, 9.60], [105.78, 9.20], [105.16, 8.75], [104.82, 8.56],
    // Southwest Coast & Cambodia / Laos Western Border (South -> North)
    [104.78, 9.15], [105.05, 9.88], [104.48, 10.38], [104.95, 10.68],
    [105.45, 10.95], [106.08, 11.02], [105.90, 11.45], [106.52, 11.82],
    [107.45, 12.18], [107.60, 13.45], [107.55, 14.55], [107.30, 15.60],
    [106.62, 16.58], [105.78, 17.55], [105.28, 18.45], [104.12, 19.35],
    [104.62, 20.38], [103.52, 20.92], [102.90, 21.38],
  ];

  const PHU_QUOC_COORDS = [
    [103.85, 10.44], [104.04, 10.42], [104.06, 10.18],
    [104.01, 10.02], [103.93, 10.03], [103.90, 10.22], [103.85, 10.36],
  ];

  function projectVN(lon, lat) {
    return [115.0 + (lon - 102.0) * 39.5, 24.0 + (23.6 - lat) * 41.0];
  }

  function coordsToSvgPath(coords) {
    return coords
      .map(([lon, lat], i) => {
        const [x, y] = projectVN(lon, lat);
        return `${i === 0 ? 'M' : 'L'} ${x.toFixed(1)} ${y.toFixed(1)}`;
      })
      .join(' ') + ' Z';
  }

  function renderRoadMap() {
    if (!state.graph) return;
    const svg = $('roadMapSvg');
    const hdr = $('mapHeader');
    const g = state.graph;

    const s4 = state.currentResult?.trace?.stage4;
    const isDijkstra = s4 && s4.mode === 'dijkstra';
    const isNoRoute = isDijkstra && s4.status === 'failed';

    if (isDijkstra && s4.status === 'passed') {
      hdr.innerHTML = `<strong class="accent-cyan">${esc(s4.from_depot)} → ${esc(s4.to_depot)}</strong> · ${fmtNum(s4.distance_km)} km (${(s4.path_hops || []).length} hop${(s4.path_hops || []).length === 1 ? '' : 's'}, ${esc(s4.vehicle)})`;
    } else if (isNoRoute) {
      hdr.innerHTML = `<strong class="accent-rose">${esc(s4.from_depot)} ✕ ${esc(s4.to_depot)}</strong> · NO_ROUTE (island disconnected)`;
    } else {
      hdr.innerHTML = `Effective ${esc(g.effective_from)} · Motorbike ≤ ${g.motorbike_max_km} km · +1 day / ${g.extra_day_km} km`;
    }

    const nodeByNorm = {};
    g.nodes.forEach((n) => {
      const [px, py] = (n.lat && n.lon) ? projectVN(n.lon, n.lat) : [n.x, n.y];
      const enriched = { ...n, px, py };
      nodeByNorm[normKey(n.name)] = enriched;
      nodeByNorm[n.id] = enriched;
    });

    const activeEdgeKeys = new Set();
    const activeNodeKeys = new Set();
    if (isDijkstra && s4.path_hops) {
      s4.path_hops.forEach((h) => {
        const a = normKey(h.from), b = normKey(h.to);
        activeEdgeKeys.add(a < b ? `${a}|${b}` : `${b}|${a}`);
        activeNodeKeys.add(a); activeNodeKeys.add(b);
      });
    }
    if (isDijkstra && s4.from_depot) activeNodeKeys.add(normKey(s4.from_depot));
    if (isDijkstra && s4.to_depot) activeNodeKeys.add(normKey(s4.to_depot));

    let beatenDirectKey = '';
    if (isDijkstra && s4.indirect_beat) {
      const a = normKey(s4.from_depot), b = normKey(s4.to_depot);
      beatenDirectKey = a < b ? `${a}|${b}` : `${b}|${a}`;
    }

    const seClusterSet = new Set(['bình phước', 'bình dương', 'đồng nai', 'hồ chí minh']);
    const isSoutheastActive = isDijkstra && s4.status === 'passed' &&
      (s4.path_hops || []).some((h) => seClusterSet.has(normKey(h.from)) && seClusterSet.has(normKey(h.to)));

    const light = isLightTheme();
    const mc = light ? {
      grid: 'rgba(148, 163, 184, 0.25)',
      gridText: '#94a3b8',
      seaText: 'rgba(100, 116, 139, 0.42)',
      landFill: 'rgba(203, 213, 225, 0.55)',
      landStroke: '#64748b',
      islandFill: 'rgba(148, 163, 184, 0.55)',
      archStroke: 'rgba(100, 116, 139, 0.45)',
      archText: '#64748b',
      insetBg: 'rgba(255, 255, 255, 0.94)',
      insetBorder: '#cbd5e1',
      insetBorderActive: '#0891b2',
      insetHeaderBg: 'rgba(241, 245, 249, 0.95)',
      insetTitle: '#334155',
      zoomBoxStroke: '#0891b2',
      edgeIdle: '#94a3b8', edgeActive: '#0891b2', edgeGlow: 'rgba(8,145,178,0.22)', edgeBeaten: '#e11d48',
      pillBgActive: '#ecfeff', pillBgBeaten: '#fff1f2', pillBgIdle: '#ffffff',
      pillStrokeActive: '#0891b2', pillStrokeBeaten: '#e11d48', pillStrokeIdle: '#cbd5e1',
      pillTextActive: '#0e7490', pillTextBeaten: '#be123c', pillTextIdle: '#475569',
      nodeFillConn: '#ffffff', nodeFillIso: '#fff1f2', nodeStrokeConn: '#475569', nodeStrokeIso: '#e11d48',
      nodeOriginStroke: '#047857', nodeDestStroke: '#0e7490', nodeHopStroke: '#b45309',
      labelActive: '#0f172a', labelIdle: '#1e293b', mergerText: '#b45309',
    } : {
      grid: 'rgba(51, 65, 85, 0.35)',
      gridText: '#475569',
      seaText: 'rgba(100, 116, 139, 0.32)',
      landFill: 'rgba(30, 41, 59, 0.72)',
      landStroke: '#3b4f73',
      islandFill: 'rgba(51, 65, 85, 0.85)',
      archStroke: 'rgba(71, 85, 105, 0.55)',
      archText: '#64748b',
      insetBg: 'rgba(10, 16, 30, 0.92)',
      insetBorder: '#263554',
      insetBorderActive: '#22d3ee',
      insetHeaderBg: 'rgba(17, 26, 46, 0.95)',
      insetTitle: '#94a3b8',
      zoomBoxStroke: '#22d3ee',
      edgeIdle: '#475569', edgeActive: '#22d3ee', edgeGlow: 'rgba(6,182,212,0.34)', edgeBeaten: '#f43f5e',
      pillBgActive: '#083344', pillBgBeaten: '#4c0519', pillBgIdle: '#0f172a',
      pillStrokeActive: '#22d3ee', pillStrokeBeaten: '#f43f5e', pillStrokeIdle: '#334155',
      pillTextActive: '#67e8f9', pillTextBeaten: '#fda4af', pillTextIdle: '#94a3b8',
      nodeFillConn: '#1e293b', nodeFillIso: '#111827', nodeStrokeConn: '#94a3b8', nodeStrokeIso: '#f43f5e',
      nodeOriginStroke: '#a7f3d0', nodeDestStroke: '#cffafe', nodeHopStroke: '#fef3c7',
      labelActive: '#f8fafc', labelIdle: '#cbd5e1', mergerText: '#f59e0b',
    };

    const mainlandD = coordsToSvgPath(VN_MAINLAND_COORDS);
    const phuQuocD = coordsToSvgPath(PHU_QUOC_COORDS);
    const [cdX, cdY] = projectVN(106.61, 8.69);

    // Subtle Lat/Lon Graticule
    const graticuleLines = [];
    [104, 106, 108].forEach((lon) => {
      const [gx] = projectVN(lon, 23.6);
      graticuleLines.push(`<line x1="${gx.toFixed(1)}" y1="12" x2="${gx.toFixed(1)}" y2="668" stroke="${mc.grid}" stroke-dasharray="3 6"/>`);
      graticuleLines.push(`<text x="${(gx + 3).toFixed(1)}" y="672" fill="${mc.gridText}" font-size="8.5" font-family="JetBrains Mono">${lon}°E</text>`);
    });
    [10, 16, 21].forEach((lat) => {
      const [, gy] = projectVN(102.0, lat);
      graticuleLines.push(`<line x1="10" y1="${gy.toFixed(1)}" x2="510" y2="${gy.toFixed(1)}" stroke="${mc.grid}" stroke-dasharray="3 6"/>`);
      graticuleLines.push(`<text x="488" y="${(gy - 3).toFixed(1)}" fill="${mc.gridText}" font-size="8.5" font-family="JetBrains Mono">${lat}°N</text>`);
    });

    const parts = [`
      <defs>
        <filter id="glowCyan" x="-40%" y="-40%" width="180%" height="180%">
          <feGaussianBlur stdDeviation="3.2" result="blur"/>
          <feMerge><feMergeNode in="blur"/><feMergeNode in="SourceGraphic"/></feMerge>
        </filter>
        <filter id="landShadow" x="-10%" y="-10%" width="120%" height="120%">
          <feDropShadow dx="0" dy="2" stdDeviation="3" flood-color="#000" flood-opacity="${light ? '0.08' : '0.35'}"/>
        </filter>
      </defs>

      <!-- Lat/Lon Graticule -->
      ${graticuleLines.join('')}

      <!-- Compass Rose (Top-Right) -->
      <g transform="translate(482, 40)">
        <circle cx="0" cy="0" r="14" fill="none" stroke="${mc.grid}" stroke-width="1"/>
        <polygon points="0,-10 3.2,2 0,0 -3.2,2" fill="${mc.edgeActive}"/>
        <polygon points="0,10 2.5,2 0,0 -2.5,2" fill="${mc.gridText}" opacity="0.5"/>
        <text x="0" y="-17" text-anchor="middle" fill="${mc.gridText}" font-size="8.5" font-weight="700" font-family="JetBrains Mono">N</text>
      </g>

      <!-- East Sea Watermark -->
      <text x="448" y="218" text-anchor="middle" fill="${mc.seaText}" font-size="11" font-weight="700" letter-spacing="2.5" font-family="Inter, sans-serif">BIỂN ĐÔNG</text>

      <!-- Vietnam Mainland & Islands -->
      <path d="${mainlandD}" fill="${mc.landFill}" stroke="${mc.landStroke}" stroke-width="1.4" stroke-linejoin="round" filter="url(#landShadow)"/>
      <path d="${phuQuocD}" fill="${mc.islandFill}" stroke="${mc.landStroke}" stroke-width="1.2" stroke-linejoin="round"/>
      <circle cx="${cdX.toFixed(1)}" cy="${cdY.toFixed(1)}" r="2.2" fill="${mc.islandFill}" stroke="${mc.landStroke}" stroke-width="0.8"/>

      <!-- Quần đảo Hoàng Sa (Paracel Islands) -->
      <g transform="translate(454, 314)">
        <rect x="-42" y="-22" width="84" height="44" rx="6" fill="none" stroke="${mc.archStroke}" stroke-dasharray="3 3" stroke-width="0.9"/>
        <circle cx="-12" cy="-5" r="1.8" fill="${mc.archText}"/>
        <circle cx="4" cy="-9" r="1.5" fill="${mc.archText}"/>
        <circle cx="14" cy="-2" r="1.6" fill="${mc.archText}"/>
        <circle cx="-2" cy="3" r="1.4" fill="${mc.archText}"/>
        <circle cx="10" cy="5" r="1.2" fill="${mc.archText}"/>
        <text x="0" y="17" text-anchor="middle" fill="${mc.archText}" font-size="7.8" font-weight="600" font-family="Inter, sans-serif">QĐ. Hoàng Sa</text>
      </g>

      <!-- Quần đảo Trường Sa (Spratly Islands) -->
      <g transform="translate(454, 558)">
        <rect x="-42" y="-24" width="84" height="48" rx="6" fill="none" stroke="${mc.archStroke}" stroke-dasharray="3 3" stroke-width="0.9"/>
        <circle cx="-15" cy="-7" r="1.6" fill="${mc.archText}"/>
        <circle cx="-2" cy="-11" r="1.4" fill="${mc.archText}"/>
        <circle cx="12" cy="-6" r="1.7" fill="${mc.archText}"/>
        <circle cx="-8" cy="2" r="1.3" fill="${mc.archText}"/>
        <circle cx="5" cy="4" r="1.6" fill="${mc.archText}"/>
        <circle cx="17" cy="3" r="1.3" fill="${mc.archText}"/>
        <text x="0" y="19" text-anchor="middle" fill="${mc.archText}" font-size="7.8" font-weight="600" font-family="Inter, sans-serif">QĐ. Trường Sa</text>
      </g>
    `];

    // Helper to draw a road edge
    const drawEdge = (x1, y1, x2, y2, km, key, opts = {}) => {
      const isActive = activeEdgeKeys.has(key);
      const isBeaten = key === beatenDirectKey;
      let pathD = `M ${x1.toFixed(1)} ${y1.toFixed(1)} L ${x2.toFixed(1)} ${y2.toFixed(1)}`;
      let labelX = opts.lx ?? (x1 + x2) / 2;
      let labelY = opts.ly ?? (y1 + y2) / 2;

      if (opts.curveX !== undefined && opts.curveY !== undefined) {
        pathD = `M ${x1.toFixed(1)} ${y1.toFixed(1)} Q ${opts.curveX.toFixed(1)} ${opts.curveY.toFixed(1)} ${x2.toFixed(1)} ${y2.toFixed(1)}`;
        // Approximate point on quadratic bezier at t=0.5
        labelX = opts.lx ?? (0.25 * x1 + 0.5 * opts.curveX + 0.25 * x2);
        labelY = opts.ly ?? (0.25 * y1 + 0.5 * opts.curveY + 0.25 * y2);
      }

      if (isActive) {
        parts.push(`<path d="${pathD}" fill="none" stroke="${mc.edgeGlow}" stroke-width="${opts.thin ? 5 : 8}" stroke-linecap="round"/>`);
        parts.push(`<path d="${pathD}" fill="none" stroke="${mc.edgeActive}" stroke-width="${opts.thin ? 2.2 : 3}" stroke-linecap="round" class="map-edge-active" ${light ? '' : 'filter="url(#glowCyan)"'}/>`);
      } else if (isBeaten) {
        parts.push(`<path d="${pathD}" fill="none" stroke="${mc.edgeBeaten}" stroke-width="${opts.thin ? 1.5 : 2}" stroke-dasharray="5 4" opacity="0.9"/>`);
      } else {
        parts.push(`<path d="${pathD}" fill="none" stroke="${mc.edgeIdle}" stroke-width="${opts.thin ? 1.3 : 1.8}" opacity="0.85"/>`);
      }

      if (!opts.hidePill) {
        const pillBg = isActive ? mc.pillBgActive : isBeaten ? mc.pillBgBeaten : mc.pillBgIdle;
        const pillStroke = isActive ? mc.pillStrokeActive : isBeaten ? mc.pillStrokeBeaten : mc.pillStrokeIdle;
        const pillText = isActive ? mc.pillTextActive : isBeaten ? mc.pillTextBeaten : mc.pillTextIdle;
        const txt = isBeaten ? `${km}km (direct)` : `${km}km`;
        const w = txt.length * 6.0 + 11;
        parts.push(`
          <g transform="translate(${labelX.toFixed(1)}, ${labelY.toFixed(1)})">
            <rect x="${(-w / 2).toFixed(1)}" y="-8.5" width="${w.toFixed(1)}" height="17" rx="8.5" fill="${pillBg}" stroke="${pillStroke}" stroke-width="1"/>
            <text x="0" y="3.2" text-anchor="middle" fill="${pillText}" font-size="9" font-weight="600" font-family="JetBrains Mono">${txt}</text>
          </g>
        `);
      }
    };

    const isFullNetwork = g.nodes.length > 15;
    const majorHubLabels = new Set([
      'hà nội', 'hải phòng', 'lào cai', 'nghệ an', 'huế',
      'đà nẵng', 'khánh hòa', 'đắk lắk', 'hồ chí minh', 'cần thơ', 'cà mau',
    ]);

    // Draw National-Scale Road Edges
    if (isFullNetwork) {
      // Pass 1: thin background highway network (no pills to avoid overlap)
      g.edges.forEach((e) => {
        const a = nodeByNorm[normKey(e.from)], b = nodeByNorm[normKey(e.to)];
        if (!a || !b) return;
        const na = normKey(e.from), nb = normKey(e.to);
        const key = na < nb ? `${na}|${nb}` : `${nb}|${na}`;
        if (activeEdgeKeys.has(key) || key === beatenDirectKey) return;
        drawEdge(a.px, a.py, b.px, b.py, e.km, key, { thin: true, hidePill: true });
      });
      // Pass 2: active route hops & beaten direct edges drawn on top with distance pills
      g.edges.forEach((e) => {
        const a = nodeByNorm[normKey(e.from)], b = nodeByNorm[normKey(e.to)];
        if (!a || !b) return;
        const na = normKey(e.from), nb = normKey(e.to);
        const key = na < nb ? `${na}|${nb}` : `${nb}|${na}`;
        if (!activeEdgeKeys.has(key) && key !== beatenDirectKey) return;
        drawEdge(a.px, a.py, b.px, b.py, e.km, key, {
          thin: true,
          hidePill: activeEdgeKeys.size > 8,
        });
      });
    } else {
      g.edges.forEach((e) => {
        const a = nodeByNorm[normKey(e.from)], b = nodeByNorm[normKey(e.to)];
        if (!a || !b) return;
        const na = normKey(e.from), nb = normKey(e.to);
        const key = na < nb ? `${na}|${nb}` : `${nb}|${na}`;
        const bothSE = seClusterSet.has(na) && seClusterSet.has(nb);

        if (e.km > 1000) {
          // Hà Nội -> Hồ Chí Minh curved gracefully along National Highway 1A coastal corridor
          drawEdge(a.px, a.py, b.px, b.py, e.km, key, {
            curveX: 392, curveY: 360, lx: 382, ly: 432,
          });
        } else if (bothSE) {
          // Draw crisp thin lines on national map (detailed pills live inside Southeast Metro Zoom Inset)
          drawEdge(a.px, a.py, b.px, b.py, e.km, key, { thin: true, hidePill: true });
        } else {
          // Central corridor (Đà Nẵng <-> Quảng Nam 70km)
          drawEdge(a.px, a.py, b.px, b.py, e.km, key, {
            lx: (a.px + b.px) / 2 - 30,
            ly: (a.py + b.py) / 2 + 2,
          });
        }
      });
    }

    // If NO_ROUTE, draw dashed red connector from Phú Quốc Island -> destination
    if (isNoRoute) {
      const a = nodeByNorm[normKey(s4.from_depot)], b = nodeByNorm[normKey(s4.to_depot)];
      if (a && b) {
        parts.push(`<line x1="${a.px.toFixed(1)}" y1="${a.py.toFixed(1)}" x2="${b.px.toFixed(1)}" y2="${b.py.toFixed(1)}" stroke="${mc.edgeBeaten}" stroke-width="2" stroke-dasharray="4 5"/>`);
        const mx = (a.px + b.px) / 2, my = (a.py + b.py) / 2 + 16;
        parts.push(`
          <g transform="translate(${mx.toFixed(1)}, ${my.toFixed(1)})">
            <rect x="-38" y="-9.5" width="76" height="19" rx="9.5" fill="${mc.pillBgBeaten}" stroke="${mc.edgeBeaten}"/>
            <text x="0" y="3.5" text-anchor="middle" fill="${mc.pillTextBeaten}" font-size="9.5" font-weight="700" font-family="JetBrains Mono">NO ROUTE</text>
          </g>
        `);
      }
    }

    // Zoom Highlight Frame around Southeast Cluster on National Map + Dashed Leader Lines to Inset
    const zoomBox = { x: 286, y: 506, w: 40, h: 56 };
    const insetBox = { x: 14, y: 274, w: 210, h: 226 };
    const insetStroke = isSoutheastActive ? mc.insetBorderActive : mc.insetBorder;

    parts.push(`
      <rect x="${zoomBox.x}" y="${zoomBox.y}" width="${zoomBox.w}" height="${zoomBox.h}" rx="5"
        fill="${isSoutheastActive ? 'rgba(6,182,212,0.10)' : 'none'}" stroke="${mc.zoomBoxStroke}" stroke-width="${isSoutheastActive ? 1.5 : 1}" stroke-dasharray="3 3"/>
      <line x1="${insetBox.x + insetBox.w}" y1="${insetBox.y + insetBox.h - 24}" x2="${zoomBox.x}" y2="${zoomBox.y + 4}"
        stroke="${mc.zoomBoxStroke}" stroke-width="1" stroke-dasharray="3 4" opacity="0.65"/>
      <line x1="${insetBox.x + insetBox.w}" y1="${insetBox.y + insetBox.h}" x2="${zoomBox.x}" y2="${zoomBox.y + zoomBox.h}"
        stroke="${mc.zoomBoxStroke}" stroke-width="1" stroke-dasharray="3 4" opacity="0.65"/>
    `);

    // Helper to style & draw a hub pin
    const drawNode = (n, x, y, opts = {}) => {
      const nk = normKey(n.name);
      const isOrigin = isDijkstra && s4.from_depot && normKey(s4.from_depot) === nk;
      const isDest = isDijkstra && s4.to_depot && normKey(s4.to_depot) === nk;
      const isOnPath = activeNodeKeys.has(nk);

      let fill = n.connected ? mc.nodeFillConn : mc.nodeFillIso;
      let stroke = n.connected ? mc.nodeStrokeConn : mc.nodeStrokeIso;
      let r = opts.compact ? 3.5 : (opts.small ? 4.8 : 7.5);
      if (isOrigin) { fill = '#10b981'; stroke = mc.nodeOriginStroke; r = opts.compact ? 6.4 : (opts.small ? 6.2 : 9.2); }
      else if (isDest) { fill = isNoRoute ? mc.edgeBeaten : '#06b6d4'; stroke = mc.nodeDestStroke; r = opts.compact ? 6.4 : (opts.small ? 6.2 : 9.2); }
      else if (isOnPath) { fill = '#f59e0b'; stroke = mc.nodeHopStroke; r = opts.compact ? 5.0 : (opts.small ? 5.6 : 8.5); }

      parts.push(`
        <g class="map-node" data-node-id="${esc(n.id)}" style="cursor:pointer;">
          ${(isOrigin || isDest || isOnPath) ? `<circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="${(r + 5).toFixed(1)}" fill="${fill}" opacity="0.22"/>` : ''}
          <circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="${r.toFixed(1)}" fill="${fill}" stroke="${stroke}" stroke-width="${n.connected ? 2 : 1.7}" ${!n.connected ? 'stroke-dasharray="2.5 2"' : ''}/>
          ${opts.hideLabel ? '' : `
            <text x="${opts.lx.toFixed(1)}" y="${opts.ly.toFixed(1)}" text-anchor="${opts.anchor || 'middle'}" fill="${isOnPath ? mc.labelActive : mc.labelIdle}" font-size="${opts.fontSize || 10.5}" font-weight="${isOnPath ? '700' : '600'}" font-family="Inter, sans-serif">${esc(opts.labelText || n.name)}</text>
            ${(!opts.hideMerger && n.merged_into) ? `<text x="${opts.lx.toFixed(1)}" y="${(opts.ly + 10.5).toFixed(1)}" text-anchor="${opts.anchor || 'middle'}" fill="${mc.mergerText}" font-size="8" font-family="JetBrains Mono">→ ${esc(n.merged_into)}</text>` : ''}
          `}
        </g>
      `);
    };

    // Draw National-Scale Hub Pins
    g.nodes.forEach((n) => {
      const node = nodeByNorm[n.id];
      const nk = normKey(n.name);
      if (seClusterSet.has(nk)) {
        // Compact pin inside zoom box; full labels live inside Southeast Metro Zoom Inset
        const isHcm = nk === 'hồ chí minh';
        drawNode(node, node.px, node.py, {
          small: !isFullNetwork,
          compact: isFullNetwork,
          hideLabel: !isHcm,
          hideMerger: true,
          lx: node.px + 28,
          ly: node.py + 14,
          anchor: 'start',
          labelText: 'TP.HCM',
          fontSize: 9.5,
        });
        return;
      }

      if (isFullNetwork) {
        const isOriginOrDest = isDijkstra && (
          (s4.from_depot && normKey(s4.from_depot) === nk) ||
          (s4.to_depot && normKey(s4.to_depot) === nk)
        );
        const showLabel = majorHubLabels.has(nk) || isOriginOrDest;
        let lx = node.px + 8, ly = node.py + 3, anchor = 'start', labelText = node.name;
        if (nk === 'hà nội' || nk === 'lào cai' || nk === 'cần thơ' || nk === 'cà mau' || nk === 'đắk lắk') {
          lx = node.px - 8;
          anchor = 'end';
        }
        drawNode(node, node.px, node.py, {
          compact: true,
          hideLabel: !showLabel,
          hideMerger: true,
          lx,
          ly,
          anchor,
          labelText,
          fontSize: 8.8,
        });
        return;
      }

      let lx = node.px, ly = node.py - 12, anchor = 'middle', labelText = node.name;
      if (nk === 'hà nội') { lx = node.px - 12; ly = node.py + 4; anchor = 'end'; }
      else if (nk === 'bắc ninh') { lx = node.px + 4; ly = node.py - 13; anchor = 'start'; }
      else if (nk === 'hải phòng') { lx = node.px + 12; ly = node.py + 4; anchor = 'start'; }
      else if (nk === 'đà nẵng') { lx = node.px + 12; ly = node.py - 2; anchor = 'start'; }
      else if (nk === 'quảng nam') { lx = node.px + 12; ly = node.py + 7; anchor = 'start'; }
      else if (nk === 'an giang') { lx = node.px - 6; ly = node.py + 21; anchor = 'middle'; labelText = 'Phú Quốc (An Giang)'; }

      drawNode(node, node.px, node.py, { lx, ly, anchor, labelText });
    });

    // --- Southeast Metro Zoom Inset (x: 14..224, y: 274..500) ---
    parts.push(`
      <g>
        <rect x="${insetBox.x}" y="${insetBox.y}" width="${insetBox.w}" height="${insetBox.h}" rx="10"
          fill="${mc.insetBg}" stroke="${insetStroke}" stroke-width="${isSoutheastActive ? 1.8 : 1.1}"/>
        <path d="M ${insetBox.x} ${insetBox.y + 10} Q ${insetBox.x} ${insetBox.y} ${insetBox.x + 10} ${insetBox.y} L ${insetBox.x + insetBox.w - 10} ${insetBox.y} Q ${insetBox.x + insetBox.w} ${insetBox.y} ${insetBox.x + insetBox.w} ${insetBox.y + 10} L ${insetBox.x + insetBox.w} ${insetBox.y + 26} L ${insetBox.x} ${insetBox.y + 26} Z"
          fill="${mc.insetHeaderBg}"/>
        <line x1="${insetBox.x}" y1="${insetBox.y + 26}" x2="${insetBox.x + insetBox.w}" y2="${insetBox.y + 26}" stroke="${mc.insetBorder}" stroke-width="0.8"/>
        <text x="${insetBox.x + 10}" y="${insetBox.y + 16.5}" fill="${isSoutheastActive ? mc.edgeActive : mc.insetTitle}" font-size="9" font-weight="700" letter-spacing="0.06em" font-family="JetBrains Mono">SOUTHEAST ZOOM · ĐÔNG NAM BỘ</text>
      </g>
    `);

    const insetPos = {
      'bình phước':  { x: 118, y: 334, lx: 118, ly: 317, anchor: 'middle' },
      'bình dương':  { x: 66,  y: 410, lx: 22,  ly: 396, anchor: 'start'  },
      'đồng nai':    { x: 176, y: 414, lx: 176, ly: 432, anchor: 'middle' },
      'hồ chí minh': { x: 86,  y: 470, lx: 86,  ly: 489, anchor: 'middle' },
    };

    const insetEdgeLabelOffsets = {
      'bình dương|bình phước': { lx: 86,  ly: 368 },
      'bình phước|đồng nai':   { lx: 158, ly: 368 },
      'bình dương|đồng nai':   { lx: 124, ly: 412 },
      'bình dương|hồ chí minh':{ lx: 50,  ly: 444 },
      'hồ chí minh|đồng nai':  { lx: 140, ly: 452 },
    };

    g.edges.forEach((e) => {
      const na = normKey(e.from), nb = normKey(e.to);
      if (!insetPos[na] || !insetPos[nb]) return;
      const key = na < nb ? `${na}|${nb}` : `${nb}|${na}`;
      const pA = insetPos[na], pB = insetPos[nb];
      const off = insetEdgeLabelOffsets[key] || {};
      drawEdge(pA.x, pA.y, pB.x, pB.y, e.km, key, { lx: off.lx, ly: off.ly });
    });

    Object.entries(insetPos).forEach(([nk, pos]) => {
      const node = nodeByNorm[nk];
      if (!node) return;
      drawNode(node, pos.x, pos.y, {
        lx: pos.lx,
        ly: pos.ly,
        anchor: pos.anchor,
        fontSize: 10,
      });
    });

    svg.innerHTML = parts.join('');

    const tooltip = $('mapTooltip');
    svg.querySelectorAll('.map-node').forEach((el) => {
      el.addEventListener('mouseenter', (evt) => {
        const node = g.nodes.find((x) => x.id === el.dataset.nodeId);
        if (!node) return;
        tooltip.innerHTML = `
          <div style="font-weight:700; margin-bottom:3px;">${esc(node.name)}</div>
          <div class="muted" style="font-size:11px;">Region: ${esc(node.region)}</div>
          <div class="mono" style="font-size:10.5px; color:var(--text-muted); margin-top:2px;">${node.lat ? `${node.lat.toFixed(2)}°N, ${node.lon.toFixed(2)}°E` : ''}</div>
          <div class="mono" style="font-size:11px; margin-top:4px;">
            Pre-Merger: ${node.pre_merger_kg} kg<br/>
            Post-Merger: ${node.post_merger_kg ? `${node.post_merger_kg} kg` : (node.merged_into ? `Merged → ${esc(node.merged_into)}` : '0 kg')}
          </div>
          ${!node.connected ? `<div class="accent-rose" style="font-size:11px; margin-top:4px;">⚠ ${esc(node.island_note || 'Not in roads.json')}</div>` : ''}
        `;
        tooltip.classList.remove('hidden');
        positionTooltip(evt);
      });
      el.addEventListener('mousemove', positionTooltip);
      el.addEventListener('mouseleave', () => tooltip.classList.add('hidden'));
    });

    function positionTooltip(evt) {
      const wrap = svg.parentElement.getBoundingClientRect();
      let left = evt.clientX - wrap.left + 12;
      let top = evt.clientY - wrap.top + 12;
      if (left + 215 > wrap.width) left = Math.max(8, wrap.width - 220);
      if (top + 125 > wrap.height) top = Math.max(8, wrap.height - 130);
      tooltip.style.left = `${left}px`;
      tooltip.style.top = `${top}px`;
    }
  }

  // --- Page 3 Right: Hub Capacity Monitor ---
  function renderHubMonitor() {
    const el = $('hubMonitorContent');
    const snaps = state.engineState.hub_snapshots || [];

    let html = '';
    if (snaps.length === 0) {
      html += `<div class="empty-hint">No hub capacity consumed yet. Click <strong>Saturate HCM (0011..13)</strong> or <strong>Merger Hub Shift (0016..17)</strong> above to see live capacity rollover.</div>`;
    } else {
      snaps.forEach((s) => {
        const pct = Math.min(100, Math.round(s.util_pct));
        const fillCls = pct >= 95 ? 'full' : pct >= 70 ? 'warn' : '';
        html += `
          <div class="hub-bar-card">
            <div class="hub-bar-head">
              <div><strong>${esc(s.hub)}</strong> <span class="mono muted">· ${esc(s.date)}</span></div>
              <span class="mono ${pct >= 95 ? 'accent-rose' : 'accent-emerald'}">${fmtKg(s.used_g)} / ${fmtKg(s.daily_cap_g)} (${pct}%)</span>
            </div>
            <div class="progress-track"><div class="progress-fill ${fillCls}" style="width:${pct}%"></div></div>
            <div style="display:flex; justify-content:space-between; font-size:11.5px; color:var(--text-muted);">
              <span>Remaining: <strong class="mono">${fmtKg(s.remaining_g)}</strong></span>
              ${s.first_available_date ? `<span class="accent-cyan mono">frontier → ${esc(s.first_available_date)}</span>` : ''}
            </div>
          </div>
        `;
      });
    }

    if (state.metadata?.capacity_boards?.length >= 2) {
      const pre = state.metadata.capacity_boards[0];
      const post = state.metadata.capacity_boards[1];
      const hubs = Array.from(new Set([...Object.keys(pre.hubs_kg), ...Object.keys(post.hubs_kg)])).sort();
      html += `
        <details class="json-drawer" style="margin-top:6px;">
          <summary><span>Reference Capacity Boards (Pre vs. Post Merger)</span><span class="muted">${hubs.length} hubs</span></summary>
          <div style="padding:10px 12px;">
            <table class="ref-cap-table">
              <thead><tr><th>Hub</th><th>Pre (${esc(pre.effective_from)})</th><th>Post (${esc(post.effective_from)})</th></tr></thead>
              <tbody>
                ${hubs.map((h) => {
                  const v1 = pre.hubs_kg[h], v2 = post.hubs_kg[h];
                  return `<tr><td>${esc(h)}</td><td class="mono">${v1 ? `${v1} kg` : '—'}</td><td class="mono ${v1 !== v2 ? 'accent-amber' : ''}">${v2 ? `${v2} kg` : 'Merged'}</td></tr>`;
                }).join('')}
              </tbody>
            </table>
          </div>
        </details>
      `;
    }

    el.innerHTML = html;
  }

  // --- Page 4: Live Go Hot-Path Benchmark ---
  async function runLiveBenchmark() {
    const btn = $('btnRunBenchmark');
    const out = $('liveBenchResult');
    const count = Number($('selBenchCount').value) || 50000;

    btn.disabled = true;
    const origHtml = btn.innerHTML;
    btn.textContent = `Running ${fmtNum(count)} orders…`;

    try {
      const res = await apiFetch('/api/benchmark', {
        method: 'POST',
        body: JSON.stringify({ count }),
      });

      out.classList.remove('hidden');
      out.innerHTML = `
        <div class="kv-item">
          <div class="kv-k">Engine Wall Time</div>
          <div class="kv-v accent-emerald">${res.elapsed_ms.toFixed(1)} ms</div>
        </div>
        <div class="kv-item">
          <div class="kv-k">Live Throughput</div>
          <div class="kv-v accent-cyan">${fmtNum(Math.round(res.orders_per_sec))} ops/s</div>
        </div>
        <div class="kv-item">
          <div class="kv-k">Avg Latency</div>
          <div class="kv-v accent-amber">${res.us_per_order.toFixed(2)} µs/order</div>
        </div>
        <div class="kv-item">
          <div class="kv-k">Outcomes (${fmtNum(res.count)})</div>
          <div class="kv-v">${fmtNum(res.quoted)} Q · ${fmtNum(res.rejected)} R · ${fmtNum(res.duplicates)} D</div>
        </div>
      `;
    } catch (err) {
      out.classList.remove('hidden');
      out.innerHTML = `<div class="accent-rose">Benchmark failed: ${esc(err.message)}</div>`;
    } finally {
      btn.disabled = false;
      btn.innerHTML = origHtml;
    }
  }

  // --- Messy Address (Gemini LLM) Parser ---
  async function runMessyAddressParse({ autoQuote = false } = {}) {
    const out = $('messyParseResult');
    const btnParse = $('btnMessyParseOnly');
    const btnQuote = $('btnMessyParseAndQuote');
    const fromText = $('inpMessyFrom').value.trim();
    const toText = $('inpMessyTo').value.trim();
    const createdAt = $('inpMessyDate').value;
    const weightG = Number($('inpMessyWeight').value) || 1500;

    if (!fromText || !toText) return;

    btnParse.disabled = true;
    btnQuote.disabled = true;
    const origParseText = btnParse.textContent;
    btnParse.textContent = 'Parsing…';
    out.classList.remove('hidden');
    out.innerHTML = `<div class="muted" style="text-align:center; padding:12px;">Calling Gemini to structure Vietnamese addresses…</div>`;

    try {
      const res = await apiFetch('/api/parse-address', {
        method: 'POST',
        body: JSON.stringify({
          from_text: fromText,
          to_text: toText,
          created_at: createdAt,
        }),
      });
      state.lastMessyParse = { res, createdAt, weightG };

      const confCls = res.confidence === 'high' ? 'badge-emerald' : res.confidence === 'medium' ? 'badge-amber' : 'badge-rose';
      const provLabel = res.provider === 'vertex_ai' ? 'Vertex AI' : 'Google AI';
      const cleanJson = JSON.stringify({ from: res.from, to: res.to }, null, 2);

      out.innerHTML = `
        <div class="messy-res-head">
          <div style="display:flex; align-items:center; gap:6px; flex-wrap:wrap;">
            <span class="badge badge-violet">${esc(provLabel)} · ${esc(res.model)}</span>
            <span class="badge ${confCls}">Confidence: ${esc(res.confidence)}</span>
          </div>
          <span class="mono muted" style="font-size:11px;">${res.latency_ms.toFixed(0)} ms</span>
        </div>

        <pre class="json-code messy-json">${esc(cleanJson)}</pre>

        ${(res.changes && res.changes.length) ? `
          <div class="messy-sec-title">What Gemini Cleaned</div>
          <ul class="arch-list messy-list">
            ${res.changes.map((c) => `<li>${esc(c)}</li>`).join('')}
          </ul>
        ` : ''}

        ${(res.warnings && res.warnings.length) ? `
          <div class="messy-warnings">
            <strong>Ambiguity / Review Warnings:</strong>
            <ul>${res.warnings.map((w) => `<li>${esc(w)}</li>`).join('')}</ul>
          </div>
        ` : ''}

        <button type="button" id="btnSendParsedToEngine" class="btn btn-primary btn-full" style="margin-top:10px;">
          Send Structured JSON to Deterministic Engine →
        </button>
      `;

      $('btnSendParsedToEngine')?.addEventListener('click', () => sendParsedToEngine());

      if (autoQuote) {
        await sendParsedToEngine();
      }
    } catch (err) {
      out.innerHTML = `<div class="messy-error"><strong>Parse failed:</strong> ${esc(err.message)}</div>`;
    } finally {
      btnParse.disabled = false;
      btnQuote.disabled = false;
      btnParse.textContent = origParseText;
    }
  }

  async function sendParsedToEngine() {
    if (!state.lastMessyParse) return;
    const { res, createdAt, weightG } = state.lastMessyParse;
    const orderId = `llm-${String(state.messyOrderSeq++).padStart(4, '0')}`;
    const order = {
      order_id: orderId,
      created_at: createdAt,
      weight_g: weightG,
      from: res.from,
      to: res.to,
    };

    populateOrderForm(order);
    await executeCustomOrder({ resetBefore: false });
    $('presetCatBadge').className = 'badge badge-violet';
    $('presetCatBadge').textContent = 'Gemini LLM';
    $('presetDesc').textContent = `Parsed messy text via ${res.provider === 'vertex_ai' ? 'Vertex AI' : 'Google AI'} (${res.model}) → ${res.from.province} → ${res.to.province}`;
    closeMessyDrawer();
    switchPage('pipeline');
  }

  document.addEventListener('DOMContentLoaded', init);
})();
