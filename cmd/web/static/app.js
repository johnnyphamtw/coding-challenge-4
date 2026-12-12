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
      title: '7. New Order + AI Address Validation (ADR-16)',
      cue: 'LLM at the edge, deterministic Go at the core: inside New Order, switch to Free-Text / Paste, validate messy Vietnamese text with Gemini, then Apply or Skip before quoting.',
      page: 'pipeline',
      action: 'openOrderDrawerFreetext',
    },
    {
      title: '8. 1M Orders Live Demo (SSE + Nyan Cat)',
      cue: 'Launch 1,000,000 synthetic JSONL orders live on the exact untouched Go CLI hot path (~5s · 196k ops/s) and watch real-time SSE progress stream across the 64-day dayBlock engine.',
      page: 'scale',
    },
    {
      title: '9. Architecture (1M & 20M/Day), Trade-Offs & AI',
      cue: 'Switch between the Single-Node (1M) whiteboard and 20M/Day Kafka hub-partition blueprint (ADR-15), then open any clickable ADR deep-dive modal (EN / VN).',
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
    adrModalOpen: false,
    adrModalIdx: 0,
    adrLang: 'en',
    addrInputMode: 'structured', // 'structured' | 'freetext'
    pendingAiReview: null,
    benchEventSource: null,
    benchRunning: false,
    archView: 'single',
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
    } else if (beat.action === 'openOrderDrawerFreetext') {
      const ex = MESSY_EXAMPLES[0];
      if (ex) {
        bumpOrderIdIfMatchesCurrent();
        $('inpDate').value = ex.date;
        $('inpWeight').value = ex.weight;
        $('inpMessyFrom').value = ex.from;
        $('inpMessyTo').value = ex.to;
        updateVolumetricPreview();
      }
      openOrderDrawer({ mode: 'freetext' });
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

  // --- Unified New Order Slide-Over Drawer ---
  function isLlmConfigured() {
    return Boolean(state.metadata?.llm?.configured);
  }

  function openOrderDrawer({ mode } = {}) {
    clearAiReview();
    if (mode === 'structured' || mode === 'freetext') {
      setAddrInputMode(mode);
    } else {
      updateOrderSubmitUI();
    }
    $('orderDrawerBackdrop').classList.remove('hidden');
  }

  function closeOrderDrawer() {
    clearAiReview();
    $('orderDrawerBackdrop').classList.add('hidden');
  }

  function setAddrInputMode(mode) {
    const target = mode === 'freetext' ? 'freetext' : 'structured';
    state.addrInputMode = target;
    clearAiReview();

    document.querySelectorAll('#addrModeTabs .addr-mode-btn').forEach((btn) => {
      const active = btn.dataset.addrMode === target;
      btn.classList.toggle('active', active);
      btn.setAttribute('aria-selected', active ? 'true' : 'false');
    });

    $('addrStructuredPanel')?.classList.toggle('hidden', target !== 'structured');
    $('addrFreetextPanel')?.classList.toggle('hidden', target !== 'freetext');
    updateOrderSubmitUI();
  }

  function updateLLMButtonState() {
    const llm = state.metadata?.llm;
    const configured = Boolean(llm && llm.configured);
    const pill = $('orderLlmBadge');
    const pillTxt = $('orderLlmBadgeText');
    const chk = $('chkAiValidate');
    const offlineNote = $('freetextOfflineNotice');

    if (pill && pillTxt) {
      pill.classList.toggle('ready', configured);
      pill.classList.toggle('offline', !configured);
      pillTxt.textContent = configured ? llm.label : 'AI Offline';
      pill.title = configured
        ? `AI address validation active (${llm.label})`
        : 'AI disabled — configure Vertex AI ADC or set GEMINI_API_KEY to enable';
    }

    if (chk) {
      chk.disabled = !configured;
      chk.checked = configured;
    }
    if (offlineNote) {
      offlineNote.classList.toggle('hidden', configured);
    }

    updateOrderSubmitUI();
  }

  function updateOrderSubmitUI() {
    const llm = state.metadata?.llm;
    const configured = isLlmConfigured();
    const chk = $('chkAiValidate');
    const bar = $('aiValidateBar');
    const hint = $('aiValidateHint');
    const submitBtn = $('btnSubmitOrder');

    const aiEnabled = configured && Boolean(chk && chk.checked);
    if (bar) bar.classList.toggle('active', aiEnabled);

    if (hint) {
      if (!configured) {
        hint.textContent = 'AI offline — configure Vertex AI ADC or set GEMINI_API_KEY';
      } else if (aiEnabled) {
        hint.textContent = state.addrInputMode === 'freetext'
          ? `Calls ${llm.label} to parse free-text — review & Apply or Skip before quoting`
          : `Checks with ${llm.label} first — auto-quotes if clean, or lets you Apply / Skip corrections`;
      } else {
        hint.textContent = state.addrInputMode === 'freetext'
          ? 'Skipped — raw free-text will be sent as-is to the deterministic Go engine'
          : 'Skipped — submits structured fields directly to the deterministic Go engine (0 ms)';
      }
    }

    if (submitBtn && !submitBtn.dataset.busy) {
      if (aiEnabled) {
        submitBtn.innerHTML = `
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m12 3-1.9 5.8a2 2 0 0 1-1.3 1.3L3 12l5.8 1.9a2 2 0 0 1 1.3 1.3L12 21l1.9-5.8a2 2 0 0 1 1.3-1.3L21 12l-5.8-1.9a2 2 0 0 1-1.3-1.3Z"/></svg>
          <span>Validate with AI &amp; Quote</span>
        `;
      } else {
        submitBtn.innerHTML = `
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2"><polygon points="5 3 19 12 5 21 5 3"/></svg>
          <span>Execute Pipeline &amp; Commit</span>
        `;
      }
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
    renderDatasetSwitcher();
  }

  function renderDatasetSwitcher() {
    const wrap = $('datasetSwitcher');
    if (!wrap) return;
    const list = state.metadata?.datasets || [];
    const active = state.metadata?.active_dataset || '';
    if (list.length <= 1) {
      wrap.classList.add('hidden');
      wrap.innerHTML = '';
      return;
    }
    wrap.classList.remove('hidden');
    wrap.innerHTML = list.map((d) => `
      <button type="button"
        class="dataset-btn ${d.id === active ? 'active' : ''}"
        data-dataset-id="${esc(d.id)}"
        aria-pressed="${d.id === active ? 'true' : 'false'}"
        title="${esc(d.label)} — ${d.province_count} provinces, ${d.road_count} roads">
        ${esc(d.label)}
      </button>
    `).join('');

    wrap.querySelectorAll('.dataset-btn').forEach((btn) => {
      btn.addEventListener('click', () => {
        if (btn.dataset.datasetId && btn.dataset.datasetId !== state.metadata?.active_dataset) {
          switchDataset(btn.dataset.datasetId);
        }
      });
    });
  }

  async function switchDataset(datasetId) {
    const wrap = $('datasetSwitcher');
    wrap?.querySelectorAll('.dataset-btn').forEach((b) => { b.disabled = true; });
    try {
      await apiFetch('/api/dataset', {
        method: 'POST',
        body: JSON.stringify({ dataset: datasetId }),
      });
      const [graph, metadata, engineState] = await Promise.all([
        apiFetch('/api/graph'),
        apiFetch('/api/metadata'),
        apiFetch('/api/state'),
      ]);
      state.graph = graph;
      state.metadata = metadata;
      state.engineState = engineState;

      populateMetadataControls();
      updateEngineStateUI();
      clearAiReview();
      renderRoadMap();
      renderHubMonitor();

      if (state.activePreset) {
        await runPreset(state.activePreset.id, { keepOverrides: state.activePage === 'whatif' });
        if (state.activePage === 'whatif') triggerSandboxUpdate();
      } else if (state.currentResult?.order) {
        await executeCustomOrder({ resetBefore: true, orderOverride: state.currentResult.order });
      }
    } catch (err) {
      console.error('Switch dataset failed:', err);
    } finally {
      renderDatasetSwitcher();
    }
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
        if (state.adrModalOpen) {
          closeAdrModal();
          return;
        }
        closeOrderDrawer();
        return;
      }
      if (state.adrModalOpen) {
        if (e.key === 'ArrowRight') {
          e.preventDefault();
          openAdrModalByIndex((state.adrModalIdx + 1) % ADR_DEEP_DIVES.length);
          return;
        }
        if (e.key === 'ArrowLeft') {
          e.preventDefault();
          openAdrModalByIndex((state.adrModalIdx - 1 + ADR_DEEP_DIVES.length) % ADR_DEEP_DIVES.length);
          return;
        }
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

    // Unified New Order Drawer open / close
    $('btnOpenDrawer').addEventListener('click', () => openOrderDrawer());
    $('btnCloseDrawer').addEventListener('click', closeOrderDrawer);
    $('orderDrawerBackdrop').addEventListener('click', (e) => {
      if (e.target === $('orderDrawerBackdrop')) closeOrderDrawer();
    });

    // Address input mode tabs (Structured Fields vs Free-Text / Paste)
    document.querySelectorAll('#addrModeTabs .addr-mode-btn').forEach((btn) => {
      btn.addEventListener('click', () => setAddrInputMode(btn.dataset.addrMode));
    });

    // Quick messy Vietnamese examples (inside Free-Text / Paste mode)
    document.querySelectorAll('.messy-preset-btn').forEach((btn) => {
      btn.addEventListener('click', () => {
        const ex = MESSY_EXAMPLES[Number(btn.dataset.messyIdx)];
        if (!ex) return;
        bumpOrderIdIfMatchesCurrent();
        $('inpDate').value = ex.date;
        $('inpWeight').value = ex.weight;
        $('inpMessyFrom').value = ex.from;
        $('inpMessyTo').value = ex.to;
        updateVolumetricPreview();
        clearAiReview();
      });
    });

    // AI pre-validation toggle
    $('chkAiValidate')?.addEventListener('change', () => {
      clearAiReview();
      updateOrderSubmitUI();
    });

    // Clear stale AI review card whenever address or date fields change
    [
      'inpDate',
      'inpFromProv', 'inpFromDist', 'inpFromWard',
      'inpToProv', 'inpToDist', 'inpToWard',
      'inpMessyFrom', 'inpMessyTo',
    ].forEach((id) => {
      $(id)?.addEventListener('input', clearAiReview);
    });

    // Unified Order Form submit (with optional AI pre-validation gate)
    $('orderForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      await handleOrderFormSubmit();
    });

    $('btnNextId').addEventListener('click', () => {
      $('inpOrderId').value = computeNextOrderId($('inpOrderId').value.trim());
    });

    document.querySelectorAll('[data-set-date]').forEach((btn) => {
      btn.addEventListener('click', () => {
        $('inpDate').value = btn.dataset.setDate === 'today' ? todayISO() : btn.dataset.setDate;
        clearAiReview();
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
      clearAiReview();
    });
    $('quickToAddr').addEventListener('change', (e) => {
      if (!e.target.value) return;
      const a = JSON.parse(e.target.value);
      $('inpToProv').value = a.province || '';
      $('inpToDist').value = a.district || '';
      $('inpToWard').value = a.ward || '';
      e.target.value = '';
      clearAiReview();
    });

    $('btnTestDuplicate').addEventListener('click', async () => {
      await executeCustomOrder({ resetBefore: false, orderOverride: readOrderFromDrawer() });
      closeOrderDrawer();
      switchPage('pipeline');
    });

    $('btnResetAndRun').addEventListener('click', async () => {
      await executeCustomOrder({ resetBefore: true, orderOverride: readOrderFromDrawer() });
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

    // Page 4: 1M Live Demo Runner (SSE + Nyan Cat)
    $('btnRunBenchmark')?.addEventListener('click', runLiveBenchmark);
    $('btnCancelBenchmark')?.addEventListener('click', cancelLiveBenchmark);
    $('chkNyanMode')?.addEventListener('change', (e) => {
      const wrap = $('nyanProgressWrap');
      if (wrap) wrap.classList.toggle('classic-mode', !e.target.checked);
    });
    $('selBenchCount')?.addEventListener('change', () => {
      if (state.benchRunning) return;
      const count = Number($('selBenchCount').value) || 1000000;
      const runBtn = $('btnRunBenchmark');
      if (runBtn) {
        const label = count === 1000000 ? 'Run 1M Live Demo' : `Run ${fmtNum(count)} Demo`;
        runBtn.innerHTML = `<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2"><polygon points="5 3 19 12 5 21 5 3"/></svg> ${label}`;
      }
      resetNyanIdle(count);
    });

    // Page 5: Architecture Blueprint Switcher (Single-Node 1M vs 20M Distributed)
    document.querySelectorAll('[data-arch-view]').forEach((btn) => {
      btn.addEventListener('click', () => switchArchBlueprint(btn.dataset.archView));
    });

    // Page 5: Clickable Key Design Deep-Dive Modal (EN / VN)
    try {
      const savedLang = localStorage.getItem('mdw-adr-lang');
      if (savedLang === 'en' || savedLang === 'vn') state.adrLang = savedLang;
    } catch (_) {}

    document.querySelectorAll('.adr-clickable').forEach((card) => {
      const trigger = () => openAdrModalByKey(card.dataset.adrKey);
      card.addEventListener('click', trigger);
      card.addEventListener('keydown', (e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          trigger();
        }
      });
    });

    $('btnCloseAdrModal')?.addEventListener('click', closeAdrModal);
    $('adrModalBackdrop')?.addEventListener('click', (e) => {
      if (e.target === $('adrModalBackdrop')) closeAdrModal();
    });
    $('btnAdrPrev')?.addEventListener('click', () => {
      openAdrModalByIndex((state.adrModalIdx - 1 + ADR_DEEP_DIVES.length) % ADR_DEEP_DIVES.length);
    });
    $('btnAdrNext')?.addEventListener('click', () => {
      openAdrModalByIndex((state.adrModalIdx + 1) % ADR_DEEP_DIVES.length);
    });
    document.querySelectorAll('[data-adr-lang]').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.adrLang = btn.dataset.adrLang === 'vn' ? 'vn' : 'en';
        try { localStorage.setItem('mdw-adr-lang', state.adrLang); } catch (_) {}
        renderAdrModal();
      });
    });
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

  async function executeCustomOrder({
    resetBefore = false,
    orderOverride = null,
    badgeText = 'Custom',
    badgeClass = 'badge',
    descText = null,
  } = {}) {
    const order = orderOverride || readOrderFromForm();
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
      $('presetCatBadge').className = badgeClass;
      $('presetCatBadge').textContent = badgeText;
      $('presetDesc').textContent = descText || `Custom order ${order.order_id} (${order.from.province} → ${order.to.province})`;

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
    if (allMatch) {
      vb.textContent = `✓ Official Match (${results.length}/${results.length})`;
      return;
    }
    const activeDS = (state.metadata?.datasets || []).find((d) => d.id === state.metadata?.active_dataset);
    if (activeDS && activeDS.id !== 'demo') {
      vb.textContent = `${activeDS.label} (${activeDS.province_count}p)`;
    } else {
      vb.textContent = 'Differs from snapshot';
      vb.classList.add('warn');
    }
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

  // --- Page 4: 1M Orders Live Demo (SSE + Nyan Cat Progress Bar) ---
  function setNyanTrackPct(pct) {
    const clamped = Math.max(0, Math.min(100, Number(pct) || 0));
    const track = $('nyanTrack');
    if (track) {
      track.style.setProperty('--bench-pct', `${clamped.toFixed(2)}%`);
      track.style.setProperty('--bench-ratio', (clamped / 100).toFixed(4));
      track.setAttribute('aria-valuenow', String(Math.round(clamped)));
    }
  }

  function resetNyanIdle(count) {
    const wrap = $('nyanProgressWrap');
    if (wrap) {
      wrap.classList.remove('is-running', 'is-done');
    }
    setNyanTrackPct(0);
    const badge = $('benchPhaseBadge');
    if (badge) {
      badge.className = 'badge badge-cyan';
      badge.textContent = 'READY';
    }
    const txt = $('benchProgressText');
    if (txt) txt.textContent = `0 / ${fmtNum(count)} orders · 0.0%`;
    const rate = $('benchLiveRate');
    if (rate) rate.textContent = '— ops/s';
    const tm = $('benchLiveTime');
    if (tm) tm.textContent = '0.00 s';
  }

  function renderBenchResultCards(res) {
    const out = $('liveBenchResult');
    if (!out) return;
    const wallTimeStr = res.elapsed_ms >= 1000
      ? `${(res.elapsed_ms / 1000).toFixed(2)} s`
      : `${res.elapsed_ms.toFixed(1)} ms`;
    const genStr = res.gen_ms != null
      ? ` · gen ${(res.gen_ms / 1000).toFixed(2)}s`
      : '';

    out.classList.remove('hidden');
    out.innerHTML = `
      <div class="kv-item">
        <div class="kv-k">Engine Wall Time</div>
        <div class="kv-v accent-emerald">${wallTimeStr}</div>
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
        <div class="kv-k">Outcomes (${fmtNum(res.count)}${genStr})</div>
        <div class="kv-v">${fmtNum(res.quoted)} Q · ${fmtNum(res.rejected)} R · ${fmtNum(res.duplicates)} D</div>
      </div>
    `;
  }

  function finishBenchmarkUI(origBtnHtml) {
    state.benchRunning = false;
    if (state.benchEventSource) {
      state.benchEventSource.close();
      state.benchEventSource = null;
    }
    const btn = $('btnRunBenchmark');
    const sel = $('selBenchCount');
    const cancelBtn = $('btnCancelBenchmark');
    if (btn) {
      btn.disabled = false;
      if (origBtnHtml) btn.innerHTML = origBtnHtml;
    }
    if (sel) sel.disabled = false;
    if (cancelBtn) cancelBtn.classList.add('hidden');
    $('nyanProgressWrap')?.classList.remove('is-running');
  }

  function cancelLiveBenchmark() {
    if (!state.benchRunning) return;
    const count = Number($('selBenchCount')?.value) || 1000000;
    const label = count === 1000000 ? 'Run 1M Live Demo' : `Run ${fmtNum(count)} Demo`;
    const origHtml = `<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2"><polygon points="5 3 19 12 5 21 5 3"/></svg> ${label}`;
    finishBenchmarkUI(origHtml);
    const badge = $('benchPhaseBadge');
    if (badge) {
      badge.className = 'badge badge-amber';
      badge.textContent = 'CANCELLED';
    }
  }

  async function runLiveBenchmark() {
    if (state.benchRunning) return;
    const btn = $('btnRunBenchmark');
    const sel = $('selBenchCount');
    const cancelBtn = $('btnCancelBenchmark');
    const wrap = $('nyanProgressWrap');
    const badge = $('benchPhaseBadge');
    const txt = $('benchProgressText');
    const rate = $('benchLiveRate');
    const tm = $('benchLiveTime');
    const out = $('liveBenchResult');
    const count = Number(sel?.value) || 1000000;

    state.benchRunning = true;
    const origHtml = btn.innerHTML;
    btn.disabled = true;
    if (sel) sel.disabled = true;
    if (cancelBtn) cancelBtn.classList.remove('hidden');
    btn.textContent = `Streaming ${fmtNum(count)}…`;
    if (out) out.classList.add('hidden');

    if (wrap) {
      wrap.classList.toggle('classic-mode', !$('chkNyanMode')?.checked);
      wrap.classList.remove('is-done');
      wrap.classList.add('is-running');
    }
    setNyanTrackPct(2);
    if (badge) {
      badge.className = 'badge badge-amber';
      badge.textContent = 'GENERATING';
    }
    if (txt) txt.textContent = `Generating ${fmtNum(count)} synthetic JSONL orders…`;
    if (rate) rate.textContent = 'preparing…';
    if (tm) tm.textContent = '0.00 s';

    // Prefer SSE live streaming for smooth real-time Nyan Cat progress
    if (typeof window.EventSource === 'function') {
      const es = new EventSource(`/api/benchmark-stream?count=${encodeURIComponent(count)}`);
      state.benchEventSource = es;

      es.onmessage = (evt) => {
        if (!state.benchRunning) return;
        let ev;
        try {
          ev = JSON.parse(evt.data);
        } catch (_) {
          return;
        }

        if (ev.phase === 'generating') {
          if (badge) {
            badge.className = 'badge badge-amber';
            badge.textContent = 'GENERATING';
          }
          const genPct = ev.count > 0 ? Math.min(4, (ev.processed / ev.count) * 4) : 1;
          setNyanTrackPct(Math.max(2, genPct));
          if (txt) {
            txt.textContent = ev.processed > 0
              ? `Generating JSONL payloads: ${fmtNum(ev.processed)} / ${fmtNum(ev.count)}…`
              : `Generating ${fmtNum(ev.count)} synthetic JSONL payloads…`;
          }
          if (tm && ev.gen_ms != null) tm.textContent = `${(ev.gen_ms / 1000).toFixed(2)} s gen`;
          return;
        }

        if (ev.phase === 'running') {
          if (badge) {
            badge.className = 'badge badge-cyan';
            badge.textContent = 'RUNNING ENGINE';
          }
          setNyanTrackPct(ev.pct);
          if (txt) txt.textContent = `${fmtNum(ev.processed)} / ${fmtNum(ev.count)} orders · ${ev.pct.toFixed(1)}%`;
          if (rate) rate.textContent = `${fmtNum(Math.round(ev.orders_per_sec))} ops/s`;
          if (tm) tm.textContent = `${(ev.elapsed_ms / 1000).toFixed(2)} s`;
          return;
        }

        if (ev.phase === 'done') {
          setNyanTrackPct(100);
          if (wrap) wrap.classList.add('is-done');
          if (badge) {
            badge.className = 'badge badge-emerald';
            badge.textContent = 'COMPLETE ✓';
          }
          if (txt) txt.textContent = `${fmtNum(ev.processed)} / ${fmtNum(ev.count)} orders · 100.0%`;
          if (rate) rate.textContent = `${fmtNum(Math.round(ev.orders_per_sec))} ops/s`;
          if (tm) tm.textContent = `${(ev.elapsed_ms / 1000).toFixed(2)} s`;
          renderBenchResultCards(ev);
          finishBenchmarkUI(origHtml);
        }
      };

      es.onerror = () => {
        if (!state.benchRunning) return;
        finishBenchmarkUI(origHtml);
        if (badge) {
          badge.className = 'badge badge-rose';
          badge.textContent = 'STREAM ERROR';
        }
        if (out) {
          out.classList.remove('hidden');
          out.innerHTML = `<div class="accent-rose">SSE benchmark stream interrupted. Try again.</div>`;
        }
      };
      return;
    }

    // Fallback to classic POST /api/benchmark if EventSource is unavailable
    try {
      const res = await apiFetch('/api/benchmark', {
        method: 'POST',
        body: JSON.stringify({ count }),
      });
      setNyanTrackPct(100);
      if (wrap) wrap.classList.add('is-done');
      if (badge) {
        badge.className = 'badge badge-emerald';
        badge.textContent = 'COMPLETE ✓';
      }
      if (txt) txt.textContent = `${fmtNum(res.count)} / ${fmtNum(res.count)} orders · 100.0%`;
      if (rate) rate.textContent = `${fmtNum(Math.round(res.orders_per_sec))} ops/s`;
      if (tm) tm.textContent = `${(res.elapsed_ms / 1000).toFixed(2)} s`;
      renderBenchResultCards(res);
    } catch (err) {
      if (out) {
        out.classList.remove('hidden');
        out.innerHTML = `<div class="accent-rose">Benchmark failed: ${esc(err.message)}</div>`;
      }
    } finally {
      finishBenchmarkUI(origHtml);
    }
  }

  // --- Page 5: Architecture Blueprint Switcher (Single-Node 1M vs 20M Distributed) ---
  function switchArchBlueprint(view) {
    const target = view === '20m' ? '20m' : 'single';
    state.archView = target;
    document.querySelectorAll('[data-arch-view]').forEach((btn) => {
      const isActive = btn.dataset.archView === target;
      btn.classList.toggle('active', isActive);
      btn.setAttribute('aria-selected', isActive ? 'true' : 'false');
    });
    $('systemDesignDiagram')?.classList.toggle('hidden', target !== 'single');
    $('scale20mSection')?.classList.toggle('hidden', target !== '20m');
  }

  // --- Unified New Order AI Pre-Validation Gate & Review Diff ---
  function computeNextOrderId(cur) {
    const m = (cur || '').match(/^(.*?)(\d+)$/);
    if (m) {
      return m[1] + String(Number(m[2]) + 1).padStart(m[2].length, '0');
    }
    return `order-${Date.now().toString().slice(-4)}`;
  }

  function bumpOrderIdIfMatchesCurrent() {
    const curId = $('inpOrderId').value.trim();
    const activeId = state.currentResult?.order?.order_id;
    if (curId && activeId && curId === activeId) {
      $('inpOrderId').value = computeNextOrderId(curId);
    }
  }

  function readOrderFromDrawer() {
    const ord = readOrderFromForm();
    if (state.addrInputMode === 'freetext') {
      ord.from = {
        province: $('inpMessyFrom').value.trim(),
        district: null,
        ward: null,
      };
      ord.to = {
        province: $('inpMessyTo').value.trim(),
        district: null,
        ward: null,
      };
    }
    return ord;
  }

  function composeAddressText(addr) {
    return [addr?.ward, addr?.district, addr?.province]
      .map((s) => (s || '').trim())
      .filter(Boolean)
      .join(', ');
  }

  function formatStructuredAddr(addr) {
    if (!addr) return '—';
    const parts = [addr.ward, addr.district, addr.province]
      .map((s) => (s || '').trim())
      .filter(Boolean);
    return parts.length ? parts.join(', ') : '—';
  }

  function cleanField(v) {
    return (v == null ? '' : String(v)).trim();
  }

  function addressesDiffer(origAddr, aiAddr) {
    return (
      cleanField(origAddr?.province) !== cleanField(aiAddr?.province) ||
      cleanField(origAddr?.district) !== cleanField(aiAddr?.district) ||
      cleanField(origAddr?.ward) !== cleanField(aiAddr?.ward)
    );
  }

  function clearAiReview() {
    state.pendingAiReview = null;
    const panel = $('aiReviewPanel');
    if (panel) {
      panel.classList.add('hidden');
      panel.innerHTML = '';
    }
  }

  function setSubmitBusy(busy, label = 'Validating with AI…') {
    const btn = $('btnSubmitOrder');
    if (!btn) return;
    btn.disabled = busy;
    if (busy) {
      btn.dataset.busy = '1';
      btn.innerHTML = `<span>${esc(label)}</span>`;
    } else {
      delete btn.dataset.busy;
      updateOrderSubmitUI();
    }
  }

  async function handleOrderFormSubmit() {
    const mode = state.addrInputMode;
    const configured = isLlmConfigured();
    const aiChecked = Boolean($('chkAiValidate')?.checked);
    const originalOrder = readOrderFromDrawer();

    // Bypass AI when unchecked or offline
    if (!configured || !aiChecked) {
      const isRawFreetext = mode === 'freetext';
      await executeCustomOrder({
        resetBefore: false,
        orderOverride: originalOrder,
        badgeText: isRawFreetext ? 'Raw Text (AI Skipped)' : 'Custom',
        badgeClass: isRawFreetext ? 'badge badge-amber' : 'badge',
        descText: isRawFreetext
          ? `Raw free-text order ${originalOrder.order_id} sent as-is without AI cleanup`
          : `Custom order ${originalOrder.order_id} (${originalOrder.from.province} → ${originalOrder.to.province})`,
      });
      closeOrderDrawer();
      switchPage('pipeline');
      return;
    }

    const fromText = mode === 'freetext'
      ? $('inpMessyFrom').value.trim()
      : composeAddressText(originalOrder.from);
    const toText = mode === 'freetext'
      ? $('inpMessyTo').value.trim()
      : composeAddressText(originalOrder.to);

    const panel = $('aiReviewPanel');
    if (!fromText || !toText) {
      panel.classList.remove('hidden');
      panel.innerHTML = `<div class="messy-error"><strong>Missing address:</strong> Enter both Origin and Destination before validating.</div>`;
      return;
    }

    setSubmitBusy(true, 'Validating addresses with AI…');
    panel.classList.remove('hidden');
    panel.innerHTML = `<div class="muted" style="text-align:center; padding:10px;">Calling Gemini to validate &amp; structure Vietnamese addresses…</div>`;

    try {
      const res = await apiFetch('/api/parse-address', {
        method: 'POST',
        body: JSON.stringify({
          from_text: fromText,
          to_text: toText,
          created_at: originalOrder.created_at,
        }),
      });

      const fromChanged = mode === 'freetext' || addressesDiffer(originalOrder.from, res.from);
      const toChanged = mode === 'freetext' || addressesDiffer(originalOrder.to, res.to);
      const hasWarnings = Boolean(res.warnings && res.warnings.length > 0);
      const provLabel = res.provider === 'vertex_ai' ? 'Vertex AI' : 'Google AI';

      // Auto-proceed in Structured mode when AI agrees with zero changes & zero warnings
      if (mode === 'structured' && !fromChanged && !toChanged && !hasWarnings) {
        await executeCustomOrder({
          resetBefore: false,
          orderOverride: originalOrder,
          badgeText: 'AI Verified',
          badgeClass: 'badge badge-emerald',
          descText: `AI verified (${provLabel} · ${res.latency_ms.toFixed(0)} ms) → ${originalOrder.from.province} → ${originalOrder.to.province}`,
        });
        closeOrderDrawer();
        switchPage('pipeline');
        return;
      }

      state.pendingAiReview = {
        mode,
        originalOrder,
        fromRawText: fromText,
        toRawText: toText,
        res,
        fromChanged,
        toChanged,
      };
      renderAiReviewCard();
      panel.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    } catch (err) {
      state.pendingAiReview = {
        mode,
        originalOrder,
        fromRawText: fromText,
        toRawText: toText,
        res: null,
      };
      panel.innerHTML = `
        <div class="messy-error"><strong>AI validation unavailable:</strong> ${esc(err.message)}</div>
        <button type="button" id="btnAiErrorSkip" class="btn btn-secondary btn-full">
          Skip AI &amp; Quote As-Is →
        </button>
      `;
      $('btnAiErrorSkip')?.addEventListener('click', () => skipAiAndQuoteAsIs());
    } finally {
      setSubmitBusy(false);
    }
  }

  function renderAiReviewCard() {
    const rev = state.pendingAiReview;
    const panel = $('aiReviewPanel');
    if (!rev || !rev.res || !panel) return;

    const { res, fromRawText, toRawText, fromChanged, toChanged } = rev;
    const confCls = res.confidence === 'high' ? 'badge-emerald' : res.confidence === 'medium' ? 'badge-amber' : 'badge-rose';
    const provLabel = res.provider === 'vertex_ai' ? 'Vertex AI' : 'Google AI';

    const renderDiffRow = (label, dotCls, origText, aiAddr, changed) => `
      <div class="ai-diff-item">
        <div class="ai-diff-head">
          <span><span class="dot ${dotCls}"></span> ${label}</span>
          <span class="badge ${changed ? 'badge-violet' : 'badge-emerald'}">${changed ? 'SUGGESTED FIX' : 'UNCHANGED'}</span>
        </div>
        ${changed ? `
          <div class="ai-diff-old">${esc(origText || '—')}</div>
          <div class="ai-diff-new">→ ${esc(formatStructuredAddr(aiAddr))}</div>
        ` : `
          <div class="ai-diff-same">✓ ${esc(formatStructuredAddr(aiAddr))}</div>
        `}
      </div>
    `;

    panel.classList.remove('hidden');
    panel.innerHTML = `
      <div class="messy-res-head">
        <div style="display:flex; align-items:center; gap:6px; flex-wrap:wrap;">
          <span class="badge badge-violet">${esc(provLabel)} · ${esc(res.model)}</span>
          <span class="badge ${confCls}">Confidence: ${esc(res.confidence)}</span>
        </div>
        <span class="mono muted" style="font-size:11px;">${res.latency_ms.toFixed(0)} ms</span>
      </div>

      <div class="ai-diff-list">
        ${renderDiffRow('Origin (From)', 'dot-origin', fromRawText, res.from, fromChanged)}
        ${renderDiffRow('Destination (To)', 'dot-dest', toRawText, res.to, toChanged)}
      </div>

      ${(res.changes && res.changes.length) ? `
        <div class="messy-sec-title">What AI Cleaned</div>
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

      <div class="ai-review-actions">
        <div class="ai-review-actions-row">
          <button type="button" id="btnAiApplyAndQuote" class="btn btn-primary btn-sm">
            Apply AI &amp; Quote →
          </button>
          <button type="button" id="btnAiSkipAndQuote" class="btn btn-secondary btn-sm">
            Skip AI &amp; Quote As-Is
          </button>
        </div>
        <button type="button" id="btnAiEditStructured" class="ai-edit-link">
          Edit suggested fields in Structured mode
        </button>
      </div>
    `;

    $('btnAiApplyAndQuote')?.addEventListener('click', () => applyAiSuggestionAndQuote());
    $('btnAiSkipAndQuote')?.addEventListener('click', () => skipAiAndQuoteAsIs());
    $('btnAiEditStructured')?.addEventListener('click', () => editAiSuggestionInStructured());
  }

  async function applyAiSuggestionAndQuote() {
    const rev = state.pendingAiReview;
    if (!rev || !rev.res) return;

    const { originalOrder, res } = rev;
    const correctedOrder = {
      ...originalOrder,
      from: {
        province: cleanField(res.from?.province),
        district: cleanField(res.from?.district) || null,
        ward: cleanField(res.from?.ward) || null,
      },
      to: {
        province: cleanField(res.to?.province),
        district: cleanField(res.to?.district) || null,
        ward: cleanField(res.to?.ward) || null,
      },
    };
    const provLabel = res.provider === 'vertex_ai' ? 'Vertex AI' : 'Google AI';

    populateOrderForm(correctedOrder);
    await executeCustomOrder({
      resetBefore: false,
      orderOverride: correctedOrder,
      badgeText: 'Gemini AI Applied',
      badgeClass: 'badge badge-violet',
      descText: `Cleaned via ${provLabel} (${res.model}) → ${correctedOrder.from.province} → ${correctedOrder.to.province}`,
    });
    closeOrderDrawer();
    switchPage('pipeline');
  }

  async function skipAiAndQuoteAsIs() {
    const rev = state.pendingAiReview;
    const order = rev ? rev.originalOrder : readOrderFromDrawer();
    const isFreetext = (rev ? rev.mode : state.addrInputMode) === 'freetext';

    await executeCustomOrder({
      resetBefore: false,
      orderOverride: order,
      badgeText: 'AI Skipped',
      badgeClass: 'badge badge-amber',
      descText: isFreetext
        ? `Skipped AI — sent raw text order ${order.order_id} as-is to deterministic Go engine`
        : `Skipped AI — sent original fields for ${order.order_id} (${order.from.province} → ${order.to.province})`,
    });
    closeOrderDrawer();
    switchPage('pipeline');
  }

  function editAiSuggestionInStructured() {
    const rev = state.pendingAiReview;
    if (!rev || !rev.res) return;

    const { originalOrder, res } = rev;
    populateOrderForm({
      ...originalOrder,
      from: res.from,
      to: res.to,
    });
    setAddrInputMode('structured');
    if ($('chkAiValidate')) {
      $('chkAiValidate').checked = false;
    }
    updateOrderSubmitUI();
  }

  // --- Key Design Bilingual Deep-Dive Modal (EN / VN + Diagrams) ---
  const ADR_DEEP_DIVES = [
    {
      key: 'adr-01-03',
      badge: 'ADR-01 & 03',
      badgeCls: 'badge-cyan',
      diagram: (lang) => `
        <svg class="adr-diagram-svg" viewBox="0 0 780 186" role="img" aria-label="Sequential Conveyor vs Goroutine Pool Diagram">
          <defs>
            <marker id="aCyan1" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 1L10 5L0 9z" fill="var(--cyan)"/></marker>
            <marker id="aEm1" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 1L10 5L0 9z" fill="var(--emerald)"/></marker>
          </defs>
          <rect x="8" y="8" width="764" height="82" rx="10" fill="var(--emerald-bg)" stroke="var(--emerald-border)" stroke-width="1.3"/>
          <text x="24" y="29" fill="var(--emerald)" font-size="11" font-weight="700" font-family="JetBrains Mono">${lang === 'vn' ? '✓ CHỌN: LUỒNG TUẦN TỰ 1 CORE (ZERO LOCK · 1.89 µs/ĐƠN · 196K OPS/S)' : '✓ CHOSEN: SINGLE-CORE SEQUENTIAL CONVEYOR (ZERO LOCKS · 1.89 µs/ORDER · 196K OPS/S)'}</text>
          <rect x="24" y="42" width="110" height="34" rx="6" fill="var(--bg-card)" stroke="var(--emerald-border)"/>
          <text x="79" y="63" text-anchor="middle" fill="var(--text-primary)" font-size="11" font-weight="600" font-family="JetBrains Mono">bufio 1MB</text>
          <line x1="134" y1="59" x2="162" y2="59" stroke="var(--emerald)" stroke-width="2" marker-end="url(#aEm1)"/>
          <rect x="164" y="42" width="130" height="34" rx="6" fill="var(--bg-card)" stroke="var(--cyan-border)"/>
          <text x="229" y="63" text-anchor="middle" fill="var(--text-primary)" font-size="11" font-weight="600" font-family="JetBrains Mono">Validate/Resolve</text>
          <line x1="294" y1="59" x2="322" y2="59" stroke="var(--cyan)" stroke-width="2" marker-end="url(#aCyan1)"/>
          <rect x="324" y="42" width="125" height="34" rx="6" fill="var(--bg-card)" stroke="var(--cyan-border)"/>
          <text x="386" y="63" text-anchor="middle" fill="var(--text-primary)" font-size="11" font-weight="600" font-family="JetBrains Mono">Route + Price</text>
          <line x1="449" y1="59" x2="477" y2="59" stroke="var(--cyan)" stroke-width="2" marker-end="url(#aCyan1)"/>
          <rect x="479" y="42" width="130" height="34" rx="6" fill="var(--bg-card)" stroke="var(--amber-border)"/>
          <text x="544" y="63" text-anchor="middle" fill="var(--text-primary)" font-size="11" font-weight="600" font-family="JetBrains Mono">FIFO Dispatch</text>
          <line x1="609" y1="59" x2="637" y2="59" stroke="var(--emerald)" stroke-width="2" marker-end="url(#aEm1)"/>
          <rect x="639" y="42" width="116" height="34" rx="6" fill="var(--bg-card)" stroke="var(--emerald-border)"/>
          <text x="697" y="63" text-anchor="middle" fill="var(--emerald)" font-size="11" font-weight="700" font-family="JetBrains Mono">STDOUT 256KB</text>

          <rect x="8" y="104" width="764" height="72" rx="10" fill="var(--rose-bg)" stroke="var(--rose-border)" stroke-width="1.2" stroke-dasharray="5 4"/>
          <text x="24" y="126" fill="var(--rose)" font-size="11" font-weight="700" font-family="JetBrains Mono">${lang === 'vn' ? '✕ BỎ QUA: GOROUTINE POOL TRONG CLI' : '✕ SKIPPED: GOROUTINE WORKER POOL IN CLI'}</text>
          <text x="24" y="148" fill="var(--text-secondary)" font-size="12" font-family="Inter">${lang === 'vn' ? 'Phải đồng bộ FIFO cho sức chứa kho (AC-05) & thứ tự xuất stdout + chi phí channel/mutex (~1–2 µs) lớn hơn chính thời gian tính 1 đơn hàng!' : 'Must preserve strict FIFO hub booking (AC-05) + stdout line order; mutex/channel coordination costs more than the 1.89 µs order computation itself!'}</text>
        </svg>
      `,
      en: {
        title: 'Go Sequential Streaming CLI',
        subtitle: 'Why boring single-threaded Go beats goroutine pools for a 1M-order FIFO stream',
        problem: 'The AC-09 scale requirement demands processing 1,000,000 JSONL orders in under 60 seconds while preserving strict arrival order for hub capacity (AC-05) and exact line-by-line stdout ordering.',
        how: [
          'Streams stdin through a <code>1 MB bufio.Scanner</code> into a lock-free sequential pipeline and flushes via a <code>256 KB bufio.Writer</code>.',
          'All reference catalogs load once at boot; every order runs in <code>1.89 µs</code> (938 B, 19 allocs) with zero mutex contention.',
          'At <strong>196k orders/sec</strong>, 1M orders finish in <strong>5.10s</strong> (nearly 12× under the 60s target) using a single CPU core.'
        ],
        tradeoff: 'We deliberately skipped Python (too slow for 1M), Rust (higher friction during a 10-minute live rule edit), and CLI goroutines (synchronizing FIFO hub state costs more than computing an order). When scaling to 20M/day across machines, we partition Kafka by origin hub instead.',
        soundbite: '“When each order takes 1.89 microseconds, a single lock-free conveyor belt beats a goroutine pool — and gives us zero race conditions plus effortless 10-minute live edits.”',
      },
      vn: {
        title: 'CLI Go Xử Lý Tuần Tự Dạng Stream',
        subtitle: 'Vì sao luồng đơn (single-threaded) trong Go nhanh và gọn hơn goroutine pool cho 1 triệu đơn FIFO',
        problem: 'Yêu cầu AC-09 đòi xử lý 1.000.000 đơn JSONL dưới 60 giây, đồng thời phải giữ đúng thứ tự đến (FIFO) khi trừ sức chứa kho (AC-05) và in ra stdout đúng thứ tự từng dòng.',
        how: [
          'Đọc stdin bằng <code>bufio.Scanner 1MB</code>, chạy thẳng qua pipeline không cần mutex, và ghi đệm qua <code>bufio.Writer 256KB</code>.',
          'Toàn bộ dữ liệu tham chiếu nạp 1 lần lúc khởi động; mỗi đơn chỉ tốn <code>1,89 µs</code> (938 B, 19 lần cấp phát bộ nhớ).',
          'Đạt tốc độ <strong>196.000 đơn/giây</strong> — hoàn thành 1 triệu đơn trong <strong>5,10 giây</strong> (nhanh gấp gần 12 lần mục tiêu 60s) chỉ trên 1 nhân CPU.'
        ],
        tradeoff: 'Cố ý không dùng Python (khó đạt 1M dưới 60s), không dùng Rust (dễ vướng borrow-checker khi sửa luật nóng trong 10 phút), và không dùng goroutine pool trong CLI vì chi phí khóa/đồng bộ thứ tự còn đắt hơn thời gian tính 1 đơn. Khi mở rộng lên 20 triệu đơn/ngày nhiều máy, ta chia partition Kafka theo hub.',
        soundbite: '“Khi mỗi đơn chỉ mất 1,89 micro-giây, một băng chuyền tuần tự không lock chạy nhanh hơn goroutine pool — vừa không sợ race condition, vừa sửa luật cực nhanh trong bài thi 10 phút.”',
      },
    },
    {
      key: 'adr-11',
      badge: 'ADR-11',
      badgeCls: 'badge-emerald',
      diagram: (lang) => `
        <svg class="adr-diagram-svg" viewBox="0 0 780 202" role="img" aria-label="64-Day Bitmask dayBlock Calendar Diagram">
          <defs>
            <marker id="aJump" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6.5" markerHeight="6.5" orient="auto"><path d="M0 1L10 5L0 9z" fill="var(--emerald)"/></marker>
          </defs>
          <!-- Block 0: Full 64 days -->
          <rect x="18" y="48" width="236" height="96" rx="10" fill="var(--rose-bg)" stroke="var(--rose-border)" stroke-width="1.4"/>
          <text x="32" y="70" fill="var(--rose)" font-size="11" font-weight="700" font-family="JetBrains Mono">Block #0 (Days 0..63)</text>
          <text x="32" y="90" fill="var(--text-primary)" font-size="11" font-family="JetBrains Mono">touched = 0xFFFF...FFFF</text>
          <text x="32" y="108" fill="var(--text-primary)" font-size="11" font-family="JetBrains Mono">maxRem  = 4,000 g &lt; 15,000 g</text>
          <text x="32" y="128" fill="var(--rose)" font-size="10.5" font-weight="600" font-family="Inter">${lang === 'vn' ? 'Cả 64 ngày đều không đủ chỗ!' : 'All 64 days too small — safe skip!'}</text>

          <!-- O(1) Leap Arc -->
          <path d="M 136 48 Q 275 2 396 46" fill="none" stroke="var(--emerald)" stroke-width="2.4" marker-end="url(#aJump)"/>
          <rect x="190" y="10" width="176" height="22" rx="11" fill="var(--bg-card)" stroke="var(--emerald-border)"/>
          <text x="278" y="24.5" text-anchor="middle" fill="var(--emerald)" font-size="10.5" font-weight="700" font-family="JetBrains Mono">O(1) Leap +64 days</text>

          <!-- Merger Day Clamp Barrier -->
          <line x1="286" y1="54" x2="286" y2="156" stroke="var(--amber)" stroke-width="2" stroke-dasharray="5 4"/>
          <rect x="242" y="160" width="122" height="24" rx="6" fill="var(--amber-bg)" stroke="var(--amber-border)"/>
          <text x="303" y="176" text-anchor="middle" fill="var(--amber)" font-size="10" font-weight="700" font-family="JetBrains Mono">2025-07-01 Clamp</text>

          <!-- Block 1: Has Open Slot -->
          <rect x="330" y="48" width="218" height="96" rx="10" fill="var(--emerald-bg)" stroke="var(--emerald-border)" stroke-width="1.4"/>
          <text x="344" y="70" fill="var(--emerald)" font-size="11" font-weight="700" font-family="JetBrains Mono">Block #1 (Days 64..127)</text>
          <text x="344" y="90" fill="var(--text-primary)" font-size="11" font-family="JetBrains Mono">maxRem = 150,000 g ✓</text>
          <text x="344" y="108" fill="var(--text-secondary)" font-size="11" font-family="Inter">${lang === 'vn' ? 'Tìm ngày đầu tiên ≥ 15kg' : 'Scan inside block → Book slot'}</text>
          <text x="344" y="128" fill="var(--emerald)" font-size="10.5" font-weight="600" font-family="Inter">${lang === 'vn' ? 'Giữ nguyên ô trống lẻ (backfill)' : 'Zero false skips on partial fills'}</text>

          <!-- Speed Comparison Card -->
          <rect x="572" y="48" width="192" height="96" rx="10" fill="var(--bg-card)" stroke="var(--cyan-border)" stroke-width="1.3"/>
          <text x="586" y="70" fill="var(--cyan)" font-size="11" font-weight="700" font-family="JetBrains Mono">BENCHMARK IMPACT</text>
          <text x="586" y="92" fill="var(--rose)" font-size="11" font-family="JetBrains Mono">Naive O(N²):  ~70s</text>
          <text x="586" y="111" fill="var(--amber)" font-size="11" font-family="JetBrains Mono">firstAvail:   5.50s (bug)</text>
          <text x="586" y="130" fill="var(--emerald)" font-size="11.5" font-weight="700" font-family="JetBrains Mono">dayBlock:     5.10s ✓</text>
        </svg>
      `,
      en: {
        title: '64-Day Bitmask dayBlock Calendar',
        subtitle: 'Exact O(1) 64-day fast-forward that fixes partial-fill bugs and hits 196k ops/s',
        problem: 'Under 1M-order load (AC-09), hubs saturate for thousands of days. Naive day-by-day scanning is O(N·K), while a single global <code>firstAvailable</code> pointer has a subtle bug: if heavy 30 kg parcels spill past Day 1 (20 kg left) and fill Day 2 to 0, a global pointer jumps over Day 1 and strands later 10 kg parcels on Day 3!',
        how: [
          'Partitions every hub calendar into 64-day blocks: <code>rem [64]int</code>, a <code>touched uint64</code> bitmask, and exact <code>maxRem int</code>.',
          'Skips an entire 64-day block in 1 check <strong>only when</strong> <code>touched == ^uint64(0)</code> (all 64 days initialized) <strong>AND</strong> <code>maxRem &lt; chargeableG</code>.',
          'For motorbike hubs, jumps clamp cleanly at <code>MergerDate (2025-07-01)</code> so pre-merger Bình Dương spillover always switches to the merged HCM hub.'
        ],
        tradeoff: 'Costs ~528 bytes per touched 64-day block in exchange for mathematically sound skipping, exact partial-slot backfilling, out-of-order date safety, and a faster 5.10s 1M-order runtime (beating the buggy shortcut by 0.40s!).',
        soundbite: '“We caught a real partial-fill bug in our first fast-forward pointer during AC audit, then replaced it with a 64-day bitmask block index that is both 100% exact and 0.40 seconds faster at 1M scale.”',
      },
      vn: {
        title: 'Lịch Kho Theo Khối 64 Ngày (dayBlock Bitmask)',
        subtitle: 'Nhảy cóc O(1) chính xác tuyệt đối, triệt tiêu lỗi bỏ sót ngày trống lẻ và đạt 196k đơn/giây',
        problem: 'Khi chạy 1 triệu đơn (AC-09), các kho bị đầy hàng nghìn ngày liên tiếp. Quét từng ngày bị O(N·K) rất chậm; còn dùng con trỏ toàn cục <code>firstAvailable</code> dính lỗi tinh vi: nếu Ngày 1 còn lẻ 20kg, các đơn nặng 30kg tràn sang lấp đầy Ngày 2 (0kg) làm con trỏ nhảy vượt qua Ngày 1 — khiến đơn nhẹ 10kg đến sau bị đẩy oan sang Ngày 3!',
        how: [
          'Chia lịch của mỗi kho thành từng khối 64 ngày gồm: <code>rem [64]int</code> (sức chứa còn lại), bitmask <code>touched uint64</code> (đánh dấu ngày đã khởi tạo), và <code>maxRem int</code> (sức chứa lớn nhất trong khối).',
          'Chỉ nhảy qua cả khối 64 ngày trong 1 lệnh kiểm tra khi <strong>đồng thời thỏa mãn</strong>: <code>touched == ^uint64(0)</code> (cả 64 ngày đã chạm tới) <strong>VÀ</strong> <code>maxRem &lt; chargeableG</code>.',
          'Với hub xe máy, bước nhảy luôn chặn lại tại mốc <code>2025-07-01</code> (Merger Day) để đơn tràn từ Bình Dương chuyển sang hub TP.HCM mới đúng luật.'
        ],
        tradeoff: 'Chỉ tốn ~528 byte cho mỗi khối 64 ngày có phát sinh đơn, đổi lại không bao giờ bỏ sót chỗ trống lẻ (backfill), chịu được đơn gửi lệch ngày, và rút thời gian 1M đơn từ 5,50s xuống còn 5,10s.',
        soundbite: '“Khi audit các AC, chúng tôi phát hiện lỗi bỏ sót chỗ trống lẻ ở con trỏ firstAvailable và thay bằng cấu trúc khối 64 ngày dùng bitmask — vừa chính xác 100%, vừa nhanh hơn 0,40 giây ở mốc 1 triệu đơn.”',
      },
    },
    {
      key: 'adr-04-05',
      badge: 'ADR-04 & 05',
      badgeCls: 'badge-amber',
      diagram: (lang) => `
        <svg class="adr-diagram-svg" viewBox="0 0 780 176" role="img" aria-label="Generic BoardLookup[T] Temporal Timeline">
          <defs>
            <marker id="aAmb" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 1L10 5L0 9z" fill="var(--amber)"/></marker>
          </defs>
          <line x1="36" y1="88" x2="744" y2="88" stroke="var(--border-strong)" stroke-width="3"/>
          <!-- Timeline Nodes -->
          <circle cx="90" cy="88" r="8" fill="var(--bg-card)" stroke="var(--cyan)" stroke-width="2.5"/>
          <text x="90" y="114" text-anchor="middle" fill="var(--text-primary)" font-size="11" font-weight="700" font-family="JetBrains Mono">2025-06-28</text>
          <text x="90" y="130" text-anchor="middle" fill="var(--text-secondary)" font-size="10" font-family="JetBrains Mono">P 21050 / D 19707</text>

          <circle cx="245" cy="88" r="8" fill="var(--amber-bg)" stroke="var(--amber)" stroke-width="2.5"/>
          <text x="245" y="114" text-anchor="middle" fill="var(--amber)" font-size="11" font-weight="700" font-family="JetBrains Mono">2025-07-01</text>
          <text x="245" y="130" text-anchor="middle" fill="var(--text-secondary)" font-size="10" font-family="Inter">Merger Cap Board</text>

          <circle cx="400" cy="88" r="9" fill="var(--emerald-bg)" stroke="var(--emerald)" stroke-width="2.5"/>
          <text x="400" y="114" text-anchor="middle" fill="var(--emerald)" font-size="11" font-weight="700" font-family="JetBrains Mono">2025-07-07</text>
          <text x="400" y="130" text-anchor="middle" fill="var(--text-secondary)" font-size="10" font-family="JetBrains Mono">P 19906 / D 20480</text>

          <circle cx="555" cy="88" r="8" fill="var(--bg-card)" stroke="var(--cyan)" stroke-width="2.5"/>
          <text x="555" y="114" text-anchor="middle" fill="var(--text-primary)" font-size="11" font-weight="700" font-family="JetBrains Mono">2025-09-01</text>
          <text x="555" y="130" text-anchor="middle" fill="var(--text-secondary)" font-size="10" font-family="Inter">Roads + Fuel Board</text>

          <circle cx="695" cy="88" r="8" fill="var(--violet-bg)" stroke="var(--violet)" stroke-width="2.5"/>
          <text x="695" y="114" text-anchor="middle" fill="var(--violet-text)" font-size="11" font-weight="700" font-family="JetBrains Mono">Today (Sync)</text>
          <text x="695" y="130" text-anchor="middle" fill="var(--text-secondary)" font-size="10" font-family="JetBrains Mono">Live Petrolimex</text>

          <!-- Query Callout -->
          <rect x="292" y="14" width="224" height="32" rx="8" fill="var(--amber-bg)" stroke="var(--amber-border)"/>
          <text x="404" y="34" text-anchor="middle" fill="var(--amber)" font-size="11" font-weight="700" font-family="JetBrains Mono">created_at = 2025-07-12</text>
          <line x1="404" y1="46" x2="400" y2="75" stroke="var(--amber)" stroke-width="2" marker-end="url(#aAmb)"/>
          <text x="404" y="160" text-anchor="middle" fill="var(--text-muted)" font-size="11" font-family="Inter">${lang === 'vn' ? 'sort.Search O(log B) → chọn bảng mới nhất có effective_from ≤ created_at (không phụ thuộc đồng hồ hệ thống)' : 'sort.Search O(log B) → latest board with effective_from ≤ created_at (100% deterministic historical replay)'}</text>
        </svg>
      `,
      en: {
        title: 'Generic BoardLookup[T] & Replay-Safe Core',
        subtitle: 'One reusable time-versioned lookup for fuel, capacity, and any future dated policy',
        problem: 'Fuel prices and hub capacities change over time, and historical orders must always replay with the exact board active on their <code>created_at</code> date — never today’s wall clock.',
        how: [
          'Implemented one generic Go struct <code>BoardLookup[T]</code> (<code>internal/data/board.go</code>) sorted ascending by <code>effective_from</code>.',
          '<code>Lookup(orderDate)</code> runs <code>sort.Search</code> in O(log B) to find the rightmost board where <code>Date &lt;= orderDate</code> (returning <code>nil</code> → <code>NO_PRICE_BOARD</code> if earlier than all boards).',
          'Both <code>FuelPrices</code> and <code>HubCapacity</code> share this single primitive; core pricing/dispatch never calls <code>time.Now()</code>.'
        ],
        tradeoff: 'Tiny O(log B) binary search per lookup (~20 ns) in exchange for zero duplicated date-lookup code, 100% deterministic replays, and instant extensibility: if judges ask for date-versioned fee tables in the live test, we just wrap <code>FeesConfig</code> in <code>BoardLookup[FeesConfig]</code>!',
        soundbite: '“Our core engine is a pure time machine driven solely by created_at — and because BoardLookup[T] is generic, date-versioning any new rule during the live change test takes 5 lines.”',
      },
      vn: {
        title: 'BoardLookup[T] Tổng Quát & Lõi Tái Lập Theo Thời Gian',
        subtitle: 'Một cấu trúc tra cứu theo ngày hiệu lực dùng chung cho giá xăng, sức chứa kho và mọi bảng luật tương lai',
        problem: 'Giá xăng và sức chứa kho thay đổi theo từng mốc thời gian; đơn hàng quá khứ (ví dụ tháng 6/2025) khi chạy lại vào năm 2026 vẫn phải ra đúng giá lịch sử theo <code>created_at</code>, tuyệt đối không phụ thuộc ngày hiện tại.',
        how: [
          'Thiết kế 1 kiểu generic Go duy nhất <code>BoardLookup[T]</code> lưu danh sách bảng đã sắp xếp theo <code>effective_from</code>.',
          'Hàm <code>Lookup(orderDate)</code> dùng tìm kiếm nhị phân <code>sort.Search</code> O(log B) lấy bảng mới nhất có <code>Date &lt;= orderDate</code> (nếu trước bảng đầu tiên → trả <code>nil</code> → từ chối <code>NO_PRICE_BOARD</code>).',
          'Cả <code>FuelPrices</code> lẫn <code>HubCapacity</code> dùng chung 1 hàm này; lõi tính giá & điều phối hoàn toàn không gọi <code>time.Now()</code>.'
        ],
        tradeoff: 'Chi phí tìm kiếm nhị phân cực nhỏ (~20 ns) nhưng loại bỏ hoàn toàn code lặp, đảm bảo tái lập lịch sử chính xác 100%, và nếu giám khảo yêu cầu đổi bảng cước theo ngày trong bài sửa luật 10 phút thì chỉ cần bọc <code>FeesConfig</code> bằng <code>BoardLookup[FeesConfig]</code>.',
        soundbite: '“Lõi tính giá của chúng tôi giống như cỗ máy thời gian chạy thuần theo created_at — và nhờ BoardLookup[T] dùng generics, việc phiên-bản-hóa bất kỳ bảng giá nào chỉ tốn vài dòng code.”',
      },
    },
    {
      key: 'adr-07',
      badge: 'ADR-07',
      badgeCls: 'badge-cyan',
      diagram: (lang) => `
        <svg class="adr-diagram-svg" viewBox="0 0 780 186" role="img" aria-label="Lazy Dijkstra and Symmetric Pair Cache">
          <defs>
            <marker id="aCy7" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 1L10 5L0 9z" fill="var(--cyan)"/></marker>
          </defs>
          <!-- Graph side -->
          <rect x="14" y="14" width="380" height="158" rx="10" fill="var(--bg-card)" stroke="var(--border)"/>
          <text x="28" y="34" fill="var(--cyan)" font-size="10.5" font-weight="700" font-family="JetBrains Mono">ORDER-0020 · DIJKSTRA MIN-HEAP</text>
          <line x1="76" y1="74" x2="320" y2="74" stroke="var(--rose)" stroke-width="2" stroke-dasharray="5 4"/>
          <rect x="150" y="54" width="96" height="18" rx="9" fill="var(--rose-bg)" stroke="var(--rose-border)"/>
          <text x="198" y="66.5" text-anchor="middle" fill="var(--rose)" font-size="9.5" font-weight="700" font-family="JetBrains Mono">120km direct</text>

          <line x1="76" y1="74" x2="198" y2="136" stroke="var(--cyan)" stroke-width="3"/>
          <line x1="198" y1="136" x2="320" y2="74" stroke="var(--cyan)" stroke-width="3"/>
          <rect x="94" y="102" width="46" height="18" rx="9" fill="var(--cyan-bg)" stroke="var(--cyan-border)"/>
          <text x="117" y="114.5" text-anchor="middle" fill="var(--cyan)" font-size="9.5" font-weight="700" font-family="JetBrains Mono">85km</text>
          <rect x="256" y="102" width="46" height="18" rx="9" fill="var(--cyan-bg)" stroke="var(--cyan-border)"/>
          <text x="279" y="114.5" text-anchor="middle" fill="var(--cyan)" font-size="9.5" font-weight="700" font-family="JetBrains Mono">25km</text>

          <circle cx="76" cy="74" r="10" fill="var(--emerald)"/><text x="76" y="100" text-anchor="middle" fill="var(--text-primary)" font-size="10.5" font-weight="600">Bình Phước</text>
          <circle cx="198" cy="136" r="10" fill="var(--amber)"/><text x="198" y="160" text-anchor="middle" fill="var(--text-primary)" font-size="10.5" font-weight="600">Bình Dương</text>
          <circle cx="320" cy="74" r="10" fill="var(--cyan)"/><text x="320" y="100" text-anchor="middle" fill="var(--text-primary)" font-size="10.5" font-weight="600">Đồng Nai</text>

          <line x1="394" y1="93" x2="432" y2="93" stroke="var(--cyan)" stroke-width="2" marker-end="url(#aCy7)"/>

          <!-- Symmetric Cache side -->
          <rect x="436" y="14" width="330" height="158" rx="10" fill="var(--cyan-bg)" stroke="var(--cyan-border)"/>
          <text x="454" y="38" fill="var(--cyan)" font-size="11" font-weight="700" font-family="JetBrains Mono">SYMMETRIC CACHE · key = min|max</text>
          <rect x="454" y="52" width="294" height="34" rx="6" fill="var(--bg-card)" stroke="var(--cyan-border)"/>
          <text x="601" y="73" text-anchor="middle" fill="var(--text-primary)" font-size="11" font-weight="700" font-family="JetBrains Mono">"bình phước|đồng nai" → 110 km</text>
          <text x="454" y="108" fill="var(--emerald)" font-size="11.5" font-weight="600" font-family="Inter">✓ A → B: ${lang === 'vn' ? 'Tính 1 lần bằng Dijkstra' : 'Solved once via min-heap Dijkstra'}</text>
          <text x="454" y="129" fill="var(--emerald)" font-size="11.5" font-weight="600" font-family="Inter">✓ B → A: ${lang === 'vn' ? 'Trúng cache O(1) miễn phí!' : 'Instant O(1) cache hit for free!'}</text>
          <text x="454" y="152" fill="var(--text-secondary)" font-size="11" font-family="Inter">${lang === 'vn' ? '(Lưu cả -1 nếu không có đường để khỏi tìm lại)' : '(Caches -1 for unreachable islands like Phú Quốc too)'}</text>
        </svg>
      `,
      en: {
        title: 'Lazy Dijkstra + Symmetric Pair Cache',
        subtitle: 'Solve every undirected depot pair at most once; reuse both directions in O(1)',
        problem: 'From 2025-09-01 (AC-10), distance rules require shortest-path routing on the road graph — including multi-hop shortcuts like Bình Phước → Bình Dương → Đồng Nai (110 km beating the 120 km direct road). Running Dijkstra on 1,000,000 orders would waste massive CPU.',
        how: [
          'Uses a standard min-heap Dijkstra (<code>container/heap</code>) on the undirected adjacency list built from <code>roads.json</code>.',
          'Normalizes every lookup key as sorted <code>min(a,b) + "|" + max(a,b)</code> so solving <code>A → B</code> automatically caches <code>B → A</code>.',
          'Unreachable pairs (like Phú Quốc → HCM) also cache <code>-1</code> so repeated <code>NO_ROUTE</code> orders return in O(1).'
        ],
        tradeoff: 'In the single-run CLI, lazy caching avoids upfront O(V³) Floyd-Warshall cost when only a few routes appear. At 20M orders/day across stateless worker nodes, we switch to a tiny read-only precomputed Floyd-Warshall matrix at boot so workers need zero cache locks.',
        soundbite: '“Because Vietnam’s road graph is undirected, sorting the cache key as min|max halves our Dijkstra work and turns 99.99% of 1M orders into O(1) map hits.”',
      },
      vn: {
        title: 'Dijkstra Lười + Bộ Nhớ Đệm Đối Xứng (min|max)',
        subtitle: 'Mỗi cặp kho chỉ chạy Dijkstra tối đa 1 lần; chiều ngược lại tự động trúng cache O(1)',
        problem: 'Từ 01/09/2025 (AC-10), hệ thống phải tìm đường đi ngắn nhất trên đồ thị đường bộ — kể cả đường vòng ngắn hơn đường thẳng (như Bình Phước → Bình Dương → Đồng Nai = 110km ngắn hơn đường thẳng 120km). Chạy lại Dijkstra cho 1 triệu đơn sẽ cực kỳ lãng phí CPU.',
        how: [
          'Dùng Dijkstra với hàng đợi ưu tiên min-heap (<code>container/heap</code>) trên đồ thị vô hướng đọc từ <code>roads.json</code>.',
          'Chuẩn hóa khóa cache theo thứ tự chữ cái <code>min(a,b) + "|" + max(a,b)</code>: tính xong chiều <code>A → B</code> thì chiều <code>B → A</code> có sẵn ngay!',
          'Các cặp không có đường đi (như đảo Phú Quốc → TP.HCM) cũng được cache giá trị <code>-1</code> để các đơn <code>NO_ROUTE</code> sau trả về tức thì.'
        ],
        tradeoff: 'Trong CLI chạy một lần, cache lười giúp không phải tính trước O(V³) cho những tuyến không có đơn. Khi mở rộng lên 20 triệu đơn/ngày trên nhiều máy stateless, ta chuyển sang ma trận Floyd-Warshall chỉ-đọc nạp lúc khởi động để không cần lock.',
        soundbite: '“Vì đồ thị đường bộ là vô hướng, chỉ cần sắp xếp khóa cache theo dạng min|max là giảm một nửa số lần chạy Dijkstra và biến 99,99% trong 1 triệu đơn thành tra cứu O(1).”',
      },
    },
    {
      key: 'adr-09-13',
      badge: 'ADR-09 & 13',
      badgeCls: 'badge-violet',
      diagram: (lang) => `
        <svg class="adr-diagram-svg" viewBox="0 0 780 186" role="img" aria-label="Untyped RawOrder Priority and Raw Byte Cache">
          <!-- Left: AC-04 Priority Funnel -->
          <rect x="14" y="14" width="360" height="158" rx="10" fill="var(--bg-card)" stroke="var(--violet-border)"/>
          <text x="28" y="34" fill="var(--violet-text)" font-size="10.5" font-weight="700" font-family="JetBrains Mono">ADR-09 · UNTYPED interface{} PARSING</text>
          <text x="28" y="54" fill="var(--text-secondary)" font-size="11" font-family="JetBrains Mono">{"created_at":"2025-06-20","weight_g":"abc"}</text>
          <rect x="28" y="66" width="332" height="24" rx="5" fill="var(--emerald-bg)" stroke="var(--emerald-border)"/>
          <text x="38" y="82" fill="var(--emerald)" font-size="11" font-weight="600" font-family="JetBrains Mono">1. NO_PRICE_BOARD  ← fires FIRST ✓</text>
          <rect x="28" y="96" width="332" height="22" rx="5" fill="var(--bg-input)" stroke="var(--border)"/>
          <text x="38" y="111" fill="var(--text-muted)" font-size="10.5" font-family="JetBrains Mono">2. UNKNOWN_PROVINCE → 3. MISSING_DISTRICT</text>
          <rect x="28" y="124" width="332" height="22" rx="5" fill="var(--bg-input)" stroke="var(--border)"/>
          <text x="38" y="139" fill="var(--text-muted)" font-size="10.5" font-family="JetBrains Mono">4. BAD_WEIGHT → 5. BAD_DIMENSIONS</text>
          <text x="28" y="162" fill="var(--rose)" font-size="10" font-family="Inter">${lang === 'vn' ? '(Nếu dùng int chuẩn, json.Unmarshal sẽ crash sớm trước bước 1!)' : '(Strict *int would crash during json.Unmarshal before step 1!)'}</text>

          <!-- Right: GC Pointer Pressure -->
          <rect x="394" y="14" width="372" height="158" rx="10" fill="var(--bg-card)" stroke="var(--emerald-border)"/>
          <text x="410" y="34" fill="var(--emerald)" font-size="10.5" font-weight="700" font-family="JetBrains Mono">ADR-13 · RAW []byte DEDUPE CACHE (1M ORDERS)</text>
          <rect x="410" y="50" width="340" height="44" rx="7" fill="var(--rose-bg)" stroke="var(--rose-border)"/>
          <text x="422" y="68" fill="var(--rose)" font-size="11" font-weight="700" font-family="JetBrains Mono">✕ map[string]QuoteOutput</text>
          <text x="422" y="85" fill="var(--text-secondary)" font-size="11" font-family="Inter">${lang === 'vn' ? '10 con trỏ/struct × 1M = 10.000.000 con trỏ GC phải quét!' : '10 pointers/struct × 1M = 10,000,000 heap pointers for GC!'}</text>

          <rect x="410" y="106" width="340" height="52" rx="7" fill="var(--emerald-bg)" stroke="var(--emerald-border)"/>
          <text x="422" y="125" fill="var(--emerald)" font-size="11" font-weight="700" font-family="JetBrains Mono">✓ map[string][]byte (flat JSON)</text>
          <text x="422" y="143" fill="var(--text-primary)" font-size="11" font-family="Inter">${lang === 'vn' ? '0 con trỏ nội bộ → GC lướt qua tức thì, trùng lặp chỉ ~240 ns!' : '0 interior pointers → near-zero GC pauses, ~240 ns dup flip!'}</text>
        </svg>
      `,
      en: {
        title: 'Untyped RawOrder & Raw-Byte Dedupe Cache',
        subtitle: 'Strict AC-04 error precedence without unmarshal crashes + GC-friendly 1M caching',
        problem: 'Two subtle Go traps: (1) Strict typed JSON fields crash on invalid types like <code>"weight_g": "abc"</code> before higher-priority AC-04 rules like <code>NO_PRICE_BOARD</code> can run. (2) Caching 1M <code>QuoteOutput</code> structs with 10 pointer fields creates 10M pointers for Go’s GC to trace.',
        how: [
          '<code>RawOrder</code> declares <code>WeightG</code> and dimensions as <code>interface{}</code>, letting <code>ValidateOrder</code> enforce AC-04 checks in exact 1→5 priority order.',
          'The deduplication cache stores already-serialized JSON bytes (<code>map[string][]byte</code>) instead of Go structs.',
          'On a duplicate hit, we simply flip <code>"duplicate":false</code> → <code>"duplicate":true</code> and emit the exact first-seen quote.'
        ],
        tradeoff: 'Duplicates pay ~240 ns to flip the flag, while 98%+ unique orders in a 1M stream avoid millions of heap pointers and keep Go garbage collection pauses below 1 ms.',
        soundbite: '“Keeping RawOrder untyped protects AC-04 validation priority, and storing flat []byte JSON in the dedupe cache eliminates 10 million GC pointers at 1M-order scale.”',
      },
      vn: {
        title: 'RawOrder Kiểu Động & Cache Byte Thô ([]byte)',
        subtitle: 'Bảo toàn thứ tự lỗi AC-04 và giảm 10 triệu con trỏ cho Garbage Collector ở mốc 1 triệu đơn',
        problem: 'Hai cái bẫy tinh vi trong Go: (1) Nếu khai báo <code>weight_g int</code>, JSON sai kiểu như <code>"weight_g": "abc"</code> sẽ làm <code>json.Unmarshal</code> chết ngay trước khi kịp kiểm tra lỗi ưu tiên cao hơn là <code>NO_PRICE_BOARD</code>. (2) Cache 1 triệu struct <code>QuoteOutput</code> (mỗi struct có 10 con trỏ) tạo ra 10 triệu con trỏ khiến GC của Go phải quét rất nặng.',
        how: [
          '<code>RawOrder</code> dùng <code>interface{}</code> cho khối lượng và kích thước, nhờ đó <code>ValidateOrder</code> luôn kiểm tra đủ 5 bước AC-04 theo đúng thứ tự ưu tiên 1→5.',
          'Bộ đệm chống trùng đơn lưu thẳng chuỗi JSON đã encode (<code>map[string][]byte</code>) thay vì lưu struct.',
          'Khi gặp đơn trùng <code>order_id</code>, chỉ cần bật cờ <code>"duplicate":true</code> từ bản lưu đầu tiên mà không đụng tới sức chứa kho.'
        ],
        tradeoff: 'Đơn trùng tốn thêm ~240 ns để sửa cờ, đổi lại hơn 98% đơn mới trong tệp 1 triệu đơn không tạo rác con trỏ, giữ thời gian dừng GC dưới 1 ms.',
        soundbite: '“Dùng interface{} giúp thứ tự ưu tiên lỗi AC-04 luôn chuẩn xác, còn lưu []byte phẳng trong dedupe cache giúp loại bỏ 10 triệu con trỏ GC khi chạy 1 triệu đơn.”',
      },
    },
    {
      key: 'adr-12-14',
      badge: 'ADR-12 & 14',
      badgeCls: 'badge-emerald',
      diagram: (lang) => `
        <svg class="adr-diagram-svg" viewBox="0 0 780 186" role="img" aria-label="Pure Integer Money and Isolated Web UI">
          <!-- Left: Int vs Float -->
          <rect x="14" y="14" width="366" height="158" rx="10" fill="var(--bg-card)" stroke="var(--emerald-border)"/>
          <text x="28" y="34" fill="var(--emerald)" font-size="10.5" font-weight="700" font-family="JetBrains Mono">ADR-12 · PURE INTEGER MONEY MATH</text>
          <rect x="28" y="50" width="338" height="42" rx="6" fill="var(--rose-bg)" stroke="var(--rose-border)"/>
          <text x="40" y="68" fill="var(--rose)" font-size="11" font-weight="700" font-family="JetBrains Mono">✕ float64: floor(35000 * 0.03)</text>
          <text x="40" y="84" fill="var(--text-secondary)" font-size="10.5" font-family="JetBrains Mono">IEEE-754 drift → 1049.9999999 → 1049 VND!</text>
          <rect x="28" y="104" width="338" height="52" rx="6" fill="var(--emerald-bg)" stroke="var(--emerald-border)"/>
          <text x="40" y="124" fill="var(--emerald)" font-size="11" font-weight="700" font-family="JetBrains Mono">✓ int: (base * pct) / 100</text>
          <text x="40" y="144" fill="var(--text-primary)" font-size="10.5" font-family="JetBrains Mono">(35000 * 3) / 100 = 1050 VND · Exact 100%</text>

          <!-- Right: Isolated UI Track -->
          <rect x="400" y="14" width="366" height="158" rx="10" fill="var(--bg-card)" stroke="var(--cyan-border)"/>
          <text x="414" y="34" fill="var(--cyan)" font-size="10.5" font-weight="700" font-family="JetBrains Mono">ADR-14 · DUAL-TRACK ISOLATION</text>
          <rect x="414" y="50" width="338" height="36" rx="6" fill="var(--emerald-bg)" stroke="var(--emerald-border)"/>
          <text x="426" y="72" fill="var(--emerald)" font-size="11" font-weight="700" font-family="JetBrains Mono">CLI: ProcessOrder() → 0 trace branches</text>
          <rect x="414" y="96" width="338" height="36" rx="6" fill="var(--violet-bg)" stroke="var(--violet-border)"/>
          <text x="426" y="118" fill="var(--violet-text)" font-size="11" font-weight="700" font-family="JetBrains Mono">UI:  ProcessOrderWithTrace() → 6-stage JSON</text>
          <text x="414" y="154" fill="var(--cyan)" font-size="11" font-weight="600" font-family="Inter">✓ ${lang === 'vn' ? 'trace_test.go khóa chặt 22 ví dụ giống nhau 100%' : 'trace_test.go enforces byte-identical parity on all 22 examples'}</text>
        </svg>
      `,
      en: {
        title: 'Whole-Number Money & Isolated Web UI',
        subtitle: 'Zero IEEE-754 rounding surprises + zero-overhead separation between CLI and Demo UI',
        problem: 'Floating-point multiplication in money calculations can silently drift (e.g., <code>1049.99999998</code> floored to <code>1049</code> instead of <code>1050</code>). Meanwhile, sprinkling <code>if trace != nil</code> branches inside the CLI hot loop hurts 1M-order throughput.',
        how: [
          'All 3 roundings use pure integer arithmetic: volumetric <code>(L*W*H + 4) / 5</code>, extra blocks <code>(rem + step - 1) / step</code>, surcharge <code>(base * pct) / 100</code>, and half-up 1,000 VND via modulo <code>raw % 1000 >= 500</code>.',
          'The Web UI calls a dedicated <code>ProcessOrderWithTrace</code> wrapper in <code>internal/engine/trace.go</code> instead of polluting <code>Engine.ProcessOrder</code>.',
          '<code>trace_test.go</code> automatically verifies that both paths return identical <code>QuoteOutput</code> on every single worked example.'
        ],
        tradeoff: 'Maintaining a separate traced wrapper means updating two places when rules change, which is guarded immediately by our automated parity test suite.',
        soundbite: '“Never trust float64 with money, and never let presentation telemetry slow down a 1M-order hot loop — automated parity tests keep both tracks 100% locked together.”',
      },
      vn: {
        title: 'Tiền Tệ Số Nguyên & Tách Biệt Hoàn Toàn Web UI',
        subtitle: 'Tuyệt đối không sai số dấu phẩy động IEEE-754 và không ảnh hưởng tốc độ lõi CLI',
        problem: 'Nhân chia tiền bằng <code>float64</code> rất dễ bị lệch cực nhỏ (như <code>1049.9999998</code> làm tròn xuống thành <code>1049</code> thay vì <code>1050</code>). Đồng thời, nếu chèn nhánh <code>if trace != nil</code> vào vòng lặp chính thì hiệu năng 1 triệu đơn sẽ bị ảnh hưởng.',
        how: [
          'Cả 3 phép làm tròn đều viết bằng số nguyên thuần: trọng lượng quy đổi <code>(L*W*H + 4) / 5</code>, bước khối lượng thêm <code>(rem + step - 1) / step</code>, phụ phí <code>(base * pct) / 100</code>, và làm tròn 1.000đ bằng phép chia dư <code>raw % 1000 >= 500</code>.',
          'Web UI gọi hàm bọc riêng <code>ProcessOrderWithTrace</code> thay vì đụng vào vòng lặp nóng <code>Engine.ProcessOrder</code> của CLI.',
          'Bộ test <code>trace_test.go</code> tự động kiểm tra 22 ví dụ chuẩn để bảo đảm cả hai luồng ra kết quả giống hệt nhau từng byte.'
        ],
        tradeoff: 'Phải giữ đồng bộ 2 luồng khi sửa luật, nhưng đổi lại bài test tự động sẽ báo đỏ ngay nếu có bất kỳ sai lệch nào.',
        soundbite: '“Tuyệt đối không dùng float64 để tính tiền, và không bao giờ để telemetry giao diện làm chậm luồng CLI 1 triệu đơn — test đối chiếu tự động giữ 2 luồng luôn khớp 100%.”',
      },
    },
    {
      key: 'adr-16',
      badge: 'ADR-16',
      badgeCls: 'badge-violet',
      diagram: (lang) => `
        <svg class="adr-diagram-svg" viewBox="0 0 780 186" role="img" aria-label="LLM at the Edge, Deterministic Go at the Core">
          <defs>
            <marker id="aVi16" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 1L10 5L0 9z" fill="var(--violet)"/></marker>
            <marker id="aCy16" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 1L10 5L0 9z" fill="var(--cyan)"/></marker>
          </defs>
          <!-- Untrusted Messy Input -->
          <rect x="14" y="34" width="194" height="114" rx="10" fill="var(--amber-bg)" stroke="var(--amber-border)"/>
          <text x="28" y="56" fill="var(--amber)" font-size="10.5" font-weight="700" font-family="JetBrains Mono">UNTRUSTED EDGE</text>
          <text x="28" y="78" fill="var(--text-primary)" font-size="11" font-family="Inter">"230 Dai lo Binh Duong,</text>
          <text x="28" y="96" fill="var(--text-primary)" font-size="11" font-family="Inter">P. Phu Cuong, TDM, BD"</text>
          <text x="28" y="122" fill="var(--text-secondary)" font-size="10.5" font-family="Inter">${lang === 'vn' ? 'Viết tắt, thiếu dấu, chú thích' : 'Slang, no accents, landmarks'}</text>

          <line x1="208" y1="91" x2="244" y2="91" stroke="var(--violet)" stroke-width="2" marker-end="url(#aVi16)"/>

          <!-- Gemini / Vertex AI Edge -->
          <rect x="248" y="24" width="234" height="134" rx="10" fill="var(--violet-bg)" stroke="var(--violet-border)" stroke-width="1.5"/>
          <text x="262" y="46" fill="var(--violet-text)" font-size="10.5" font-weight="700" font-family="JetBrains Mono">GEMINI FLASH EDGE PARSER</text>
          <text x="262" y="68" fill="var(--text-primary)" font-size="11" font-family="Inter">• Vertex AI ADC (OAuth2 refresh)</text>
          <text x="262" y="88" fill="var(--text-primary)" font-size="11" font-family="Inter">• or Google AI Studio API Key</text>
          <text x="262" y="108" fill="var(--text-primary)" font-size="11" font-family="Inter">• Strict JSON output + confidence</text>
          <text x="262" y="132" fill="var(--emerald)" font-size="10.5" font-weight="600" font-family="JetBrains Mono">No key? Clean 503 + UI disabled</text>

          <line x1="482" y1="91" x2="518" y2="91" stroke="var(--cyan)" stroke-width="2" marker-end="url(#aCy16)"/>

          <!-- Deterministic Go Core -->
          <rect x="522" y="24" width="244" height="134" rx="10" fill="var(--cyan-bg)" stroke="var(--cyan-border)" stroke-width="1.5"/>
          <text x="536" y="46" fill="var(--cyan)" font-size="10.5" font-weight="700" font-family="JetBrains Mono">DETERMINISTIC GO CORE</text>
          <text x="536" y="70" fill="var(--text-primary)" font-size="11" font-family="JetBrains Mono">{"province":"Bình Dương",</text>
          <text x="536" y="88" fill="var(--text-primary)" font-size="11" font-family="JetBrains Mono"> "district":"Thủ Dầu Một",</text>
          <text x="536" y="106" fill="var(--text-primary)" font-size="11" font-family="JetBrains Mono"> "ward":"Phú Cường"}</text>
          <text x="536" y="134" fill="var(--emerald)" font-size="10.5" font-weight="700" font-family="Inter">✓ ${lang === 'vn' ? 'Go tính giá & kho — AI không đoán tiền!' : 'Go owns all pricing, routing & hubs!'}</text>
        </svg>
      `,
      en: {
        title: 'Gemini / Vertex AI Messy Address Parser',
        subtitle: 'Probabilistic AI strictly at the input edge; deterministic Go owns every rule',
        problem: 'Real Vietnamese shippers type messy free-text addresses like <code>"45 Le Loi, gan cho Ben Thanh, Ben Nghe, Q1, SG"</code> or <code>"TDM, BD"</code> that rule-based prefix strippers alone cannot parse.',
        how: [
          '<code>POST /api/parse-address</code> calls Gemini Flash (auto-discovering Vertex AI ADC with OAuth2 token refresh + <code>x-goog-user-project</code>, or Google AI Studio API Key) with catalog-grounded prompt and strict JSON output.',
          'Returns structured <code>province / district / ward</code>, confidence level, list of cleaned tokens, and ambiguity warnings.',
          'Hands the structured address to the exact deterministic Go engine — and disables cleanly (HTTP 503 + dimmed button) whenever credentials are absent so offline judging never breaks.'
        ],
        tradeoff: 'An LLM call adds ~400–900 ms at the edge, so it is strictly opt-in for messy human text — never placed inside the 196k ops/sec structured CLI pipeline.',
        soundbite: '“We use AI only where language is fuzzy — parsing messy Vietnamese courier text at the edge — and never let an LLM hallucinate prices, rounding, or hub capacity.”',
      },
      vn: {
        title: 'Phân Tích Địa Chỉ Lộn Xộn Bằng Gemini / Vertex AI',
        subtitle: 'AI xác suất chỉ đứng ở biên đầu vào; lõi Go tất định quyết định toàn bộ giá & điều phối',
        problem: 'Khách gửi hàng thực tế ở Việt Nam thường gõ địa chỉ tự do như <code>"45 Le Loi, gan cho Ben Thanh, Ben Nghe, Q1, SG"</code> hay <code>"TDM, BD"</code> — bộ tách tiền tố thuần quy tắc không thể hiểu hết được.',
        how: [
          'Endpoint <code>POST /api/parse-address</code> gọi Gemini Flash (tự động nhận diện Vertex AI ADC kèm làm mới token OAuth2 hoặc dùng Google AI API Key) với prompt gắn danh mục tỉnh/phường chuẩn và ép trả về JSON.',
          'Trả về đầy đủ <code>province / district / ward</code>, độ tin cậy, danh sách các cụm từ đã làm sạch và cảnh báo mơ hồ.',
          'Chuyển địa chỉ sạch đó sang lõi Go tất định để báo giá — và tự động tắt gọn (HTTP 503 + làm mờ nút) khi không có key để không bao giờ lỗi lúc chấm offline.'
        ],
        tradeoff: 'Gọi LLM tốn ~400–900 ms nên chỉ bật theo nhu cầu cho văn bản tự do ở giao diện, tuyệt đối không đưa vào luồng CLI 196k đơn/giây.',
        soundbite: '“Chúng tôi chỉ dùng AI ở nơi ngôn ngữ mơ hồ là chuẩn hóa địa chỉ Việt Nam ngoài biên — tuyệt đối không để LLM tự đoán giá tiền, làm tròn hay sức chứa kho.”',
      },
    },
    {
      key: 'fuelsync',
      badge: 'internal/fuelsync',
      badgeCls: 'badge-emerald',
      diagram: (lang) => `
        <svg class="adr-diagram-svg" viewBox="0 0 780 186" role="img" aria-label="Boot-Time Live Fuel Sync Flow">
          <defs>
            <marker id="aEmF" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 1L10 5L0 9z" fill="var(--emerald)"/></marker>
            <marker id="aCyF" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 1L10 5L0 9z" fill="var(--cyan)"/></marker>
            <marker id="aAmF" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 1L10 5L0 9z" fill="var(--amber)"/></marker>
          </defs>
          <!-- Node 1: Boot -->
          <rect x="14" y="64" width="114" height="54" rx="8" fill="var(--bg-card)" stroke="var(--cyan-border)"/>
          <text x="71" y="88" text-anchor="middle" fill="var(--text-primary)" font-size="11" font-weight="700" font-family="JetBrains Mono">Engine Boot</text>
          <text x="71" y="105" text-anchor="middle" fill="var(--text-secondary)" font-size="10" font-family="JetBrains Mono">SyncIfStale()</text>

          <line x1="128" y1="91" x2="158" y2="91" stroke="var(--cyan)" stroke-width="2" marker-end="url(#aCyF)"/>

          <!-- Decision: latest == today? -->
          <polygon points="222,48 286,91 222,134 158,91" fill="var(--bg-card)" stroke="var(--amber)" stroke-width="1.6"/>
          <text x="222" y="88" text-anchor="middle" fill="var(--text-primary)" font-size="10.5" font-weight="700">latest ==</text>
          <text x="222" y="102" text-anchor="middle" fill="var(--text-primary)" font-size="10.5" font-weight="700">today?</text>

          <!-- YES branch (top) -->
          <path d="M 222 48 L 222 24 L 624 24 L 624 62" fill="none" stroke="var(--emerald)" stroke-width="1.8" marker-end="url(#aEmF)"/>
          <rect x="318" y="12" width="214" height="22" rx="11" fill="var(--emerald-bg)" stroke="var(--emerald-border)"/>
          <text x="425" y="26.5" text-anchor="middle" fill="var(--emerald)" font-size="10" font-weight="700" font-family="JetBrains Mono">YES → 0 HTTP calls (&lt;0.1 ms)</text>

          <!-- NO branch (middle) -->
          <line x1="286" y1="91" x2="322" y2="91" stroke="var(--cyan)" stroke-width="2" marker-end="url(#aCyF)"/>
          <rect x="324" y="60" width="228" height="62" rx="8" fill="var(--cyan-bg)" stroke="var(--cyan-border)"/>
          <text x="438" y="81" text-anchor="middle" fill="var(--cyan)" font-size="10.5" font-weight="700" font-family="JetBrains Mono">GET Petrolimex &lt;tbody&gt; (3s)</text>
          <text x="438" y="99" text-anchor="middle" fill="var(--text-primary)" font-size="10.5" font-family="JetBrains Mono">RON 95 + DO 0,05S → .tmp rename</text>
          <text x="438" y="114" text-anchor="middle" fill="var(--text-secondary)" font-size="9.5" font-family="Inter">${lang === 'vn' ? 'Ghi nguyên tử vào fuel-prices.json' : 'Atomic append to fuel-prices.json'}</text>

          <line x1="552" y1="91" x2="584" y2="91" stroke="var(--emerald)" stroke-width="2" marker-end="url(#aEmF)"/>

          <!-- Fallback branch (bottom) -->
          <path d="M 438 122 L 438 158 L 624 158 L 624 120" fill="none" stroke="var(--amber)" stroke-width="1.7" stroke-dasharray="4 3" marker-end="url(#aAmF)"/>
          <rect x="352" y="146" width="246" height="22" rx="11" fill="var(--amber-bg)" stroke="var(--amber-border)"/>
          <text x="475" y="160.5" text-anchor="middle" fill="var(--amber)" font-size="10" font-weight="700" font-family="JetBrains Mono">${lang === 'vn' ? 'Lỗi/Offline → Giữ nguyên JSON cũ' : 'Error / Offline → Keep existing JSON'}</text>

          <!-- Final LoadAll -->
          <rect x="586" y="64" width="178" height="54" rx="8" fill="var(--emerald-bg)" stroke="var(--emerald-border)"/>
          <text x="675" y="88" text-anchor="middle" fill="var(--emerald)" font-size="11" font-weight="700" font-family="JetBrains Mono">data.LoadAll()</text>
          <text x="675" y="105" text-anchor="middle" fill="var(--text-primary)" font-size="10" font-family="Inter">${lang === 'vn' ? '2025 cũ vẫn nguyên vẹn!' : '2025 tests 100% untouched'}</text>
        </svg>
      `,
      en: {
        title: 'Boot-Time Live Vietnam Fuel Price Sync',
        subtitle: 'Stdlib-only startup component that keeps fuel-prices.json fresh with zero risk to offline or historical runs',
        problem: 'Fetching live fuel prices on every order would crush latency and break determinism, while scraping Cloudflare-gated sites (like PVOIL 403) fails reliably from a Go binary.',
        how: [
          'Standalone package <code>internal/fuelsync</code> runs once at boot in both <code>cmd/engine</code> and <code>cmd/web</code> before <code>data.LoadAll</code>.',
          'Checks the latest <code>effective_from</code> in <code>data/fuel-prices.json</code>: if already equal to today, skips network in <code>&lt; 0.1 ms</code>.',
          'If stale, fetches the open Petrolimex retail table (<code>webgia.com</code>, <strong>3s timeout</strong>), extracts Region 1 Petrol (<code>RON 95</code>) &amp; Diesel (<code>DO 0,05S</code>) from <code>&lt;tbody&gt;</code>, and atomically writes via <code>.tmp</code> + <code>os.Rename</code>. Any error leaves existing JSON untouched.'
        ],
        tradeoff: 'Appending today’s date strictly after <code>2025-09-01</code> means all 19 official 2025 worked examples remain 100% identical, while any order dated today automatically quotes real Vietnamese market diesel & petrol prices.',
        soundbite: '“It checks the JSON date once at boot, fetches real Petrolimex prices in under 3 seconds if stale, writes atomically, and silently falls back offline — zero impact on historical accuracy or 1M throughput.”',
      },
      vn: {
        title: 'Đồng Bộ Giá Xăng Dầu Việt Nam Trực Tuyến Lúc Khởi Động',
        subtitle: 'Thành phần độc lập chỉ dùng stdlib Go — tự động cập nhật fuel-prices.json an toàn tuyệt đối',
        problem: 'Gọi HTTP lấy giá xăng ở từng đơn hàng sẽ phá vỡ tốc độ lẫn tính tất định, còn trang bị chặn Cloudflare (như PVOIL trả 403) sẽ không thể đọc ổn định từ Go.',
        how: [
          'Gói tách biệt <code>internal/fuelsync</code> chạy duy nhất 1 lần lúc khởi động ở cả <code>cmd/engine</code> và <code>cmd/web</code>, ngay trước <code>data.LoadAll</code>.',
          'Kiểm tra ngày <code>effective_from</code> mới nhất trong <code>data/fuel-prices.json</code>: nếu đã là hôm nay, bỏ qua mạng ngay trong <code>&lt; 0,1 ms</code>.',
          'Nếu cũ hơn, gọi bảng giá bán lẻ Petrolimex công khai (<code>webgia.com</code>, <strong>timeout 3 giây</strong>), trích xuất Xăng <code>RON 95</code> & Dầu <code>DO 0,05S</code> Vùng 1 từ thẻ <code>&lt;tbody&gt;</code> và ghi nguyên tử qua file tạm <code>.tmp</code> + đổi tên. Mọi lỗi mạng/parse đều giữ nguyên file JSON cũ.'
        ],
        tradeoff: 'Vì ngày hôm nay nằm hoàn toàn sau mốc <code>2025-09-01</code>, cả 19 bộ test chính thức năm 2025 giữ nguyên 100%, trong khi đơn đặt hôm nay tự động tính theo giá xăng dầu thực tế của thị trường Việt Nam.',
        soundbite: '“Thành phần đồng bộ chỉ kiểm tra ngày 1 lần lúc khởi động, tự lấy giá Petrolimex thật với timeout 3 giây, ghi file nguyên tử và tự lùi về dữ liệu cũ khi mất mạng — không ảnh hưởng bài test lịch sử hay tốc độ 1 triệu đơn.”',
      },
    },
  ];

  function openAdrModalByKey(key) {
    const idx = ADR_DEEP_DIVES.findIndex((d) => d.key === key);
    if (idx >= 0) openAdrModalByIndex(idx);
  }

  function openAdrModalByIndex(idx) {
    state.adrModalIdx = idx;
    state.adrModalOpen = true;
    $('adrModalBackdrop')?.classList.remove('hidden');
    renderAdrModal();
  }

  function closeAdrModal() {
    state.adrModalOpen = false;
    $('adrModalBackdrop')?.classList.add('hidden');
  }

  function renderAdrModal() {
    if (!state.adrModalOpen) return;
    const item = ADR_DEEP_DIVES[state.adrModalIdx];
    if (!item) return;

    const lang = state.adrLang === 'vn' ? 'vn' : 'en';
    const copy = item[lang];
    const labels = lang === 'vn'
      ? {
          problem: 'Vấn đề cần giải quyết',
          how: 'Cách hoạt động bên trong',
          tradeoff: 'Đánh đổi kỹ thuật',
          soundbite: 'Câu trả lời ngắn gọn cho Hội đồng',
          prev: '← Thiết kế trước',
          next: 'Thiết kế tiếp →',
        }
      : {
          problem: 'The Problem',
          how: 'How It Works Under the Hood',
          tradeoff: 'Why This Trade-Off Wins',
          soundbite: 'Evaluator Q&A Soundbite',
          prev: '← Previous Design',
          next: 'Next Design →',
        };

    const badge = $('adrModalBadge');
    badge.className = `badge ${item.badgeCls}`;
    badge.textContent = item.badge;
    $('adrModalCounter').textContent = `${state.adrModalIdx + 1} / ${ADR_DEEP_DIVES.length}`;
    $('adrModalTitle').textContent = copy.title;
    $('adrModalSubtitle').textContent = copy.subtitle;

    document.querySelectorAll('[data-adr-lang]').forEach((btn) => {
      btn.classList.toggle('active', btn.dataset.adrLang === lang);
    });

    $('adrModalDiagram').innerHTML = item.diagram(lang);
    $('adrModalSections').innerHTML = `
      <div class="exp-card exp-amber">
        <div class="exp-card-title">⚡ ${esc(labels.problem)}</div>
        <p>${copy.problem}</p>
      </div>
      <div class="exp-card exp-cyan">
        <div class="exp-card-title">⚙ ${esc(labels.how)}</div>
        <ul>${copy.how.map((h) => `<li>${h}</li>`).join('')}</ul>
      </div>
      <div class="exp-card exp-emerald">
        <div class="exp-card-title">✓ ${esc(labels.tradeoff)}</div>
        <p>${copy.tradeoff}</p>
      </div>
    `;
    $('adrModalSoundbite').innerHTML = `
      <div class="adr-soundbite-lbl">💬 ${esc(labels.soundbite)}</div>
      <div class="adr-soundbite-txt">${esc(copy.soundbite)}</div>
    `;

    $('btnAdrPrev').textContent = labels.prev;
    $('btnAdrNext').textContent = labels.next;
  }

  document.addEventListener('DOMContentLoaded', init);
})();
