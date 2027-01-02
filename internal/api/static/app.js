const state = {
  health: {},
  channels: [],
  chatEvents: [],
  chatDatesIncluded: [],
  chatHasMore: false,
  chatDays: 30,
  chatLimit: 500,
  activityEvents: [],
  dates: [],
  nodes: [],
  nodeByPrefix: {},
  nodeByName: {},
  selectedChannel: null,
  radioConnected: false,
  maxReplyBytes: 135,
  settingsDirty: false,
  lastFeedSig: '',
  lastFeedChan: null,
};

let refreshTimer = null;
const DEFAULT_REPLY_TEMPLATE = 'Pong @{sender} | {hops}h {path} | SNR {snr}dB RSSI {rssi}';

function getToken() { return sessionStorage.getItem('meshcore_token') || ''; }
function saveToken() {
  sessionStorage.setItem('meshcore_token', document.getElementById('token-input').value);
  loadAll();
  loadSettings();
}

async function apiFetch(url, opts) {
  const o = opts || {};
  const h = Object.assign({}, o.headers || {});
  const t = getToken();
  if (t) h['Authorization'] = 'Bearer ' + t;
  let r = await fetch(url, Object.assign({}, o, { headers: h }));
  if (r.status === 401) {
    const tok = prompt('Enter bearer token:');
    if (tok) {
      sessionStorage.setItem('meshcore_token', tok);
      h['Authorization'] = 'Bearer ' + tok;
      r = await fetch(url, Object.assign({}, o, { headers: h }));
    }
  }
  return r;
}

function switchTab(name) {
  document.querySelectorAll('.tab-btn').forEach(b => b.classList.toggle('active', b.dataset.tab === name));
  document.querySelectorAll('.tab-panel').forEach(p => p.classList.toggle('active', p.id === 'tab-' + name));
  if (name === 'settings' && !state.settingsDirty) loadSettings();
  if (name === 'repeaters' && window.loadRepeatersTab) window.loadRepeatersTab();
}

async function loadHealth() {
  try {
    const r = await apiFetch('/api/health');
    if (!r.ok) return;
    const d = await r.json();
    state.health = d;
    state.radioConnected = !!d.radio_connected;
    const rPill = document.getElementById('radio-connected');
    rPill.textContent = d.radio_connected
      ? ('Radio: Connected · ' + (d.bot_name || 'Radio'))
      : `Radio: Disconnected (${d.reconnect_attempts || 0} tries)`;
    rPill.className = 'pill ' + (d.radio_connected ? 'ok' : 'err');

    const txPill = document.getElementById('mode-display');
    txPill.textContent = d.observe_only ? 'OBSERVE-ONLY' : 'AUTO-REPLY LIVE';
    txPill.className = 'pill ' + (d.observe_only ? 'info' : 'warn');

    document.getElementById('capture-mode').textContent = d.capture_mode || '—';
    document.getElementById('channels-count').textContent = d.channels_count != null ? d.channels_count : state.channels.length;
    document.getElementById('auto-reconnect').checked = !!d.auto_reconnect;
    document.getElementById('reconnect-attempts').textContent = d.reconnect_attempts || 0;
    const s = d.storage || {};
    document.getElementById('storage-stats').textContent = `${s.event_count || 0} events, ${s.total_bytes || 0} B`;
    updateComposerState();
  } catch (e) {}
}

async function setAutoReconnect(enabled, now) {
  try {
    const r = await apiFetch('/api/reconnect', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled, now: !!now }),
    });
    if (r.ok) loadHealth();
  } catch (e) {}
}

async function loadChannels() {
  try {
    const r = await apiFetch('/api/channels');
    if (!r.ok) return;
    const list = await r.json();
    state.channels = Array.isArray(list) ? list : [];
    document.getElementById('channels-count').textContent = state.channels.length;
    renderChannelList();
    if (!state.settingsDirty) renderSettingsChannels();
  } catch (e) {}
}

async function loadNodes() {
  try {
    const r = await apiFetch('/api/nodes');
    if (!r.ok) return;
    const list = await r.json();
    state.nodes = Array.isArray(list) ? list : [];
    const bp = {}, bn = {};
    state.nodes.forEach(n => {
      const score = (n.node_type === 2 ? 100 : 0) + ((n.town || n.country) ? 50 : 0) + (n.name ? 10 : 0);
      [n.prefix2, n.prefix1].forEach(p => {
        if (p && (!bp[p] || score > bp[p]._s)) bp[p] = Object.assign({ _s: score }, n);
      });
      if (n.name) {
        const k = n.name.toLowerCase();
        if (!bn[k] || score > bn[k]._s) bn[k] = Object.assign({ _s: score }, n);
      }
    });
    state.nodeByPrefix = bp;
    state.nodeByName = bn;
  } catch (e) {}
}

function fmtPlace(loc, full) {
  if (!loc) return '';
  const cc = loc.country_code || (loc.country || '');
  if (loc.town && cc) return full && loc.country ? `${loc.town}, ${loc.country} (${cc})` : `${loc.town}, ${cc}`;
  return loc.town || (full && loc.country ? `${loc.country}${loc.country_code ? ' (' + loc.country_code + ')' : ''}` : (loc.country || loc.country_code || ''));
}

function resolveMsgGeo(ev) {
  const e = ev.event || ev;
  const hops = ev.hops != null ? ev.hops : e.path_len;
  const rawHashes = ev.path_hashes || e.path_hashes || [];
  const pathLocs = (ev.path_locations && ev.path_locations.length) ? ev.path_locations : rawHashes.map(h => {
    const k = String(h || '').toLowerCase();
    const n = state.nodeByPrefix[k] || state.nodeByPrefix[k.slice(0, 2)];
    return n ? { hash: k, node_name: n.name, town: n.town, country: n.country, country_code: n.country_code } : { hash: k };
  });
  let orig = ev.origin_location;
  if (!orig && e.sender) {
    const sn = state.nodeByName[e.sender.toLowerCase()];
    if (sn && (sn.town || sn.country)) orig = sn;
  }
  if (!orig) orig = pathLocs.find(x => x.town || x.country) || null;
  return { hops, rawHashes, orig, pathLocs };
}

function matchesSelectedChannel(ev, ch) {
  const e = ev.event || ev;
  if (e.type !== 'channel_msg') return false;
  if (!ch) return true;
  if (ch.idx >= 0 && e.channel_idx != null && e.channel_name === ch.name) return true;
  if (ch.idx >= 0 && e.channel_idx === ch.idx && !e.channel_name) return true;
  return !!(e.channel_name && e.channel_name.toLowerCase() === ch.name.toLowerCase());
}

function channelMsgCount(ch) {
  return state.chatEvents.filter(ev => matchesSelectedChannel(ev, ch)).length;
}

function isAutoReplyChan(name) {
  if (!name) return false;
  const low = name.toLowerCase();
  return state.channels.some(c => c.auto_reply && c.name && c.name.toLowerCase() === low);
}

function renderChannelList() {
  const root = document.getElementById('channel-list');
  root.textContent = '';
  const makeBtn = (ch, label, subBadge) => {
    const btn = document.createElement('button');
    btn.type = 'button';
    const active = (!ch && !state.selectedChannel) || (ch && state.selectedChannel && ch.idx === state.selectedChannel.idx && ch.name === state.selectedChannel.name);
    btn.className = 'chan-item' + (active ? ' active' : '');
    const left = document.createElement('span');
    left.className = 'chan-name';
    if (ch && ch.idx >= 0) {
      const slot = document.createElement('span');
      slot.className = 'badge';
      slot.textContent = '[' + ch.idx + ']';
      left.appendChild(slot);
    }
    const nm = document.createElement('span');
    nm.textContent = label;
    left.appendChild(nm);
    if (subBadge) {
      const ab = document.createElement('span');
      ab.className = 'badge auto';
      ab.textContent = subBadge;
      left.appendChild(ab);
    }
    const cnt = document.createElement('span');
    cnt.className = 'badge mono-num';
    cnt.textContent = String(channelMsgCount(ch));
    btn.appendChild(left);
    btn.appendChild(cnt);
    btn.addEventListener('click', () => {
      state.selectedChannel = ch;
      renderChannelList();
      renderChannelFeed();
      updateComposerState();
    });
    return btn;
  };
  root.appendChild(makeBtn(null, 'All Channels', ''));
  state.channels.forEach(ch => root.appendChild(makeBtn(ch, ch.name, ch.auto_reply ? 'AUTO' : '')));
}

function updateComposerState() {
  const inp = document.getElementById('send-text');
  const btn = document.getElementById('send-btn');
  const sel = state.selectedChannel;
  const title = document.getElementById('selected-chan-title');
  const meta = document.getElementById('selected-chan-meta');
  if (!sel) {
    title.textContent = 'All Channels';
    meta.textContent = 'Live + Buffered';
    inp.disabled = true;
    btn.disabled = true;
    inp.placeholder = 'Select a discovered channel on the left to send...';
  } else if (sel.idx < 0) {
    title.textContent = sel.name;
    meta.textContent = 'Slot unknown';
    inp.disabled = true;
    btn.disabled = true;
    inp.placeholder = 'Waiting for radio connection to resolve slot...';
  } else {
    title.textContent = `[${sel.idx}] ${sel.name}`;
    meta.textContent = sel.auto_reply ? 'Auto-Reply Enabled' : 'Monitor Only';
    inp.disabled = !state.radioConnected;
    btn.disabled = !state.radioConnected;
    inp.placeholder = state.radioConnected ? `Send message to ${sel.name}...` : 'Connect radio to send...';
  }
  const len = new TextEncoder().encode(inp.value).length;
  document.getElementById('send-bytes').textContent = `${len}/${state.maxReplyBytes} B`;
}

function parseMsgTimestamp(ev) {
  const e = ev.event || ev;
  const raw = ev.recorded_at || e.ts || '';
  if (!raw) return null;
  const dt = new Date(raw);
  return isNaN(dt.getTime()) ? null : dt;
}

function localDayKey(dt, fallbackRaw) {
  if (!dt) return (fallbackRaw && fallbackRaw.length >= 10) ? fallbackRaw.slice(0, 10) : 'Unknown Date';
  const y = dt.getFullYear();
  const m = String(dt.getMonth() + 1).padStart(2, '0');
  const d = String(dt.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

function formatDayDividerLabel(dayKey, dt) {
  const now = new Date();
  const todayKey = localDayKey(now, '');
  const yest = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  const yestKey = localDayKey(yest, '');
  let pretty = dayKey;
  if (dt) {
    try {
      pretty = new Intl.DateTimeFormat(undefined, { weekday: 'short', month: 'short', day: 'numeric', year: 'numeric' }).format(dt);
    } catch (err) {
      pretty = dayKey;
    }
  }
  if (dayKey === todayKey) return 'Today · ' + pretty;
  if (dayKey === yestKey) return 'Yesterday · ' + pretty;
  return pretty;
}

function formatCompactTime(dt, raw) {
  if (dt) {
    const hh = String(dt.getHours()).padStart(2, '0');
    const mm = String(dt.getMinutes()).padStart(2, '0');
    return `${hh}:${mm}`;
  }
  return raw || '';
}

function updateHistoryControls() {
  const hMeta = document.getElementById('chat-history-meta');
  const loadBtn = document.getElementById('load-older-btn');
  const daysN = state.chatDatesIncluded.length;
  hMeta.textContent = daysN > 1 ? `Multi-day stream · ${daysN} days (${state.chatEvents.length} msgs)` : `Multi-day stream · Last ${state.chatDays} days`;
  loadBtn.classList.toggle('hidden', !state.chatHasMore);
}

function renderChannelFeed(forceRedraw) {
  const feed = document.getElementById('channel-feed');
  const sel = state.selectedChannel;
  const msgs = state.chatEvents.filter(ev => matchesSelectedChannel(ev, sel));
  const chanKey = (sel ? (sel.idx + ':' + sel.name) : 'ALL') + '|days=' + state.chatDays + '|lim=' + state.chatLimit;
  const lastEv = msgs.length ? msgs[msgs.length - 1] : null;
  const sig = chanKey + '|' + msgs.length + '|' + state.nodes.length + '|' + (lastEv ? (lastEv.recorded_at || '') + '|' + ((lastEv.event && lastEv.event.text) || '') : '');
  if (!forceRedraw && sig === state.lastFeedSig) return;

  const switched = state.lastFeedChan !== chanKey;
  const prevTop = feed.scrollTop;
  const prevHeight = feed.scrollHeight;
  const atBottom = prevHeight <= feed.clientHeight || (prevHeight - prevTop - feed.clientHeight) < 40;
  state.lastFeedSig = sig;
  state.lastFeedChan = chanKey;
  feed.textContent = '';

  if (msgs.length === 0) {
    const empty = document.createElement('div');
    empty.className = 'empty';
    empty.textContent = `No channel messages recorded in the last ${state.chatDays} days for ${sel ? sel.name : 'All Channels'}.`;
    feed.appendChild(empty);
    return;
  }

  let prevDayKey = '';
  msgs.forEach(ev => {
    const e = ev.event || ev;
    const rawTs = ev.recorded_at || e.ts || '';
    const dt = parseMsgTimestamp(ev);
    const dKey = localDayKey(dt, rawTs);
    if (dKey !== prevDayKey) {
      prevDayKey = dKey;
      const div = document.createElement('div');
      div.className = 'day-divider';
      div.setAttribute('role', 'separator');
      const lbl = document.createElement('span');
      lbl.textContent = formatDayDividerLabel(dKey, dt);
      div.appendChild(lbl);
      feed.appendChild(div);
    }

    const card = document.createElement('article');
    card.className = 'msg-card' + (ev.decision === 'manual_tx' ? ' out' : '');
    const meta = document.createElement('div');
    meta.className = 'msg-meta';
    const left = document.createElement('span');
    left.className = 'msg-meta-left';

    const snd = document.createElement('span');
    snd.className = 'msg-sender';
    snd.textContent = e.sender || 'Unknown';
    left.appendChild(snd);

    if (e.channel_name) {
      const chBadge = document.createElement('span');
      chBadge.className = 'badge';
      chBadge.textContent = e.channel_name;
      left.appendChild(chBadge);
    }

    const geo = resolveMsgGeo(ev);
    const origTxt = fmtPlace(geo.orig, true) || (geo.hops === 0 ? 'Direct (local)' : '');
    if (origTxt) {
      const ob = document.createElement('span');
      ob.className = 'badge origin';
      ob.textContent = 'From: ' + origTxt;
      left.appendChild(ob);
    }

    const ts = document.createElement('span');
    ts.className = 'msg-time';
    ts.textContent = formatCompactTime(dt, rawTs);
    if (rawTs) ts.title = rawTs;
    meta.appendChild(left);
    meta.appendChild(ts);

    const body = document.createElement('div');
    body.className = 'msg-body';
    body.textContent = e.text || '';

    const foot = document.createElement('div');
    foot.className = 'msg-footer';
    const hashes = geo.rawHashes.join('>');
    const snr = ev.snr != null ? ev.snr : e.snr;
    const rssi = ev.rssi != null ? ev.rssi : e.rssi;
    const rfParts = [];
    if (geo.hops != null) rfParts.push(geo.hops + 'h');
    if (hashes) rfParts.push(hashes);
    if (snr != null) rfParts.push('SNR ' + Number(snr).toFixed(1) + 'dB');
    if (rssi != null) rfParts.push('RSSI ' + rssi + 'dBm');
    if (rfParts.length) {
      const rf = document.createElement('span');
      rf.textContent = rfParts.join(' · ');
      foot.appendChild(rf);
    }
    if (geo.pathLocs.length) {
      const trail = geo.pathLocs.map(p => {
        const pl = fmtPlace(p, false);
        return `[${p.hash}] ${pl || (p.node_name || '?')}`;
      }).join(' -> ');
      const tr = document.createElement('span');
      tr.textContent = 'Route: ' + trail;
      foot.appendChild(tr);
    }

    const showDec = ev.decision && !((ev.decision === 'ignored' || ev.decision === 'ignored_stale') && !isAutoReplyChan(e.channel_name));
    if (showDec) {
      const db = document.createElement('span');
      db.className = 'badge ' + (ev.decision === 'replied' ? 'live' : ev.decision === 'dry_run' ? 'dry' : ev.decision === 'manual_tx' ? 'tx' : '');
      db.textContent = (ev.suppress_reason && !(ev.decision === 'dry_run' && ev.suppress_reason === 'observe_only'))
        ? (ev.decision + ' (' + ev.suppress_reason + ')')
        : ev.decision;
      foot.appendChild(db);
    }
    if (ev.reply_text && ev.decision === 'dry_run') {
      const rt = document.createElement('span');
      rt.textContent = '↳ ' + ev.reply_text;
      foot.appendChild(rt);
    }

    card.appendChild(meta);
    card.appendChild(body);
    if (foot.childNodes.length) card.appendChild(foot);
    feed.appendChild(card);

    if (ev.decision === 'replied' && ev.reply_text) {
      const out = document.createElement('article');
      out.className = 'msg-card out';
      const om = document.createElement('div');
      om.className = 'msg-meta';
      const ol = document.createElement('span');
      ol.className = 'msg-meta-left';
      const ob = document.createElement('span');
      ob.className = 'badge live';
      ob.textContent = 'AUTO-REPLY';
      ol.appendChild(ob);
      const os = document.createElement('span');
      os.className = 'msg-sender';
      os.textContent = (state.health && state.health.bot_name) || 'Bot';
      ol.appendChild(os);
      const chTag = document.createElement('span');
      chTag.className = 'badge';
      chTag.textContent = e.channel_name || '#ping';
      ol.appendChild(chTag);
      const ot = document.createElement('span');
      ot.className = 'msg-time';
      ot.textContent = formatCompactTime(dt, rawTs);
      if (rawTs) ot.title = rawTs;
      om.appendChild(ol);
      om.appendChild(ot);
      const obody = document.createElement('div');
      obody.className = 'msg-body';
      obody.textContent = ev.reply_text;
      const ofoot = document.createElement('div');
      ofoot.className = 'msg-footer';
      ofoot.textContent = 'Reply to ' + (e.sender || 'Unknown');
      out.appendChild(om);
      out.appendChild(obody);
      out.appendChild(ofoot);
      feed.appendChild(out);
    }
  });

  if (switched || atBottom) {
    feed.scrollTop = feed.scrollHeight;
  } else {
    feed.scrollTop = prevTop;
  }
}

async function loadRecentChat() {
  try {
    const url = `/api/events/recent.jsonl?type=channel_msg&days=${state.chatDays}&limit=${state.chatLimit}`;
    const r = await apiFetch(url);
    if (!r.ok) return;
    const datesHdr = r.headers.get('X-Dates-Included') || '';
    state.chatDatesIncluded = datesHdr ? datesHdr.split(',').filter(Boolean) : [];
    state.chatHasMore = r.headers.get('X-Has-More') === 'true';
    const text = await r.text();
    const parsed = [];
    text.split('\n').filter(l => l.trim()).forEach(line => {
      try { parsed.push(JSON.parse(line)); } catch (err) {}
    });
    state.chatEvents = parsed;
    updateHistoryControls();
    renderChannelList();
    renderChannelFeed(false);
  } catch (e) {}
}

function syncActivityDatePicker(dates, chosen) {
  const sel = document.getElementById('event-date');
  sel.textContent = '';
  dates.forEach(d => {
    const o = document.createElement('option');
    o.value = d;
    o.textContent = d;
    sel.appendChild(o);
  });
  if (chosen) sel.value = chosen;
}

async function loadDates() {
  try {
    const r = await apiFetch('/api/dates');
    if (!r.ok) return;
    const dates = await r.json();
    state.dates = Array.isArray(dates) ? dates : [];
    const prev = document.getElementById('event-date').value;
    const chosen = (prev && state.dates.includes(prev)) ? prev : (state.dates.length ? state.dates[0] : '');
    syncActivityDatePicker(state.dates, chosen);
    if (chosen) await loadEvents(chosen);
  } catch (e) {}
}

function formatDetails(evType, e) {
  if (evType === 'channel_msg') return e.text || '';
  if (evType === 'status') return 'status: ' + (e.status || 'unknown');
  if (evType === 'self_info') return 'Connected as ' + (e.bot_name || 'unknown') + (e.bot_pubkey ? ' (' + e.bot_pubkey.slice(0, 12) + '...)' : '');
  if (evType === 'rx_log_data') {
    if (e.packet_hash) return 'RX ' + e.packet_hash;
    if (e.packet_hex) return 'RX ' + Math.floor(e.packet_hex.length / 2) + 'B ' + e.packet_hex.slice(0, 24);
    return 'raw RX packet';
  }
  return e.text || e.status || e.bot_name || '';
}

async function loadEvents(date) {
  try {
    const r = await apiFetch('/api/events/' + date + '.jsonl');
    if (!r.ok) return;
    const text = await r.text();
    const parsed = [];
    text.split('\n').filter(l => l.trim()).forEach(line => {
      try { parsed.push(JSON.parse(line)); } catch (err) {}
    });
    state.activityEvents = parsed;
    const tbody = document.getElementById('event-body');
    tbody.textContent = '';
    const types = new Set(), channels = new Set(), decisions = new Set();
    parsed.slice().reverse().forEach(ev => {
      const tr = document.createElement('tr');
      const e = ev.event || ev;
      const evType = e.type || '';
      const isRF = evType === 'channel_msg' || evType === 'rx_log_data' || evType === 'advert';
      const geo = isRF ? resolveMsgGeo(ev) : null;
      const hops = isRF ? (ev.hops != null ? ev.hops : e.path_len) : '';
      const rawHashTxt = isRF ? ((ev.path_hashes || e.path_hashes || []).join('>')) : '';
      const locSuffix = geo && geo.pathLocs.length ? (' (' + geo.pathLocs.map(p => fmtPlace(p, false) || '?').join('>') + ')') : '';
      const hashes = rawHashTxt + locSuffix;
      const snrVal = isRF ? (ev.snr != null ? ev.snr : e.snr) : null;
      const rssiVal = isRF ? (ev.rssi != null ? ev.rssi : e.rssi) : null;
      const cells = [
        ev.recorded_at || e.ts || e.timestamp, evType, e.channel_name, e.sender,
        formatDetails(evType, e), hops != null ? hops : '', hashes,
        snrVal != null ? Number(snrVal).toFixed(1) : '', rssiVal != null ? rssiVal : '',
        ev.decision, ev.reply_text, ev.suppress_reason,
      ];
      cells.forEach(c => {
        const td = document.createElement('td');
        td.textContent = c == null ? '' : String(c);
        tr.appendChild(td);
      });
      tbody.appendChild(tr);
      if (evType) types.add(evType);
      if (e.channel_name) channels.add(e.channel_name);
      if (ev.decision) decisions.add(ev.decision);
    });
    populateFilter('filter-type', types);
    populateFilter('filter-channel', channels);
    populateFilter('filter-decision', decisions);
    applyFilters();
  } catch (e) {}
}

function populateFilter(id, set) {
  const sel = document.getElementById(id);
  const prev = sel.value;
  sel.textContent = '';
  const allOpt = document.createElement('option');
  allOpt.value = '';
  allOpt.textContent = 'All';
  sel.appendChild(allOpt);
  [...set].sort().forEach(v => {
    const o = document.createElement('option');
    o.value = v;
    o.textContent = v;
    sel.appendChild(o);
  });
  if (prev && set.has(prev)) sel.value = prev;
}

function applyFilters() {
  const ty = document.getElementById('filter-type').value;
  const ch = document.getElementById('filter-channel').value;
  const dec = document.getElementById('filter-decision').value;
  const q = document.getElementById('filter-search').value.toLowerCase();
  document.getElementById('event-body').querySelectorAll('tr').forEach(tr => {
    const cells = tr.querySelectorAll('td');
    let show = true;
    if (ty && cells[1].textContent !== ty) show = false;
    if (ch && cells[2].textContent !== ch) show = false;
    if (dec && cells[9].textContent !== dec) show = false;
    if (q && !cells[3].textContent.toLowerCase().includes(q) && !cells[4].textContent.toLowerCase().includes(q)) show = false;
    tr.style.display = show ? '' : 'none';
  });
}

function renderSettingsChannels(allowedList) {
  const wrap = document.getElementById('settings-chan-checks');
  const currentChecked = new Set(allowedList || [...wrap.querySelectorAll('input[type=checkbox]:checked')].map(i => i.value));
  wrap.textContent = '';
  const knownNames = new Set();
  state.channels.forEach(ch => {
    if (!ch.name) return;
    knownNames.add(ch.name.toLowerCase());
    const lbl = document.createElement('label');
    lbl.className = 'chan-check';
    const cb = document.createElement('input');
    cb.type = 'checkbox';
    cb.value = ch.name;
    cb.checked = currentChecked.has(ch.name) || [...currentChecked].some(a => a.toLowerCase() === ch.name.toLowerCase());
    cb.addEventListener('change', () => { state.settingsDirty = true; });
    lbl.appendChild(cb);
    lbl.appendChild(document.createTextNode((ch.idx >= 0 ? `[${ch.idx}] ` : '') + ch.name));
    wrap.appendChild(lbl);
  });
  if (allowedList) {
    const extras = allowedList.filter(a => !knownNames.has(a.toLowerCase()));
    document.getElementById('cfg-custom-channels').value = extras.join(', ');
  }
}

function updateReplyPreview() {
  const maxBytes = Number(document.getElementById('cfg-max-reply-bytes').value) || 135;
  const maxSender = Number(document.getElementById('cfg-max-sender-len').value) || 14;
  const sender = 'MeshOperatorExample'.slice(0, Math.max(1, maxSender));
  const rawTpl = document.getElementById('cfg-reply-template').value || DEFAULT_REPLY_TEMPLATE;
  let sample = rawTpl
    .replace(/\{sender\}/g, sender)
    .replace(/\{origin\}/g, 'Budapest, HU')
    .replace(/\{hops\}/g, '2')
    .replace(/\{path\}/g, 'ab12>cd34')
    .replace(/\{snr\}/g, '6.5')
    .replace(/\{rssi\}/g, '-88')
    .replace(/\{channel\}/g, '#ping')
    .replace(/\{bot\}/g, (state.health && state.health.bot_name) || 'NHPing')
    .replace(/\{text\}/g, 'ping')
    .replace(/[^\x20-\x7e]/g, '')
    .replace(/\s+/g, ' ')
    .trim();
  if (sample.length > maxBytes) sample = sample.slice(0, maxBytes).trim();
  document.getElementById('reply-preview').textContent = sample;
  document.getElementById('reply-preview-bytes').textContent = `${sample.length}/${maxBytes} B`;
}

async function loadSettings() {
  try {
    const r = await apiFetch('/api/settings');
    if (!r.ok) return;
    const d = await r.json();
    state.maxReplyBytes = d.max_reply_bytes || 135;
    document.getElementById('mode-observe').checked = !!d.observe_only;
    document.getElementById('mode-live').checked = !d.observe_only;
    renderSettingsChannels(d.allowed_channels || []);
    document.getElementById('cfg-triggers').value = (d.triggers || []).join(', ');
    document.getElementById('cfg-reply-template').value = d.reply_template || DEFAULT_REPLY_TEMPLATE;
    document.getElementById('cfg-max-trigger-len').value = d.max_trigger_len ?? 32;
    document.getElementById('cfg-max-reply-bytes').value = d.max_reply_bytes ?? 135;
    document.getElementById('cfg-max-sender-len').value = d.max_sender_len ?? 14;
    document.getElementById('cfg-max-hops').value = d.max_response_hops ?? 6;
    document.getElementById('cfg-jitter-min').value = d.jitter_min_ms ?? 1500;
    document.getElementById('cfg-jitter-max').value = d.jitter_max_ms ?? 3500;
    document.getElementById('cfg-dedup-sec').value = d.dedup_window_sec ?? 15;
    document.getElementById('cfg-cooldown-sec').value = d.sender_cooldown_sec ?? 60;
    document.getElementById('cfg-spacing-sec').value = d.channel_spacing_sec ?? 15;
    document.getElementById('cfg-max-tx-10m').value = d.max_tx_per_10min ?? 6;
    document.getElementById('cfg-max-tx-1h').value = d.max_tx_per_hour ?? 20;
    document.getElementById('cfg-capture-mode').value = d.capture_mode || 'all';
    document.getElementById('cfg-log-rx').checked = !!d.log_rx_raw;
    document.getElementById('cfg-log-adverts').checked = !!d.log_adverts;
    document.getElementById('cfg-log-other').checked = !!d.log_other_channels;
    document.getElementById('cfg-auto-reconnect').checked = !!d.auto_reconnect;
    state.settingsDirty = false;
    updateReplyPreview();
    updateComposerState();
  } catch (e) {}
}

async function saveSettings() {
  const fb = document.getElementById('settings-feedback');
  fb.textContent = 'Saving...';
  fb.className = 'msg-status';
  const checked = [...document.querySelectorAll('#settings-chan-checks input[type=checkbox]:checked')].map(i => i.value);
  const custom = document.getElementById('cfg-custom-channels').value.split(',').map(s => s.trim()).filter(Boolean);
  const allowed = [...new Set([...checked, ...custom])];
  const triggers = document.getElementById('cfg-triggers').value.split(',').map(s => s.trim()).filter(Boolean);
  const payload = {
    observe_only: document.getElementById('mode-observe').checked,
    allowed_channels: allowed,
    triggers: triggers,
    reply_template: document.getElementById('cfg-reply-template').value,
    max_trigger_len: Number(document.getElementById('cfg-max-trigger-len').value),
    max_reply_bytes: Number(document.getElementById('cfg-max-reply-bytes').value),
    max_sender_len: Number(document.getElementById('cfg-max-sender-len').value),
    max_response_hops: Number(document.getElementById('cfg-max-hops').value),
    jitter_min_ms: Number(document.getElementById('cfg-jitter-min').value),
    jitter_max_ms: Number(document.getElementById('cfg-jitter-max').value),
    dedup_window_sec: Number(document.getElementById('cfg-dedup-sec').value),
    sender_cooldown_sec: Number(document.getElementById('cfg-cooldown-sec').value),
    channel_spacing_sec: Number(document.getElementById('cfg-spacing-sec').value),
    max_tx_per_10min: Number(document.getElementById('cfg-max-tx-10m').value),
    max_tx_per_hour: Number(document.getElementById('cfg-max-tx-1h').value),
    capture_mode: document.getElementById('cfg-capture-mode').value,
    log_rx_raw: document.getElementById('cfg-log-rx').checked,
    log_adverts: document.getElementById('cfg-log-adverts').checked,
    log_other_channels: document.getElementById('cfg-log-other').checked,
    auto_reconnect: document.getElementById('cfg-auto-reconnect').checked,
  };
  try {
    const r = await apiFetch('/api/settings', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
    const d = await r.json();
    if (!r.ok) {
      fb.textContent = 'Error: ' + (d.error || r.status);
      fb.className = 'msg-status err';
      return;
    }
    state.settingsDirty = false;
    state.maxReplyBytes = d.max_reply_bytes || 135;
    fb.textContent = d.config_persisted ? 'Saved to config.json & applied live.' : 'Applied live.';
    fb.className = 'msg-status ok';
    await loadHealth();
    await loadChannels();
    await loadSettings();
  } catch (e) {
    fb.textContent = 'Save failed.';
    fb.className = 'msg-status err';
  }
}

async function sendMessage() {
  const sel = state.selectedChannel;
  if (!sel || sel.idx < 0) return;
  const inp = document.getElementById('send-text');
  const fb = document.getElementById('send-feedback');
  const text = inp.value.trim();
  if (!text) return;
  fb.textContent = 'Sending...';
  fb.className = 'msg-status';
  try {
    const r = await apiFetch('/api/send', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ channel_idx: sel.idx, text }),
    });
    const d = await r.json();
    if (!r.ok) {
      fb.textContent = 'Error: ' + (d.error || r.status);
      fb.className = 'msg-status err';
      return;
    }
    inp.value = '';
    updateComposerState();
    fb.textContent = `Sent to ${sel.name}.`;
    fb.className = 'msg-status ok';
    await Promise.all([loadRecentChat(), loadDates()]);
  } catch (e) {
    fb.textContent = 'Send failed.';
    fb.className = 'msg-status err';
  }
}

async function loadSummary() {
  try {
    const r = await apiFetch('/api/summaries/latest.json');
    if (!r.ok) {
      document.getElementById('summary-content').textContent = 'No summary available.';
      return;
    }
    const d = await r.json();
    document.getElementById('summary-content').textContent = JSON.stringify(d, null, 2);
  } catch (e) {
    document.getElementById('summary-content').textContent = 'Failed to load summary.';
  }
}

function toggleRefresh() {
  if (refreshTimer) { clearInterval(refreshTimer); refreshTimer = null; }
  if (document.getElementById('auto-refresh').checked) {
    refreshTimer = setInterval(() => {
      loadHealth();
      loadChannels();
      loadNodes();
      loadRecentChat();
      loadDates();
      loadSummary();
      if (document.getElementById('tab-repeaters')?.classList.contains('active') && window.loadRepeatersTab) {
        window.loadRepeatersTab();
      }
    }, 5000);
  }
}

function loadAll() {
  loadHealth();
  loadChannels();
  loadNodes().then(() => {
    loadRecentChat();
    loadDates();
  });
  loadSummary();
}

document.getElementById('save-token-btn').addEventListener('click', saveToken);
document.querySelectorAll('.tab-btn').forEach(b => b.addEventListener('click', () => switchTab(b.dataset.tab)));
document.getElementById('auto-reconnect').addEventListener('change', e => { setAutoReconnect(e.target.checked, e.target.checked); });
document.getElementById('reconnect-now').addEventListener('click', () => { setAutoReconnect(true, true); });
document.getElementById('auto-refresh').addEventListener('change', toggleRefresh);
document.getElementById('event-date').addEventListener('change', e => { if (e.target.value) loadEvents(e.target.value); });
document.getElementById('load-older-btn').addEventListener('click', async () => {
  state.chatDays = 90;
  state.chatLimit += 500;
  await loadRecentChat();
  renderChannelFeed(true);
});
document.getElementById('filter-type').addEventListener('change', applyFilters);
document.getElementById('filter-channel').addEventListener('change', applyFilters);
document.getElementById('filter-decision').addEventListener('change', applyFilters);
document.getElementById('apply-filters-btn').addEventListener('click', applyFilters);
document.getElementById('send-text').addEventListener('input', updateComposerState);
document.getElementById('send-text').addEventListener('keydown', e => { if (e.key === 'Enter') sendMessage(); });
document.getElementById('send-btn').addEventListener('click', sendMessage);
document.getElementById('save-settings-btn').addEventListener('click', saveSettings);
document.getElementById('reload-settings-btn').addEventListener('click', () => { state.settingsDirty = false; loadSettings(); });
document.querySelectorAll('#tab-settings input,#tab-settings select').forEach(el => el.addEventListener('input', () => { state.settingsDirty = true; updateReplyPreview(); }));
document.querySelectorAll('.tpl-ins').forEach(b => b.addEventListener('click', () => {
  const inp = document.getElementById('cfg-reply-template');
  const s = inp.selectionStart ?? inp.value.length;
  const e = inp.selectionEnd ?? inp.value.length;
  inp.value = inp.value.slice(0, s) + b.dataset.tok + inp.value.slice(e);
  inp.focus();
  state.settingsDirty = true;
  updateReplyPreview();
}));
document.getElementById('tpl-reset-btn').addEventListener('click', () => {
  document.getElementById('cfg-reply-template').value = DEFAULT_REPLY_TEMPLATE;
  state.settingsDirty = true;
  updateReplyPreview();
});

loadAll();
loadSettings();
toggleRefresh();
