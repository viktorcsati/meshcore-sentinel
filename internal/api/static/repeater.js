(function () {
  const INTERVAL_PRESETS = [300, 600, 900, 1800, 3600, 7200, 14400, 21600, 43200, 86400];

  const repState = {
    list: [],
    selectedId: '',
    selectedOverview: null,
    hours: 24,
    history: [],
    settingsOpen: false,
    isNew: false,
  };

  function el(id) { return document.getElementById(id); }

  function fmtDurHours(h) {
    if (h == null || !isFinite(h)) return '—';
    if (h < 24) return h.toFixed(1) + 'h';
    const d = Math.floor(h / 24);
    const rem = Math.round(h % 24);
    return d + 'd ' + rem + 'h';
  }

  function fmtUptime(sec) {
    if (!sec || sec <= 0) return '—';
    const d = Math.floor(sec / 86400);
    const h = Math.floor((sec % 86400) / 3600);
    if (d > 0) return d + 'd ' + h + 'h';
    const m = Math.floor((sec % 3600) / 60);
    return h + 'h ' + m + 'm';
  }

  function fmtShortTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return iso;
    return d.toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false });
  }

  function fmtInterval(sec) {
    const s = Math.max(60, Number(sec) || 3600);
    if (s < 3600) return Math.round(s / 60) + 'm';
    if (s % 3600 === 0) return (s / 3600) + 'h';
    return Math.floor(s / 3600) + 'h ' + Math.round((s % 3600) / 60) + 'm';
  }

  function fmtNextTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return iso;
    const now = new Date();
    if (d.toDateString() === now.toDateString()) {
      return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false });
    }
    return fmtShortTime(iso);
  }

  function fmtCountdown(ms) {
    if (ms <= 0) return 'due now';
    if (ms < 60000) return 'in ' + Math.max(1, Math.ceil(ms / 1000)) + 's';
    if (ms < 3600000) return 'in ' + Math.floor(ms / 60000) + 'm';
    return 'in ' + Math.floor(ms / 3600000) + 'h ' + Math.floor((ms % 3600000) / 60000) + 'm';
  }

  function renderPollSchedule(ov) {
    const lastEl = el('rep-last-poll');
    const nextEl = el('rep-next-poll');
    if (!lastEl || !nextEl) return;
    if (!ov) {
      lastEl.textContent = 'Last poll: —';
      nextEl.textContent = 'Next poll: —';
      return;
    }
    lastEl.textContent = 'Last poll: ' + (ov.last_poll_at ? fmtShortTime(ov.last_poll_at) : '—');
    const every = 'Every ' + fmtInterval(ov.poll_interval_sec || 3600);
    if (!ov.enabled) {
      nextEl.textContent = 'Next poll: Paused · ' + every;
      return;
    }
    if (ov.next_poll_at) {
      const diffMs = new Date(ov.next_poll_at).getTime() - Date.now();
      if (!isFinite(diffMs)) {
        nextEl.textContent = 'Next poll: Pending · ' + every;
      } else if (diffMs <= 0) {
        nextEl.textContent = 'Next poll: Due now · ' + every;
      } else {
        nextEl.textContent = 'Next poll: ' + fmtNextTime(ov.next_poll_at) + ' (' + fmtCountdown(diffMs) + ') · ' + every;
      }
      return;
    }
    nextEl.textContent = 'Next poll: Pending · ' + every;
  }

  function statusPillInfo(status) {
    switch (status) {
      case 'surplus': return { cls: 'ok', label: 'SOLAR SUFFICIENT' };
      case 'marginal': return { cls: 'warn', label: 'MARGINAL DRAIN' };
      case 'deficit': return { cls: 'err', label: 'SOLAR DEFICIT' };
      default: return { cls: 'info', label: 'COLLECTING' };
    }
  }

  function fmtRouteLabel(ov) {
    if (!ov) return 'Direct (0 hops)';
    const mode = (ov.path_mode || 'direct').toLowerCase();
    if (mode === 'custom') return ov.path ? ('Custom (' + ov.path.replace(/,/g, '>') + ')') : 'Custom';
    if (mode === 'flood') return 'Flood';
    if (mode === 'radio') return 'Radio cached';
    return 'Direct (0 hops)';
  }

  function syncPathFieldVisibility() {
    const modeEl = el('rep-cfg-path-mode');
    const rowEl = el('rep-cfg-path-row');
    const pathEl = el('rep-cfg-path');
    if (!modeEl || !rowEl || !pathEl) return;
    const isCustom = modeEl.value === 'custom';
    rowEl.classList.toggle('hidden', !isCustom);
    pathEl.disabled = !isCustom;
  }

  function syncAuthFieldVisibility() {
    const authEl = el('rep-cfg-auth-mode');
    const rowEl = el('rep-cfg-password-row');
    const pwdEl = el('rep-cfg-password');
    if (!authEl || !rowEl || !pwdEl) return;
    const isPwd = authEl.value === 'password';
    rowEl.classList.toggle('hidden', !isPwd);
    pwdEl.disabled = !isPwd;
  }

  function syncIntervalFieldVisibility() {
    const presetEl = el('rep-cfg-interval-preset');
    const rowEl = el('rep-cfg-interval-custom-row');
    const minEl = el('rep-cfg-interval-min');
    if (!presetEl || !rowEl || !minEl) return;
    const isCustom = presetEl.value === 'custom';
    rowEl.classList.toggle('hidden', !isCustom);
    minEl.disabled = !isCustom;
  }

  function setFeedback(msg, kind) {
    const fb = el('rep-feedback');
    if (!fb) return;
    fb.textContent = msg || '';
    fb.className = 'msg-status' + (kind ? ' ' + kind : '');
  }

  function renderSelector() {
    const sel = el('rep-select');
    if (!sel) return;
    sel.replaceChildren();
    if (!repState.list.length) {
      const opt = document.createElement('option');
      opt.value = '';
      opt.textContent = 'No repeaters configured';
      sel.appendChild(opt);
      return;
    }
    repState.list.forEach(r => {
      const opt = document.createElement('option');
      opt.value = r.id;
      opt.textContent = (r.name || r.id) + (r.enabled ? '' : ' (paused)');
      sel.appendChild(opt);
    });
    if (!repState.selectedId || !repState.list.some(r => r.id === repState.selectedId)) {
      repState.selectedId = repState.list[0].id;
    }
    sel.value = repState.selectedId;
  }

  function renderKPIs(ov) {
    repState.selectedOverview = ov || null;
    renderPollSchedule(ov);
    if (!ov) {
      el('rep-kpi-volt').textContent = '—';
      el('rep-kpi-volt-sub').textContent = 'Add a repeater via + Add to begin monitoring.';
      el('rep-kpi-solar').textContent = '—';
      el('rep-kpi-solar-sub').textContent = 'Collecting baseline';
      el('rep-kpi-temp').textContent = '—';
      el('rep-kpi-temp-sub').textContent = '—';
      el('rep-kpi-rf').textContent = '—';
      el('rep-kpi-rf-sub').textContent = '—';
      return;
    }
    const fc = ov.forecast || {};
    const lat = ov.latest || null;
    const pill = statusPillInfo(fc.status);
    const pillEl = el('rep-status-pill');
    pillEl.className = 'pill ' + pill.cls;
    pillEl.textContent = pill.label;

    el('rep-freeze-pill').classList.toggle('hidden', !fc.freezing_charge_risk);
    if (ov.last_error) {
      setFeedback('Last poll warning: ' + ov.last_error, 'err');
    }

    if (fc.current_mv > 0) {
      let deltaText = 'Baseline collecting';
      if (fc.has_delta_24h) {
        const dVal = fc.delta_24h_mv || 0;
        const dSign = dVal >= 0 ? '+' : '';
        deltaText = `24h delta: ${dSign}${dVal} mV`;
      } else if (fc.has_delta_span) {
        const dVal = fc.delta_span_mv || 0;
        const dSign = dVal >= 0 ? '+' : '';
        const spanLbl = fc.span_hours >= 1
          ? (Number(fc.span_hours).toFixed(1) + 'h')
          : (Math.max(1, Math.round((fc.span_hours || 0) * 60)) + 'm');
        deltaText = `${spanLbl} delta: ${dSign}${dVal} mV`;
      }
      el('rep-kpi-volt').textContent = (fc.current_mv / 1000).toFixed(2) + ' V · ' + fc.current_soc_pct.toFixed(0) + '%';
      el('rep-kpi-volt-sub').textContent = `${deltaText} (${fc.current_mv} mV · ${fc.capacity_mah || 3200} mAh)`;
    } else {
      el('rep-kpi-volt').textContent = '—';
      el('rep-kpi-volt-sub').textContent = 'No battery sample recorded yet';
    }

    if (fc.estimated_empty_hours != null && fc.estimated_empty_hours > 0) {
      el('rep-kpi-solar').textContent = 'Empty ~' + fmtDurHours(fc.estimated_empty_hours);
      el('rep-kpi-solar-sub').textContent = (fc.predicted_empty_at ? ('Est: ' + fmtShortTime(fc.predicted_empty_at) + ' · ') : '') +
        (fc.est_load_ma > 0 ? (`Night load ~${fc.est_load_ma.toFixed(1)} mA`) : fc.summary || '');
    } else {
      el('rep-kpi-solar').textContent = fc.status === 'surplus'
        ? (`+${(fc.net_soc_per_day || 0).toFixed(1)}%/d`)
        : (fc.summary || 'Collecting');
      const parts = [];
      if (fc.zero_sun_autonomy_hours != null) parts.push('0-sun: ' + fmtDurHours(fc.zero_sun_autonomy_hours));
      if (fc.est_load_ma > 0) parts.push(`Load ~${fc.est_load_ma.toFixed(1)}mA (${fc.est_load_mw.toFixed(0)}mW)`);
      if (fc.day_gain_mah_per_day > 0) parts.push(`Solar +${fc.day_gain_mah_per_day.toFixed(0)} mAh/d`);
      el('rep-kpi-solar-sub').textContent = parts.length ? parts.join(' · ') : (fc.summary || 'Need 24h baseline');
    }

    if (fc.temp_current_c != null) {
      el('rep-kpi-temp').textContent = fc.temp_current_c.toFixed(1) + ' °C';
      if (fc.temp_min_24h_c != null && fc.temp_max_24h_c != null) {
        el('rep-kpi-temp-sub').textContent = `24h range: ${fc.temp_min_24h_c.toFixed(1)}°C .. ${fc.temp_max_24h_c.toFixed(1)}°C`;
      } else {
        el('rep-kpi-temp-sub').textContent = fc.freezing_charge_risk ? 'Warning: sub-zero Li-Ion charge risk' : 'Normal operating range';
      }
    } else {
      el('rep-kpi-temp').textContent = '—';
      el('rep-kpi-temp-sub').textContent = 'No temperature reading yet';
    }

    const routeLabel = fmtRouteLabel(ov);
    if (lat && lat.ok) {
      el('rep-kpi-rf').textContent = `SNR ${Number(lat.last_snr || 0).toFixed(1)} dB · ${lat.last_rssi || 0} dBm`;
      el('rep-kpi-rf-sub').textContent = `Path: ${routeLabel} · Uptime ${fmtUptime(lat.uptime_sec)} · ${fc.sample_count || 0} pts`;
    } else {
      el('rep-kpi-rf').textContent = routeLabel;
      el('rep-kpi-rf-sub').textContent = 'Awaiting successful RF reply';
    }
  }

  function renderSVGChart(containerId, hoverId, series, opts) {
    const box = el(containerId);
    const hoverEl = el(hoverId);
    if (!box) return;
    if (!series.length) {
      const empty = document.createElement('div');
      empty.className = 'empty';
      empty.textContent = 'No data points in this time window yet.';
      box.replaceChildren(empty);
      return;
    }

    const W = 560, H = 210, padL = 46, padR = 14, padT = 14, padB = 26;
    const plotW = W - padL - padR, plotH = H - padT - padB;

    let minY = opts.minY, maxY = opts.maxY;
    series.forEach(p => {
      if (p.y < minY) minY = p.y;
      if (p.y > maxY) maxY = p.y;
    });
    if (opts.forecast && opts.forecast.length) {
      opts.forecast.forEach(p => {
        if (p.y < minY) minY = p.y;
        if (p.y > maxY) maxY = p.y;
      });
    }
    if (maxY - minY < 0.2) { minY -= 0.1; maxY += 0.1; }

    let minT = series[0].t, maxT = series[series.length - 1].t;
    if (opts.forecast && opts.forecast.length) {
      const fLast = opts.forecast[opts.forecast.length - 1].t;
      if (fLast > maxT) maxT = fLast;
    }
    if (maxT <= minT) { minT -= 3600000; maxT += 3600000; }

    const sx = t => padL + ((t - minT) / (maxT - minT)) * plotW;
    const sy = y => padT + plotH - ((y - minY) / (maxY - minY)) * plotH;

    const svgNS = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(svgNS, 'svg');
    svg.setAttribute('viewBox', `0 0 ${W} ${H}`);
    svg.setAttribute('class', 'chart-svg');

    // Y gridlines
    for (let i = 0; i <= 4; i++) {
      const val = minY + ((maxY - minY) * i) / 4;
      const y = sy(val);
      const gl = document.createElementNS(svgNS, 'line');
      gl.setAttribute('x1', padL); gl.setAttribute('x2', W - padR);
      gl.setAttribute('y1', y); gl.setAttribute('y2', y);
      gl.setAttribute('class', 'chart-grid-line');
      svg.appendChild(gl);
      const lbl = document.createElementNS(svgNS, 'text');
      lbl.setAttribute('x', padL - 6); lbl.setAttribute('y', y + 3);
      lbl.setAttribute('text-anchor', 'end');
      lbl.setAttribute('class', 'chart-axis-text');
      lbl.textContent = val.toFixed(opts.decimals ?? 2) + opts.unit;
      svg.appendChild(lbl);
    }

    // X labels (start, mid, end)
    [minT, (minT + maxT) / 2, maxT].forEach((tVal, idx) => {
      const lbl = document.createElementNS(svgNS, 'text');
      lbl.setAttribute('x', sx(tVal));
      lbl.setAttribute('y', H - 6);
      lbl.setAttribute('text-anchor', idx === 0 ? 'start' : (idx === 2 ? 'end' : 'middle'));
      lbl.setAttribute('class', 'chart-axis-text');
      lbl.textContent = fmtShortTime(new Date(tVal).toISOString());
      svg.appendChild(lbl);
    });

    // Reference threshold line (e.g. 3.30V or 0°C)
    if (opts.refY != null && opts.refY >= minY && opts.refY <= maxY) {
      const ry = sy(opts.refY);
      const rl = document.createElementNS(svgNS, 'line');
      rl.setAttribute('x1', padL); rl.setAttribute('x2', W - padR);
      rl.setAttribute('y1', ry); rl.setAttribute('y2', ry);
      rl.setAttribute('class', 'chart-ref-line');
      rl.setAttribute('stroke', opts.refColor || '#ffb4ab');
      svg.appendChild(rl);
    }

    // Measured polyline
    const ptsStr = series.map(p => `${sx(p.t).toFixed(1)},${sy(p.y).toFixed(1)}`).join(' ');
    const line = document.createElementNS(svgNS, 'polyline');
    line.setAttribute('fill', 'none');
    line.setAttribute('stroke', opts.color || '#57f1db');
    line.setAttribute('stroke-width', '2');
    line.setAttribute('points', ptsStr);
    svg.appendChild(line);

    // Optional forecast dashed line
    if (opts.forecast && opts.forecast.length >= 2) {
      const fStr = opts.forecast.map(p => `${sx(p.t).toFixed(1)},${sy(p.y).toFixed(1)}`).join(' ');
      const fl = document.createElementNS(svgNS, 'polyline');
      fl.setAttribute('fill', 'none');
      fl.setAttribute('stroke', '#ffc640');
      fl.setAttribute('stroke-width', '1.8');
      fl.setAttribute('stroke-dasharray', '5 4');
      fl.setAttribute('points', fStr);
      svg.appendChild(fl);
    }

    // Points + hover inspection
    series.forEach(p => {
      const c = document.createElementNS(svgNS, 'circle');
      c.setAttribute('cx', sx(p.t).toFixed(1));
      c.setAttribute('cy', sy(p.y).toFixed(1));
      c.setAttribute('r', series.length > 72 ? '2.2' : '3.2');
      c.setAttribute('fill', opts.color || '#57f1db');
      c.addEventListener('mouseenter', () => {
        if (hoverEl) hoverEl.textContent = `${fmtShortTime(new Date(p.t).toISOString())} · ${p.label}`;
      });
      svg.appendChild(c);
    });

    box.replaceChildren(svg);
  }

  function renderCharts(ov, samples) {
    const fc = (ov && ov.forecast) || {};
    const okSamples = (samples || []).filter(s => s.ok && s.battery_mv > 0);
    const voltPts = okSamples.map(s => ({
      t: new Date(s.ts).getTime(),
      y: s.battery_mv / 1000,
      label: `${(s.battery_mv / 1000).toFixed(3)}V (${Number(s.soc_pct || 0).toFixed(0)}%)`,
    })).filter(p => !isNaN(p.t));

    let forecastPts = [];
    if (voltPts.length >= 2 && fc.net_mv_per_day && Math.abs(fc.net_mv_per_day) > 1 && fc.status !== 'collecting') {
      const last = voltPts[voltPts.length - 1];
      const horizonHours = Math.min(72, fc.estimated_empty_hours ? Math.max(12, fc.estimated_empty_hours) : 48);
      const endV = Math.max((ov.empty_mv || 3300) / 1000, Math.min((ov.full_mv || 4190) / 1000, last.y + (fc.net_mv_per_day / 1000) * (horizonHours / 24)));
      forecastPts = [
        { t: last.t, y: last.y },
        { t: last.t + horizonHours * 3600000, y: endV },
      ];
    }
    renderSVGChart('rep-chart-volt', 'rep-hover-volt', voltPts, {
      minY: ((ov && ov.empty_mv) || 3300) / 1000 - 0.05,
      maxY: ((ov && ov.full_mv) || 4190) / 1000 + 0.05,
      refY: ((ov && ov.empty_mv) || 3300) / 1000,
      refColor: '#ffb4ab',
      color: '#57f1db',
      unit: 'V',
      decimals: 2,
      forecast: forecastPts,
    });

    const tempPts = okSamples.filter(s => s.temp_c != null).map(s => ({
      t: new Date(s.ts).getTime(),
      y: Number(s.temp_c),
      label: `${Number(s.temp_c).toFixed(1)} °C`,
    })).filter(p => !isNaN(p.t));
    renderSVGChart('rep-chart-temp', 'rep-hover-temp', tempPts, {
      minY: 0,
      maxY: 25,
      refY: 0,
      refColor: '#60a5fa',
      color: '#ffc640',
      unit: '°C',
      decimals: 1,
    });
  }

  function populateForm(ov) {
    if (!ov || repState.isNew) {
      el('rep-form-title').textContent = 'Add New Repeater';
      el('rep-cfg-id').value = '';
      el('rep-cfg-id').disabled = false;
      el('rep-cfg-name').value = '';
      el('rep-cfg-pubkey').value = '';
      el('rep-cfg-auth-mode').value = 'acl';
      el('rep-cfg-password').value = '';
      el('rep-cfg-enabled').checked = true;
      el('rep-cfg-interval-preset').value = '3600';
      el('rep-cfg-interval-min').value = 60;
      el('rep-cfg-path-mode').value = 'direct';
      el('rep-cfg-path').value = '';
      el('rep-cfg-cap').value = 3200;
      el('rep-cfg-empty').value = 3300;
      el('rep-cfg-full').value = 4190;
      el('rep-cfg-ret').value = 365;
      syncAuthFieldVisibility();
      syncIntervalFieldVisibility();
      syncPathFieldVisibility();
      return;
    }
    el('rep-form-title').textContent = 'Repeater Settings: ' + (ov.name || ov.id);
    el('rep-cfg-id').value = ov.id || '';
    el('rep-cfg-id').disabled = true;
    el('rep-cfg-name').value = ov.name || '';
    el('rep-cfg-pubkey').value = ov.pubkey || '';
    el('rep-cfg-auth-mode').value = ov.auth_mode || (ov.has_password ? 'password' : 'acl');
    el('rep-cfg-password').value = '';
    el('rep-cfg-password').placeholder = ov.has_password ? 'Stored securely (leave blank to keep)' : 'Enter repeater admin password';
    el('rep-cfg-enabled').checked = !!ov.enabled;
    const intervalSec = ov.poll_interval_sec || 3600;
    if (INTERVAL_PRESETS.includes(intervalSec)) {
      el('rep-cfg-interval-preset').value = String(intervalSec);
      el('rep-cfg-interval-min').value = Math.max(5, Math.round(intervalSec / 60));
    } else {
      el('rep-cfg-interval-preset').value = 'custom';
      el('rep-cfg-interval-min').value = Math.max(5, Math.round(intervalSec / 60));
    }
    el('rep-cfg-path-mode').value = ov.path_mode || 'direct';
    el('rep-cfg-path').value = ov.path || '';
    el('rep-cfg-cap').value = ov.capacity_mah || 3200;
    el('rep-cfg-empty').value = ov.empty_mv || 3300;
    el('rep-cfg-full').value = ov.full_mv || 4190;
    el('rep-cfg-ret').value = ov.retention_days || 365;
    syncAuthFieldVisibility();
    syncIntervalFieldVisibility();
    syncPathFieldVisibility();
  }

  async function loadSelectedHistory() {
    const ov = repState.list.find(r => r.id === repState.selectedId) || null;
    if (!ov) {
      renderKPIs(null);
      renderCharts(null, []);
      return;
    }
    renderKPIs(ov);
    try {
      const r = await apiFetch(`/api/repeaters/${encodeURIComponent(ov.id)}/history?hours=${repState.hours}`);
      if (!r.ok) return;
      const data = await r.json();
      repState.history = Array.isArray(data.samples) ? data.samples : [];
      if (data.repeater) {
        renderKPIs(data.repeater);
        renderCharts(data.repeater, repState.history);
      }
    } catch (e) {}
  }

  window.loadRepeatersTab = async function () {
    try {
      const r = await apiFetch('/api/repeaters');
      if (!r.ok) return;
      const list = await r.json();
      repState.list = Array.isArray(list) ? list : [];
      renderSelector();
      if (repState.settingsOpen && !repState.isNew) {
        populateForm(repState.list.find(x => x.id === repState.selectedId));
      }
      await loadSelectedHistory();
    } catch (e) {}
  };

  function toggleSettings(open, asNew) {
    repState.settingsOpen = open;
    repState.isNew = !!asNew;
    el('rep-settings-panel').classList.toggle('hidden', !open);
    if (open) {
      populateForm(asNew ? null : repState.list.find(x => x.id === repState.selectedId));
    }
  }

  el('rep-select').addEventListener('change', e => {
    repState.selectedId = e.target.value;
    setFeedback('', '');
    loadSelectedHistory();
    if (repState.settingsOpen && !repState.isNew) {
      populateForm(repState.list.find(x => x.id === repState.selectedId));
    }
  });

  document.querySelectorAll('.rep-range').forEach(btn => btn.addEventListener('click', () => {
    document.querySelectorAll('.rep-range').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    repState.hours = parseInt(btn.dataset.hours || '168', 10);
    loadSelectedHistory();
  }));

  el('rep-poll-btn').addEventListener('click', async () => {
    if (!repState.selectedId) return;
    setFeedback('Polling repeater over LoRa...', '');
    try {
      const r = await apiFetch(`/api/repeaters/${encodeURIComponent(repState.selectedId)}/poll`, { method: 'POST' });
      const d = await r.json();
      if (!r.ok) {
        setFeedback('Poll failed: ' + (d.error || r.status), 'err');
        return;
      }
      setFeedback('Poll queued; awaiting LoRa reply (~5-15s)...', 'ok');
      setTimeout(() => { window.loadRepeatersTab(); }, 6000);
      setTimeout(() => { window.loadRepeatersTab(); }, 14000);
    } catch (e) {
      setFeedback('Poll request error.', 'err');
    }
  });

  el('rep-settings-toggle').addEventListener('click', () => toggleSettings(!repState.settingsOpen || repState.isNew, false));
  el('rep-new-btn').addEventListener('click', () => toggleSettings(true, true));
  el('rep-cancel-btn').addEventListener('click', () => toggleSettings(false, false));
  el('rep-cfg-auth-mode').addEventListener('change', syncAuthFieldVisibility);
  el('rep-cfg-interval-preset').addEventListener('change', syncIntervalFieldVisibility);
  el('rep-cfg-path-mode').addEventListener('change', syncPathFieldVisibility);

  el('rep-save-btn').addEventListener('click', async () => {
    const fb = el('rep-cfg-feedback');
    const authMode = el('rep-cfg-auth-mode').value || 'acl';
    const pathMode = el('rep-cfg-path-mode').value || 'direct';
    const presetVal = el('rep-cfg-interval-preset').value;
    const pollIntervalSec = presetVal === 'custom'
      ? Math.round(parseFloat(el('rep-cfg-interval-min').value || '60') * 60)
      : parseInt(presetVal || '3600', 10);
    if (!isFinite(pollIntervalSec) || pollIntervalSec < 300) {
      fb.textContent = 'Poll interval must be at least 5 minutes (300s).';
      fb.className = 'msg-status err';
      return;
    }
    const payload = {
      id: el('rep-cfg-id').value.trim(),
      name: el('rep-cfg-name').value.trim(),
      pubkey: el('rep-cfg-pubkey').value.trim(),
      auth_mode: authMode,
      password: authMode === 'password' ? el('rep-cfg-password').value : '',
      enabled: el('rep-cfg-enabled').checked,
      poll_interval_sec: pollIntervalSec,
      path_mode: pathMode,
      path: pathMode === 'custom' ? el('rep-cfg-path').value.trim() : '',
      capacity_mah: parseInt(el('rep-cfg-cap').value || '3200', 10),
      empty_mv: parseInt(el('rep-cfg-empty').value || '3300', 10),
      full_mv: parseInt(el('rep-cfg-full').value || '4190', 10),
      retention_days: parseInt(el('rep-cfg-ret').value || '365', 10),
    };
    fb.textContent = 'Saving...';
    fb.className = 'msg-status';
    try {
      const r = await apiFetch('/api/repeaters', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      const d = await r.json();
      if (!r.ok) {
        fb.textContent = d.error || ('Error ' + r.status);
        fb.className = 'msg-status err';
        return;
      }
      repState.selectedId = d.id || payload.id;
      fb.textContent = 'Saved repeater configuration.';
      fb.className = 'msg-status ok';
      await window.loadRepeatersTab();
      toggleSettings(false, false);
    } catch (e) {
      fb.textContent = 'Save failed.';
      fb.className = 'msg-status err';
    }
  });

  el('rep-delete-btn').addEventListener('click', async () => {
    const id = el('rep-cfg-id').value.trim();
    if (!id) return;
    const r = await apiFetch(`/api/repeaters/${encodeURIComponent(id)}`, { method: 'DELETE' });
    if (r.ok) {
      repState.selectedId = '';
      toggleSettings(false, false);
      await window.loadRepeatersTab();
    }
  });

  setInterval(() => {
    if (repState.selectedOverview) {
      renderPollSchedule(repState.selectedOverview);
    }
  }, 15000);
})();
