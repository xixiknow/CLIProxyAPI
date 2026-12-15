package api

import (
	"bytes"
	"strings"
)

const managementAuthFilesListUIScriptMarker = `id="cpa-auth-files-list-ui"`

const managementAuthFilesListUIScript = `<script id="cpa-auth-files-list-ui">
(function () {
  if (window.__cpaAuthFilesListUILoaded) return;
  window.__cpaAuthFilesListUILoaded = true;

  var PREFS_KEY = 'cpa_auth_files_list_prefs_v1';

  var PROVIDER_LABELS = {
    all: '全部',
    codex: 'Codex',
    claude: 'Claude',
    anthropic: 'Claude',
    antigravity: 'Antigravity',
    gemini: 'Gemini',
    'gemini-cli': 'Gemini CLI',
    aistudio: 'AI Studio',
    vertex: 'Vertex',
    kimi: 'Kimi',
    copilot: 'Copilot',
    qwen: 'Qwen',
    iflow: 'iFlow',
    xai: 'xAI',
    devin: 'Devin',
    meta: 'Meta',
    'google-ultra': 'Google Ultra'
  };

  var PROVIDER_COLORS = {
    codex: { bg: 'rgba(16, 163, 127, 0.14)', text: '#0f8c6c', border: 'rgba(16, 163, 127, 0.32)' },
    claude: { bg: 'rgba(217, 119, 6, 0.14)', text: '#b45309', border: 'rgba(217, 119, 6, 0.32)' },
    antigravity: { bg: 'rgba(124, 58, 237, 0.14)', text: '#7c3aed', border: 'rgba(124, 58, 237, 0.32)' },
    gemini: { bg: 'rgba(37, 99, 235, 0.14)', text: '#2563eb', border: 'rgba(37, 99, 235, 0.32)' },
    'gemini-cli': { bg: 'rgba(37, 99, 235, 0.14)', text: '#2563eb', border: 'rgba(37, 99, 235, 0.32)' },
    aistudio: { bg: 'rgba(2, 132, 199, 0.14)', text: '#0284c7', border: 'rgba(2, 132, 199, 0.32)' },
    vertex: { bg: 'rgba(14, 116, 144, 0.14)', text: '#0e7490', border: 'rgba(14, 116, 144, 0.32)' },
    kimi: { bg: 'rgba(219, 39, 119, 0.14)', text: '#be185d', border: 'rgba(219, 39, 119, 0.32)' },
    copilot: { bg: 'rgba(79, 70, 229, 0.14)', text: '#4f46e5', border: 'rgba(79, 70, 229, 0.32)' },
    xai: { bg: 'rgba(100, 116, 139, 0.16)', text: '#475569', border: 'rgba(100, 116, 139, 0.34)' },
    devin: { bg: 'rgba(13, 148, 136, 0.14)', text: '#0f766e', border: 'rgba(13, 148, 136, 0.32)' },
    meta: { bg: 'rgba(59, 130, 246, 0.14)', text: '#1d4ed8', border: 'rgba(59, 130, 246, 0.32)' },
    'google-ultra': { bg: 'rgba(37, 99, 235, 0.14)', text: '#1d4ed8', border: 'rgba(37, 99, 235, 0.32)' }
  };

  var ZONE_META = [
    { key: 'ok', label: '正常', color: 'var(--success-color,#1b7d52)' },
    { key: 'cooldown', label: '冷却中', color: 'var(--warning-color,#b45309)' },
    { key: 'resting', label: '休息中', color: '#6366f1' },
    { key: 'relogin', label: '需重登', color: 'var(--error-color,#c43a2c)' },
    { key: 'error', label: '异常', color: '#dc2626' },
    { key: 'disabled', label: '已禁用', color: 'var(--text-tertiary,#6a6970)' }
  ];

  function loadPrefs() {
    var fallback = {
      viewMode: 'card',
      density: 'standard',
      pageSize: 50,
      grouped: false,
      columns: { quota: true, load: true, health: true, schedule: true, updated: true }
    };
    try {
      var raw = window.localStorage.getItem(PREFS_KEY);
      if (!raw) return fallback;
      var parsed = JSON.parse(raw);
      if (!parsed || typeof parsed !== 'object') return fallback;
      var cols = parsed.columns && typeof parsed.columns === 'object' ? parsed.columns : {};
      return {
        viewMode: parsed.viewMode === 'list' ? 'list' : 'card',
        density: parsed.density === 'compact' ? 'compact' : 'standard',
        pageSize: [20, 50, 100, 200].indexOf(Number(parsed.pageSize)) >= 0 ? Number(parsed.pageSize) : 50,
        grouped: parsed.grouped === true,
        columns: {
          quota: cols.quota !== false,
          load: cols.load !== false,
          health: cols.health !== false,
          schedule: cols.schedule !== false,
          updated: cols.updated !== false
        }
      };
    } catch (e) {
      return fallback;
    }
  }

  function savePrefs() {
    try {
      window.localStorage.setItem(PREFS_KEY, JSON.stringify({
        viewMode: state.viewMode,
        density: state.density,
        pageSize: state.pageSize,
        grouped: state.grouped,
        columns: state.columns
      }));
    } catch (e) {}
  }

  var initialPrefs = loadPrefs();

  var state = {
    apiBase: '',
    authHeader: '',
    authValue: '',
    files: [],
    observedAtMs: Date.now(),
    loaded: false,
    loading: false,
    error: '',

    // View preferences
    viewMode: initialPrefs.viewMode, // 'card' | 'list'
    density: initialPrefs.density,   // 'standard' | 'compact'
    pageSize: initialPrefs.pageSize, // 20 | 50 | 100 | 200
    grouped: initialPrefs.grouped,   // boolean
    columns: initialPrefs.columns,
    colMenuOpen: false,

    // Synced filters from native AuthFilesPage controls + summary zone filter
    providerFilter: 'all',
    statusFilter: 'all', // 'all' | 'enabled' | 'disabled' | 'problem'
    zoneFilter: 'all',   // 'all' | 'ok' | 'cooldown' | 'resting' | 'relogin' | 'error' | 'disabled'
    search: '',
    sortKey: 'default',  // 'default' | 'az' | 'problem' | 'quota' | 'expiry' | 'reset' | 'inflight' | 'today' | 'spend' | 'total' | 'priority' | 'updated'
    sortDir: 'asc',      // 'asc' | 'desc'
    page: 1,

    // Selection & expansion & collapsed status groups
    selected: {},        // name -> true
    lastClickedKey: '',
    expanded: {},        // key -> true
    collapsedGroups: {}, // zoneKey -> true

    // Async trackers & caches
    statusBusy: {},      // key -> true
    refreshBusy: {},     // key -> true
    verifyBusy: {},      // key -> true
    verifyResults: {},   // key -> { ok, channel, latencyMs, error }
    cooldownBusy: {},    // authIndex -> true
    quotaBusy: {},       // authIndex -> true
    resetCreditBusy: {}, // key -> true
    quotaCache: {},      // authIndex -> { plan, primary, secondary, credits, resetCredits, fetchedAt, live }
    detailCache: {},     // name -> { loading, data, error }
    batchBusy: false,
    dirtyForCardSync: false,

    // Active overflow menu & modal
    openMenuKey: '',
    openMenuRect: null,
    modal: null,         // null | { type: 'models'|'edit'|'confirm-delete'|'relogin'|'confirm-reset-credit', ... }
    toasts: []
  };

  function extractBaseFromURL(rawUrl) {
    if (!rawUrl || typeof rawUrl !== 'string') return null;
    var m = rawUrl.match(/^(https?:\/\/[^\/]+)?(.*?)(\/v(?:0|8)\/management(?:\/|$))/i);
    if (!m) return null;
    return (m[1] || '') + (m[2] || '');
  }

  function isManagementURL(rawUrl) {
    return extractBaseFromURL(rawUrl) !== null;
  }

  function isCredentialsListURL(rawUrl, method) {
    if (!rawUrl || typeof rawUrl !== 'string') return false;
    var m = (method || 'GET').toUpperCase();
    if (m !== 'GET') return false;
    var noHash = rawUrl.split('#')[0];
    var parts = noHash.split('?');
    var path = parts[0];
    var query = parts[1] || '';
    if (!/\/v(?:0|8)\/management\/(?:credentials|auth-files)\/?$/i.test(path)) return false;
    if (/(?:^|&)(?:name|auth_index)=/i.test(query)) return false;
    return true;
  }

  function isAPICallURL(rawUrl, method) {
    if (!rawUrl || typeof rawUrl !== 'string') return false;
    if ((method || '').toUpperCase() !== 'POST') return false;
    var path = rawUrl.split('#')[0].split('?')[0];
    return /\/v(?:0|8)\/management\/(?:requests\/api-call|api-call)\/?$/i.test(path);
  }

  function captureAuth(rawUrl, headerName, headerValue) {
    if (!headerName || !headerValue) return;
    var lower = String(headerName).toLowerCase();
    if (lower !== 'authorization' && lower !== 'x-management-key') return;
    var base = extractBaseFromURL(rawUrl);
    if (base === null) return;
    var changed = (state.authHeader !== headerName || state.authValue !== headerValue || state.apiBase !== base);
    state.apiBase = base;
    state.authHeader = headerName;
    state.authValue = headerValue;
    if (changed && state.viewMode === 'list' && !state.loaded && !state.loading) {
      fetchCredentials(true);
    }
  }

  function ingestCredentialsPayload(data) {
    if (!data || typeof data !== 'object' || !Array.isArray(data.files)) return;
    state.files = data.files.slice();
    var obs = data.observed_at ? Date.parse(data.observed_at) : NaN;
    state.observedAtMs = isFinite(obs) ? obs : Date.now();
    state.loaded = true;
    state.loading = false;
    state.error = '';

    // Prune stale selections and expansions
    var validNames = {};
    var validKeys = {};
    for (var i = 0; i < state.files.length; i++) {
      var f = state.files[i];
      if (f && f.name) validNames[f.name] = true;
      validKeys[fileKey(f)] = true;
    }
    Object.keys(state.selected).forEach(function (name) {
      if (!validNames[name]) delete state.selected[name];
    });
    Object.keys(state.expanded).forEach(function (k) {
      if (!validKeys[k]) delete state.expanded[k];
    });

    scheduleSync();
  }

  function parseTimestampMs(raw) {
    if (raw === undefined || raw === null || raw === '') return 0;
    if (typeof raw === 'number' && isFinite(raw)) {
      if (raw > 1e12) return raw;
      if (raw > 1e9) return raw * 1000;
      return 0;
    }
    var s = String(raw).trim();
    if (!s) return 0;
    if (/^\d+(?:\.\d+)?$/.test(s)) {
      var num = parseFloat(s);
      if (num > 1e12) return num;
      if (num > 1e9) return num * 1000;
      return 0;
    }
    var parsed = Date.parse(s);
    return isFinite(parsed) ? parsed : 0;
  }

  function buildWindowInfo(label, usedPct, windowMinutes, resetAtMs) {
    if (usedPct === null || usedPct === undefined || !isFinite(usedPct)) return null;
    var used = Math.max(0, Math.min(100, Number(usedPct)));
    var rem = Math.max(0, Math.min(100, Math.round(100 - used)));
    var mins = (windowMinutes && isFinite(windowMinutes) && windowMinutes > 0) ? Math.round(windowMinutes) : 0;
    var nowMs = Date.now();
    var resetMs = resetAtMs && isFinite(resetAtMs) ? resetAtMs : 0;
    var overdue = resetMs > 0 && resetMs <= nowMs;
    var resetSec = resetMs > nowMs ? Math.round((resetMs - nowMs) / 1000) : 0;
    var timePct = null;
    var pace = null;
    if (mins > 0 && resetMs > 0) {
      var winMs = mins * 60000;
      var elapsedMs = winMs - Math.max(0, resetMs - nowMs);
      var clampedElapsed = Math.max(0, Math.min(winMs, elapsedMs));
      timePct = Math.round((clampedElapsed / winMs) * 100);
      if (timePct >= 5) {
        pace = used / timePct;
      }
    }
    return {
      label: label || (mins ? formatWindowMinutes(mins) : '主窗口'),
      usedPct: Math.round(used),
      remainingPct: rem,
      windowMinutes: mins,
      resetAtMs: resetMs,
      resetSec: resetSec,
      overdue: overdue,
      timePct: timePct,
      pace: pace
    };
  }

  function parseCodexQuotaBody(bodyObj) {
    if (!bodyObj || typeof bodyObj !== 'object') return null;
    var plan = bodyObj.plan_type || bodyObj.planType || '';
    var rl = bodyObj.rate_limit || bodyObj.rateLimit || null;
    var primary = null;
    var secondary = null;
    if (rl && typeof rl === 'object') {
      var pw = rl.primary_window || rl.primaryWindow;
      var sw = rl.secondary_window || rl.secondaryWindow;
      if (pw && typeof pw.used_percent === 'number') {
        var pMins = typeof pw.limit_window_seconds === 'number' ? Math.round(pw.limit_window_seconds / 60) : 300;
        var pReset = parseTimestampMs(pw.reset_at);
        if (!pReset && typeof pw.reset_after_seconds === 'number' && pw.reset_after_seconds > 0) {
          pReset = Date.now() + pw.reset_after_seconds * 1000;
        }
        primary = buildWindowInfo(formatWindowMinutes(pMins), pw.used_percent, pMins, pReset);
      }
      if (sw && typeof sw.used_percent === 'number') {
        var sMins = typeof sw.limit_window_seconds === 'number' ? Math.round(sw.limit_window_seconds / 60) : 10080;
        var sReset = parseTimestampMs(sw.reset_at);
        if (!sReset && typeof sw.reset_after_seconds === 'number' && sw.reset_after_seconds > 0) {
          sReset = Date.now() + sw.reset_after_seconds * 1000;
        }
        secondary = buildWindowInfo(formatWindowMinutes(sMins), sw.used_percent, sMins, sReset);
      }
    }
    var credits = null;
    if (bodyObj.credits && typeof bodyObj.credits === 'object') {
      credits = {
        has_credits: Boolean(bodyObj.credits.has_credits),
        unlimited: Boolean(bodyObj.credits.unlimited),
        balance: bodyObj.credits.balance !== undefined && bodyObj.credits.balance !== null ? String(bodyObj.credits.balance) : ''
      };
    }
    if (!plan && !primary && !secondary && !credits) return null;
    return {
      plan: normalizePlanLabel(plan),
      primary: primary,
      secondary: secondary,
      credits: credits,
      resetCredits: null,
      fetchedAt: new Date().toISOString(),
      live: true
    };
  }

  function parseClaudeQuotaBody(bodyObj) {
    if (!bodyObj || typeof bodyObj !== 'object') return null;
    var five = bodyObj.five_hour;
    var seven = bodyObj.seven_day;
    var primary = null;
    var secondary = null;
    if (five && typeof five.utilization === 'number') {
      var u5 = five.utilization <= 1 ? five.utilization * 100 : five.utilization;
      primary = buildWindowInfo('5h', u5, 300, parseTimestampMs(five.resets_at));
    }
    if (seven && typeof seven.utilization === 'number') {
      var u7 = seven.utilization <= 1 ? seven.utilization * 100 : seven.utilization;
      secondary = buildWindowInfo('7d', u7, 10080, parseTimestampMs(seven.resets_at));
    }
    if (!primary && !secondary) return null;
    return {
      plan: '',
      primary: primary,
      secondary: secondary,
      credits: null,
      resetCredits: null,
      fetchedAt: new Date().toISOString(),
      live: true
    };
  }

  function ingestAPICallQuota(reqBodyText, respObj) {
    try {
      if (!reqBodyText || !respObj || typeof respObj !== 'object') return;
      if (typeof respObj.status_code !== 'number' || respObj.status_code < 200 || respObj.status_code >= 300) return;
      var req = JSON.parse(reqBodyText);
      var authIdx = req.auth_index || req.authIndex || req.AuthIndex || '';
      var url = String(req.url || '');
      if (!authIdx || !url) return;
      var parsedBody = typeof respObj.body === 'string' ? JSON.parse(respObj.body) : respObj.body;
      var q = null;
      if (url.indexOf('/wham/usage') >= 0) {
        q = parseCodexQuotaBody(parsedBody);
      } else if (url.indexOf('/api/oauth/usage') >= 0) {
        q = parseClaudeQuotaBody(parsedBody);
      }
      if (q) {
        state.quotaCache[authIdx] = q;
        scheduleSync();
      }
    } catch (e) {}
  }

  // Install XHR and fetch hooks before app bundle runs
  var origOpen = XMLHttpRequest.prototype.open;
  var origSetHeader = XMLHttpRequest.prototype.setRequestHeader;
  var origSend = XMLHttpRequest.prototype.send;

  XMLHttpRequest.prototype.open = function (method, url) {
    this.__cpaAflMethod = typeof method === 'string' ? method : 'GET';
    this.__cpaAflUrl = typeof url === 'string' ? url : '';
    return origOpen.apply(this, arguments);
  };

  XMLHttpRequest.prototype.setRequestHeader = function (name, value) {
    try {
      if (this.__cpaAflUrl && isManagementURL(this.__cpaAflUrl)) {
        captureAuth(this.__cpaAflUrl, name, value);
      }
    } catch (e) {}
    return origSetHeader.apply(this, arguments);
  };

  XMLHttpRequest.prototype.send = function (body) {
    try {
      var xhr = this;
      var url = xhr.__cpaAflUrl || '';
      var method = xhr.__cpaAflMethod || 'GET';
      if (isCredentialsListURL(url, method)) {
        xhr.addEventListener('load', function () {
          try {
            if (xhr.status >= 200 && xhr.status < 300) {
              var text = typeof xhr.responseText === 'string' ? xhr.responseText : '';
              if (text) ingestCredentialsPayload(JSON.parse(text));
            }
          } catch (e) {}
        });
      } else if (isAPICallURL(url, method) && typeof body === 'string') {
        var reqBodyCopy = body;
        xhr.addEventListener('load', function () {
          try {
            if (xhr.status >= 200 && xhr.status < 300 && typeof xhr.responseText === 'string') {
              ingestAPICallQuota(reqBodyCopy, JSON.parse(xhr.responseText));
            }
          } catch (e) {}
        });
      }
    } catch (e) {}
    return origSend.apply(this, arguments);
  };

  var prevFetch = typeof window.fetch === 'function' ? window.fetch.bind(window) : null;
  if (prevFetch) {
    window.fetch = function (input, init) {
      var url = '';
      var method = 'GET';
      var bodyText = '';
      try {
        url = typeof input === 'string' ? input : (input && input.url ? input.url : '');
        method = (init && init.method) || (input && input.method) || 'GET';
        if (init && typeof init.body === 'string') bodyText = init.body;
        if (url && isManagementURL(url)) {
          var headers = (init && init.headers) || (input && input.headers);
          if (headers) {
            if (typeof headers.forEach === 'function') {
              headers.forEach(function (v, k) { captureAuth(url, k, v); });
            } else if (Array.isArray(headers)) {
              headers.forEach(function (pair) {
                if (pair && pair.length >= 2) captureAuth(url, pair[0], pair[1]);
              });
            } else if (typeof headers === 'object') {
              Object.keys(headers).forEach(function (k) { captureAuth(url, k, headers[k]); });
            }
          }
        }
      } catch (e) {}

      var promise = prevFetch.apply(window, arguments);
      if (isCredentialsListURL(url, method)) {
        promise.then(function (resp) {
          if (resp && resp.ok && typeof resp.clone === 'function') {
            resp.clone().json().then(ingestCredentialsPayload).catch(function () {});
          }
        }).catch(function () {});
      } else if (isAPICallURL(url, method) && bodyText) {
        promise.then(function (resp) {
          if (resp && resp.ok && typeof resp.clone === 'function') {
            resp.clone().json().then(function (d) { ingestAPICallQuota(bodyText, d); }).catch(function () {});
          }
        }).catch(function () {});
      }
      return promise;
    };
  }

  function apiURL(path) {
    var base = state.apiBase || '';
    if (base.endsWith('/')) base = base.slice(0, -1);
    return base + path;
  }

  function authHeaders(extra) {
    var h = {};
    if (state.authHeader && state.authValue) {
      h[state.authHeader] = state.authValue;
    }
    if (extra) {
      Object.keys(extra).forEach(function (k) { h[k] = extra[k]; });
    }
    return h;
  }

  function rawFetch(path, opts) {
    var fn = prevFetch || window.fetch.bind(window);
    opts = opts || {};
    opts.headers = authHeaders(opts.headers || {});
    return fn(apiURL(path), opts);
  }

  // ---------- Domain & Formatting Helpers ----------

  function normalizeProvider(raw) {
    var s = String(raw || '').trim().toLowerCase();
    if (!s) return 'unknown';
    if (s === 'anthropic') return 'claude';
    return s;
  }

  function providerDisplay(prov) {
    var p = normalizeProvider(prov);
    return PROVIDER_LABELS[p] || (p ? p.charAt(0).toUpperCase() + p.slice(1) : 'Unknown');
  }

  function providerStyle(prov) {
    var p = normalizeProvider(prov);
    var c = PROVIDER_COLORS[p];
    if (c) return 'background:' + c.bg + ';color:' + c.text + ';border-color:' + c.border + ';';
    return 'background:var(--bg-tertiary,#e9e6de);color:var(--text-secondary,#4d4c52);border-color:var(--border-color,#e0dcd2);';
  }

  function fileKey(f) {
    if (!f) return '';
    return String(f.auth_index || f.id || f.name || '');
  }

  function isRuntimeOnly(f) {
    return Boolean(f && (f.runtime_only === true || f.runtimeOnly === true || String(f.runtime_only) === 'true'));
  }

  function getPrimaryIdentity(f) {
    if (!f) return { primary: '', secondary: '', mono: false };
    var email = typeof f.email === 'string' ? f.email.trim() : '';
    var account = typeof f.account === 'string' ? f.account.trim() : '';
    var label = typeof f.label === 'string' ? f.label.trim() : '';
    var name = typeof f.name === 'string' ? f.name.trim() : '';
    var primary = email || account || label || name || String(f.id || '');
    var mono = (!email && !account && !label && Boolean(name));
    var secondary = (name && name !== primary) ? name : '';
    return { primary: primary, secondary: secondary, mono: mono };
  }

  function getActiveCooldowns(f) {
    if (!f || !Array.isArray(f.cooldowns) || f.cooldowns.length === 0) return [];
    var elapsedSec = Math.max(0, Math.floor((Date.now() - state.observedAtMs) / 1000));
    var out = [];
    for (var i = 0; i < f.cooldowns.length; i++) {
      var c = f.cooldowns[i];
      if (!c) continue;
      var rem = 0;
      if (typeof c.remaining_seconds === 'number') {
        rem = Math.max(0, Math.round(c.remaining_seconds - elapsedSec));
      } else if (c.retry_at) {
        var ts = Date.parse(c.retry_at);
        if (isFinite(ts)) rem = Math.max(0, Math.round((ts - Date.now()) / 1000));
      }
      if (rem > 0) {
        out.push({
          scope: c.scope || 'model',
          modelKey: c.model_key || '',
          reason: c.reason || '',
          remainingSeconds: rem,
          httpStatus: c.http_status || 0,
          retryAt: c.retry_at || ''
        });
      }
    }
    return out;
  }

  function needsSignIn(f) {
    if (!f) return false;
    return f.requires_sign_in === true || f.next_action === 'sign_in';
  }

  function isRestingFile(f) {
    return Boolean(f && !f.disabled && f.active_hours && f.active_hours_active === false);
  }

  function getAccountZone(f) {
    if (!f) return 'error';
    if (f.disabled === true) return 'disabled';
    if (needsSignIn(f)) return 'relogin';
    if (getActiveCooldowns(f).length > 0) return 'cooldown';
    if (f.unavailable === true || String(f.status || '').toLowerCase() === 'error' || f.quota_blocked === true) return 'error';
    if (isRestingFile(f)) return 'resting';
    return 'ok';
  }

  function isProblemFile(f) {
    var z = getAccountZone(f);
    return z === 'relogin' || z === 'cooldown' || z === 'error';
  }

  function statusSeverity(f) {
    var z = getAccountZone(f);
    if (z === 'relogin') return 0;
    if (z === 'error') return 1;
    if (z === 'cooldown') return 2;
    if (z === 'resting') return 3;
    if (z === 'ok') return 4;
    return 5;
  }

  function normalizePlanLabel(raw) {
    var s = String(raw || '').trim();
    if (!s) return '';
    var lower = s.toLowerCase().replace(/[\s_-]+/g, '_');
    if (lower === 'free') return 'Free';
    if (lower === 'go' || lower === 'chatgpt_go') return 'Go';
    if (lower === 'edu_plus' || lower === 'eduplus') return 'Edu Plus';
    if (lower === 'edu_pro' || lower === 'edupro') return 'Edu Pro';
    if (lower === 'edu' || lower.indexOf('education') >= 0) return 'Edu';
    if (lower === 'business' || lower.indexOf('business') >= 0) return 'Business';
    if (lower === 'team' || lower.indexOf('team') >= 0) return 'Team';
    if (lower === 'enterprise' || lower.indexOf('enterprise') >= 0) return 'Enterprise';
    if (lower === 'plus' || lower.indexOf('plus') >= 0) return 'Plus';
    if (lower === 'pro' || lower.indexOf('pro') >= 0) return 'Pro';
    if (lower.indexOf('max_20x') >= 0 || lower.indexOf('20x') >= 0) return 'Max 20x';
    if (lower.indexOf('max_5x') >= 0 || lower.indexOf('5x') >= 0) return 'Max 5x';
    if (lower.indexOf('max') >= 0) return 'Max';
    if (lower.indexOf('ultra') >= 0) return 'Ultra';
    return s.length > 14 ? s.slice(0, 14) : s;
  }

  function formatWindowMinutes(mins) {
    if (!isFinite(mins) || mins <= 0) return '主窗口';
    if (mins >= 10000) return '7d';
    if (mins >= 1440) return Math.round(mins / 1440) + 'd';
    if (mins >= 60) return Math.round(mins / 60) + 'h';
    return mins + 'm';
  }

  function getSignalCI(signals, key) {
    if (!signals || typeof signals !== 'object') return null;
    if (signals[key] !== undefined && signals[key] !== null) return signals[key];
    var target = key.toLowerCase();
    var keys = Object.keys(signals);
    for (var i = 0; i < keys.length; i++) {
      if (keys[i].toLowerCase() === target) return signals[keys[i]];
    }
    return null;
  }

  function getSubscriptionExpiryInfo(f) {
    if (!f) return null;
    var raw = f.subscription_expires_at || '';
    var source = f.subscription_expires_source || '';
    if (!raw && f.id_token && typeof f.id_token === 'object' && f.id_token.chatgpt_subscription_active_until) {
      raw = f.id_token.chatgpt_subscription_active_until;
      source = 'oauth';
    }
    if (!raw) return null;
    var ts = parseTimestampMs(raw);
    if (!ts) return null;
    var diffMs = ts - Date.now();
    var diffDays = diffMs / 86400000;
    var label = '';
    var tone = 'neutral';
    if (diffMs <= 0) {
      label = '已过期';
      tone = 'err';
    } else if (diffDays < 1) {
      label = '剩 ' + Math.max(1, Math.ceil(diffMs / 3600000)) + 'h';
      tone = 'err';
    } else if (diffDays <= 3) {
      label = '剩 ' + Math.ceil(diffDays) + 'd';
      tone = 'err';
    } else if (diffDays <= 7) {
      label = '剩 ' + Math.ceil(diffDays) + 'd';
      tone = 'warn';
    } else {
      label = '剩 ' + Math.floor(diffDays) + 'd';
      tone = 'ok';
    }
    var d = new Date(ts);
    var dateStr = d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
    return {
      ts: ts,
      raw: String(raw),
      dateStr: dateStr,
      source: source || 'oauth',
      label: label,
      tone: tone,
      diffDays: diffDays
    };
  }

  function convertServerCodexWindow(w, fallbackLabel, defaultMins) {
    if (!w || typeof w !== 'object') return null;
    var used = w.used_percent;
    if (used === undefined || used === null || !isFinite(Number(used))) return null;
    var mins = w.window_minutes ? Number(w.window_minutes) : defaultMins;
    var resetMs = parseTimestampMs(w.reset_at);
    if (!resetMs && typeof w.reset_after_seconds === 'number' && w.reset_after_seconds > 0) {
      resetMs = Date.now() + w.reset_after_seconds * 1000;
    }
    var lbl = w.label || (mins ? formatWindowMinutes(mins) : fallbackLabel);
    return buildWindowInfo(lbl, Number(used), mins, resetMs);
  }

  function extractQuotaSummary(f) {
    if (!f) return null;
    var prov = normalizeProvider(f.type || f.provider);
    var authIdx = String(f.auth_index || '');
    var cached = authIdx && state.quotaCache[authIdx] ? state.quotaCache[authIdx] : null;
    var srv = f.codex_quota && typeof f.codex_quota === 'object' ? f.codex_quota : null;
    var sig = f.quota && f.quota.signals && typeof f.quota.signals === 'object' ? f.quota.signals : null;

    var plan = '';
    if (cached && cached.plan) plan = cached.plan;
    if (!plan && srv && srv.plan_type) plan = normalizePlanLabel(srv.plan_type);
    if (!plan && f.id_token && typeof f.id_token === 'object') {
      plan = normalizePlanLabel(f.id_token.chatgpt_plan_type || f.id_token.plan_type || '');
    }
    if (!plan && sig) {
      plan = normalizePlanLabel(getSignalCI(sig, 'X-Codex-Plan-Type') || getSignalCI(sig, 'plan') || '');
    }
    if (!plan && (f.rate_limit_tier || f.organization_type)) {
      plan = normalizePlanLabel(f.rate_limit_tier || f.organization_type);
    }

    var primary = cached && cached.primary ? cached.primary : null;
    var secondary = cached && cached.secondary ? cached.secondary : null;
    var credits = (cached && cached.credits) || (srv && srv.credits) || null;
    var resetCredits = (cached && cached.resetCredits) || (srv && srv.reset_credits) || null;
    var fetchedAt = (cached && cached.fetchedAt) || (srv && srv.fetched_at) || '';
    var live = Boolean((cached && cached.live) || (srv && srv.source === 'wham_usage'));

    if (!primary && srv && srv.primary) {
      primary = convertServerCodexWindow(srv.primary, '5h', 300);
    }
    if (!secondary && srv && srv.secondary) {
      secondary = convertServerCodexWindow(srv.secondary, '7d', 10080);
    }

    // Fallback to passive signals
    if (!primary && !secondary && sig) {
      if (prov === 'codex') {
        var pu = parseFloat(getSignalCI(sig, 'X-Codex-Primary-Used-Percent'));
        var su = parseFloat(getSignalCI(sig, 'X-Codex-Secondary-Used-Percent'));
        var pm = parseFloat(getSignalCI(sig, 'X-Codex-Primary-Window-Minutes'));
        var sm = parseFloat(getSignalCI(sig, 'X-Codex-Secondary-Window-Minutes'));
        var pr = parseTimestampMs(getSignalCI(sig, 'X-Codex-Primary-Reset-At'));
        var sr = parseTimestampMs(getSignalCI(sig, 'X-Codex-Secondary-Reset-At'));
        if (isFinite(pu)) primary = buildWindowInfo(isFinite(pm) ? formatWindowMinutes(pm) : '5h', pu, isFinite(pm) ? pm : 300, pr);
        if (isFinite(su)) secondary = buildWindowInfo(isFinite(sm) ? formatWindowMinutes(sm) : '7d', su, isFinite(sm) ? sm : 10080, sr);
        if (!credits) {
          var hc = getSignalCI(sig, 'X-Codex-Credits-Has-Credits');
          var unl = getSignalCI(sig, 'X-Codex-Credits-Unlimited');
          var bal = getSignalCI(sig, 'X-Codex-Credits-Balance');
          if (hc !== null || unl !== null || bal !== null) {
            credits = {
              has_credits: String(hc).toLowerCase() === 'true',
              unlimited: String(unl).toLowerCase() === 'true',
              balance: bal !== null ? String(bal) : ''
            };
          }
        }
      } else if (prov === 'claude') {
        var u5 = parseFloat(getSignalCI(sig, 'Anthropic-Ratelimit-Unified-5h-Utilization'));
        var u7 = parseFloat(getSignalCI(sig, 'Anthropic-Ratelimit-Unified-7d-Utilization'));
        if (isFinite(u5)) primary = buildWindowInfo('5h', u5 <= 1 ? u5 * 100 : u5, 300, parseTimestampMs(getSignalCI(sig, 'Anthropic-Ratelimit-Unified-5h-Reset')));
        if (isFinite(u7)) secondary = buildWindowInfo('7d', u7 <= 1 ? u7 * 100 : u7, 10080, parseTimestampMs(getSignalCI(sig, 'Anthropic-Ratelimit-Unified-7d-Reset')));
      } else if (prov === 'devin') {
        var dr = parseFloat(getSignalCI(sig, 'daily_quota_remaining_percent'));
        var wr = parseFloat(getSignalCI(sig, 'weekly_quota_remaining_percent'));
        if (isFinite(dr)) primary = buildWindowInfo('日', 100 - dr, 1440, 0);
        if (isFinite(wr)) secondary = buildWindowInfo('周', 100 - wr, 10080, 0);
      }
    }

    if (!plan && !primary && !secondary && !credits && !resetCredits) return null;
    return {
      plan: plan,
      primary: primary,
      secondary: secondary,
      primaryLabel: primary ? primary.label : '',
      primaryPct: primary ? primary.remainingPct : null,
      secondaryLabel: secondary ? secondary.label : '',
      secondaryPct: secondary ? secondary.remainingPct : null,
      credits: credits,
      resetCredits: resetCredits,
      fetchedAt: fetchedAt,
      live: live
    };
  }

  function supportsLiveQuotaProbe(f) {
    if (!f || isRuntimeOnly(f) || f.disabled) return false;
    var p = normalizeProvider(f.type || f.provider);
    if (p === 'codex') return Boolean(f.name || f.auth_index);
    if (p === 'claude') return Boolean(f.auth_index);
    return false;
  }

  function formatDurationShort(sec) {
    if (!isFinite(sec) || sec <= 0) return '0s';
    if (sec < 60) return sec + 's';
    if (sec < 3600) return Math.ceil(sec / 60) + 'm';
    if (sec < 86400) {
      var h = Math.floor(sec / 3600);
      var m = Math.round((sec % 3600) / 60);
      return m > 0 ? (h + 'h' + m + 'm') : (h + 'h');
    }
    var d = Math.floor(sec / 86400);
    var rh = Math.round((sec % 86400) / 3600);
    return rh > 0 ? (d + 'd' + rh + 'h') : (d + 'd');
  }

  function formatRelativeTime(raw) {
    if (!raw) return '—';
    var ts = typeof raw === 'number' ? raw : Date.parse(raw);
    if (!isFinite(ts) || ts <= 0) return '—';
    var diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
    if (diffSec < 60) return '刚刚';
    if (diffSec < 3600) return Math.floor(diffSec / 60) + 'm';
    if (diffSec < 86400) return Math.floor(diffSec / 3600) + 'h';
    if (diffSec < 86400 * 30) return Math.floor(diffSec / 86400) + 'd';
    var d = new Date(ts);
    var mm = String(d.getMonth() + 1).padStart(2, '0');
    var dd = String(d.getDate()).padStart(2, '0');
    return mm + '-' + dd;
  }

  function formatFullTime(raw) {
    if (!raw) return '';
    var ts = typeof raw === 'number' ? raw : Date.parse(raw);
    if (!isFinite(ts) || ts <= 0) return String(raw);
    try {
      return new Date(ts).toLocaleString();
    } catch (e) {
      return String(raw);
    }
  }

  function formatSize(bytes) {
    if (!bytes || bytes <= 0) return '—';
    if (bytes < 1024) return bytes + ' B';
    return (bytes / 1024).toFixed(1) + ' KB';
  }

  function formatUSD(v) {
    var n = Number(v || 0);
    if (!isFinite(n) || n <= 0) return '$0.00';
    if (n < 0.0001) return '$' + Number(n.toPrecision(4)).toFixed(12).replace(/0+$/, '');
    if (n < 0.01) return '$' + n.toFixed(4);
    if (n < 10) return '$' + n.toFixed(2);
    return '$' + n.toFixed(1);
  }

  function formatTokensShort(v) {
    var n = Number(v || 0);
    if (!isFinite(n) || n <= 0) return '0';
    if (n >= 1e9) return (n / 1e9).toFixed(2) + 'B';
    if (n >= 1e6) return (n / 1e6).toFixed(2) + 'M';
    if (n >= 1e3) return (n / 1e3).toFixed(1) + 'K';
    return String(Math.round(n));
  }

  function formatCreditsBadge(credits) {
    if (!credits || typeof credits !== 'object') return '';
    if (credits.unlimited) return '<span class="cpa-afl-chip ok" title="Codex Credits: Unlimited">积分 无限</span>';
    if (credits.has_credits) {
      var bal = credits.balance ? String(credits.balance) : '可用';
      return '<span class="cpa-afl-chip info cpa-afl-mono" title="Codex 额外积分余额">积分 ' + escapeHtml(bal) + '</span>';
    }
    return '<span class="cpa-afl-chip muted" title="无 Codex 额外积分">无积分</span>';
  }

  function formatResetCreditsBadge(rc, key, compact) {
    if (!rc || typeof rc !== 'object') return '';
    var cnt = Number(rc.available_count || 0);
    if (!isFinite(cnt) || cnt <= 0) return '';
    var earliestMs = 0;
    if (Array.isArray(rc.credits)) {
      for (var i = 0; i < rc.credits.length; i++) {
        var ms = parseTimestampMs(rc.credits[i] && rc.credits[i].expires_at);
        if (ms > 0 && (earliestMs === 0 || ms < earliestMs)) earliestMs = ms;
      }
    }
    var tip = '可用限流重置券 ' + cnt + ' 张';
    if (earliestMs > Date.now()) {
      tip += ' · 最早到期 ' + formatDurationShort(Math.round((earliestMs - Date.now()) / 1000));
    }
    return '<span class="cpa-afl-chip warn cpa-afl-mono" title="' + escapeHtml(tip) + '">重置券×' + cnt + '</span>';
  }

  function quotaBarColor(pct) {
    if (pct >= 50) return 'var(--success-color,#1b7d52)';
    if (pct >= 20) return 'var(--quota-medium-color,#e0aa14)';
    return 'var(--error-color,#c43a2c)';
  }

  function escapeHtml(str) {
    return String(str === undefined || str === null ? '' : str)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function addToast(msg, tone) {
    var id = 't_' + Date.now() + '_' + Math.random().toString(36).slice(2, 6);
    state.toasts.push({ id: id, msg: msg, tone: tone || 'info' });
    renderToasts();
    setTimeout(function () {
      state.toasts = state.toasts.filter(function (t) { return t.id !== id; });
      renderToasts();
    }, 3000);
  }

  // ---------- API Actions ----------

  function fetchCredentials(silent) {
    if (!state.authHeader || !state.authValue) return Promise.resolve();
    if (!silent) {
      state.loading = true;
      renderAll();
    }
    return rawFetch('/v8/management/credentials', {
      method: 'GET',
      headers: { Accept: 'application/json' }
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      ingestCredentialsPayload(data);
    }).catch(function (err) {
      state.loading = false;
      state.error = err && err.message ? err.message : '加载认证文件失败';
      renderAll();
    });
  }

  function replaceCredentialInState(updated) {
    if (!updated || typeof updated !== 'object') return;
    var uKey = fileKey(updated);
    for (var i = 0; i < state.files.length; i++) {
      if ((updated.name && state.files[i].name === updated.name) || (uKey && fileKey(state.files[i]) === uKey)) {
        state.files[i] = updated;
        return;
      }
    }
  }

  function toggleEnableFile(f) {
    if (!f || isRuntimeOnly(f)) return;
    var key = fileKey(f);
    if (state.statusBusy[key]) return;
    var nextDisabled = !f.disabled;
    state.statusBusy[key] = true;
    renderAll();

    var payload = { name: f.name, disabled: nextDisabled };
    if (f.auth_index) payload.auth_index = f.auth_index;

    rawFetch('/v8/management/credentials/status', {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(payload)
    }).then(function (resp) {
      if (!resp.ok) return resp.text().then(function (t) { throw new Error(t || ('HTTP ' + resp.status)); });
      f.disabled = nextDisabled;
      state.dirtyForCardSync = true;
      addToast(getPrimaryIdentity(f).primary + (nextDisabled ? ' 已禁用' : ' 已启用'), nextDisabled ? 'info' : 'success');
      return fetchCredentials(true);
    }).catch(function (err) {
      addToast('更新状态失败: ' + (err.message || err), 'error');
    }).finally(function () {
      delete state.statusBusy[key];
      renderAll();
    });
  }

  function manualRefreshFile(f) {
    if (!f || isRuntimeOnly(f) || f.disabled) return;
    var key = fileKey(f);
    if (state.refreshBusy[key]) return;
    state.refreshBusy[key] = true;
    renderAll();

    var payload = { name: f.name };
    if (f.auth_index) payload.auth_index = f.auth_index;

    rawFetch('/v8/management/credentials/refresh', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(payload)
    }).then(function (resp) {
      if (!resp.ok) return resp.text().then(function (t) { throw new Error(t || ('HTTP ' + resp.status)); });
      state.dirtyForCardSync = true;
      addToast('已刷新 ' + getPrimaryIdentity(f).primary, 'success');
      return fetchCredentials(true);
    }).catch(function (err) {
      addToast('刷新失败: ' + (err.message || err), 'error');
    }).finally(function () {
      delete state.refreshBusy[key];
      renderAll();
    });
  }

  function verifyLivenessFile(f) {
    if (!f || isRuntimeOnly(f) || f.disabled) return;
    var key = fileKey(f);
    if (state.verifyBusy[key]) return;
    state.verifyBusy[key] = true;
    renderAll();

    var payload = { name: f.name };
    if (f.auth_index) payload.auth_index = f.auth_index;
    var expectChannel = (normalizeProvider(f.type || f.provider) === 'codex' && f.use_siwc === true) ? 'siwc' : '';

    rawFetch('/v8/management/credentials/verify', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (data) {
        if (!resp.ok) {
          var errMsg = (data && (data.error || data.message)) || ('HTTP ' + resp.status);
          var ch = (data && data.probe_channel) || expectChannel;
          state.verifyResults[key] = { ok: false, channel: ch, latencyMs: data && data.latency_ms ? data.latency_ms : 0, error: errMsg };
          throw new Error(errMsg + (ch ? ' [' + ch.toUpperCase() + ']' : ''));
        }
        return data;
      });
    }).then(function (data) {
      var ch = (data && data.probe_channel) || expectChannel || normalizeProvider(f.type || f.provider);
      var lat = data && typeof data.latency_ms === 'number' ? data.latency_ms : 0;
      state.verifyResults[key] = { ok: true, channel: ch, latencyMs: lat, error: '' };
      if (data && data.credential) {
        replaceCredentialInState(data.credential);
      }
      state.dirtyForCardSync = true;
      addToast('测活通过 · ' + getPrimaryIdentity(f).primary + ' [' + String(ch).toUpperCase() + (lat ? ' ' + lat + 'ms' : '') + ']', 'success');
      return fetchCredentials(true);
    }).catch(function (err) {
      addToast('测活失败: ' + (err.message || err), 'error');
    }).finally(function () {
      delete state.verifyBusy[key];
      renderAll();
    });
  }

  function resetCooldownFile(f) {
    if (!f || !f.auth_index) return Promise.resolve(false);
    var idx = String(f.auth_index);
    if (state.cooldownBusy[idx]) return Promise.resolve(false);
    state.cooldownBusy[idx] = true;
    renderAll();

    return rawFetch('/v8/management/routing/cooldown/reset', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ auth_index: idx })
    }).then(function (resp) {
      if (!resp.ok) return resp.text().then(function (t) { throw new Error(t || ('HTTP ' + resp.status)); });
      state.dirtyForCardSync = true;
      addToast('已重置 ' + getPrimaryIdentity(f).primary + ' 的冷却状态', 'success');
      return fetchCredentials(true).then(function () { return true; });
    }).catch(function (err) {
      addToast('重置冷却失败: ' + (err.message || err), 'error');
      return false;
    }).finally(function () {
      delete state.cooldownBusy[idx];
      renderAll();
    });
  }

  function probeLiveQuota(f, silentToast) {
    if (!supportsLiveQuotaProbe(f)) return Promise.resolve(false);
    var authIdx = String(f.auth_index || f.name || '');
    if (state.quotaBusy[authIdx]) return Promise.resolve(false);
    var prov = normalizeProvider(f.type || f.provider);

    state.quotaBusy[authIdx] = true;
    renderAll();

    if (prov === 'codex') {
      var payload = { name: f.name };
      if (f.auth_index) payload.auth_index = f.auth_index;
      return rawFetch('/v8/management/credentials/codex-quota/refresh', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(payload)
      }).then(function (resp) {
        return resp.json().catch(function () { return {}; }).then(function (data) {
          if (!resp.ok) throw new Error((data && data.error) || ('HTTP ' + resp.status));
          return data;
        });
      }).then(function (data) {
        if (data && data.credential) {
          replaceCredentialInState(data.credential);
        }
        if (f.auth_index) delete state.quotaCache[String(f.auth_index)];
        if (!silentToast) {
          var warn = data && data.warning ? (' (' + data.warning + ')') : '';
          addToast('已刷新 ' + getPrimaryIdentity(f).primary + ' 配额与积分' + warn, 'success');
        }
        return true;
      }).catch(function (err) {
        if (!silentToast) addToast('刷新配额失败: ' + (err.message || err), 'error');
        return false;
      }).finally(function () {
        delete state.quotaBusy[authIdx];
        renderAll();
      });
    }

    // Claude live quota probe via api-call
    var reqBody = {
      auth_index: String(f.auth_index),
      method: 'GET',
      url: 'https://api.anthropic.com/api/oauth/usage',
      header: {
        Authorization: 'Bearer $TOKEN$',
        'Content-Type': 'application/json',
        Accept: 'application/json',
        'anthropic-beta': 'oauth-2025-04-20',
        'User-Agent': 'claude-cli/2.1.280 (external, cli)'
      }
    };

    return rawFetch('/v8/management/requests/api-call', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(reqBody)
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      if (!data || data.status_code < 200 || data.status_code >= 300) {
        throw new Error('上游返回 ' + (data ? data.status_code : '异常'));
      }
      var parsed = typeof data.body === 'string' ? JSON.parse(data.body) : data.body;
      var q = parseClaudeQuotaBody(parsed);
      if (!q) throw new Error('未解析到配额窗口');
      state.quotaCache[String(f.auth_index)] = q;
      if (!silentToast) addToast('已更新 ' + getPrimaryIdentity(f).primary + ' 配额', 'success');
      return true;
    }).catch(function (err) {
      if (!silentToast) addToast('查询配额失败: ' + (err.message || err), 'error');
      return false;
    }).finally(function () {
      delete state.quotaBusy[authIdx];
      renderAll();
    });
  }

  function consumeResetCreditFile(f) {
    if (!f) return;
    var key = fileKey(f);
    if (state.resetCreditBusy[key]) return;
    state.resetCreditBusy[key] = true;
    renderAll();

    var payload = { name: f.name };
    if (f.auth_index) payload.auth_index = f.auth_index;

    rawFetch('/v8/management/credentials/codex-quota/reset', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (data) {
        if (!resp.ok) throw new Error((data && data.error) || ('HTTP ' + resp.status));
        return data;
      });
    }).then(function (data) {
      if (data && data.credential) replaceCredentialInState(data.credential);
      if (f.auth_index) delete state.quotaCache[String(f.auth_index)];
      state.dirtyForCardSync = true;
      addToast('已为 ' + getPrimaryIdentity(f).primary + ' 使用 1 张重置券并清除冷却', 'success');
      return fetchCredentials(true);
    }).catch(function (err) {
      addToast('使用重置券失败: ' + (err.message || err), 'error');
    }).finally(function () {
      delete state.resetCreditBusy[key];
      renderAll();
    });
  }

  function downloadFile(name) {
    if (!name) return Promise.resolve();
    return rawFetch('/v8/management/credentials/download?name=' + encodeURIComponent(name), {
      method: 'GET'
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.blob();
    }).then(function (blob) {
      var url = URL.createObjectURL(blob);
      var a = document.createElement('a');
      a.href = url;
      a.download = name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(function () { URL.revokeObjectURL(url); }, 1000);
      addToast('已下载 ' + name, 'info');
    }).catch(function (err) {
      addToast('下载失败: ' + (err.message || err), 'error');
    });
  }

  function loadFileDetailJSON(name) {
    if (!name) return Promise.resolve(null);
    var cached = state.detailCache[name];
    if (cached && cached.data) return Promise.resolve(cached.data);
    if (cached && cached.loading) return Promise.resolve(null);

    state.detailCache[name] = { loading: true, data: null, error: '' };
    renderAll();

    return rawFetch('/v8/management/credentials/download?name=' + encodeURIComponent(name), {
      method: 'GET',
      headers: { Accept: 'application/json' }
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (jsonData) {
      state.detailCache[name] = { loading: false, data: jsonData, error: '' };
      renderAll();
      return jsonData;
    }).catch(function (err) {
      state.detailCache[name] = { loading: false, data: null, error: err && err.message ? err.message : '读取失败' };
      renderAll();
      return null;
    });
  }

  function deleteFilesByNames(names) {
    if (!names || !names.length) return Promise.resolve();
    state.batchBusy = true;
    renderAll();
    return rawFetch('/v8/management/credentials', {
      method: 'DELETE',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ names: names })
    }).then(function (resp) {
      if (!resp.ok) return resp.text().then(function (t) { throw new Error(t || ('HTTP ' + resp.status)); });
      names.forEach(function (n) {
        delete state.selected[n];
        delete state.detailCache[n];
      });
      state.dirtyForCardSync = true;
      addToast('已删除 ' + names.length + ' 个认证文件', 'warning');
      return fetchCredentials(true);
    }).catch(function (err) {
      addToast('删除失败: ' + (err.message || err), 'error');
    }).finally(function () {
      state.batchBusy = false;
      renderAll();
    });
  }

  function runWithConcurrency(items, limit, worker) {
    var idx = 0;
    var ok = 0;
    var fail = 0;
    function next() {
      if (idx >= items.length) return Promise.resolve();
      var current = items[idx++];
      return Promise.resolve().then(function () { return worker(current); }).then(function (res) {
        if (res === false) fail++;
        else ok++;
      }).catch(function () {
        fail++;
      }).then(next);
    }
    var runners = [];
    var n = Math.min(limit, items.length);
    for (var i = 0; i < n; i++) runners.push(next());
    return Promise.all(runners).then(function () { return { ok: ok, fail: fail }; });
  }

  function batchToggleStatus(names, nextDisabled) {
    if (!names || !names.length || state.batchBusy) return;
    state.batchBusy = true;
    renderAll();
    runWithConcurrency(names, 3, function (name) {
      var f = findFileByName(name);
      if (!f || isRuntimeOnly(f) || f.disabled === nextDisabled) return true;
      var payload = { name: f.name, disabled: nextDisabled };
      if (f.auth_index) payload.auth_index = f.auth_index;
      return rawFetch('/v8/management/credentials/status', {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(payload)
      }).then(function (resp) {
        if (!resp.ok) return false;
        f.disabled = nextDisabled;
        return true;
      });
    }).then(function (res) {
      state.dirtyForCardSync = true;
      var verb = nextDisabled ? '禁用' : '启用';
      if (res.fail > 0) addToast('批量' + verb + '完成：成功 ' + res.ok + '，失败 ' + res.fail, 'warning');
      else addToast('已批量' + verb + ' ' + res.ok + ' 个账号', 'success');
      return fetchCredentials(true);
    }).finally(function () {
      state.batchBusy = false;
      renderAll();
    });
  }

  function batchResetCooldown(names) {
    if (!names || !names.length || state.batchBusy) return;
    var targets = names.map(findFileByName).filter(function (f) { return f && f.auth_index; });
    if (!targets.length) { addToast('所选账号无可用 auth_index', 'warning'); return; }
    state.batchBusy = true;
    renderAll();
    runWithConcurrency(targets, 3, function (f) {
      return rawFetch('/v8/management/routing/cooldown/reset', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify({ auth_index: String(f.auth_index) })
      }).then(function (resp) { return resp.ok; });
    }).then(function (res) {
      state.dirtyForCardSync = true;
      addToast('批量重置冷却：成功 ' + res.ok + (res.fail > 0 ? ('，失败 ' + res.fail) : ''), res.fail > 0 ? 'warning' : 'success');
      return fetchCredentials(true);
    }).finally(function () {
      state.batchBusy = false;
      renderAll();
    });
  }

  function batchProbeQuota(names) {
    if (!names || !names.length || state.batchBusy) return;
    var targets = names.map(findFileByName).filter(function (f) { return f && supportsLiveQuotaProbe(f); });
    if (!targets.length) { addToast('所选账号中没有支持配额查询的 Codex/Claude 账号', 'warning'); return; }
    state.batchBusy = true;
    renderAll();
    runWithConcurrency(targets, 3, function (f) {
      return probeLiveQuota(f, true);
    }).then(function (res) {
      addToast('批量查配额完成：成功 ' + res.ok + (res.fail > 0 ? ('，失败 ' + res.fail) : ''), res.fail > 0 ? 'warning' : 'success');
      return fetchCredentials(true);
    }).finally(function () {
      state.batchBusy = false;
      renderAll();
    });
  }

  function chargeParts(w) {
    function usd(n) {
      return '$' + Number(n || 0).toFixed(12).replace(/\.?0+$/, '');
    }
    return '输入 ' + usd(w.input_cost_usd) + ' · 输出 ' + usd(w.output_cost_usd) +
      ' · 缓存读 ' + usd(w.cache_read_cost_usd) + ' · 缓存写 ' + usd(w.cache_creation_cost_usd) +
      (w.legacy_cost_usd ? ' · 旧账 ' + usd(w.legacy_cost_usd) : '') +
      (w.reported_requests ? ' · 上游报告 ' + usd(w.reported_cost_usd) + '（' + Number(w.reported_requests) + ' 次）' : '') +
      (w.unpriced_requests ? ' · 未计价 ' + Number(w.unpriced_requests) + ' 次' : '');
  }

  function openCharges(f) {
    var modal = {type: 'charges', file: f, loading: true, charges: []};
    state.modal = modal;
    renderModal();
    var query = f.auth_index ? 'auth_index=' + encodeURIComponent(f.auth_index) : 'name=' + encodeURIComponent(f.name);
    rawFetch('/v8/management/credentials/charges?' + query, {headers: {Accept: 'application/json'}})
      .then(function (resp) {
        if (!resp.ok) throw new Error('HTTP ' + resp.status);
        return resp.json();
      }).then(function (data) {
        modal.charges = Array.isArray(data.charges) ? data.charges : [];
      }).catch(function (err) {
        modal.error = err.message || '获取明细失败';
      }).finally(function () {
        modal.loading = false;
        if (state.modal === modal) renderModal();
      });
  }

  function openModelsModal(f) {
    state.modal = {
      type: 'models',
      file: f,
      loading: true,
      models: [],
      error: ''
    };
    renderModal();
    rawFetch('/v8/management/credentials/models?name=' + encodeURIComponent(f.name), {
      method: 'GET',
      headers: { Accept: 'application/json' }
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      if (!state.modal || state.modal.type !== 'models') return;
      state.modal.loading = false;
      state.modal.models = Array.isArray(data && data.models) ? data.models : [];
      renderModal();
    }).catch(function (err) {
      if (!state.modal || state.modal.type !== 'models') return;
      state.modal.loading = false;
      state.modal.error = err && err.message ? err.message : '获取模型失败';
      renderModal();
    });
  }

  function openEditModal(f) {
    var ah = f.active_hours && typeof f.active_hours === 'object' ? f.active_hours : null;
    var subExp = f.subscription_expires_source === 'manual' && f.subscription_expires_at ? String(f.subscription_expires_at) : '';
    state.modal = {
      type: 'edit',
      file: f,
      loading: true,
      saving: false,
      error: '',
      form: {
        prefix: typeof f.prefix === 'string' ? f.prefix : '',
        proxy_url: '',
        priority: f.priority !== undefined && f.priority !== null ? String(f.priority) : '',
        weight: f.weight !== undefined && f.weight !== null ? String(f.weight) : '',
        note: typeof f.note === 'string' ? f.note : '',
        max_concurrency: typeof f.max_concurrency === 'number' && f.max_concurrency > 0 ? String(f.max_concurrency) : '',
        max_rpm: typeof f.max_rpm === 'number' && f.max_rpm > 0 ? String(f.max_rpm) : '',
        active_hours_start: ah && ah.start ? String(ah.start) : '',
        active_hours_end: ah && ah.end ? String(ah.end) : '',
        active_hours_tz: ah && ah.timezone ? String(ah.timezone) : '',
        subscription_expires_at: subExp
      }
    };
    renderModal();
    loadFileDetailJSON(f.name).then(function (jsonData) {
      if (!state.modal || state.modal.type !== 'edit' || state.modal.file.name !== f.name) return;
      state.modal.loading = false;
      if (jsonData && typeof jsonData === 'object') {
        if (typeof jsonData.prefix === 'string') state.modal.form.prefix = jsonData.prefix;
        if (typeof jsonData.proxy_url === 'string') state.modal.form.proxy_url = jsonData.proxy_url;
        if (jsonData.priority !== undefined && jsonData.priority !== null && String(jsonData.priority) !== '') {
          state.modal.form.priority = String(jsonData.priority);
        }
        if (jsonData.weight !== undefined && jsonData.weight !== null && String(jsonData.weight) !== '') {
          state.modal.form.weight = String(jsonData.weight);
        }
        if (typeof jsonData.note === 'string') state.modal.form.note = jsonData.note;
        if (jsonData.max_concurrency !== undefined && jsonData.max_concurrency !== null && Number(jsonData.max_concurrency) > 0) {
          state.modal.form.max_concurrency = String(jsonData.max_concurrency);
        }
        if (jsonData.max_rpm !== undefined && jsonData.max_rpm !== null && Number(jsonData.max_rpm) > 0) {
          state.modal.form.max_rpm = String(jsonData.max_rpm);
        }
        if (jsonData.active_hours && typeof jsonData.active_hours === 'object') {
          state.modal.form.active_hours_start = String(jsonData.active_hours.start || '');
          state.modal.form.active_hours_end = String(jsonData.active_hours.end || '');
          state.modal.form.active_hours_tz = String(jsonData.active_hours.timezone || '');
        }
        if (typeof jsonData.subscription_expires_at === 'string') {
          state.modal.form.subscription_expires_at = jsonData.subscription_expires_at;
        }
      }
      renderModal();
    });
  }

  function saveEditModal() {
    if (!state.modal || state.modal.type !== 'edit' || state.modal.saving) return;
    var f = state.modal.file;
    var form = state.modal.form;
    var payload = {
      name: f.name,
      prefix: String(form.prefix || '').trim(),
      proxy_url: String(form.proxy_url || '').trim(),
      note: String(form.note || '').trim(),
      subscription_expires_at: String(form.subscription_expires_at || '').trim()
    };

    var pStr = String(form.priority || '').trim();
    if (pStr === '') {
      payload.priority = null;
    } else {
      var pNum = parseInt(pStr, 10);
      if (isNaN(pNum)) { state.modal.error = '优先级必须为整数'; renderModal(); return; }
      payload.priority = pNum;
    }

    var wStr = String(form.weight || '').trim();
    if (wStr === '') {
      payload.weight = null;
    } else {
      var wNum = parseInt(wStr, 10);
      if (isNaN(wNum) || wNum < 1) { state.modal.error = '权重必须为正整数'; renderModal(); return; }
      payload.weight = wNum;
    }

    var mcStr = String(form.max_concurrency || '').trim();
    if (mcStr === '') {
      payload.max_concurrency = null;
    } else {
      var mcNum = parseInt(mcStr, 10);
      if (isNaN(mcNum) || mcNum < 0) { state.modal.error = '最大并发必须为非负整数'; renderModal(); return; }
      payload.max_concurrency = mcNum === 0 ? null : mcNum;
    }

    var mrStr = String(form.max_rpm || '').trim();
    if (mrStr === '') {
      payload.max_rpm = null;
    } else {
      var mrNum = parseInt(mrStr, 10);
      if (isNaN(mrNum) || mrNum < 0) { state.modal.error = '最大 RPM 必须为非负整数'; renderModal(); return; }
      payload.max_rpm = mrNum === 0 ? null : mrNum;
    }

    var ahStart = String(form.active_hours_start || '').trim();
    var ahEnd = String(form.active_hours_end || '').trim();
    var ahTz = String(form.active_hours_tz || '').trim();
    if (!ahStart && !ahEnd) {
      payload.active_hours = null;
    } else if (!ahStart || !ahEnd) {
      state.modal.error = '活跃时段需同时填写开始和结束时间 (HH:MM)';
      renderModal();
      return;
    } else {
      payload.active_hours = { start: ahStart, end: ahEnd, timezone: ahTz || 'UTC' };
    }

    state.modal.saving = true;
    state.modal.error = '';
    renderModal();

    rawFetch('/v8/management/credentials/fields', {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(payload)
    }).then(function (resp) {
      if (!resp.ok) return resp.text().then(function (t) { throw new Error(t || ('HTTP ' + resp.status)); });
      delete state.detailCache[f.name];
      state.dirtyForCardSync = true;
      state.modal = null;
      renderModal();
      addToast('已保存 ' + getPrimaryIdentity(f).primary + ' 的配置', 'success');
      return fetchCredentials(true);
    }).catch(function (err) {
      if (!state.modal || state.modal.type !== 'edit') return;
      state.modal.saving = false;
      state.modal.error = err && err.message ? err.message : '保存失败';
      renderModal();
    });
  }

  var RELOGIN_STAGE_LABELS = {
    queued: '排队中',
    submitting: '提交任务',
    initializing_session: '初始化会话',
    authorizing: '初始化 OAuth 授权',
    identifying: '提交账号邮箱',
    verifying_password: '验证账号密码',
    issuing_mfa: '发起 MFA 校验',
    verifying_mfa: '验证 TOTP 动态码',
    selecting_workspace: '自动选择工作区',
    granting_consent: '确认动态 Agent 授权 (SIWC)',
    capturing_callback: '捕获 OAuth 回调',
    exchanging_token: '换取正式 Token',
    verifying_identity: 'OIDC/JWKS 验签核对',
    saving_credential: '保存凭据并加载',
    binding_siwc: '写入 SIWC 绑定',
    siwc_authorizing: 'SIWC：初始化授权',
    siwc_verifying_password: 'SIWC：验证密码',
    siwc_verifying_mfa: 'SIWC：验证 TOTP',
    siwc_granting_consent: 'SIWC：确认 Agent 授权',
    siwc_exchanging_token: 'SIWC：换取 Token',
    siwc_binding_siwc: 'SIWC：写入绑定'
  };

  var reloginPollTimer = null;
  function stopReloginPoll() {
    if (reloginPollTimer) {
      clearTimeout(reloginPollTimer);
      reloginPollTimer = null;
    }
  }

  function closeModal() {
    stopReloginPoll();
    state.modal = null;
    renderModal();
  }

  function hasFiveHourQuota(f) {
    if (!f) return false;
    var p = normalizeProvider(f.type || f.provider);
    if (p === 'codex' || p === 'claude') return true;
    if (f.usage_summary && Array.isArray(f.usage_summary.five_hour_windows) && f.usage_summary.five_hour_windows.length > 0) return true;
    return false;
  }

  function formatFiveHourRange(startRaw, endRaw) {
    var sMs = parseTimestampMs(startRaw);
    var eMs = parseTimestampMs(endRaw);
    if (!sMs || !eMs) return '5H';
    var sd = new Date(sMs);
    var ed = new Date(eMs);
    var pad = function (n) { return String(n).padStart(2, '0'); };
    var sDate = pad(sd.getMonth() + 1) + '-' + pad(sd.getDate());
    var sTime = pad(sd.getHours()) + ':' + pad(sd.getMinutes());
    var eTime = pad(ed.getHours()) + ':' + pad(ed.getMinutes());
    return sDate + ' ' + sTime + '–' + eTime;
  }

  function vaultBaseName(raw) {
    var s = String(raw || '').trim();
    if (!s) return '';
    var idx = Math.max(s.lastIndexOf('/'), s.lastIndexOf('\\'));
    return idx >= 0 ? s.slice(idx + 1) : s;
  }

  function matchVaultProfileForFile(profiles, f) {
    if (!Array.isArray(profiles) || !profiles.length || !f) return null;
    var fName = String(f.name || '').trim();
    var fId = String(f.id || '').trim();
    var fEmail = String(f.email || '').trim().toLowerCase();
    var fAcct = (f.id_token && f.id_token.chatgpt_account_id) ? String(f.id_token.chatgpt_account_id).trim() : '';

    // 1. Exact auth_id match
    for (var i = 0; i < profiles.length; i++) {
      var p = profiles[i];
      if (p && ((fName && p.auth_id === fName) || (fId && p.auth_id === fId))) return p;
    }
    // 2. Case-insensitive auth_id / basename match
    var fNameLow = fName.toLowerCase();
    var fIdLow = fId.toLowerCase();
    var fBaseLow = vaultBaseName(fName || fId).toLowerCase();
    for (var j = 0; j < profiles.length; j++) {
      var p2 = profiles[j];
      if (!p2 || !p2.auth_id) continue;
      var pidLow = String(p2.auth_id).trim().toLowerCase();
      var pBaseLow = vaultBaseName(p2.auth_id).toLowerCase();
      if ((fNameLow && pidLow === fNameLow) || (fIdLow && pidLow === fIdLow) || (fBaseLow && pBaseLow === fBaseLow)) {
        return p2;
      }
    }
    // 3. Case-insensitive email + exact account_id match
    if (fEmail && fAcct) {
      for (var k = 0; k < profiles.length; k++) {
        var p3 = profiles[k];
        if (p3 && String(p3.email || '').trim().toLowerCase() === fEmail && String(p3.account_id || '').trim() === fAcct) {
          return p3;
        }
      }
    }
    // 4. Case-insensitive email match (preferring one with saved password)
    if (fEmail) {
      var fallback = null;
      for (var m = 0; m < profiles.length; m++) {
        var p4 = profiles[m];
        if (p4 && String(p4.email || '').trim().toLowerCase() === fEmail) {
          if (p4.has_password) return p4;
          if (!fallback) fallback = p4;
        }
      }
      if (fallback) return fallback;
    }
    return null;
  }

  function startReloginFlow(f) {
    if (!f) return;
    stopReloginPoll();
    var prov = normalizeProvider(f.oauth_provider || f.type || f.provider);
    if (prov === 'anthropic') prov = 'claude';
    var isCodex = prov === 'codex';
    var defaultEmail = typeof f.email === 'string' ? f.email.trim() : '';
    var expectedAcct = (f.id_token && f.id_token.chatgpt_account_id) ? String(f.id_token.chatgpt_account_id) : '';
    state.modal = {
      type: 'relogin',
      file: f,
      prov: prov,
      isCodex: isCodex,
      mode: isCodex ? 'auto' : 'browser',
      authSvcLoading: isCodex,
      authSvcConfigured: false,
      vaultProfile: null,
      vaultMode: 'auto',
      vaultBusy: false,
      vaultMsg: '',
      vaultErr: false,
      autoForm: {
        email: defaultEmail,
        password: '',
        mfa_secret: '',
        workspace_policy: 'auto',
        expected_account_id: expectedAcct,
        login_codex: f.siwc_only !== true,
        bind_siwc: Boolean(f.siwc_only || f.siwc_bound || f.use_siwc),
        save_for_auto_relogin: true,
        proxy_url: ''
      },
      autoBusy: false,
      autoState: '',
      autoStage: '',
      autoMsg: '',
      autoErr: false,
      browserLoading: false,
      browserUrl: '',
      browserState: '',
      browserUserCode: '',
      browserCallbackUrl: '',
      browserSubmitting: false,
      browserMsg: '',
      browserErr: false
    };
    renderModal();

    if (!isCodex) {
      loadBrowserReloginURL();
      return;
    }

    var targetModal = state.modal;
    Promise.all([
      rawFetch('/v8/management/oauth/codex-auth-service/config', {
        method: 'GET',
        headers: { Accept: 'application/json' }
      }).then(function (r) { return r.ok ? r.json() : null; }).catch(function () { return null; }),
      rawFetch('/v8/management/oauth/codex-auth-service/accounts', {
        method: 'GET',
        headers: { Accept: 'application/json' }
      }).then(function (r) { return r.ok ? r.json() : null; }).catch(function () { return null; })
    ]).then(function (pair) {
      if (state.modal !== targetModal) return;
      var cfg = pair[0];
      var accData = pair[1];
      targetModal.authSvcLoading = false;
      targetModal.authSvcConfigured = Boolean(cfg && cfg.configured);
      if (cfg && cfg.workspace_policy) {
        targetModal.autoForm.workspace_policy = cfg.workspace_policy;
      }
      var profiles = accData && Array.isArray(accData.accounts) ? accData.accounts : [];
      var matched = matchVaultProfileForFile(profiles, f);
      targetModal.vaultProfile = matched;
      if (matched) {
        if (!targetModal.autoForm.email && matched.email) {
          targetModal.autoForm.email = matched.email;
        }
        if (matched.workspace_policy) {
          targetModal.autoForm.workspace_policy = matched.workspace_policy;
        }
        if (!targetModal.autoForm.proxy_url && matched.proxy_url) {
          targetModal.autoForm.proxy_url = matched.proxy_url;
        }
      }
      if (targetModal.authSvcConfigured && matched && matched.has_password) {
        targetModal.mode = 'vault';
      } else if (targetModal.authSvcConfigured) {
        targetModal.mode = 'auto';
      } else {
        targetModal.mode = 'browser';
        loadBrowserReloginURL();
      }
      renderModal();
    });
  }

  function loadBrowserReloginURL() {
    if (!state.modal || state.modal.type !== 'relogin' || state.modal.browserLoading) return;
    stopReloginPoll();
    var m = state.modal;
    var f = m.file;
    m.browserLoading = true;
    m.browserUrl = '';
    m.browserState = '';
    m.browserUserCode = '';
    m.browserMsg = '';
    m.browserErr = false;
    renderModal();

    var q = 'provider=' + encodeURIComponent(m.prov) + '&is_webui=true&name=' + encodeURIComponent(f.name || '');
    if (f.auth_index) q += '&auth_index=' + encodeURIComponent(f.auth_index);
    rawFetch('/v8/management/oauth/auth-url?' + q, {
      method: 'GET',
      headers: { Accept: 'application/json' }
    }).then(function (resp) {
      if (!resp.ok) return resp.text().then(function (t) { throw new Error(t || ('HTTP ' + resp.status)); });
      return resp.json();
    }).then(function (data) {
      if (state.modal !== m) return;
      m.browserLoading = false;
      m.browserUrl = (data && (data.url || data.auth_url)) || '';
      m.browserState = (data && data.state) || '';
      m.browserUserCode = (data && (data.user_code || data.userCode)) || '';
      if (!m.browserUrl) {
        m.browserMsg = '未获取到 OAuth 授权链接';
        m.browserErr = true;
      } else if (m.browserState) {
        m.browserMsg = '等待完成浏览器授权或粘贴回调 URL...';
        scheduleReloginOAuthPoll('browser', m.browserState);
      }
      renderModal();
    }).catch(function (err) {
      if (state.modal !== m) return;
      m.browserLoading = false;
      m.browserMsg = err && err.message ? err.message : '发起重登失败';
      m.browserErr = true;
      renderModal();
    });
  }

  function submitBrowserReloginCallback() {
    if (!state.modal || state.modal.type !== 'relogin' || state.modal.browserSubmitting) return;
    var m = state.modal;
    var raw = String(m.browserCallbackUrl || '').trim();
    if (!raw) {
      m.browserMsg = '请先粘贴浏览器授权完成后的回调 URL';
      m.browserErr = true;
      renderModal();
      return;
    }
    m.browserSubmitting = true;
    m.browserMsg = '正在提交回调并换取凭据...';
    m.browserErr = false;
    renderModal();
    rawFetch('/v8/management/oauth/callback', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({
        provider: m.prov,
        state: m.browserState || '',
        redirect_url: raw
      })
    }).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (data) {
        if (!resp.ok) throw new Error((data && data.error) || ('HTTP ' + resp.status));
        return data;
      });
    }).then(function () {
      if (state.modal !== m) return;
      m.browserSubmitting = false;
      m.browserCallbackUrl = '';
      m.browserMsg = '回调已提交，正在确认凭据恢复...';
      m.browserErr = false;
      renderModal();
      if (m.browserState) {
        scheduleReloginOAuthPoll('browser', m.browserState);
      } else {
        state.dirtyForCardSync = true;
        addToast('已提交重登回调', 'success');
        fetchCredentials(true);
      }
    }).catch(function (err) {
      if (state.modal !== m) return;
      m.browserSubmitting = false;
      m.browserMsg = '提交回调失败: ' + (err && err.message ? err.message : err);
      m.browserErr = true;
      renderModal();
    });
  }

  function startAutoRelogin() {
    if (!state.modal || state.modal.type !== 'relogin' || state.modal.autoBusy) return;
    var m = state.modal;
    var f = m.file;
    var email = String(m.autoForm.email || '').trim();
    var password = String(m.autoForm.password || '');
    var hasVaultPwd = Boolean(m.vaultProfile && m.vaultProfile.has_password);
    if (!m.autoForm.login_codex && !m.autoForm.bind_siwc) {
      m.autoMsg = '请至少勾选一项重登目标（Codex 或 SIWC）';
      m.autoErr = true;
      renderModal();
      return;
    }
    if (!email || (!password && !hasVaultPwd)) {
      m.autoMsg = '请填写账号邮箱和密码';
      m.autoErr = true;
      renderModal();
      return;
    }
    stopReloginPoll();
    m.autoBusy = true;
    m.autoState = '';
    m.autoStage = 'submitting';
    m.autoMsg = '正在提交自动重登任务...';
    m.autoErr = false;
    renderModal();

    var payload = {
      name: f.name,
      email: email,
      password: password,
      mfa_secret: String(m.autoForm.mfa_secret || '').trim(),
      workspace_policy: m.autoForm.workspace_policy || 'auto',
      expected_account_id: String(m.autoForm.expected_account_id || '').trim(),
      login_codex: Boolean(m.autoForm.login_codex),
      bind_siwc: Boolean(m.autoForm.bind_siwc),
      save_for_auto_relogin: Boolean(m.autoForm.save_for_auto_relogin)
    };
    if (f.auth_index) payload.auth_index = f.auth_index;
    var pUrl = String(m.autoForm.proxy_url || '').trim();
    if (pUrl) payload.proxy_url = pUrl;

    rawFetch('/v8/management/oauth/codex-auth-service/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (data) {
        if (!resp.ok) throw new Error((data && data.error) || ('HTTP ' + resp.status));
        return data;
      });
    }).then(function (data) {
      if (state.modal !== m) return;
      m.autoState = data.state || '';
      m.autoStage = data.stage || 'authorizing';
      m.autoMsg = '自动重登进行中...';
      m.autoErr = false;
      renderModal();
      if (m.autoState) {
        scheduleReloginOAuthPoll('auto', m.autoState);
      }
    }).catch(function (err) {
      if (state.modal !== m) return;
      m.autoBusy = false;
      m.autoStage = '';
      m.autoMsg = '启动失败: ' + (err && err.message ? err.message : err);
      m.autoErr = true;
      renderModal();
    });
  }

  function cancelAutoRelogin() {
    if (!state.modal || state.modal.type !== 'relogin' || !state.modal.autoState) return;
    var m = state.modal;
    var st = m.autoState;
    stopReloginPoll();
    m.autoBusy = false;
    m.autoState = '';
    m.autoStage = '';
    m.autoMsg = '已取消自动重登任务';
    m.autoErr = false;
    renderModal();
    rawFetch('/v8/management/oauth/session?state=' + encodeURIComponent(st), {
      method: 'DELETE',
      headers: { Accept: 'application/json' }
    }).catch(function () {});
  }

  function scheduleReloginOAuthPoll(kind, activeState) {
    stopReloginPoll();
    reloginPollTimer = setTimeout(function () {
      pollReloginOAuthStatus(kind, activeState);
    }, 1200);
  }

  function pollReloginOAuthStatus(kind, activeState) {
    if (!state.modal || state.modal.type !== 'relogin') return;
    var m = state.modal;
    if (kind === 'auto' && (!m.autoBusy || m.autoState !== activeState)) return;
    if (kind === 'browser' && m.browserState !== activeState) return;
    rawFetch('/v8/management/oauth/status?state=' + encodeURIComponent(activeState), {
      method: 'GET',
      headers: { Accept: 'application/json' }
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      if (state.modal !== m) return;
      if (kind === 'auto') {
        if (data.stage) m.autoStage = data.stage;
        if (data.status === 'wait') {
          renderModal();
          scheduleReloginOAuthPoll('auto', activeState);
          return;
        }
        stopReloginPoll();
        m.autoBusy = false;
        if (data.status === 'ok') {
          m.autoForm.password = '';
          m.autoForm.mfa_secret = '';
          m.autoMsg = data.vault_saved === true
            ? '自动重登成功，凭据已恢复并已记录到保险库'
            : '自动重登成功，凭据已恢复并刷新';
          m.autoErr = false;
          state.dirtyForCardSync = true;
          addToast(getPrimaryIdentity(m.file).primary + ' 自动重登成功', 'success');
          fetchCredentials(true);
          if (m.autoForm.save_for_auto_relogin || data.vault_saved === true) {
            rawFetch('/v8/management/oauth/codex-auth-service/accounts', {
              method: 'GET',
              headers: { Accept: 'application/json' }
            }).then(function (r) { return r.ok ? r.json() : null; }).then(function (accData) {
              if (state.modal !== m || !accData) return;
              var matched = matchVaultProfileForFile(accData.accounts || [], m.file);
              if (matched) {
                m.vaultProfile = matched;
                renderModal();
              }
            }).catch(function () {});
          }
        } else {
          m.autoMsg = '自动重登失败: ' + (data.error || 'unknown error');
          m.autoErr = true;
        }
        renderModal();
      } else {
        if (data.status === 'wait') {
          scheduleReloginOAuthPoll('browser', activeState);
          return;
        }
        stopReloginPoll();
        if (data.status === 'ok') {
          m.browserMsg = '浏览器 OAuth 重登成功，凭据已恢复';
          m.browserErr = false;
          state.dirtyForCardSync = true;
          addToast(getPrimaryIdentity(m.file).primary + ' 重登成功', 'success');
          fetchCredentials(true);
        } else {
          m.browserMsg = '重登失败: ' + (data.error || 'unknown error');
          m.browserErr = true;
        }
        renderModal();
      }
    }).catch(function (err) {
      if (state.modal !== m) return;
      stopReloginPoll();
      if (kind === 'auto') {
        m.autoBusy = false;
        m.autoMsg = '轮询状态失败: ' + (err && err.message ? err.message : err);
        m.autoErr = true;
      } else {
        m.browserMsg = '轮询状态失败: ' + (err && err.message ? err.message : err);
        m.browserErr = true;
      }
      renderModal();
    });
  }

  function triggerVaultRelogin() {
    if (!state.modal || state.modal.type !== 'relogin' || state.modal.vaultBusy) return;
    var m = state.modal;
    var f = m.file;
    stopReloginPoll();
    m.vaultBusy = true;
    m.vaultMsg = '正在触发托管保险库一键重登...';
    m.vaultErr = false;
    renderModal();

    rawFetch('/v8/management/oauth/codex-auth-service/accounts/relogin', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({
        auth_id: f.id || f.name,
        name: f.name,
        mode: m.vaultMode || 'auto'
      })
    }).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (data) {
        if (!resp.ok) throw new Error((data && data.error) || ('HTTP ' + resp.status));
        return data;
      });
    }).then(function () {
      if (state.modal !== m) return;
      m.vaultMsg = '已触发托管重登，等待后台完成...';
      m.vaultErr = false;
      renderModal();
      pollVaultReloginStatus(m, 0);
    }).catch(function (err) {
      if (state.modal !== m) return;
      m.vaultBusy = false;
      m.vaultMsg = '触发失败: ' + (err && err.message ? err.message : err);
      m.vaultErr = true;
      renderModal();
    });
  }

  function pollVaultReloginStatus(m, attempt) {
    stopReloginPoll();
    reloginPollTimer = setTimeout(function () {
      if (state.modal !== m || !m.vaultBusy) return;
      rawFetch('/v8/management/oauth/codex-auth-service/accounts', {
        method: 'GET',
        headers: { Accept: 'application/json' }
      }).then(function (r) { return r.ok ? r.json() : null; }).then(function (data) {
        if (state.modal !== m) return;
        var list = data && Array.isArray(data.accounts) ? data.accounts : [];
        var found = matchVaultProfileForFile(list, m.file);
        if (found) m.vaultProfile = found;
        if (found && found.in_flight && attempt < 45) {
          m.vaultMsg = '托管重登执行中 (' + (attempt + 1) + ')...';
          renderModal();
          pollVaultReloginStatus(m, attempt + 1);
          return;
        }
        m.vaultBusy = false;
        state.dirtyForCardSync = true;
        if (found && found.last_error) {
          m.vaultMsg = '托管重登结束，最近报错: ' + found.last_error;
          m.vaultErr = true;
        } else {
          m.vaultMsg = '托管重登已完成，正在刷新凭据列表';
          m.vaultErr = false;
          addToast(getPrimaryIdentity(m.file).primary + ' 托管重登已完成', 'success');
        }
        fetchCredentials(true);
        renderModal();
      }).catch(function () {
        if (state.modal !== m) return;
        m.vaultBusy = false;
        m.vaultMsg = '已触发后台托管重登，可稍后刷新列表确认结果';
        renderModal();
      });
    }, 2000);
  }

  function findFileByName(name) {
    for (var i = 0; i < state.files.length; i++) {
      if (state.files[i] && state.files[i].name === name) return state.files[i];
    }
    return null;
  }

  function findFileByKey(key) {
    for (var i = 0; i < state.files.length; i++) {
      if (fileKey(state.files[i]) === key) return state.files[i];
    }
    return null;
  }

  // ---------- Filtering & Sorting ----------

  function getOrderedProviderTypes() {
    var seen = { all: true };
    var out = ['all'];
    for (var i = 0; i < state.files.length; i++) {
      var p = normalizeProvider(state.files[i].type || state.files[i].provider);
      if (p && !seen[p]) {
        seen[p] = true;
        out.push(p);
      }
    }
    return out;
  }

  function getBaseFilteredFiles() {
    var q = state.search.trim().toLowerCase();
    var list = [];
    for (var i = 0; i < state.files.length; i++) {
      var f = state.files[i];
      if (!f) continue;
      if (state.statusFilter === 'enabled' && f.disabled === true) continue;
      if (state.statusFilter === 'disabled' && f.disabled !== true) continue;
      if (state.statusFilter === 'problem' && !isProblemFile(f)) continue;

      var prov = normalizeProvider(f.type || f.provider);
      if (state.providerFilter !== 'all' && prov !== state.providerFilter) continue;

      if (q) {
        var orgTitle = f.id_token && f.id_token.organization_title ? f.id_token.organization_title : '';
        var planType = f.id_token && f.id_token.plan_type ? f.id_token.plan_type : (f.codex_quota && f.codex_quota.plan_type ? f.codex_quota.plan_type : '');
        var hay = [
          f.email || '',
          f.account || '',
          f.label || '',
          f.name || '',
          f.note || '',
          f.provider || '',
          f.type || '',
          f.project_id || '',
          f.prefix || '',
          f.proxy_label || '',
          orgTitle,
          planType,
          f.subscription_expires_at || ''
        ].join(' ').toLowerCase();
        if (hay.indexOf(q) < 0) continue;
      }
      list.push(f);
    }
    return list;
  }

  function getFilteredAndSorted() {
    var base = getBaseFilteredFiles();
    var list = state.zoneFilter === 'all' ? base : base.filter(function (f) { return getAccountZone(f) === state.zoneFilter; });

    var dir = state.sortDir === 'desc' ? -1 : 1;
    var cmpName = function (a, b) {
      return getPrimaryIdentity(a).primary.toLowerCase().localeCompare(getPrimaryIdentity(b).primary.toLowerCase());
    };
    if (state.sortKey === 'az') {
      list.sort(function (a, b) { return cmpName(a, b) * dir; });
    } else if (state.sortKey === 'problem') {
      list.sort(function (a, b) {
        var diff = statusSeverity(a) - statusSeverity(b);
        return diff !== 0 ? diff * dir : cmpName(a, b);
      });
    } else if (state.sortKey === 'priority') {
      list.sort(function (a, b) {
        var pa = typeof a.priority === 'number' ? a.priority : 0;
        var pb = typeof b.priority === 'number' ? b.priority : 0;
        if (pa !== pb) return (pb - pa) * dir;
        var wa = typeof a.weight === 'number' ? a.weight : 1;
        var wb = typeof b.weight === 'number' ? b.weight : 1;
        if (wa !== wb) return (wb - wa) * dir;
        return cmpName(a, b);
      });
    } else if (state.sortKey === 'quota') {
      list.sort(function (a, b) {
        var qa = extractQuotaSummary(a);
        var qb = extractQuotaSummary(b);
        var va = qa && qa.primaryPct !== null ? qa.primaryPct : (qa && qa.secondaryPct !== null ? qa.secondaryPct : -1);
        var vb = qb && qb.primaryPct !== null ? qb.primaryPct : (qb && qb.secondaryPct !== null ? qb.secondaryPct : -1);
        return va !== vb ? (vb - va) * dir : cmpName(a, b);
      });
    } else if (state.sortKey === 'expiry') {
      list.sort(function (a, b) {
        var ea = getSubscriptionExpiryInfo(a);
        var eb = getSubscriptionExpiryInfo(b);
        var va = ea ? ea.ts : 9e15;
        var vb = eb ? eb.ts : 9e15;
        return va !== vb ? (va - vb) * dir : cmpName(a, b);
      });
    } else if (state.sortKey === 'reset') {
      list.sort(function (a, b) {
        var qa = extractQuotaSummary(a);
        var qb = extractQuotaSummary(b);
        var ca = qa && qa.resetCredits ? Number(qa.resetCredits.available_count || 0) : 0;
        var cb = qb && qb.resetCredits ? Number(qb.resetCredits.available_count || 0) : 0;
        return ca !== cb ? (cb - ca) * dir : cmpName(a, b);
      });
    } else if (state.sortKey === 'inflight') {
      list.sort(function (a, b) {
        var va = Number(a.in_flight || 0);
        var vb = Number(b.in_flight || 0);
        return va !== vb ? (vb - va) * dir : cmpName(a, b);
      });
    } else if (state.sortKey === 'today') {
      list.sort(function (a, b) {
        var va = a.usage_summary && a.usage_summary.today ? Number(a.usage_summary.today.requests || 0) : 0;
        var vb = b.usage_summary && b.usage_summary.today ? Number(b.usage_summary.today.requests || 0) : 0;
        return va !== vb ? (vb - va) * dir : cmpName(a, b);
      });
    } else if (state.sortKey === 'spend5h') {
      list.sort(function (a, b) {
        var va = a.usage_summary && a.usage_summary.window_5h ? Number(a.usage_summary.window_5h.cost_usd || 0) : 0;
        var vb = b.usage_summary && b.usage_summary.window_5h ? Number(b.usage_summary.window_5h.cost_usd || 0) : 0;
        return va !== vb ? (vb - va) * dir : cmpName(a, b);
      });
    } else if (state.sortKey === 'spend') {
      list.sort(function (a, b) {
        var va = a.usage_summary && a.usage_summary.window_7d ? Number(a.usage_summary.window_7d.cost_usd || 0) : 0;
        var vb = b.usage_summary && b.usage_summary.window_7d ? Number(b.usage_summary.window_7d.cost_usd || 0) : 0;
        return va !== vb ? (vb - va) * dir : cmpName(a, b);
      });
    } else if (state.sortKey === 'total') {
      list.sort(function (a, b) {
        var va = a.usage_summary && a.usage_summary.lifetime ? Number(a.usage_summary.lifetime.cost_usd || 0) : 0;
        var vb = b.usage_summary && b.usage_summary.lifetime ? Number(b.usage_summary.lifetime.cost_usd || 0) : 0;
        return va !== vb ? (vb - va) * dir : cmpName(a, b);
      });
    } else if (state.sortKey === 'updated') {
      list.sort(function (a, b) {
        var ta = Date.parse(a.modtime || a.updated_at || '') || 0;
        var tb = Date.parse(b.modtime || b.updated_at || '') || 0;
        return (tb - ta) * dir;
      });
    }
    return list;
  }

  // ---------- Styles ----------

  var styleEl = null;
  function ensureStyles() {
    if (styleEl || !document.head) return;
    styleEl = document.createElement('style');
    styleEl.id = 'cpa-auth-files-list-ui-style';
    styleEl.textContent = [
      '.cpa-afl-mode-list > :not([class*="ProviderTabs-module__tabs___"]):not([class*="AuthFilesToolbar-module__toolbar___"]):not([class*="AuthFilesPage-module__errorBanner___"]):not(.cpa-afl-root){display:none !important;}',
      '.cpa-afl-view-switch{display:inline-flex;align-items:center;gap:2px;padding:2px;border-radius:9999px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-tertiary,#e9e6de);flex-shrink:0;}',
      '.cpa-afl-view-btn{display:inline-flex;align-items:center;gap:5px;border:0;background:transparent;color:var(--text-secondary,#4d4c52);border-radius:9999px;padding:5px 11px;font-size:12px;font-weight:550;line-height:1.25;cursor:pointer;white-space:nowrap;transition:all .15s ease;}',
      '.cpa-afl-view-btn:hover:not(.active){color:var(--text-primary,#16161a);}',
      '.cpa-afl-view-btn.active{background:var(--floating-surface,var(--bg-primary,#fbfaf6));color:var(--text-primary,#16161a);font-weight:650;box-shadow:var(--shadow,0 1px 2px rgba(0,0,0,.08));}',
      '.cpa-afl-root{display:flex;flex-direction:column;gap:0;border:1px solid var(--border-color,#e0dcd2);border-radius:14px;background:var(--bg-primary,#fbfaf6);min-width:0;overflow:visible;}',
      '.cpa-afl-pulse{display:grid;grid-template-columns:minmax(220px,1.4fr) minmax(170px,1fr) minmax(220px,1.2fr);gap:12px;padding:10px 14px;border-bottom:1px solid var(--border-color,#e0dcd2);background:var(--bg-primary,#fbfaf6);border-radius:14px 14px 0 0;font-size:12px;}',
      '@media (max-width:960px){.cpa-afl-pulse{grid-template-columns:1fr;}}',
      '.cpa-afl-pulse-box{display:flex;flex-direction:column;gap:6px;min-width:0;}',
      '.cpa-afl-pulse-title{display:flex;align-items:center;justify-content:space-between;gap:6px;font-size:11.5px;font-weight:650;color:var(--text-tertiary,#6a6970);}',
      '.cpa-afl-zone-bar{display:flex;height:7px;border-radius:9999px;overflow:hidden;background:var(--bg-tertiary,#e9e6de);gap:1px;}',
      '.cpa-afl-zone-seg{height:100%;cursor:pointer;transition:opacity .15s;}',
      '.cpa-afl-zone-seg:hover{opacity:.82;}',
      '.cpa-afl-zone-chips{display:flex;align-items:center;gap:5px;flex-wrap:wrap;}',
      '.cpa-afl-zone-chip{display:inline-flex;align-items:center;gap:4px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);color:var(--text-secondary,#4d4c52);border-radius:9999px;padding:1px 7px;font-size:11px;font-weight:550;cursor:pointer;white-space:nowrap;}',
      '.cpa-afl-zone-chip.active{border-color:var(--primary-color,#0e3f66);background:var(--primary-8,rgba(14,63,102,.12));color:var(--text-primary,#16161a);font-weight:650;}',
      '.cpa-afl-hist{display:grid;grid-template-columns:repeat(5,1fr);gap:4px;align-items:end;height:28px;}',
      '.cpa-afl-hist-col{display:flex;flex-direction:column;align-items:center;gap:2px;height:100%;justify-content:flex-end;}',
      '.cpa-afl-hist-bar{width:100%;border-radius:3px 3px 1px 1px;min-height:2px;transition:height .2s;}',
      '.cpa-afl-hist-lbl{font-size:10px;color:var(--text-tertiary,#6a6970);line-height:1;}',
      '.cpa-afl-kpis{display:grid;grid-template-columns:repeat(3,1fr);gap:6px;}',
      '.cpa-afl-kpi{padding:5px 8px;border-radius:8px;background:var(--bg-secondary,#efece5);border:1px solid var(--border-color,#e0dcd2);display:flex;flex-direction:column;gap:1px;min-width:0;}',
      '.cpa-afl-kpi-k{font-size:10.5px;color:var(--text-tertiary,#6a6970);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;}',
      '.cpa-afl-kpi-v{font-size:13px;font-weight:700;color:var(--text-primary,#16161a);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;}',
      '.cpa-afl-kpi-sub{font-size:10.5px;color:var(--text-secondary,#4d4c52);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;}',
      '.cpa-afl-subbar{display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;padding:8px 14px;border-bottom:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);font-size:12px;color:var(--text-secondary,#4d4c52);}',
      '.cpa-afl-subbar-group{display:flex;align-items:center;gap:8px;flex-wrap:wrap;}',
      '.cpa-afl-select{border:1px solid var(--border-color,#e0dcd2);background:var(--bg-primary,#fbfaf6);color:var(--text-primary,#16161a);border-radius:8px;padding:3px 8px;font-size:12px;font-weight:550;cursor:pointer;}',
      '.cpa-afl-pill-group{display:inline-flex;align-items:center;gap:2px;padding:2px;border-radius:8px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-tertiary,#e9e6de);}',
      '.cpa-afl-pill{border:0;background:transparent;color:var(--text-secondary,#4d4c52);padding:3px 8px;border-radius:6px;font-size:12px;font-weight:500;cursor:pointer;white-space:nowrap;}',
      '.cpa-afl-pill.active{background:var(--floating-surface,var(--bg-primary,#fbfaf6));color:var(--text-primary,#16161a);font-weight:600;box-shadow:0 1px 2px rgba(0,0,0,.08);}',
      '.cpa-afl-col-wrap{position:relative;}',
      '.cpa-afl-col-btn{display:inline-flex;align-items:center;gap:5px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-primary,#fbfaf6);color:var(--text-secondary,#4d4c52);border-radius:8px;padding:4px 9px;font-size:12px;font-weight:550;cursor:pointer;}',
      '.cpa-afl-col-btn:hover{color:var(--text-primary,#16161a);border-color:var(--border-hover,#bdb7aa);}',
      '.cpa-afl-col-pop{position:absolute;right:0;top:calc(100% + 6px);z-index:40;min-width:190px;padding:10px 12px;border-radius:12px;border:1px solid var(--border-color,#e0dcd2);background:var(--floating-surface,var(--bg-primary,#fbfaf6));box-shadow:var(--floating-shadow,0 12px 28px rgba(0,0,0,.16));display:flex;flex-direction:column;gap:8px;}',
      '.cpa-afl-col-item{display:flex;align-items:center;justify-content:space-between;gap:10px;font-size:12px;color:var(--text-primary,#16161a);cursor:pointer;user-select:none;}',
      '.cpa-afl-table-wrap{width:100%;overflow-x:auto;}',
      '.cpa-afl-table{width:100%;border-collapse:separate;border-spacing:0;font-size:12.5px;}',
      '.cpa-afl-table thead th{position:sticky;top:0;z-index:12;background:var(--bg-secondary,#efece5);border-bottom:1px solid var(--border-color,#e0dcd2);color:var(--text-tertiary,#6a6970);font-size:12px;font-weight:600;text-align:left;padding:9px 10px;white-space:nowrap;user-select:none;}',
      '.cpa-afl-table thead th.sortable{cursor:pointer;}',
      '.cpa-afl-table thead th.sortable:hover{color:var(--text-primary,#16161a);}',
      '.cpa-afl-table thead th.right,.cpa-afl-table tbody td.right{text-align:right;}',
      '.cpa-afl-table tbody tr.cpa-afl-row{background:var(--bg-primary,#fbfaf6);transition:background-color .12s ease;}',
      '.cpa-afl-table tbody tr.cpa-afl-row:hover{background:var(--bg-hover,#e3dfd6);}',
      '.cpa-afl-table tbody tr.cpa-afl-row.is-selected{background:var(--primary-8,rgba(14,63,102,.08));}',
      '.cpa-afl-table tbody tr.cpa-afl-row.is-disabled td:not(.no-dim){opacity:.55;}',
      '.cpa-afl-table tbody tr.cpa-afl-row td{border-bottom:1px solid var(--border-color,#e0dcd2);padding:9px 10px;vertical-align:middle;}',
      '.cpa-afl-table.is-compact tbody tr.cpa-afl-row td{padding:5px 10px;}',
      '.cpa-afl-grp-row td{background:var(--bg-tertiary,#e9e6de);border-bottom:1px solid var(--border-color,#e0dcd2);padding:6px 12px;font-size:12px;font-weight:650;color:var(--text-primary,#16161a);cursor:pointer;}',
      '.cpa-afl-table thead th.sticky-right,.cpa-afl-table tbody td.sticky-right{position:sticky;right:0;z-index:10;box-shadow:-8px 0 12px -10px rgba(0,0,0,.18);}',
      '.cpa-afl-table thead th.sticky-right{z-index:15;background:var(--bg-secondary,#efece5);}',
      '.cpa-afl-table tbody td.sticky-right{background:inherit;}',
      '.cpa-afl-accent-sel td:first-child{box-shadow:inset 3px 0 0 var(--primary-color,#0e3f66);}',
      '.cpa-afl-accent-err td:first-child{box-shadow:inset 3px 0 0 var(--error-color,#c43a2c);}',
      '.cpa-afl-accent-warn td:first-child{box-shadow:inset 3px 0 0 var(--warning-color,#b45309);}',
      '.cpa-afl-sel-cell{display:inline-flex;align-items:center;gap:4px;}',
      '.cpa-afl-chk{width:15px;height:15px;accent-color:var(--primary-color,#0e3f66);cursor:pointer;margin:0;}',
      '.cpa-afl-exp-btn{width:22px;height:22px;border:0;border-radius:6px;background:transparent;color:var(--text-tertiary,#6a6970);display:inline-flex;align-items:center;justify-content:center;cursor:pointer;transition:background-color .12s,color .12s;}',
      '.cpa-afl-exp-btn:hover{background:var(--bg-tertiary,#e9e6de);color:var(--text-primary,#16161a);}',
      '.cpa-afl-id-cell{min-width:240px;max-width:390px;}',
      '.cpa-afl-id-top{display:flex;align-items:center;gap:5px;min-width:0;flex-wrap:nowrap;}',
      '.cpa-afl-badge{display:inline-flex;align-items:center;padding:2px 6px;border-radius:6px;border:1px solid transparent;font-size:11.5px;font-weight:600;line-height:1.15;flex-shrink:0;}',
      '.cpa-afl-chip{display:inline-flex;align-items:center;gap:3px;padding:1px 5px;border-radius:5px;font-size:10.5px;font-weight:600;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);color:var(--text-secondary,#4d4c52);white-space:nowrap;flex-shrink:0;}',
      '.cpa-afl-chip.ok{background:var(--success-badge-bg,#1b7d521a);color:var(--success-badge-text,#165f3f);border-color:var(--success-badge-border,#1b7d5252);}',
      '.cpa-afl-chip.warn{background:var(--warning-bg,#b453091a);color:var(--warning-text,#8a4005);border-color:var(--warning-border,#b4530952);}',
      '.cpa-afl-chip.err{background:var(--failure-badge-bg,#c43a2c1a);color:var(--failure-badge-text,#9e2e22);border-color:var(--failure-badge-border,#c43a2c52);}',
      '.cpa-afl-chip.info{background:rgba(14,116,144,.12);color:#0e7490;border-color:rgba(14,116,144,.32);}',
      '.cpa-afl-chip.muted{background:var(--bg-tertiary,#e9e6de);color:var(--text-tertiary,#6a6970);border-color:var(--border-color,#e0dcd2);}',
      '.cpa-afl-chip.clickable{cursor:pointer;}',
      '.cpa-afl-account{font-size:13px;font-weight:600;color:var(--text-primary,#16161a);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;}',
      '.cpa-afl-mono{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-variant-numeric:tabular-nums;}',
      '.cpa-afl-subline{display:flex;align-items:center;gap:5px;margin-top:3px;font-size:11.5px;color:var(--text-tertiary,#6a6970);min-width:0;flex-wrap:wrap;}',
      '.cpa-afl-filename{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:190px;}',
      '.cpa-afl-note-inline{color:var(--text-secondary,#4d4c52);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:150px;}',
      '.cpa-afl-status-pill{display:inline-flex;align-items:center;gap:5px;padding:2px 8px;border-radius:9999px;font-size:12px;font-weight:600;border:1px solid transparent;white-space:nowrap;}',
      '.cpa-afl-status-pill.ok{color:var(--text-primary,#16161a);background:transparent;padding-left:0;}',
      '.cpa-afl-status-pill.warn{background:var(--warning-bg,#b453091a);color:var(--warning-text,#8a4005);border-color:var(--warning-border,#b4530952);}',
      '.cpa-afl-status-pill.err{background:var(--failure-badge-bg,#c43a2c1a);color:var(--failure-badge-text,#9e2e22);border-color:var(--failure-badge-border,#c43a2c52);}',
      '.cpa-afl-status-pill.rest{background:rgba(99,102,241,.12);color:#4f46e5;border-color:rgba(99,102,241,.32);}',
      '.cpa-afl-status-pill.muted{background:var(--bg-tertiary,#e9e6de);color:var(--text-tertiary,#6a6970);border-color:var(--border-color,#e0dcd2);}',
      '.cpa-afl-dot{width:7px;height:7px;border-radius:9999px;flex-shrink:0;}',
      '.cpa-afl-link-btn{border:0;background:transparent;color:var(--primary-color,#0e3f66);font-size:12px;font-weight:600;cursor:pointer;padding:1px 3px;text-decoration:underline;text-underline-offset:2px;}',
      '.cpa-afl-siwc-tag{display:inline-flex;align-items:center;margin-top:3px;padding:1px 5px;border-radius:5px;font-size:11px;font-weight:600;border:1px solid var(--border-color,#e0dcd2);}',
      '.cpa-afl-siwc-tag.ok{background:var(--success-badge-bg,#1b7d521a);color:var(--success-badge-text,#165f3f);border-color:var(--success-badge-border,#1b7d5252);}',
      '.cpa-afl-siwc-tag.err{background:var(--failure-badge-bg,#c43a2c1a);color:var(--failure-badge-text,#9e2e22);border-color:var(--failure-badge-border,#c43a2c52);}',
      '.cpa-afl-quota-box{min-width:176px;max-width:236px;display:flex;flex-direction:column;gap:4px;}',
      '.cpa-afl-quota-head{display:flex;align-items:center;justify-content:space-between;gap:5px;font-size:12px;}',
      '.cpa-afl-plan-chip{padding:1px 6px;border-radius:5px;background:var(--bg-secondary,#efece5);border:1px solid var(--border-color,#e0dcd2);color:var(--text-primary,#16161a);font-size:11px;font-weight:650;white-space:nowrap;flex-shrink:0;}',
      '.cpa-afl-quota-bars{display:grid;grid-template-columns:1fr 1fr;gap:5px;}',
      '.cpa-afl-quota-track{position:relative;height:5px;border-radius:9999px;background:var(--bg-tertiary,#e9e6de);overflow:visible;}',
      '.cpa-afl-quota-fill{height:100%;border-radius:9999px;transition:width .2s ease;}',
      '.cpa-afl-time-tick{position:absolute;top:-2px;bottom:-2px;width:2px;background:var(--text-primary,#16161a);border-radius:1px;opacity:.75;pointer-events:none;}',
      '.cpa-afl-load-cell{display:flex;flex-direction:column;gap:3px;min-width:128px;}',
      '.cpa-afl-health{display:inline-flex;align-items:center;gap:8px;}',
      '.cpa-afl-bars{display:inline-flex;align-items:flex-end;gap:2px;height:16px;}',
      '.cpa-afl-bar{width:3px;border-radius:1px;}',
      '.cpa-afl-sched-chip{display:inline-flex;align-items:center;padding:2px 6px;border-radius:6px;background:var(--bg-secondary,#efece5);border:1px solid var(--border-color,#e0dcd2);color:var(--text-primary,#16161a);font-size:12px;}',
      '.cpa-afl-actions{display:inline-flex;align-items:center;justify-content:flex-end;gap:4px;}',
      '.cpa-afl-switch{position:relative;display:inline-flex;align-items:center;width:34px;height:19px;border-radius:9999px;border:1px solid var(--border-primary,#cdc8bc);background:var(--bg-tertiary,#e9e6de);cursor:pointer;padding:0;margin-right:4px;transition:background-color .15s,border-color .15s;flex-shrink:0;}',
      '.cpa-afl-switch[aria-checked="true"]{background:var(--primary-solid,#0e3f66);border-color:var(--primary-solid,#0e3f66);}',
      '.cpa-afl-switch:disabled{opacity:.5;cursor:not-allowed;}',
      '.cpa-afl-switch-thumb{width:13px;height:13px;border-radius:9999px;background:var(--primary-contrast,#fff);transform:translateX(2px);transition:transform .15s;box-shadow:0 1px 2px rgba(0,0,0,.22);}',
      '.cpa-afl-switch[aria-checked="true"] .cpa-afl-switch-thumb{transform:translateX(17px);}',
      '.cpa-afl-icon-btn{width:27px;height:27px;border-radius:7px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);color:var(--text-primary,#16161a);display:inline-flex;align-items:center;justify-content:center;cursor:pointer;padding:0;transition:background-color .12s,border-color .12s;}',
      '.cpa-afl-icon-btn:hover:not(:disabled){background:var(--bg-hover,#e3dfd6);border-color:var(--border-hover,#bdb7aa);}',
      '.cpa-afl-icon-btn:disabled{opacity:.42;cursor:not-allowed;}',
      '.cpa-afl-mini-btn{border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);color:var(--text-secondary,#4d4c52);border-radius:6px;padding:2px 7px;font-size:11.5px;font-weight:550;cursor:pointer;white-space:nowrap;}',
      '.cpa-afl-mini-btn:hover:not(:disabled){color:var(--text-primary,#16161a);border-color:var(--border-hover,#bdb7aa);}',
      '.cpa-afl-exp-row td{background:var(--bg-secondary,#efece5);border-bottom:1px solid var(--border-color,#e0dcd2);padding:12px 16px;}',
      '.cpa-afl-exp-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(260px,1fr));gap:14px;font-size:12px;}',
      '.cpa-afl-exp-card{background:var(--bg-primary,#fbfaf6);border:1px solid var(--border-color,#e0dcd2);border-radius:10px;padding:10px 12px;display:flex;flex-direction:column;gap:7px;}',
      '.cpa-afl-exp-title{font-weight:650;color:var(--text-primary,#16161a);display:flex;align-items:center;justify-content:space-between;gap:8px;}',
      '.cpa-afl-kv{display:grid;grid-template-columns:84px 1fr;gap:4px 8px;font-size:11.5px;}',
      '.cpa-afl-kv-k{color:var(--text-tertiary,#6a6970);}',
      '.cpa-afl-kv-v{color:var(--text-primary,#16161a);word-break:break-all;}',
      '.cpa-afl-usage-tbl{width:100%;border-collapse:collapse;font-size:11.5px;}',
      '.cpa-afl-usage-tbl th,.cpa-afl-usage-tbl td{padding:3px 4px;border-bottom:1px solid var(--border-color,#e0dcd2);text-align:right;}',
      '.cpa-afl-usage-tbl th:first-child,.cpa-afl-usage-tbl td:first-child{text-align:left;color:var(--text-tertiary,#6a6970);}',
      '.cpa-afl-5h-list{display:flex;flex-direction:column;gap:4px;max-height:132px;overflow-y:auto;padding-right:2px;}',
      '.cpa-afl-5h-row{display:grid;grid-template-columns:108px 1fr auto;align-items:center;gap:6px;font-size:11px;padding:3px 6px;border-radius:6px;background:var(--bg-secondary,#efece5);}',
      '.cpa-afl-5h-bar-bg{height:5px;border-radius:9999px;background:var(--bg-tertiary,#e9e6de);overflow:hidden;}',
      '.cpa-afl-5h-bar-fill{height:100%;border-radius:9999px;background:var(--primary-color,#0e3f66);}',
      '.cpa-afl-seg{display:flex;gap:4px;padding:3px;border-radius:10px;background:var(--bg-secondary,#efece5);border:1px solid var(--border-color,#e0dcd2);}',
      '.cpa-afl-seg-btn{flex:1;border:0;background:transparent;color:var(--text-secondary,#4d4c52);padding:6px 8px;border-radius:7px;font-size:12px;font-weight:600;cursor:pointer;white-space:nowrap;}',
      '.cpa-afl-seg-btn.active{background:var(--bg-primary,#fbfaf6);color:var(--text-primary,#16161a);box-shadow:0 1px 2px rgba(0,0,0,.08);}',
      '.cpa-afl-notice{padding:8px 10px;border-radius:8px;font-size:12px;line-height:1.45;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);color:var(--text-primary,#16161a);}',
      '.cpa-afl-notice.ok{border-color:var(--success-badge-border,#1b7d5252);background:var(--success-badge-bg,#1b7d521a);color:var(--success-badge-text,#165f3f);}',
      '.cpa-afl-notice.warn{border-color:var(--warning-border,#b4530952);background:var(--warning-bg,#b453091a);color:var(--warning-text,#8a4005);}',
      '.cpa-afl-notice.err{border-color:var(--failure-badge-border,#c43a2c52);background:var(--failure-badge-bg,#c43a2c1a);color:var(--failure-badge-text,#9e2e22);}',
      '.cpa-afl-exp-banner{padding:8px 10px;border-radius:8px;border:1px solid var(--failure-badge-border,#c43a2c52);background:var(--failure-badge-bg,#c43a2c1a);color:var(--failure-badge-text,#9e2e22);display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;margin-bottom:10px;font-size:12px;}',
      '.cpa-afl-foot{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap;padding:10px 14px;border-top:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);border-radius:0 0 14px 14px;font-size:12px;color:var(--text-tertiary,#6a6970);}',
      '.cpa-afl-btn{border:1px solid var(--border-primary,#cdc8bc);background:var(--bg-primary,#fbfaf6);color:var(--text-primary,#16161a);border-radius:8px;padding:5px 11px;font-size:12px;font-weight:600;cursor:pointer;display:inline-flex;align-items:center;gap:5px;}',
      '.cpa-afl-btn:hover:not(:disabled){background:var(--bg-hover,#e3dfd6);}',
      '.cpa-afl-btn:disabled{opacity:.45;cursor:not-allowed;}',
      '.cpa-afl-btn.primary{background:var(--primary-solid,#0e3f66);border-color:var(--primary-solid,#0e3f66);color:var(--primary-contrast,#fff);}',
      '.cpa-afl-btn.danger{background:var(--failure-badge-bg,#c43a2c1a);border-color:var(--failure-badge-border,#c43a2c52);color:var(--failure-badge-text,#9e2e22);}',
      '.cpa-afl-btn.ok{background:var(--success-badge-bg,#1b7d521a);border-color:var(--success-badge-border,#1b7d5252);color:var(--success-badge-text,#165f3f);}',
      '.cpa-afl-batch{position:sticky;bottom:10px;z-index:25;margin:10px 12px 12px;padding:9px 14px;border-radius:12px;border:1px solid var(--border-primary,#cdc8bc);background:var(--floating-surface,var(--bg-primary,#fbfaf6));box-shadow:var(--floating-shadow,0 12px 28px rgba(0,0,0,.18));display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;font-size:12px;}',
      '.cpa-afl-menu{position:fixed;z-index:1200;min-width:170px;padding:5px;border-radius:11px;border:1px solid var(--border-color,#e0dcd2);background:var(--floating-surface,var(--bg-primary,#fbfaf6));box-shadow:var(--floating-shadow,0 12px 28px rgba(0,0,0,.18));display:flex;flex-direction:column;gap:2px;}',
      '.cpa-afl-menu-item{border:0;background:transparent;color:var(--text-primary,#16161a);text-align:left;padding:7px 10px;border-radius:7px;font-size:12px;font-weight:550;cursor:pointer;white-space:nowrap;}',
      '.cpa-afl-menu-item:hover{background:var(--bg-hover,#e3dfd6);}',
      '.cpa-afl-menu-item.danger{color:var(--error-color,#c43a2c);}',
      '.cpa-afl-menu-sep{height:1px;background:var(--border-color,#e0dcd2);margin:3px 4px;}',
      '.cpa-afl-modal-bg{position:fixed;inset:0;z-index:1300;background:rgba(0,0,0,.48);display:flex;align-items:center;justify-content:center;padding:16px;}',
      '.cpa-afl-modal{width:min(560px,100%);max-height:86vh;display:flex;flex-direction:column;border-radius:14px;border:1px solid var(--border-color,#e0dcd2);background:var(--floating-surface,var(--bg-primary,#fbfaf6));box-shadow:var(--floating-shadow,0 18px 42px rgba(0,0,0,.28));overflow:hidden;}',
      '.cpa-afl-modal-head{padding:14px 18px;border-bottom:1px solid var(--border-color,#e0dcd2);display:flex;align-items:center;justify-content:space-between;gap:12px;}',
      '.cpa-afl-modal-body{padding:16px 18px;overflow-y:auto;display:flex;flex-direction:column;gap:12px;font-size:12.5px;}',
      '.cpa-afl-modal-foot{padding:12px 18px;border-top:1px solid var(--border-color,#e0dcd2);display:flex;justify-content:flex-end;gap:8px;}',
      '.cpa-afl-input{width:100%;padding:7px 10px;border-radius:8px;border:1px solid var(--border-primary,#cdc8bc);background:var(--bg-primary,#fbfaf6);color:var(--text-primary,#16161a);font-size:12.5px;outline:none;box-sizing:border-box;}',
      '.cpa-afl-input:focus{border-color:var(--primary-color,#0e3f66);}',
      '.cpa-afl-toasts{position:fixed;top:16px;right:16px;z-index:1400;display:flex;flex-direction:column;gap:8px;pointer-events:none;}',
      '.cpa-afl-toast{padding:9px 14px;border-radius:10px;border:1px solid var(--border-color,#e0dcd2);background:var(--floating-surface,var(--bg-primary,#fbfaf6));color:var(--text-primary,#16161a);box-shadow:var(--floating-shadow,0 10px 24px rgba(0,0,0,.18));font-size:12.5px;font-weight:550;}',
      '.cpa-afl-toast.success{border-color:var(--success-badge-border,#1b7d5252);color:var(--success-badge-text,#165f3f);}',
      '.cpa-afl-toast.warning{border-color:var(--warning-border,#b4530952);color:var(--warning-text,#8a4005);}',
      '.cpa-afl-toast.error{border-color:var(--failure-badge-border,#c43a2c52);color:var(--failure-badge-text,#9e2e22);}',
      '.cpa-afl-empty{padding:44px 16px;text-align:center;color:var(--text-tertiary,#6a6970);font-size:13px;}',
      '@keyframes cpaAflSpin{to{transform:rotate(360deg);}}',
      '.cpa-afl-spin{animation:cpaAflSpin .75s linear infinite;}'
    ].join('');
    document.head.appendChild(styleEl);
  }

  // ---------- Icons (Inline SVG) ----------

  var ICON_CARD = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/></svg>';
  var ICON_LIST = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><line x1="8" y1="6" x2="21" y2="6"/><line x1="8" y1="12" x2="21" y2="12"/><line x1="8" y1="18" x2="21" y2="18"/><line x1="3" y1="6" x2="3.01" y2="6"/><line x1="3" y1="12" x2="3.01" y2="12"/><line x1="3" y1="18" x2="3.01" y2="18"/></svg>';
  var ICON_MODELS = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16z"/></svg>';
  var ICON_EDIT = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 20h9"/><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg>';
  var ICON_REFRESH = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 12a9 9 0 0 0-9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/><path d="M3 12a9 9 0 0 0 9 9 9.75 9.75 0 0 0 6.74-2.74L21 16"/></svg>';
  var ICON_PULSE = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><polyline points="22 12 18 12 15 21 9 3 6 12 2 12"/></svg>';
  var ICON_MORE = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/></svg>';
  var ICON_COLS = '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><line x1="4" y1="21" x2="4" y2="14"/><line x1="4" y1="10" x2="4" y2="3"/><line x1="12" y1="21" x2="12" y2="12"/><line x1="12" y1="8" x2="12" y2="3"/><line x1="20" y1="21" x2="20" y2="16"/><line x1="20" y1="12" x2="20" y2="3"/><line x1="1" y1="14" x2="7" y2="14"/><line x1="9" y1="8" x2="15" y2="8"/><line x1="17" y1="16" x2="23" y2="16"/></svg>';

  // ---------- Native Page Control Sync ----------

  function getWorkbench() {
    var page = document.querySelector('[class*="AuthFilesPage-module__page___"]');
    if (!page) return null;
    return page.querySelector('[class*="AuthFilesPage-module__workbench___"]');
  }

  function triggerNativeRefreshIfDirty() {
    if (!state.dirtyForCardSync) return;
    state.dirtyForCardSync = false;
    try {
      var header = document.querySelector('[class*="VaultHeader-module__actions___"]');
      if (!header) return;
      var btns = header.querySelectorAll('button');
      if (btns.length > 0) {
        btns[btns.length - 1].click();
      }
    } catch (e) {}
  }

  function readFiltersFromNativeDOM(workbench) {
    if (!workbench) return;
    var changed = false;

    var searchInput = workbench.querySelector('[class*="AuthFilesToolbar-module__search___"] input');
    if (searchInput && searchInput.value !== state.search) {
      state.search = searchInput.value;
      state.page = 1;
      changed = true;
    }

    var segBtns = workbench.querySelectorAll('[class*="AuthFilesToolbar-module__segmented___"] button');
    var statusKeys = ['all', 'enabled', 'disabled', 'problem'];
    for (var i = 0; i < segBtns.length && i < statusKeys.length; i++) {
      if (segBtns[i].getAttribute('aria-pressed') === 'true') {
        if (state.statusFilter !== statusKeys[i]) {
          state.statusFilter = statusKeys[i];
          state.page = 1;
          changed = true;
        }
        break;
      }
    }

    var tabBtns = workbench.querySelectorAll('[class*="ProviderTabs-module__tabs___"] button');
    if (tabBtns.length > 0) {
      var ordered = getOrderedProviderTypes();
      for (var t = 0; t < tabBtns.length; t++) {
        if (tabBtns[t].getAttribute('aria-pressed') === 'true') {
          var nextProv = 'all';
          if (t > 0) {
            var labelEl = tabBtns[t].querySelector('[class*="ProviderTabs-module__tabLabel___"]');
            var labelText = labelEl ? labelEl.textContent.trim().toLowerCase() : '';
            var matched = '';
            for (var k = 1; k < ordered.length; k++) {
              if (ordered[k] === labelText || providerDisplay(ordered[k]).toLowerCase() === labelText) {
                matched = ordered[k];
                break;
              }
            }
            nextProv = matched || ordered[t] || 'all';
          }
          if (state.providerFilter !== nextProv) {
            state.providerFilter = nextProv;
            state.page = 1;
            changed = true;
          }
          break;
        }
      }
    }

    return changed;
  }

  function bindNativeListeners(workbench) {
    if (!workbench || workbench.__cpaAflBound) return;
    workbench.__cpaAflBound = true;

    workbench.addEventListener('input', function (e) {
      if (e.target && e.target.closest && e.target.closest('[class*="AuthFilesToolbar-module__search___"]')) {
        state.search = e.target.value || '';
        state.page = 1;
        if (state.viewMode === 'list') renderListRoot();
      }
    });

    workbench.addEventListener('click', function (e) {
      if (!e.target || !e.target.closest) return;
      if (e.target.closest('[class*="ProviderTabs-module__tabs___"]') ||
          e.target.closest('[class*="AuthFilesToolbar-module__segmented___"]')) {
        setTimeout(function () {
          readFiltersFromNativeDOM(workbench);
          if (state.viewMode === 'list') renderListRoot();
        }, 0);
      }
    });
  }

  // ---------- Rendering ----------

  function renderFleetPulse(files) {
    var counts = { ok: 0, cooldown: 0, resting: 0, relogin: 0, error: 0, disabled: 0 };
    var bins = [0, 0, 0, 0, 0];
    var pctList = [];
    var totalInFlight = 0;
    var todayReqs = 0;
    var todayCost = 0;
    var spend7d = 0;
    var req7d = 0;
    var ok7d = 0;

    for (var i = 0; i < files.length; i++) {
      var f = files[i];
      var z = getAccountZone(f);
      if (counts[z] !== undefined) counts[z]++;
      totalInFlight += Number(f.in_flight || 0);
      var us = f.usage_summary;
      if (us && typeof us === 'object') {
        if (us.today) {
          todayReqs += Number(us.today.requests || 0);
          todayCost += Number(us.today.cost_usd || 0);
        }
        if (us.window_7d) {
          spend7d += Number(us.window_7d.cost_usd || 0);
          req7d += Number(us.window_7d.requests || 0);
          ok7d += Number(us.window_7d.success || 0);
        }
      }
      var q = extractQuotaSummary(f);
      var pct = q ? (q.secondaryPct !== null ? q.secondaryPct : q.primaryPct) : null;
      if (pct !== null && isFinite(pct)) {
        pctList.push(pct);
        var bIdx = Math.min(4, Math.max(0, Math.floor(pct / 20)));
        bins[bIdx]++;
      }
    }

    var total = Math.max(1, files.length);
    var segsHtml = ZONE_META.map(function (zm) {
      var c = counts[zm.key] || 0;
      if (c <= 0) return '';
      var w = (c / total) * 100;
      return '<div class="cpa-afl-zone-seg" data-afl-zone="' + zm.key + '" style="width:' + w.toFixed(2) + '%;background:' + zm.color + ';" title="' + zm.label + ': ' + c + '"></div>';
    }).join('');

    var chipsHtml = '<button type="button" class="cpa-afl-zone-chip ' + (state.zoneFilter === 'all' ? 'active' : '') + '" data-afl-zone="all">全部 <span class="cpa-afl-mono">' + files.length + '</span></button>' +
      ZONE_META.map(function (zm) {
        var c = counts[zm.key] || 0;
        if (c <= 0 && state.zoneFilter !== zm.key) return '';
        return '<button type="button" class="cpa-afl-zone-chip ' + (state.zoneFilter === zm.key ? 'active' : '') + '" data-afl-zone="' + zm.key + '">' +
          '<span class="cpa-afl-dot" style="background:' + zm.color + ';width:6px;height:6px;"></span>' +
          zm.label + ' <span class="cpa-afl-mono">' + c + '</span></button>';
      }).join('');

    var maxBin = Math.max(1, Math.max.apply(null, bins));
    var medianText = '—';
    if (pctList.length > 0) {
      pctList.sort(function (a, b) { return a - b; });
      var mid = Math.floor(pctList.length / 2);
      var med = pctList.length % 2 === 1 ? pctList[mid] : Math.round((pctList[mid - 1] + pctList[mid]) / 2);
      medianText = med + '%';
    }
    var binLabels = ['0-20', '20-40', '40-60', '60-80', '80+'];
    var binColors = ['#c43a2c', '#d97706', '#e0aa14', '#4d9a6a', '#1b7d52'];
    var histHtml = bins.map(function (c, idx) {
      var h = c > 0 ? Math.max(18, Math.round((c / maxBin) * 100)) : 8;
      return '<div class="cpa-afl-hist-col" title="' + binLabels[idx] + '% 剩余：' + c + ' 个账号">' +
        '<div class="cpa-afl-hist-bar" style="height:' + h + '%;background:' + (c > 0 ? binColors[idx] : 'var(--bg-tertiary,#e9e6de)') + ';"></div>' +
        '<span class="cpa-afl-hist-lbl cpa-afl-mono">' + binLabels[idx] + '</span></div>';
    }).join('');

    var srText = req7d > 0 ? ((ok7d / req7d) * 100).toFixed(1) + '%' : '—';

    return '<div class="cpa-afl-pulse">' +
      '<div class="cpa-afl-pulse-box">' +
        '<div class="cpa-afl-pulse-title"><span>账号池状态分布（点击筛选）</span><span class="cpa-afl-mono">' + counts.ok + '/' + files.length + ' 可用</span></div>' +
        '<div class="cpa-afl-zone-bar">' + segsHtml + '</div>' +
        '<div class="cpa-afl-zone-chips">' + chipsHtml + '</div>' +
      '</div>' +
      '<div class="cpa-afl-pulse-box">' +
        '<div class="cpa-afl-pulse-title"><span>7D 配额余量分布</span><span class="cpa-afl-mono">中位 ' + medianText + ' (' + pctList.length + ')</span></div>' +
        '<div class="cpa-afl-hist">' + histHtml + '</div>' +
      '</div>' +
      '<div class="cpa-afl-pulse-box">' +
        '<div class="cpa-afl-pulse-title"><span>实时负载与花费</span><span class="cpa-afl-mono">' + (totalInFlight > 0 ? '活跃中' : '空闲') + '</span></div>' +
        '<div class="cpa-afl-kpis">' +
          '<div class="cpa-afl-kpi"><span class="cpa-afl-kpi-k">当前并发</span><span class="cpa-afl-kpi-v cpa-afl-mono" style="color:' + (totalInFlight > 0 ? 'var(--primary-color,#0e3f66)' : 'inherit') + ';">' + totalInFlight + '</span><span class="cpa-afl-kpi-sub">in-flight</span></div>' +
          '<div class="cpa-afl-kpi"><span class="cpa-afl-kpi-k">今日请求 / 花费</span><span class="cpa-afl-kpi-v cpa-afl-mono">' + todayReqs + '</span><span class="cpa-afl-kpi-sub cpa-afl-mono">' + formatUSD(todayCost) + '</span></div>' +
          '<div class="cpa-afl-kpi"><span class="cpa-afl-kpi-k">7天花费 / 成功率</span><span class="cpa-afl-kpi-v cpa-afl-mono">' + formatUSD(spend7d) + '</span><span class="cpa-afl-kpi-sub cpa-afl-mono">' + srText + ' (' + req7d + ')</span></div>' +
        '</div>' +
      '</div>' +
    '</div>';
  }

  function renderStatusCell(f, compact) {
    var key = fileKey(f);
    var extraTags = '';
    if (f.siwc_bound === true || (f.siwc_status && f.siwc_status !== 'off')) {
      var isOk = f.siwc_status === 'valid';
      if (!compact) {
        var siwcPrefix = f.siwc_only ? '仅 SIWC ' : (f.use_siwc ? 'SIWC·启 ' : 'SIWC ');
        extraTags += '<span class="cpa-afl-siwc-tag ' + (isOk ? 'ok' : 'err') + '" title="' + (f.siwc_only ? '独立 SIWC 凭据（无外层 Codex OAuth）' : (f.use_siwc ? '已开启 SIWC（测活仅走 SIWC）' : 'SIWC 已绑定')) + '">' +
          siwcPrefix + (isOk ? '有效' : escapeHtml(f.siwc_status || '失效')) + '</span>';
      }
    }
    var vr = state.verifyResults[key];
    if (vr && !compact) {
      extraTags += vr.ok
        ? '<span class="cpa-afl-chip ok cpa-afl-mono" style="margin-top:3px;" title="本次测活通道: ' + escapeHtml(vr.channel) + '">✓ ' + escapeHtml(String(vr.channel || '').toUpperCase()) + (vr.latencyMs ? ' ' + vr.latencyMs + 'ms' : '') + '</span>'
        : '<span class="cpa-afl-chip err" style="margin-top:3px;" title="' + escapeHtml(vr.error) + '">✗ 测活失败</span>';
    }
    var extraWrap = extraTags ? '<div style="display:flex;align-items:center;gap:4px;flex-wrap:wrap;">' + extraTags + '</div>' : '';

    if (needsSignIn(f)) {
      var tip = f.status_message || f.recovery_hint || '需要重新登录恢复';
      return '<div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">' +
        '<span class="cpa-afl-status-pill err" title="' + escapeHtml(tip) + '"><span class="cpa-afl-dot" style="background:var(--error-color,#c43a2c);"></span>需重登</span>' +
        '<button type="button" class="cpa-afl-link-btn" data-afl-act="relogin" data-key="' + escapeHtml(key) + '">重登</button>' +
        '</div>' + extraWrap;
    }

    var cds = getActiveCooldowns(f);
    if (cds.length > 0) {
      var minSec = cds[0].remainingSeconds;
      for (var i = 1; i < cds.length; i++) {
        if (cds[i].remainingSeconds < minSec) minSec = cds[i].remainingSeconds;
      }
      var cdBusy = f.auth_index && state.cooldownBusy[String(f.auth_index)];
      return '<div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">' +
        '<span class="cpa-afl-status-pill warn cpa-afl-mono" title="' + cds.length + ' 项冷却中">冷却 ' + formatDurationShort(minSec) + '</span>' +
        (f.auth_index ? '<button type="button" class="cpa-afl-link-btn" ' + (cdBusy ? 'disabled' : '') + ' data-afl-act="reset-cd" data-key="' + escapeHtml(key) + '">' + (cdBusy ? '重置中...' : '重置') + '</button>' : '') +
        '</div>' + extraWrap;
    }

    if (f.disabled === true) {
      return '<span class="cpa-afl-status-pill muted">已禁用</span>';
    }

    if (f.unavailable === true || String(f.status || '').toLowerCase() === 'error' || f.quota_blocked === true) {
      var errTip = f.status_message || '凭据当前异常不可用';
      return '<span class="cpa-afl-status-pill warn" title="' + escapeHtml(errTip) + '"><span class="cpa-afl-dot" style="background:var(--warning-color,#b45309);"></span>异常</span>' + extraWrap;
    }

    if (isRestingFile(f)) {
      var nextMs = parseTimestampMs(f.active_hours_next_start);
      var restTip = '当前不在活跃时段' + (nextMs > Date.now() ? (' · 预计 ' + formatDurationShort(Math.round((nextMs - Date.now()) / 1000)) + ' 后恢复') : '');
      return '<span class="cpa-afl-status-pill rest" title="' + escapeHtml(restTip) + '"><span class="cpa-afl-dot" style="background:#4f46e5;"></span>休息中</span>' + extraWrap;
    }

    return '<div style="display:flex;align-items:center;gap:6px;">' +
      '<span class="cpa-afl-status-pill ok"><span class="cpa-afl-dot" style="background:var(--success-color,#1b7d52);"></span>正常</span>' +
      '</div>' + extraWrap;
  }

  function renderQuotaCell(f, compact) {
    var q = extractQuotaSummary(f);
    var canProbe = supportsLiveQuotaProbe(f);
    var key = fileKey(f);
    var busyKey = String(f.auth_index || f.name || '');
    var busy = busyKey && state.quotaBusy[busyKey];

    if (!q) {
      if (canProbe) {
        return '<button type="button" class="cpa-afl-mini-btn" ' + (busy ? 'disabled' : '') + ' data-afl-act="probe-quota" data-key="' + escapeHtml(key) + '">' + (busy ? '查询中...' : '查询配额') + '</button>';
      }
      return '<span style="color:var(--text-tertiary,#6a6970);">—</span>';
    }

    var probeBtn = canProbe
      ? '<button type="button" class="cpa-afl-exp-btn" style="width:20px;height:20px;" ' + (busy ? 'disabled' : '') + ' data-afl-act="probe-quota" data-key="' + escapeHtml(key) + '" title="刷新实时配额与积分">' +
        '<span class="' + (busy ? 'cpa-afl-spin' : '') + '" style="display:inline-flex;">' + ICON_REFRESH + '</span></button>'
      : '';

    var creditsHtml = formatCreditsBadge(q.credits);
    var rcHtml = formatResetCreditsBadge(q.resetCredits, key, compact);

    if (q.primaryPct === null && q.secondaryPct === null) {
      return '<div style="display:flex;align-items:center;gap:5px;flex-wrap:wrap;">' +
        (q.plan ? '<span class="cpa-afl-plan-chip">' + escapeHtml(q.plan) + '</span>' : '') +
        creditsHtml + rcHtml +
        (canProbe ? '<button type="button" class="cpa-afl-mini-btn" ' + (busy ? 'disabled' : '') + ' data-afl-act="probe-quota" data-key="' + escapeHtml(key) + '">' + (busy ? '查询中...' : '查配额') + '</button>' : '') +
        '</div>';
    }

    if (compact) {
      var pct = q.primaryPct !== null ? q.primaryPct : q.secondaryPct;
      return '<div style="display:flex;align-items:center;gap:5px;min-width:152px;">' +
        (q.plan ? '<span class="cpa-afl-plan-chip">' + escapeHtml(q.plan) + '</span>' : '') +
        '<div class="cpa-afl-quota-track" style="flex:1;min-width:44px;"><div class="cpa-afl-quota-fill" style="width:' + pct + '%;background:' + quotaBarColor(pct) + ';"></div></div>' +
        '<span class="cpa-afl-mono" style="font-size:12px;width:32px;text-align:right;">' + pct + '%</span>' +
        rcHtml +
        probeBtn +
        '</div>';
    }

    var pctParts = [];
    if (q.primary) {
      var pReset = q.primary.overdue ? ' <span style="color:var(--warning-text,#8a4005);">待刷新</span>' : (q.primary.resetSec > 0 ? ' <span style="opacity:.7;">' + formatDurationShort(q.primary.resetSec) + '</span>' : '');
      pctParts.push(escapeHtml(q.primary.label) + ' <strong>' + q.primary.remainingPct + '%</strong>' + pReset);
    }
    if (q.secondary) {
      var sReset = q.secondary.overdue ? ' <span style="color:var(--warning-text,#8a4005);">待刷新</span>' : (q.secondary.resetSec > 0 ? ' <span style="opacity:.7;">' + formatDurationShort(q.secondary.resetSec) + '</span>' : '');
      pctParts.push(escapeHtml(q.secondary.label) + ' ' + q.secondary.remainingPct + '%' + sReset);
    }

    var barsHtml = '';
    if (q.primary && q.secondary) {
      barsHtml = '<div class="cpa-afl-quota-bars">' +
        '<div class="cpa-afl-quota-track" title="' + escapeHtml(q.primary.label) + ' 剩余 ' + q.primary.remainingPct + '%"><div class="cpa-afl-quota-fill" style="width:' + q.primary.remainingPct + '%;background:' + quotaBarColor(q.primary.remainingPct) + ';"></div></div>' +
        '<div class="cpa-afl-quota-track" title="' + escapeHtml(q.secondary.label) + ' 剩余 ' + q.secondary.remainingPct + '%"><div class="cpa-afl-quota-fill" style="width:' + q.secondary.remainingPct + '%;background:' + quotaBarColor(q.secondary.remainingPct) + ';"></div></div>' +
        '</div>';
    } else {
      var onlyWin = q.primary || q.secondary;
      barsHtml = '<div class="cpa-afl-quota-track"><div class="cpa-afl-quota-fill" style="width:' + onlyWin.remainingPct + '%;background:' + quotaBarColor(onlyWin.remainingPct) + ';"></div></div>';
    }

    var bottomChips = '';
    if (creditsHtml || rcHtml) {
      bottomChips = '<div style="display:flex;align-items:center;gap:4px;flex-wrap:wrap;margin-top:1px;">' + creditsHtml + rcHtml + '</div>';
    }

    return '<div class="cpa-afl-quota-box">' +
      '<div class="cpa-afl-quota-head">' +
        (q.plan ? '<span class="cpa-afl-plan-chip">' + escapeHtml(q.plan) + '</span>' : '<span></span>') +
        '<span class="cpa-afl-mono" style="color:var(--text-secondary,#4d4c52);font-size:11px;display:inline-flex;align-items:center;gap:3px;">' + pctParts.join(' · ') + probeBtn + '</span>' +
      '</div>' +
      barsHtml +
      bottomChips +
      '</div>';
  }

  function renderLoadSpendCell(f, compact) {
    var inf = Number(f.in_flight || 0);
    var rpm = Number(f.rpm || 0);
    var maxConc = Number(f.max_concurrency || 0);
    var maxRpm = Number(f.max_rpm || 0);
    var us = f.usage_summary && typeof f.usage_summary === 'object' ? f.usage_summary : null;
    var todayReqs = us && us.today ? Number(us.today.requests || 0) : 0;
    var cost5h = us && us.window_5h ? Number(us.window_5h.cost_usd || 0) : 0;
    var req5h = us && us.window_5h ? Number(us.window_5h.requests || 0) : 0;
    var tok5h = us && us.window_5h ? Number(us.window_5h.total_tokens || 0) : 0;
    var cost7d = us && us.window_7d ? Number(us.window_7d.cost_usd || 0) : 0;
    var costLife = us && us.lifetime ? Number(us.lifetime.cost_usd || 0) : 0;
    var tok7d = us && us.window_7d ? Number(us.window_7d.total_tokens || 0) : 0;
    var show5h = hasFiveHourQuota(f);

    var infLabel = maxConc > 0 ? (inf + '/' + maxConc) : String(inf);
    var infTone = inf > 0 ? (maxConc > 0 && inf >= maxConc ? 'warn' : 'ok') : 'muted';
    var spendTip = '当前5H: ' + req5h + '次 / ' + formatTokensShort(tok5h) + ' / ' + formatUSD(cost5h) + ' · 今日: ' + todayReqs + '次 · 7天: ' + formatTokensShort(tok7d) + ' / ' + formatUSD(cost7d) + ' · 累计: ' + formatUSD(costLife);

    if (compact) {
      return '<div class="cpa-afl-mono" style="display:flex;align-items:center;gap:6px;font-size:11.5px;white-space:nowrap;">' +
        '<span class="cpa-afl-chip ' + infTone + '" title="实时并发 / RPM: ' + rpm + '">并发 ' + infLabel + '</span>' +
        (show5h ? '<span title="' + escapeHtml(spendTip) + '">5h <strong>' + formatUSD(cost5h) + '</strong></span>' : '') +
        '<span title="' + escapeHtml(spendTip) + '">7d <strong>' + formatUSD(cost7d) + '</strong></span>' +
        '</div>';
    }

    return '<div class="cpa-afl-load-cell cpa-afl-mono">' +
      '<div style="display:flex;align-items:center;gap:4px;font-size:11px;">' +
        '<span class="cpa-afl-chip ' + infTone + '" title="实时进行中请求数">并发 ' + infLabel + '</span>' +
        (rpm > 0 || maxRpm > 0 ? '<span class="cpa-afl-chip" title="近 1 分钟请求数">' + rpm + (maxRpm > 0 ? '/' + maxRpm : '') + ' rpm</span>' : '') +
        (show5h ? '<span class="cpa-afl-chip info" title="' + escapeHtml(spendTip) + '">5h ' + formatUSD(cost5h) + '</span>' : '') +
      '</div>' +
      '<div style="font-size:11.5px;color:var(--text-secondary,#4d4c52);display:flex;align-items:center;gap:5px;white-space:nowrap;" title="' + escapeHtml(spendTip) + '">' +
        '<span>今 ' + todayReqs + '次</span>' +
        '<span style="opacity:.45;">·</span>' +
        '<span>7d <strong style="color:var(--text-primary,#16161a);">' + formatUSD(cost7d) + '</strong></span>' +
        (costLife > cost7d ? '<span style="opacity:.7;">/ ' + formatUSD(costLife) + '</span>' : '') +
      '</div>' +
    '</div>';
  }

  function renderHealthCell(f) {
    var ok = typeof f.success === 'number' ? f.success : 0;
    var fail = typeof f.failed === 'number' ? f.failed : 0;
    var recent = Array.isArray(f.recent_requests) ? f.recent_requests : [];
    var slots = recent.slice(-16);
    var pad = Math.max(0, 16 - slots.length);
    var bars = '';
    for (var p = 0; p < pad; p++) {
      bars += '<span class="cpa-afl-bar" style="height:4px;background:var(--border-primary,#cdc8bc);opacity:.55;"></span>';
    }
    for (var i = 0; i < slots.length; i++) {
      var b = slots[i] || {};
      var bs = Number(b.success || 0);
      var bf = Number(b.failed || 0);
      var tot = bs + bf;
      if (tot <= 0) {
        bars += '<span class="cpa-afl-bar" style="height:4px;background:var(--border-primary,#cdc8bc);opacity:.55;" title="' + escapeHtml(b.time || '') + ' 无请求"></span>';
      } else {
        var rate = Math.round((bs / tot) * 100);
        var h = Math.max(5, Math.round((rate / 100) * 15));
        var col = rate >= 90 ? 'var(--success-color,#1b7d52)' : (rate >= 60 ? 'var(--quota-medium-color,#e0aa14)' : 'var(--error-color,#c43a2c)');
        bars += '<span class="cpa-afl-bar" style="height:' + h + 'px;background:' + col + ';" title="' + escapeHtml(b.time || '') + ' 成功 ' + bs + ' / 失败 ' + bf + ' (' + rate + '%)"></span>';
      }
    }

    var ec = (f.error_counts && typeof f.error_counts === 'object') ? f.error_counts : (f.usage_summary && f.usage_summary.error_counts ? f.usage_summary.error_counts : null);
    var errPills = '';
    if (ec) {
      var parts = [];
      if (ec.status_429 > 0) parts.push('<span class="cpa-afl-chip warn cpa-afl-mono">429:' + ec.status_429 + '</span>');
      if (ec.status_401 > 0) parts.push('<span class="cpa-afl-chip err cpa-afl-mono">401:' + ec.status_401 + '</span>');
      if (ec.status_403 > 0) parts.push('<span class="cpa-afl-chip err cpa-afl-mono">403:' + ec.status_403 + '</span>');
      if (ec.status_5xx > 0) parts.push('<span class="cpa-afl-chip err cpa-afl-mono">5xx:' + ec.status_5xx + '</span>');
      if (parts.length > 0) errPills = '<div style="display:flex;gap:3px;margin-top:3px;flex-wrap:wrap;">' + parts.join('') + '</div>';
    }

    return '<div><div class="cpa-afl-health">' +
      '<div class="cpa-afl-bars">' + bars + '</div>' +
      '<span class="cpa-afl-mono" style="font-size:12px;white-space:nowrap;">' +
        '<span style="color:' + (ok > 0 ? 'var(--success-color,#1b7d52)' : 'var(--text-tertiary,#6a6970)') + ';">' + ok + '</span>' +
        '<span style="color:var(--text-tertiary,#6a6970);"> / </span>' +
        '<span style="color:' + (fail > 0 ? 'var(--error-color,#c43a2c)' : 'var(--text-tertiary,#6a6970)') + ';">' + fail + '</span>' +
      '</span></div>' + errPills + '</div>';
  }

  function renderExpandedWindowBar(win) {
    if (!win) return '';
    var resetStr = win.overdue
      ? '<span class="cpa-afl-chip warn">已过重置 · 待刷新</span>'
      : (win.resetSec > 0 ? ('重置 ' + formatDurationShort(win.resetSec)) : '');
    var paceStr = '';
    if (win.pace !== null && isFinite(win.pace)) {
      var paceTone = win.pace > 1.3 ? 'err' : (win.pace > 0.9 ? 'warn' : 'ok');
      paceStr = '<span class="cpa-afl-chip ' + paceTone + ' cpa-afl-mono" title="消耗速率 = 已用% ÷ 时间进度%">速率 ' + win.pace.toFixed(2) + '×</span>';
    }
    var tickHtml = (win.timePct !== null && win.timePct >= 0 && win.timePct <= 100)
      ? '<div class="cpa-afl-time-tick" style="left:' + (100 - win.timePct) + '%;" title="时间剩余刻度 (' + (100 - win.timePct) + '%)"></div>'
      : '';
    return '<div>' +
      '<div style="display:flex;justify-content:space-between;align-items:center;gap:6px;margin-bottom:4px;font-size:11.5px;">' +
        '<span><strong>' + escapeHtml(win.label) + ' 窗口</strong> ' + (resetStr ? '<span style="color:var(--text-tertiary,#6a6970);">' + resetStr + '</span>' : '') + '</span>' +
        '<span style="display:inline-flex;align-items:center;gap:5px;">' + paceStr + '<strong class="cpa-afl-mono">' + win.remainingPct + '%</strong></span>' +
      '</div>' +
      '<div class="cpa-afl-quota-track" style="height:6px;">' +
        '<div class="cpa-afl-quota-fill" style="width:' + win.remainingPct + '%;background:' + quotaBarColor(win.remainingPct) + ';"></div>' +
        tickHtml +
      '</div></div>';
  }

  function renderExpandedDetail(f, colSpan) {
    var key = fileKey(f);
    var det = state.detailCache[f.name];
    var proxyVal = f.proxy_label || (det && det.data && det.data.proxy_url ? det.data.proxy_url : (det && det.loading ? '读取中...' : '继承全局代理'));
    var prefixVal = f.prefix || (det && det.data && det.data.prefix ? det.data.prefix : (det && det.loading ? '读取中...' : '—'));
    var cds = getActiveCooldowns(f);
    var q = extractQuotaSummary(f);
    var subExp = getSubscriptionExpiryInfo(f);
    var prov = normalizeProvider(f.type || f.provider);

    var bannerHtml = '';
    if (f.status_message || needsSignIn(f) || (f.refresh_error && f.refresh_error.message)) {
      var msg = f.status_message || (f.refresh_error && f.refresh_error.message) || f.recovery_hint || '凭据需要重新登录';
      bannerHtml = '<div class="cpa-afl-exp-banner">' +
        '<span class="cpa-afl-mono" style="word-break:break-all;">' + escapeHtml(msg) + '</span>' +
        '<div style="display:flex;gap:6px;">' +
          (f.tos_appeal_url ? '<a href="' + escapeHtml(f.tos_appeal_url) + '" target="_blank" rel="noopener" class="cpa-afl-btn">' + escapeHtml(f.tos_appeal_url_text || '申诉链接') + '</a>' : '') +
          (needsSignIn(f) ? '<button type="button" class="cpa-afl-btn primary" data-afl-act="relogin" data-key="' + escapeHtml(key) + '">重新登录恢复</button>' : '') +
        '</div></div>';
    }

    // Card 1: Routing, Scheduling & Auth metadata
    var orgStr = '—';
    if (f.id_token && (f.id_token.organization_title || f.id_token.workspace_kind)) {
      orgStr = (f.id_token.organization_title || f.id_token.workspace_kind) + (f.id_token.organization_role ? ' (' + f.id_token.organization_role + ')' : '');
    }
    var ahStr = '全天候';
    if (f.active_hours && f.active_hours.start && f.active_hours.end) {
      ahStr = f.active_hours.start + '–' + f.active_hours.end + ' ' + (f.active_hours.timezone || 'UTC') + (f.active_hours_active === false ? ' · 休息中' : ' · 活跃');
    }
    var limitsStr = (f.max_concurrency ? ('并发≤' + f.max_concurrency) : '并发不限') + ' / ' + (f.max_rpm ? ('RPM≤' + f.max_rpm) : 'RPM不限');
    var verifyStr = (f.inference_verified ? '推理已验' : '未验活') + (f.renewal_verified ? ' · 续期已验' : '') + (f.renewal_state ? ' (' + f.renewal_state + ')' : '');

    // Card 2: Quota, Credits & Reset Vouchers
    var quotaDetailHtml = '';
    if (q && (q.primary || q.secondary)) {
      quotaDetailHtml = '<div style="display:flex;flex-direction:column;gap:8px;">' +
        renderExpandedWindowBar(q.primary) +
        renderExpandedWindowBar(q.secondary) +
        '</div>';
    } else {
      quotaDetailHtml = '<div style="color:var(--text-tertiary,#6a6970);">暂无已观测配额数据。</div>';
    }
    var creditsBlock = '';
    if (q && (q.credits || q.resetCredits)) {
      var rc = q.resetCredits;
      var rcCount = rc ? Number(rc.available_count || 0) : 0;
      var rcList = '';
      if (rc && Array.isArray(rc.credits) && rc.credits.length > 0) {
        rcList = '<div style="display:flex;flex-wrap:wrap;gap:4px;margin-top:4px;">' +
          rc.credits.map(function (item, i) {
            var ms = parseTimestampMs(item && item.expires_at);
            var rem = ms > Date.now() ? formatDurationShort(Math.round((ms - Date.now()) / 1000)) : '已过期';
            return '<span class="cpa-afl-chip warn cpa-afl-mono">券#' + (i + 1) + ' 剩 ' + rem + '</span>';
          }).join('') + '</div>';
      }
      var rcBusy = state.resetCreditBusy[key] === true;
      creditsBlock = '<div style="border-top:1px solid var(--border-color,#e0dcd2);padding-top:6px;display:flex;flex-direction:column;gap:5px;">' +
        '<div style="display:flex;align-items:center;justify-content:space-between;gap:6px;flex-wrap:wrap;">' +
          '<div style="display:flex;align-items:center;gap:5px;flex-wrap:wrap;">' + formatCreditsBadge(q.credits) + formatResetCreditsBadge(rc, key, false) + '</div>' +
          (prov === 'codex' && rcCount > 0 ? '<button type="button" class="cpa-afl-mini-btn" ' + (rcBusy ? 'disabled' : '') + ' data-afl-act="consume-reset" data-key="' + escapeHtml(key) + '">' + (rcBusy ? '使用中...' : '使用重置券') + '</button>' : '') +
        '</div>' + rcList +
      '</div>';
    }

    // Card 3: Cost Ledger, Per-5H-Window Breakdown, Cache Hit & Cooldowns
    var us = f.usage_summary && typeof f.usage_summary === 'object' ? f.usage_summary : null;
    var usageTableHtml = '<div style="color:var(--text-tertiary,#6a6970);">暂无用量台账记录。</div>';
    if (us) {
      var label5h = us.five_hour_anchored ? '当前 5H (对齐)' : '当前 5H';
      var rows = [
        ['今日', us.today],
        [label5h, us.window_5h],
        ['近 7D', us.window_7d],
        ['累计', us.lifetime]
      ];
      usageTableHtml = '<table class="cpa-afl-usage-tbl cpa-afl-mono">' +
        '<thead><tr><th>窗口</th><th>请求</th><th>Tokens</th><th>预估花费</th></tr></thead><tbody>' +
        rows.map(function (r) {
          var w = r[1] || {};
          return '<tr title="' + escapeHtml(chargeParts(w)) + '"><td>' + r[0] + '</td><td>' + Number(w.requests || 0) + '</td><td>' + formatTokensShort(w.total_tokens || 0) + '</td><td><strong>' + formatUSD(w.cost_usd || 0) + '</strong>' +
            (w.unpriced_requests ? '<div>未计价 ' + Number(w.unpriced_requests) + ' 次</div>' : '') + '</td></tr>';
        }).join('') +
        '</tbody></table>';
      usageTableHtml += '<div style="font-size:11px">今日：' + chargeParts(us.today || {}) + '</div>' +
        '<button type="button" class="cpa-afl-mini-btn" data-afl-act="charges" data-key="' + escapeHtml(key) + '">查看近期费用明细</button>';
      if (typeof us.cache_hit_rate === 'number') {
        usageTableHtml += '<div style="font-size:11.5px;color:var(--text-secondary,#4d4c52);">今日缓存命中率：<strong class="cpa-afl-mono">' + us.cache_hit_rate.toFixed(1) + '%</strong></div>';
      }
      if (Array.isArray(us.five_hour_windows) && us.five_hour_windows.length > 0) {
        var max5hCost = 0.0001;
        for (var fi = 0; fi < us.five_hour_windows.length; fi++) {
          var fc = Number(us.five_hour_windows[fi].cost_usd || 0);
          if (fc > max5hCost) max5hCost = fc;
        }
        usageTableHtml += '<div style="border-top:1px solid var(--border-color,#e0dcd2);padding-top:6px;">' +
          '<div style="font-size:11px;font-weight:650;color:var(--text-tertiary,#6a6970);margin-bottom:4px;">每个 5H 窗口花费' + (us.five_hour_anchored ? '（按限额重置时间对齐）' : '（按 5H 分段）') + '</div>' +
          '<div class="cpa-afl-5h-list cpa-afl-mono">' +
            us.five_hour_windows.map(function (win) {
              var cost = Number(win.cost_usd || 0);
              var pct = cost > 0 ? Math.max(6, Math.round((cost / max5hCost) * 100)) : 0;
              var rng = formatFiveHourRange(win.start_at, win.end_at);
              return '<div class="cpa-afl-5h-row" title="' + escapeHtml(rng + ' · 请求 ' + Number(win.requests || 0) + ' · Tokens ' + formatTokensShort(win.total_tokens || 0)) + '">' +
                '<span style="white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">' + escapeHtml(rng) + (win.current ? ' <span style="color:var(--primary-color,#0e3f66);font-weight:700;">今</span>' : '') + '</span>' +
                '<div class="cpa-afl-5h-bar-bg"><div class="cpa-afl-5h-bar-fill" style="width:' + pct + '%;"></div></div>' +
                '<span style="white-space:nowrap;">' + Number(win.requests || 0) + '次 · <strong>' + formatUSD(cost) + '</strong></span>' +
              '</div>';
            }).join('') +
          '</div></div>';
      }
    }

    var cooldownListHtml = cds.length > 0
      ? cds.map(function (c) {
          return '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;padding:4px 8px;border-radius:6px;background:var(--bg-secondary,#efece5);font-size:11.5px;">' +
            '<span class="cpa-afl-mono" style="font-weight:600;">' + escapeHtml(c.modelKey || c.scope) + '</span>' +
            '<span style="color:var(--text-tertiary,#6a6970);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">' + escapeHtml(c.reason) + (c.httpStatus ? ' (' + c.httpStatus + ')' : '') + '</span>' +
            '<span class="cpa-afl-mono" style="color:var(--warning-text,#8a4005);font-weight:600;white-space:nowrap;">剩余 ' + formatDurationShort(c.remainingSeconds) + '</span>' +
            '</div>';
        }).join('')
      : '<div style="color:var(--text-tertiary,#6a6970);">当前无冷却记录。</div>';

    return '<tr class="cpa-afl-exp-row"><td colspan="' + colSpan + '">' +
      bannerHtml +
      '<div class="cpa-afl-exp-grid">' +
        '<div class="cpa-afl-exp-card">' +
          '<div class="cpa-afl-exp-title"><span>文件、路由与调度</span>' +
            (!isRuntimeOnly(f) ? '<button type="button" class="cpa-afl-mini-btn" data-afl-act="edit" data-key="' + escapeHtml(key) + '">编辑属性</button>' : '') +
          '</div>' +
          '<div class="cpa-afl-kv">' +
            '<span class="cpa-afl-kv-k">文件名</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(f.name || '—') + ' (' + formatSize(f.size) + ')</span>' +
            '<span class="cpa-afl-kv-k">工作区/组织</span><span class="cpa-afl-kv-v">' + escapeHtml(orgStr) + '</span>' +
            '<span class="cpa-afl-kv-k">代理配置</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(proxyVal) + '</span>' +
            '<span class="cpa-afl-kv-k">模型前缀</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(prefixVal) + '</span>' +
            '<span class="cpa-afl-kv-k">限流阈值</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(limitsStr) + '</span>' +
            '<span class="cpa-afl-kv-k">活跃时段</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(ahStr) + '</span>' +
            '<span class="cpa-afl-kv-k">订阅到期</span><span class="cpa-afl-kv-v cpa-afl-mono">' + (subExp ? (escapeHtml(subExp.dateStr) + ' (' + escapeHtml(subExp.label) + ', ' + escapeHtml(subExp.source) + ')') : '—') + '</span>' +
            '<span class="cpa-afl-kv-k">验活与续期</span><span class="cpa-afl-kv-v">' + escapeHtml(verifyStr) + '</span>' +
            (f.access_token_expires_at ? '<span class="cpa-afl-kv-k">Token 到期</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(formatFullTime(f.access_token_expires_at)) + '</span>' : '') +
            (f.next_refresh_after ? '<span class="cpa-afl-kv-k">下次刷新</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(formatFullTime(f.next_refresh_after)) + '</span>' : '') +
            (f.websockets !== undefined ? '<span class="cpa-afl-kv-k">WebSockets</span><span class="cpa-afl-kv-v">' + (f.websockets ? '开启' : '关闭') + (typeof f.request_retry === 'number' ? ' · 重试 ' + f.request_retry : '') + '</span>' : '') +
            (f.siwc_status && f.siwc_status !== 'off' ? '<span class="cpa-afl-kv-k">SIWC</span><span class="cpa-afl-kv-v">' + escapeHtml(f.siwc_status) + (f.use_siwc ? ' (已启用 · 测活仅走 SIWC)' : '') + (f.siwc_expires_at ? ' · 到期 ' + escapeHtml(formatFullTime(f.siwc_expires_at)) : '') + '</span>' : '') +
            '<span class="cpa-afl-kv-k">完整备注</span><span class="cpa-afl-kv-v">' + escapeHtml(f.note || '—') + '</span>' +
          '</div>' +
        '</div>' +
        '<div class="cpa-afl-exp-card">' +
          '<div class="cpa-afl-exp-title"><span>配额、积分与重置券' + (q && q.plan ? ' (' + escapeHtml(q.plan) + ')' : '') + '</span>' +
            '<div style="display:flex;gap:4px;">' +
              (!isRuntimeOnly(f) && !f.disabled ? '<button type="button" class="cpa-afl-mini-btn" data-afl-act="verify" data-key="' + escapeHtml(key) + '">' + (prov === 'codex' && f.use_siwc ? '测活(SIWC)' : '测活') + '</button>' : '') +
              (supportsLiveQuotaProbe(f) ? '<button type="button" class="cpa-afl-mini-btn" data-afl-act="probe-quota" data-key="' + escapeHtml(key) + '">刷新配额</button>' : '') +
            '</div>' +
          '</div>' +
          quotaDetailHtml +
          creditsBlock +
          (q && q.fetchedAt ? '<div style="font-size:11px;color:var(--text-tertiary,#6a6970);">观测时间：' + escapeHtml(formatFullTime(q.fetchedAt)) + '</div>' : '') +
        '</div>' +
        '<div class="cpa-afl-exp-card">' +
          '<div class="cpa-afl-exp-title"><span>花费台账与冷却 (' + cds.length + ')</span>' +
            (cds.length > 0 && f.auth_index ? '<button type="button" class="cpa-afl-mini-btn" data-afl-act="reset-cd" data-key="' + escapeHtml(key) + '">重置冷却</button>' : '') +
          '</div>' +
          usageTableHtml +
          '<div style="border-top:1px solid var(--border-color,#e0dcd2);padding-top:6px;display:flex;flex-direction:column;gap:4px;">' +
            cooldownListHtml +
          '</div>' +
        '</div>' +
      '</div>' +
      '</td></tr>';
  }

  function renderDataRow(f, cols, compact, colSpan) {
    var key = fileKey(f);
    var virtual = isRuntimeOnly(f);
    var isSel = !virtual && state.selected[f.name] === true;
    var isExp = state.expanded[key] === true;
    var id = getPrimaryIdentity(f);
    var prov = normalizeProvider(f.type || f.provider);
    var note = typeof f.note === 'string' ? f.note.trim() : '';
    var cds = getActiveCooldowns(f);
    var subExp = getSubscriptionExpiryInfo(f);
    var orgTitle = f.id_token && f.id_token.organization_title && String(f.id_token.organization_title).toLowerCase() !== 'personal' ? String(f.id_token.organization_title) : '';
    var accent = isSel
      ? 'cpa-afl-accent-sel'
      : (needsSignIn(f) ? 'cpa-afl-accent-err' : ((cds.length > 0 || (f.unavailable && !f.disabled)) ? 'cpa-afl-accent-warn' : ''));

    var rowCls = 'cpa-afl-row' + (isSel ? ' is-selected' : '') + (f.disabled ? ' is-disabled' : '') + (accent ? ' ' + accent : '');
    var hasSched = (typeof f.priority === 'number' && f.priority !== 0) || (typeof f.weight === 'number' && f.weight !== 1);
    var pVal = typeof f.priority === 'number' ? f.priority : 0;
    var wVal = typeof f.weight === 'number' ? f.weight : 1;
    var tsRaw = f.modtime || f.updated_at || '';

    var html = '<tr class="' + rowCls + '" data-row-key="' + escapeHtml(key) + '">';

    // 1. Select + Expand
    html += '<td class="no-dim" style="white-space:nowrap;width:58px;">' +
      '<div class="cpa-afl-sel-cell">' +
        (virtual
          ? '<span style="width:15px;text-align:center;color:var(--text-tertiary,#6a6970);" title="虚拟凭据不可勾选">—</span>'
          : '<input type="checkbox" class="cpa-afl-chk" data-afl-sel="' + escapeHtml(f.name) + '" ' + (isSel ? 'checked' : '') + ' aria-label="选择 ' + escapeHtml(f.name) + '">') +
        '<button type="button" class="cpa-afl-exp-btn" data-afl-exp="' + escapeHtml(key) + '" title="' + (isExp ? '收起详情' : '展开详情') + '">' +
          '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" style="transform:rotate(' + (isExp ? 90 : 0) + 'deg);transition:transform .14s ease;"><polyline points="9 18 15 12 9 6"/></svg>' +
        '</button>' +
      '</div></td>';

    // 2. Account / File + subscription expiry + org/proxy/prefix/note
    var subExpBadge = subExp
      ? '<span class="cpa-afl-chip ' + subExp.tone + ' clickable cpa-afl-mono" data-afl-act="edit" data-key="' + escapeHtml(key) + '" title="订阅到期: ' + escapeHtml(subExp.dateStr) + ' (' + escapeHtml(subExp.source) + ') · 点击修改">' + escapeHtml(subExp.label) + '</span>'
      : '';

    var sublineParts = [];
    if (id.secondary) sublineParts.push('<span class="cpa-afl-filename cpa-afl-mono" title="' + escapeHtml(f.name) + '">' + escapeHtml(id.secondary) + '</span>');
    if (orgTitle) sublineParts.push('<span class="cpa-afl-chip info" title="工作区/组织">' + escapeHtml(orgTitle) + '</span>');
    if (f.proxy_label) sublineParts.push('<span class="cpa-afl-chip cpa-afl-mono" title="独立代理">' + escapeHtml(f.proxy_label) + '</span>');
    if (f.prefix) sublineParts.push('<span class="cpa-afl-chip cpa-afl-mono" title="模型前缀">' + escapeHtml(f.prefix) + '</span>');
    if (f.inference_verified) sublineParts.push('<span class="cpa-afl-chip ok" title="已完成推理验活">已验活</span>');
    if (note) sublineParts.push('<span class="cpa-afl-note-inline" title="' + escapeHtml(note) + '">' + escapeHtml(note) + '</span>');

    html += '<td class="cpa-afl-id-cell">' +
      '<div class="cpa-afl-id-top">' +
        '<span class="cpa-afl-badge" style="' + providerStyle(prov) + '">' + escapeHtml(providerDisplay(prov)) + '</span>' +
        '<span class="cpa-afl-account' + (id.mono ? ' cpa-afl-mono' : '') + '" title="' + escapeHtml(id.primary) + '">' + escapeHtml(id.primary) + '</span>' +
        subExpBadge +
        (virtual ? '<span class="cpa-afl-plan-chip">虚拟</span>' : '') +
        (compact && note ? '<span class="cpa-afl-note-inline" style="max-width:110px;" title="' + escapeHtml(note) + '">· ' + escapeHtml(note) + '</span>' : '') +
      '</div>' +
      (!compact && sublineParts.length > 0 ? '<div class="cpa-afl-subline">' + sublineParts.join('') + '</div>' : '') +
      '</td>';

    // 3. Status
    html += '<td style="white-space:nowrap;">' + renderStatusCell(f, compact) + '</td>';

    // 4. Quota / Credits / Reset Credits
    if (cols.quota) {
      html += '<td style="white-space:nowrap;">' + renderQuotaCell(f, compact) + '</td>';
    }

    // 5. Load & Spend
    if (cols.load) {
      html += '<td style="white-space:nowrap;">' + renderLoadSpendCell(f, compact) + '</td>';
    }

    // 6. Health
    if (cols.health) {
      html += '<td style="white-space:nowrap;">' + renderHealthCell(f) + '</td>';
    }

    // 7. Schedule
    if (cols.schedule) {
      var capTags = [];
      if (f.max_concurrency > 0) capTags.push('C≤' + f.max_concurrency);
      if (f.max_rpm > 0) capTags.push('R≤' + f.max_rpm);
      if (f.active_hours && f.active_hours.start) capTags.push('时段');
      html += '<td class="right cpa-afl-mono" style="white-space:nowrap;">' +
        '<div>' + (hasSched
          ? '<span class="cpa-afl-sched-chip">P' + pVal + ' · W' + wVal + '</span>'
          : '<span style="color:var(--text-tertiary,#6a6970);">P' + pVal + ' · W' + wVal + '</span>') + '</div>' +
        (!compact && capTags.length > 0 ? '<div style="margin-top:3px;font-size:10.5px;color:var(--text-tertiary,#6a6970);">' + escapeHtml(capTags.join(' · ')) + '</div>' : '') +
        '</td>';
    }

    // 8. Updated
    if (cols.updated) {
      html += '<td class="right cpa-afl-mono" style="white-space:nowrap;color:var(--text-tertiary,#6a6970);" title="' + escapeHtml(formatFullTime(tsRaw) + ' · ' + formatSize(f.size)) + '">' +
        escapeHtml(formatRelativeTime(tsRaw)) + '</td>';
    }

    // 9. Sticky Actions (keep enable switch visible; collapse all other actions into overflow menu)
    var stBusy = state.statusBusy[key] === true;
    var rowBusy = state.refreshBusy[key] === true || state.verifyBusy[key] === true || state.resetCreditBusy[key] === true;
    html += '<td class="right sticky-right no-dim" style="white-space:nowrap;">' +
      '<div class="cpa-afl-actions">' +
        (!virtual
          ? '<button type="button" role="switch" aria-checked="' + (!f.disabled ? 'true' : 'false') + '" class="cpa-afl-switch" ' + (stBusy ? 'disabled' : '') + ' data-afl-act="toggle" data-key="' + escapeHtml(key) + '" title="' + (f.disabled ? '点击启用' : '点击禁用') + '"><span class="cpa-afl-switch-thumb"></span></button>'
          : '') +
        '<button type="button" class="cpa-afl-icon-btn" data-afl-act="more" data-key="' + escapeHtml(key) + '" title="更多操作（测活 / 重登 / 配额 / 模型 / 编辑 / 刷新 / 删除）"><span class="' + (rowBusy ? 'cpa-afl-spin' : '') + '" style="display:inline-flex;">' + (rowBusy ? ICON_REFRESH : ICON_MORE) + '</span></button>' +
      '</div></td>';

    html += '</tr>';

    if (isExp) {
      html += renderExpandedDetail(f, colSpan);
    }
    return html;
  }

  function sortIndicator(key) {
    if (state.sortKey !== key) return '';
    return state.sortDir === 'desc' ? ' ↓' : ' ↑';
  }

  function renderListRoot() {
    var workbench = getWorkbench();
    if (!workbench) return;

    var root = workbench.querySelector('.cpa-afl-root');
    if (state.viewMode !== 'list') {
      workbench.classList.remove('cpa-afl-mode-list');
      if (root) root.style.display = 'none';
      return;
    }

    workbench.classList.add('cpa-afl-mode-list');
    if (!root) {
      root = document.createElement('div');
      root.className = 'cpa-afl-root';
      var toolbar = workbench.querySelector('[class*="AuthFilesToolbar-module__toolbar___"]');
      if (toolbar && toolbar.nextSibling) {
        workbench.insertBefore(root, toolbar.nextSibling);
      } else {
        workbench.appendChild(root);
      }
      bindListRootEvents(root);
    }
    root.style.display = 'flex';

    if (!state.loaded && !state.loading && state.authValue) {
      fetchCredentials(false);
    }

    var baseFiles = getBaseFilteredFiles();
    var filtered = getFilteredAndSorted();
    var totalPages = Math.max(1, Math.ceil(filtered.length / state.pageSize));
    if (state.page > totalPages) state.page = totalPages;
    var start = (state.page - 1) * state.pageSize;
    var pageItems = state.grouped ? filtered : filtered.slice(start, start + state.pageSize);
    var compact = state.density === 'compact';
    var cols = state.columns;

    var colSpan = 4; // select+expand, account, status, actions
    if (cols.quota) colSpan++;
    if (cols.load) colSpan++;
    if (cols.health) colSpan++;
    if (cols.schedule) colSpan++;
    if (cols.updated) colSpan++;

    var selectableOnPage = [];
    var selectedOnPage = 0;
    for (var i = 0; i < pageItems.length; i++) {
      if (!isRuntimeOnly(pageItems[i])) {
        selectableOnPage.push(pageItems[i]);
        if (state.selected[pageItems[i].name]) selectedOnPage++;
      }
    }
    var allPageChecked = selectableOnPage.length > 0 && selectedOnPage === selectableOnPage.length;
    var somePageChecked = selectedOnPage > 0 && selectedOnPage < selectableOnPage.length;

    var pulseHtml = renderFleetPulse(baseFiles);

    var sortOptions = [
      ['default', '默认排序'],
      ['problem', '按异常优先'],
      ['quota', '按配额余量'],
      ['expiry', '按订阅到期'],
      ['reset', '按重置券数'],
      ['inflight', '按当前并发'],
      ['today', '按今日请求'],
      ['spend5h', '按 5H 花费'],
      ['spend', '按 7D 花费'],
      ['total', '按累计花费'],
      ['priority', '按优先级/权重'],
      ['updated', '按更新时间'],
      ['az', '按名称 A-Z']
    ];

    var subbarHtml = '<div class="cpa-afl-subbar">' +
      '<div class="cpa-afl-subbar-group">' +
        '<span class="cpa-afl-mono">共 <strong>' + filtered.length + '</strong> 个账号' + (filtered.length !== state.files.length ? '（总计 ' + state.files.length + '）' : '') + '</span>' +
        '<button type="button" class="cpa-afl-mini-btn" data-afl-batch="select-problem" title="勾选当前列表中的异常/冷却/需重登账号">选异常/冷却</button>' +
        '<select class="cpa-afl-select" data-afl-sort-select="1" aria-label="排序方式">' +
          sortOptions.map(function (o) {
            return '<option value="' + o[0] + '" ' + (state.sortKey === o[0] ? 'selected' : '') + '>' + o[1] + '</option>';
          }).join('') +
        '</select>' +
      '</div>' +
      '<div class="cpa-afl-subbar-group">' +
        '<button type="button" class="cpa-afl-col-btn" data-afl-group-toggle="1" style="' + (state.grouped ? 'border-color:var(--primary-color,#0e3f66);color:var(--primary-color,#0e3f66);' : '') + '">' + (state.grouped ? '✓ 按状态分组' : '按状态分组') + '</button>' +
        '<div class="cpa-afl-pill-group" role="group" aria-label="行密度">' +
          '<button type="button" class="cpa-afl-pill ' + (state.density === 'standard' ? 'active' : '') + '" data-afl-density="standard">标准行</button>' +
          '<button type="button" class="cpa-afl-pill ' + (state.density === 'compact' ? 'active' : '') + '" data-afl-density="compact">超紧凑</button>' +
        '</div>' +
        '<div class="cpa-afl-col-wrap">' +
          '<button type="button" class="cpa-afl-col-btn" data-afl-col-menu="toggle">' + ICON_COLS + '<span>列设置</span></button>' +
          (state.colMenuOpen ? '<div class="cpa-afl-col-pop">' +
            '<label class="cpa-afl-col-item"><span>配额 / 积分 / 重置券</span><input type="checkbox" class="cpa-afl-chk" data-afl-col="quota" ' + (cols.quota ? 'checked' : '') + '></label>' +
            '<label class="cpa-afl-col-item"><span>实时负载 / 花费</span><input type="checkbox" class="cpa-afl-chk" data-afl-col="load" ' + (cols.load ? 'checked' : '') + '></label>' +
            '<label class="cpa-afl-col-item"><span>近期健康度 / 错误码</span><input type="checkbox" class="cpa-afl-chk" data-afl-col="health" ' + (cols.health ? 'checked' : '') + '></label>' +
            '<label class="cpa-afl-col-item"><span>调度 / 限流阈值</span><input type="checkbox" class="cpa-afl-chk" data-afl-col="schedule" ' + (cols.schedule ? 'checked' : '') + '></label>' +
            '<label class="cpa-afl-col-item"><span>更新时间</span><input type="checkbox" class="cpa-afl-chk" data-afl-col="updated" ' + (cols.updated ? 'checked' : '') + '></label>' +
            '</div>' : '') +
        '</div>' +
      '</div></div>';

    var bodyHtml = '';
    if (state.loading && !state.loaded) {
      bodyHtml = '<div class="cpa-afl-empty">正在加载认证文件列表...</div>';
    } else if (state.error && state.files.length === 0) {
      bodyHtml = '<div class="cpa-afl-empty" style="color:var(--error-color,#c43a2c);">' + escapeHtml(state.error) + '</div>';
    } else if (pageItems.length === 0) {
      bodyHtml = '<div class="cpa-afl-empty">没有符合当前筛选条件的认证文件</div>';
    } else {
      var rowsHtml = '';
      if (state.grouped) {
        var buckets = {};
        ZONE_META.forEach(function (z) { buckets[z.key] = []; });
        for (var g = 0; g < pageItems.length; g++) {
          var zKey = getAccountZone(pageItems[g]);
          if (!buckets[zKey]) buckets[zKey] = [];
          buckets[zKey].push(pageItems[g]);
        }
        ZONE_META.forEach(function (zm) {
          var items = buckets[zm.key] || [];
          if (!items.length) return;
          var collapsed = state.collapsedGroups[zm.key] === true;
          var grpSpend = 0;
          var grpInf = 0;
          items.forEach(function (it) {
            grpInf += Number(it.in_flight || 0);
            if (it.usage_summary && it.usage_summary.window_7d) grpSpend += Number(it.usage_summary.window_7d.cost_usd || 0);
          });
          rowsHtml += '<tr class="cpa-afl-grp-row" data-afl-grp="' + zm.key + '"><td colspan="' + colSpan + '">' +
            '<div style="display:flex;align-items:center;justify-content:space-between;gap:10px;">' +
              '<span style="display:inline-flex;align-items:center;gap:6px;">' +
                '<span>' + (collapsed ? '▸' : '▾') + '</span>' +
                '<span class="cpa-afl-dot" style="background:' + zm.color + ';"></span>' +
                '<span>' + zm.label + ' (' + items.length + ')</span>' +
              '</span>' +
              '<span class="cpa-afl-mono" style="font-size:11.5px;color:var(--text-secondary,#4d4c52);">并发 ' + grpInf + ' · 7D ' + formatUSD(grpSpend) + '</span>' +
            '</div></td></tr>';
          if (!collapsed) {
            for (var gi = 0; gi < items.length; gi++) {
              rowsHtml += renderDataRow(items[gi], cols, compact, colSpan);
            }
          }
        });
      } else {
        for (var r = 0; r < pageItems.length; r++) {
          rowsHtml += renderDataRow(pageItems[r], cols, compact, colSpan);
        }
      }

      bodyHtml = '<div class="cpa-afl-table-wrap"><table class="cpa-afl-table' + (compact ? ' is-compact' : '') + '">' +
        '<thead><tr>' +
          '<th style="width:58px;"><input type="checkbox" class="cpa-afl-chk" data-afl-sel-all="1" ' + (allPageChecked ? 'checked' : '') + ' aria-label="全选本页"></th>' +
          '<th class="sortable" data-afl-sort="az">账号 / 文件' + sortIndicator('az') + '</th>' +
          '<th class="sortable" data-afl-sort="problem">状态' + sortIndicator('problem') + '</th>' +
          (cols.quota ? '<th class="sortable" data-afl-sort="quota">配额 / 积分' + sortIndicator('quota') + '</th>' : '') +
          (cols.load ? '<th class="sortable" data-afl-sort="spend">负载 / 花费' + sortIndicator('spend') + '</th>' : '') +
          (cols.health ? '<th>近期健康度</th>' : '') +
          (cols.schedule ? '<th class="right sortable" data-afl-sort="priority">调度' + sortIndicator('priority') + '</th>' : '') +
          (cols.updated ? '<th class="right sortable" data-afl-sort="updated">更新' + sortIndicator('updated') + '</th>' : '') +
          '<th class="right sticky-right">启用 &amp; 操作</th>' +
        '</tr></thead>' +
        '<tbody>' + rowsHtml + '</tbody>' +
        '</table></div>';
    }

    var selectedNames = Object.keys(state.selected);
    var batchHtml = '';
    if (selectedNames.length > 0) {
      var selectableFilteredCount = 0;
      for (var sf = 0; sf < filtered.length; sf++) {
        if (!isRuntimeOnly(filtered[sf])) selectableFilteredCount++;
      }
      batchHtml = '<div class="cpa-afl-batch">' +
        '<div class="cpa-afl-subbar-group">' +
          '<strong class="cpa-afl-mono" style="color:var(--primary-color,#0e3f66);">已选 ' + selectedNames.length + ' 项</strong>' +
          '<button type="button" class="cpa-afl-btn" data-afl-batch="select-page">全选本页</button>' +
          '<button type="button" class="cpa-afl-btn" data-afl-batch="select-filtered">全选筛选 (' + selectableFilteredCount + ')</button>' +
          '<button type="button" class="cpa-afl-btn" data-afl-batch="invert-page">反选</button>' +
          '<button type="button" class="cpa-afl-link-btn" data-afl-batch="clear">清空</button>' +
        '</div>' +
        '<div class="cpa-afl-subbar-group">' +
          '<button type="button" class="cpa-afl-btn ok" ' + (state.batchBusy ? 'disabled' : '') + ' data-afl-batch="enable">批量启用</button>' +
          '<button type="button" class="cpa-afl-btn" ' + (state.batchBusy ? 'disabled' : '') + ' data-afl-batch="disable">批量禁用</button>' +
          '<button type="button" class="cpa-afl-btn" ' + (state.batchBusy ? 'disabled' : '') + ' data-afl-batch="reset-cooldown">批量重置冷却</button>' +
          '<button type="button" class="cpa-afl-btn" ' + (state.batchBusy ? 'disabled' : '') + ' data-afl-batch="probe-quota">批量查配额</button>' +
          '<button type="button" class="cpa-afl-btn" ' + (state.batchBusy ? 'disabled' : '') + ' data-afl-batch="download">批量下载</button>' +
          '<button type="button" class="cpa-afl-btn danger" ' + (state.batchBusy ? 'disabled' : '') + ' data-afl-batch="delete">批量删除</button>' +
        '</div></div>';
    }

    var fromNum = filtered.length === 0 ? 0 : (state.grouped ? 1 : start + 1);
    var toNum = state.grouped ? filtered.length : (start + pageItems.length);
    var pageSizes = [20, 50, 100, 200];
    var footHtml = '<div class="cpa-afl-foot">' +
      '<div class="cpa-afl-subbar-group">' +
        '<span class="cpa-afl-mono">第 ' + fromNum + '–' + toNum + ' 条 / 共 ' + filtered.length + ' 条</span>' +
        (!state.grouped ? '<div class="cpa-afl-pill-group">' +
          pageSizes.map(function (sz) {
            return '<button type="button" class="cpa-afl-pill cpa-afl-mono ' + (state.pageSize === sz ? 'active' : '') + '" data-afl-ps="' + sz + '">' + sz + '</button>';
          }).join('') +
        '</div>' : '<span style="opacity:.75;">分组模式下显示全部匹配项</span>') +
      '</div>' +
      (!state.grouped ? '<div class="cpa-afl-subbar-group">' +
        '<button type="button" class="cpa-afl-btn" ' + (state.page <= 1 ? 'disabled' : '') + ' data-afl-page="' + (state.page - 1) + '">上一页</button>' +
        '<span class="cpa-afl-mono">' + state.page + ' / ' + totalPages + '</span>' +
        '<button type="button" class="cpa-afl-btn" ' + (state.page >= totalPages ? 'disabled' : '') + ' data-afl-page="' + (state.page + 1) + '">下一页</button>' +
      '</div>' : '') + '</div>';

    root.innerHTML = pulseHtml + subbarHtml + bodyHtml + batchHtml + footHtml;

    var selAllEl = root.querySelector('[data-afl-sel-all="1"]');
    if (selAllEl) selAllEl.indeterminate = somePageChecked;
  }

  function renderOverflowMenu() {
    var el = document.getElementById('cpa-afl-overflow-menu');
    if (!state.openMenuKey || !state.openMenuRect) {
      if (el) el.remove();
      return;
    }
    var f = findFileByKey(state.openMenuKey);
    if (!f) {
      if (el) el.remove();
      return;
    }
    if (!el) {
      el = document.createElement('div');
      el.id = 'cpa-afl-overflow-menu';
      el.className = 'cpa-afl-menu';
      document.body.appendChild(el);
    }
    var cds = getActiveCooldowns(f);
    var prov = normalizeProvider(f.type || f.provider);
    var q = extractQuotaSummary(f);
    var rcCount = q && q.resetCredits ? Number(q.resetCredits.available_count || 0) : 0;
    var key = fileKey(f);
    var virtual = isRuntimeOnly(f);
    var itemsHtml = '';
    if (!virtual) {
      if (!f.disabled) {
        itemsHtml += '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="verify" data-key="' + escapeHtml(key) + '">' + (prov === 'codex' && f.use_siwc ? '测活（仅 SIWC）' : '测活（推理探测）') + '</button>';
      }
      if (supportsLiveQuotaProbe(f)) {
        itemsHtml += '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="probe-quota" data-key="' + escapeHtml(key) + '">刷新配额与积分</button>';
      }
      if (prov === 'codex' && rcCount > 0) {
        itemsHtml += '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="consume-reset" data-key="' + escapeHtml(key) + '">使用重置券 (剩 ' + rcCount + ')</button>';
      }
      if (cds.length > 0 && f.auth_index) {
        itemsHtml += '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="reset-cd" data-key="' + escapeHtml(key) + '">重置冷却</button>';
      }
      itemsHtml += '<button type="button" class="cpa-afl-menu-item" style="' + (needsSignIn(f) ? 'color:var(--primary-color,#0e3f66);font-weight:700;' : '') + '" data-afl-menu-act="relogin" data-key="' + escapeHtml(key) + '">' + (needsSignIn(f) ? '重新登录（需恢复）' : '重新登录') + '</button>';
      itemsHtml += '<div class="cpa-afl-menu-sep"></div>';
    }
    itemsHtml += '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="models" data-key="' + escapeHtml(key) + '">查看支持模型</button>';
    if (!virtual) {
      itemsHtml += '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="edit" data-key="' + escapeHtml(key) + '">编辑属性</button>';
      if (!f.disabled) {
        itemsHtml += '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="refresh" data-key="' + escapeHtml(key) + '">手动刷新凭据</button>';
      }
      itemsHtml += '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="download" data-key="' + escapeHtml(key) + '">下载 JSON</button>';
      itemsHtml += '<div class="cpa-afl-menu-sep"></div>';
      itemsHtml += '<button type="button" class="cpa-afl-menu-item danger" data-afl-menu-act="delete" data-key="' + escapeHtml(key) + '">删除认证文件</button>';
    }
    el.innerHTML = itemsHtml;

    var top = Math.max(12, Math.min(window.innerHeight - el.offsetHeight - 12, state.openMenuRect.bottom + 4));
    var left = Math.max(12, state.openMenuRect.right - el.offsetWidth);
    el.style.top = top + 'px';
    el.style.left = left + 'px';
  }

  function renderModal() {
    var existing = document.getElementById('cpa-afl-modal-bg');
    if (!state.modal) {
      if (existing) existing.remove();
      return;
    }
    var bg = existing;
    if (!bg) {
      bg = document.createElement('div');
      bg.id = 'cpa-afl-modal-bg';
      bg.className = 'cpa-afl-modal-bg';
      document.body.appendChild(bg);
    }
    var m = state.modal;
    var title = '';
    var subtitle = m.file ? (getPrimaryIdentity(m.file).primary + ' · ' + m.file.name) : '';
    var body = '';
    var foot = '<button type="button" class="cpa-afl-btn" data-afl-modal-close="1">关闭</button>';

    if (m.type === 'charges') {
      title = '费用明细 · 最近 32 笔';
      var sources = {catalog: '更新价', embedded: '内置价', config: '自定义价', missing_price: '缺少价格', incomplete_usage: '用量不完整', invalid_price: '价格异常', no_usage: '无用量'};
      if (m.loading) body = '正在加载明细…';
      else if (m.error) body = escapeHtml(m.error);
      else if (!m.charges.length) body = '旧账只有汇总金额，新请求将显示在这里。';
      else body = m.charges.map(function (v) {
        var label = [v.model, v.tier, sources[v.source] || v.source];
        if (v.long_context) label.push('长上下文');
        if (v.failed) label.push('失败');
        return '<div style="padding:8px 0;border-bottom:1px solid var(--border-color,#ddd);overflow-wrap:anywhere;">' +
          '<strong>' + (v.unpriced_requests ? '未计价' : formatUSD(v.cost_usd)) + '</strong> · ' + escapeHtml(label.join(' · ')) +
          '<div>' + escapeHtml(new Date(v.requested_at).toLocaleString()) + ' · ' + Number(v.total_tokens) + ' Tokens</div>' +
          '<div>输入 ' + Number(v.input_tokens) + ' · 输出 ' + Number(v.output_tokens) +
          '（含推理 ' + Number(v.reasoning_tokens || 0) + '） · 缓存读 ' + Number(v.cache_read_tokens) + ' · 写 ' + Number(v.cache_creation_tokens) + '</div>' +
          '<div>' + chargeParts(v) + '</div></div>';
      }).join('');
    } else if (m.type === 'models') {
      title = '支持模型列表';
      if (m.loading) {
        body = '<div style="color:var(--text-tertiary,#6a6970);">正在加载模型列表...</div>';
      } else if (m.error) {
        body = '<div style="color:var(--error-color,#c43a2c);">' + escapeHtml(m.error) + '</div>';
      } else if (!m.models.length) {
        body = '<div style="color:var(--text-tertiary,#6a6970);">暂无可用模型</div>';
      } else {
        body = m.models.map(function (item) {
          var mid = item.id || '';
          return '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;padding:7px 10px;border-radius:8px;background:var(--bg-secondary,#efece5);border:1px solid var(--border-color,#e0dcd2);">' +
            '<span class="cpa-afl-mono" style="font-weight:600;word-break:break-all;">' + escapeHtml(mid) + '</span>' +
            '<button type="button" class="cpa-afl-mini-btn" data-afl-copy="' + escapeHtml(mid) + '">复制</button>' +
            '</div>';
        }).join('');
      }
    } else if (m.type === 'edit') {
      title = '编辑凭据与调度属性';
      if (m.loading) {
        body = '<div style="color:var(--text-tertiary,#6a6970);">正在读取当前配置...</div>';
      } else {
        body = (m.error ? '<div class="cpa-afl-exp-banner" style="margin-bottom:0;">' + escapeHtml(m.error) + '</div>' : '') +
          '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px;">' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">优先级 (priority)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="priority" type="number" placeholder="留空清除" value="' + escapeHtml(m.form.priority) + '"></label>' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">权重 (weight)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="weight" type="number" min="1" placeholder="默认 1" value="' + escapeHtml(m.form.weight) + '"></label>' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">最大并发 (max_concurrency)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="max_concurrency" type="number" min="0" placeholder="留空不限" value="' + escapeHtml(m.form.max_concurrency) + '"></label>' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">最大 RPM (max_rpm)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="max_rpm" type="number" min="0" placeholder="留空不限" value="' + escapeHtml(m.form.max_rpm) + '"></label>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:1fr 1fr 1.2fr;gap:8px;">' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">活跃开始 (HH:MM)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="active_hours_start" type="text" placeholder="如 08:00" value="' + escapeHtml(m.form.active_hours_start) + '"></label>' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">活跃结束 (HH:MM)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="active_hours_end" type="text" placeholder="如 23:00" value="' + escapeHtml(m.form.active_hours_end) + '"></label>' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">时区 (IANA)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="active_hours_tz" type="text" placeholder="Asia/Shanghai" value="' + escapeHtml(m.form.active_hours_tz) + '"></label>' +
          '</div>' +
          '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">订阅到期覆盖 (subscription_expires_at)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="subscription_expires_at" type="text" placeholder="YYYY-MM-DD 或 RFC3339，留空恢复 OAuth 自动识别" value="' + escapeHtml(m.form.subscription_expires_at) + '"></label>' +
          '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">模型前缀 (prefix)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="prefix" type="text" placeholder="例如 codex-vip/" value="' + escapeHtml(m.form.prefix) + '"></label>' +
          '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">独立代理 (proxy_url)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="proxy_url" type="text" placeholder="socks5://127.0.0.1:7890" value="' + escapeHtml(m.form.proxy_url) + '"></label>' +
          '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">备注 (note)</span><input class="cpa-afl-input" data-afl-edit-field="note" type="text" placeholder="如：主力生产池 / 美西落地机" value="' + escapeHtml(m.form.note) + '"></label>';
        foot = '<button type="button" class="cpa-afl-btn" data-afl-modal-close="1">取消</button>' +
          '<button type="button" class="cpa-afl-btn primary" ' + (m.saving ? 'disabled' : '') + ' data-afl-edit-save="1">' + (m.saving ? '保存中...' : '保存修改') + '</button>';
      }
    } else if (m.type === 'confirm-delete') {
      title = '确认删除认证文件';
      subtitle = '';
      body = '<div>确定要删除选中的 <strong>' + m.names.length + '</strong> 个认证文件吗？此操作不可撤销。</div>' +
        '<div class="cpa-afl-mono" style="max-height:140px;overflow-y:auto;padding:8px 10px;border-radius:8px;background:var(--bg-secondary,#efece5);font-size:12px;">' +
        m.names.map(escapeHtml).join('<br>') + '</div>';
      foot = '<button type="button" class="cpa-afl-btn" data-afl-modal-close="1">取消</button>' +
        '<button type="button" class="cpa-afl-btn danger" data-afl-confirm-del="1">确认删除</button>';
    } else if (m.type === 'confirm-reset-credit') {
      title = '确认使用限流重置券';
      body = '<div>将为账号 <strong>' + escapeHtml(getPrimaryIdentity(m.file).primary) + '</strong> 消耗 <strong>1 张</strong> ChatGPT Rate-Limit Reset Credit，并立即清除其本地冷却状态。确认继续吗？</div>';
      foot = '<button type="button" class="cpa-afl-btn" data-afl-modal-close="1">取消</button>' +
        '<button type="button" class="cpa-afl-btn primary" data-afl-confirm-reset-credit="1">确认使用</button>';
    } else if (m.type === 'relogin') {
      title = '重新登录恢复';
      var modeTabsHtml = '';
      if (m.isCodex) {
        modeTabsHtml = '<div class="cpa-afl-seg">' +
          '<button type="button" class="cpa-afl-seg-btn ' + (m.mode === 'vault' ? 'active' : '') + '" data-afl-relogin-mode="vault">托管一键重登' + (m.vaultProfile ? ' ✓' : '') + '</button>' +
          '<button type="button" class="cpa-afl-seg-btn ' + (m.mode === 'auto' ? 'active' : '') + '" data-afl-relogin-mode="auto">账密自动重登</button>' +
          '<button type="button" class="cpa-afl-seg-btn ' + (m.mode === 'browser' ? 'active' : '') + '" data-afl-relogin-mode="browser">浏览器链接</button>' +
        '</div>';
      }

      if (m.isCodex && m.authSvcLoading) {
        body = modeTabsHtml + '<div style="color:var(--text-tertiary,#6a6970);">正在检测自动重登服务与托管保险库...</div>';
      } else if (m.isCodex && m.mode === 'vault') {
        if (!m.authSvcConfigured) {
          body = modeTabsHtml + '<div class="cpa-afl-notice warn">尚未配置 <strong>codex-auth-service</strong>，请先在 OAuth 页面配置认证服务，或切换至「浏览器链接」完成重登。</div>';
        } else if (!m.vaultProfile) {
          body = modeTabsHtml + '<div class="cpa-afl-notice">该凭据尚未录入自动重登加密保险库。请切换至「<strong>账密自动重登</strong>」并勾选“保存到自动重登保险库”，下次即可一键免密重登。</div>';
          foot = '<button type="button" class="cpa-afl-btn primary" data-afl-relogin-mode="auto">前往账密自动重登</button>' +
            '<button type="button" class="cpa-afl-btn" data-afl-modal-close="1">关闭</button>';
        } else {
          var vp = m.vaultProfile;
          var vStatus = vp.in_flight ? '重登中' : (vp.last_error ? ('上次报错: ' + vp.last_error) : (vp.enabled === false ? '已停用自动维护' : '已托管就绪'));
          var vCredSummary = (vp.has_password ? '已记录密码' : '未记录密码') + (vp.has_mfa_secret ? ' + TOTP MFA' : '');
          body = modeTabsHtml +
            '<div class="cpa-afl-notice ' + (vp.last_error ? 'warn' : 'ok') + '">' +
              '<div><strong>保险库账号：</strong><span class="cpa-afl-mono">' + escapeHtml(vp.email || m.file.email || m.file.name) + '</span> · <span>' + escapeHtml(vCredSummary) + '</span></div>' +
              '<div style="margin-top:3px;font-size:11.5px;">状态：' + escapeHtml(vStatus) + ' · 维护 Codex: ' + (vp.maintain_codex !== false ? '开' : '关') + ' · 维护 SIWC: ' + (vp.maintain_siwc ? '开' : '关') + '</div>' +
            '</div>' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">重登模式</span>' +
              '<select class="cpa-afl-input" data-afl-relogin-field="vaultMode">' +
                '<option value="auto" ' + (m.vaultMode === 'auto' ? 'selected' : '') + '>auto（智能按需恢复 Codex / SIWC）</option>' +
                '<option value="codex" ' + (m.vaultMode === 'codex' ? 'selected' : '') + '>codex（仅重登 Codex OAuth）</option>' +
                '<option value="siwc" ' + (m.vaultMode === 'siwc' ? 'selected' : '') + '>siwc（仅重登 SIWC 绑定）</option>' +
                '<option value="both" ' + (m.vaultMode === 'both' ? 'selected' : '') + '>both（同时重登 Codex + SIWC）</option>' +
              '</select>' +
            '</label>' +
            (m.vaultMsg ? '<div class="cpa-afl-notice ' + (m.vaultErr ? 'err' : 'ok') + '">' + escapeHtml(m.vaultMsg) + '</div>' : '');
          foot = '<button type="button" class="cpa-afl-btn primary" ' + (m.vaultBusy ? 'disabled' : '') + ' data-afl-relogin-act="vault-go">' + (m.vaultBusy ? '重登执行中...' : '立即一键重登') + '</button>' +
            '<button type="button" class="cpa-afl-btn" data-afl-modal-close="1">关闭</button>';
        }
      } else if (m.isCodex && m.mode === 'auto') {
        var stageText = m.autoStage ? (RELOGIN_STAGE_LABELS[m.autoStage] || m.autoStage) : '';
        var hasSavedPwd = Boolean(m.vaultProfile && m.vaultProfile.has_password);
        var hasSavedMFA = Boolean(m.vaultProfile && m.vaultProfile.has_mfa_secret);
        body = modeTabsHtml +
          (!m.authSvcConfigured ? '<div class="cpa-afl-notice warn">尚未配置 <strong>codex-auth-service</strong>（base_url / service_token），请先在 OAuth 页面完成配置，或切换至「浏览器链接」。</div>' : '') +
          (hasSavedPwd ? '<div class="cpa-afl-notice ok">已从导入记录中读取到该账号的加密密码' + (hasSavedMFA ? '与 TOTP 密钥' : '') + '，留空即可直接重登（填写新值将更新保险库记录）。</div>' : '') +
          '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px;">' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">账号邮箱</span><input class="cpa-afl-input cpa-afl-mono" data-afl-relogin-field="email" type="email" placeholder="name@example.com" value="' + escapeHtml(m.autoForm.email) + '"></label>' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">账号密码' + (hasSavedPwd ? ' (已记录，可留空)' : '') + '</span><input class="cpa-afl-input" data-afl-relogin-field="password" type="password" placeholder="' + (hasSavedPwd ? '留空使用已保存密码' : '输入密码') + '" value="' + escapeHtml(m.autoForm.password) + '"></label>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px;">' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">TOTP 密钥' + (hasSavedMFA ? ' (已记录，可留空)' : ' (可选)') + '</span><input class="cpa-afl-input cpa-afl-mono" data-afl-relogin-field="mfa_secret" type="password" placeholder="' + (hasSavedMFA ? '留空使用已保存 MFA 密钥' : 'Base32 MFA Secret') + '" value="' + escapeHtml(m.autoForm.mfa_secret) + '"></label>' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">工作区策略</span>' +
              '<select class="cpa-afl-input" data-afl-relogin-field="workspace_policy">' +
                '<option value="auto" ' + (m.autoForm.workspace_policy === 'auto' ? 'selected' : '') + '>auto（自动）</option>' +
                '<option value="prefer_personal" ' + (m.autoForm.workspace_policy === 'prefer_personal' ? 'selected' : '') + '>prefer_personal（个人优先）</option>' +
                '<option value="prefer_organization" ' + (m.autoForm.workspace_policy === 'prefer_organization' ? 'selected' : '') + '>prefer_organization（组织优先）</option>' +
              '</select>' +
            '</label>' +
          '</div>' +
          '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">本次登录代理 (可选，留空继承凭据/全局代理)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-relogin-field="proxy_url" type="text" placeholder="socks5://127.0.0.1:7890" value="' + escapeHtml(m.autoForm.proxy_url) + '"></label>' +
          '<div style="display:flex;gap:14px;flex-wrap:wrap;font-size:12px;">' +
            '<label style="display:inline-flex;align-items:center;gap:6px;cursor:pointer;"><input type="checkbox" class="cpa-afl-chk" data-afl-relogin-check="login_codex" ' + (m.autoForm.login_codex ? 'checked' : '') + '><span>重登 Codex OAuth</span></label>' +
            '<label style="display:inline-flex;align-items:center;gap:6px;cursor:pointer;"><input type="checkbox" class="cpa-afl-chk" data-afl-relogin-check="bind_siwc" ' + (m.autoForm.bind_siwc ? 'checked' : '') + '><span>重登/绑定 SIWC</span></label>' +
            '<label style="display:inline-flex;align-items:center;gap:6px;cursor:pointer;"><input type="checkbox" class="cpa-afl-chk" data-afl-relogin-check="save_for_auto_relogin" ' + (m.autoForm.save_for_auto_relogin ? 'checked' : '') + '><span>保存到自动重登保险库</span></label>' +
          '</div>' +
          (m.autoMsg || stageText ? '<div class="cpa-afl-notice ' + (m.autoErr ? 'err' : (m.autoBusy ? '' : 'ok')) + '">' + escapeHtml(m.autoMsg || '') + (stageText ? (' · 阶段：' + escapeHtml(stageText)) : '') + '</div>' : '');
        foot = (m.autoBusy
          ? '<button type="button" class="cpa-afl-btn danger" data-afl-relogin-act="auto-cancel">取消任务</button>'
          : '<button type="button" class="cpa-afl-btn primary" ' + (!m.authSvcConfigured ? 'disabled' : '') + ' data-afl-relogin-act="auto-start">开始自动重登</button>') +
          '<button type="button" class="cpa-afl-btn" data-afl-modal-close="1">关闭</button>';
      } else {
        if (m.browserLoading) {
          body = modeTabsHtml + '<div style="color:var(--text-tertiary,#6a6970);">正在生成 OAuth 授权链接...</div>';
        } else {
          body = modeTabsHtml +
            (m.browserUrl
              ? '<div>打开以下 OAuth 链接完成重新登录；如在远程浏览器登录，可将最终回调地址粘贴到下方提交：</div>' +
                '<div class="cpa-afl-mono" style="padding:8px 10px;border-radius:8px;background:var(--bg-secondary,#efece5);word-break:break-all;font-size:11.5px;">' + escapeHtml(m.browserUrl) + '</div>' +
                (m.browserUserCode ? '<div class="cpa-afl-notice"><strong>设备验证码：</strong><span class="cpa-afl-mono" style="font-size:14px;font-weight:700;">' + escapeHtml(m.browserUserCode) + '</span></div>' : '') +
                '<div style="display:flex;gap:6px;align-items:center;">' +
                  '<input class="cpa-afl-input cpa-afl-mono" data-afl-relogin-field="browserCallbackUrl" type="text" placeholder="可选：粘贴回调 URL（http://localhost:.../callback?code=...&state=...）" value="' + escapeHtml(m.browserCallbackUrl) + '">' +
                  '<button type="button" class="cpa-afl-btn" style="white-space:nowrap;" ' + (m.browserSubmitting ? 'disabled' : '') + ' data-afl-relogin-act="browser-cb-submit">' + (m.browserSubmitting ? '提交中...' : '提交回调') + '</button>' +
                '</div>'
              : '') +
            (m.browserMsg ? '<div class="cpa-afl-notice ' + (m.browserErr ? 'err' : 'ok') + '">' + escapeHtml(m.browserMsg) + '</div>' : '');
          foot = (m.browserUrl
            ? '<button type="button" class="cpa-afl-btn" data-afl-copy="' + escapeHtml(m.browserUrl) + '">复制链接</button>' +
              '<a class="cpa-afl-btn primary" href="' + escapeHtml(m.browserUrl) + '" target="_blank" rel="noopener">打开登录页</a>'
            : '<button type="button" class="cpa-afl-btn primary" data-afl-relogin-act="browser-regen">重新生成链接</button>') +
            '<button type="button" class="cpa-afl-btn" data-afl-modal-close="1">关闭</button>';
        }
      }
    }

    bg.innerHTML = '<div class="cpa-afl-modal">' +
      '<div class="cpa-afl-modal-head"><div><div style="font-size:14px;font-weight:700;color:var(--text-primary,#16161a);">' + escapeHtml(title) + '</div>' +
        (subtitle ? '<div class="cpa-afl-mono" style="font-size:11.5px;color:var(--text-tertiary,#6a6970);margin-top:2px;">' + escapeHtml(subtitle) + '</div>' : '') +
      '</div><button type="button" class="cpa-afl-exp-btn" data-afl-modal-close="1">✕</button></div>' +
      '<div class="cpa-afl-modal-body">' + body + '</div>' +
      '<div class="cpa-afl-modal-foot">' + foot + '</div></div>';
  }

  function renderToasts() {
    var stack = document.getElementById('cpa-afl-toasts');
    if (!state.toasts.length) {
      if (stack) stack.remove();
      return;
    }
    if (!stack) {
      stack = document.createElement('div');
      stack.id = 'cpa-afl-toasts';
      stack.className = 'cpa-afl-toasts';
      document.body.appendChild(stack);
    }
    stack.innerHTML = state.toasts.map(function (t) {
      return '<div class="cpa-afl-toast ' + escapeHtml(t.tone) + '">' + escapeHtml(t.msg) + '</div>';
    }).join('');
  }

  function renderToolbarSwitch(workbench) {
    if (!workbench) return;
    var toolbar = workbench.querySelector('[class*="AuthFilesToolbar-module__toolbar___"]');
    if (!toolbar) return;

    var sw = toolbar.querySelector('[data-cpa-afl-switch="1"]');
    if (!sw) {
      sw = document.createElement('div');
      sw.className = 'cpa-afl-view-switch';
      sw.setAttribute('data-cpa-afl-switch', '1');
      sw.setAttribute('role', 'radiogroup');
      sw.setAttribute('aria-label', '认证文件视图模式');
      sw.innerHTML =
        '<button type="button" class="cpa-afl-view-btn" data-afl-view="card" role="radio">' + ICON_CARD + '<span>卡片</span></button>' +
        '<button type="button" class="cpa-afl-view-btn" data-afl-view="list" role="radio">' + ICON_LIST + '<span>列表</span></button>';

      sw.addEventListener('click', function (e) {
        var btn = e.target.closest('[data-afl-view]');
        if (!btn) return;
        var next = btn.getAttribute('data-afl-view');
        if (next !== 'card' && next !== 'list') return;
        if (state.viewMode === next) return;
        state.viewMode = next;
        state.openMenuKey = '';
        state.colMenuOpen = false;
        savePrefs();
        if (next === 'card') {
          triggerNativeRefreshIfDirty();
        } else {
          readFiltersFromNativeDOM(workbench);
          if (!state.loaded && !state.loading) fetchCredentials(false);
        }
        renderAll();
      });

      var displayEl = toolbar.querySelector('[class*="AuthFilesToolbar-module__display___"]');
      if (displayEl && displayEl.parentNode === toolbar) {
        toolbar.insertBefore(sw, displayEl);
      } else {
        toolbar.appendChild(sw);
      }
    }

    var btns = sw.querySelectorAll('[data-afl-view]');
    for (var i = 0; i < btns.length; i++) {
      var mode = btns[i].getAttribute('data-afl-view');
      var active = state.viewMode === mode;
      btns[i].classList.toggle('active', active);
      btns[i].setAttribute('aria-checked', active ? 'true' : 'false');
    }
  }

  function bindListRootEvents(root) {
    root.addEventListener('click', function (e) {
      var target = e.target;
      if (!target || !target.closest) return;

      // Zone filter clicks
      var zoneEl = target.closest('[data-afl-zone]');
      if (zoneEl) {
        var z = zoneEl.getAttribute('data-afl-zone') || 'all';
        state.zoneFilter = (state.zoneFilter === z && z !== 'all') ? 'all' : z;
        state.page = 1;
        renderListRoot();
        return;
      }

      // Group toggle
      if (target.closest('[data-afl-group-toggle="1"]')) {
        state.grouped = !state.grouped;
        savePrefs();
        renderListRoot();
        return;
      }

      // Collapse status group section
      var grpRow = target.closest('[data-afl-grp]');
      if (grpRow) {
        var gk = grpRow.getAttribute('data-afl-grp');
        if (state.collapsedGroups[gk]) delete state.collapsedGroups[gk];
        else state.collapsedGroups[gk] = true;
        renderListRoot();
        return;
      }

      // Density toggle
      var densBtn = target.closest('[data-afl-density]');
      if (densBtn) {
        state.density = densBtn.getAttribute('data-afl-density') === 'compact' ? 'compact' : 'standard';
        savePrefs();
        renderListRoot();
        return;
      }

      // Column menu toggle
      if (target.closest('[data-afl-col-menu="toggle"]')) {
        e.stopPropagation();
        state.colMenuOpen = !state.colMenuOpen;
        renderListRoot();
        return;
      }

      // Page size
      var psBtn = target.closest('[data-afl-ps]');
      if (psBtn) {
        state.pageSize = Number(psBtn.getAttribute('data-afl-ps')) || 50;
        state.page = 1;
        savePrefs();
        renderListRoot();
        return;
      }

      // Pagination
      var pgBtn = target.closest('[data-afl-page]');
      if (pgBtn && !pgBtn.disabled) {
        state.page = Math.max(1, Number(pgBtn.getAttribute('data-afl-page')) || 1);
        renderListRoot();
        return;
      }

      // Header sort
      var sortTh = target.closest('[data-afl-sort]');
      if (sortTh) {
        var nextKey = sortTh.getAttribute('data-afl-sort');
        if (state.sortKey === nextKey) {
          if (state.sortDir === 'asc') state.sortDir = 'desc';
          else { state.sortKey = 'default'; state.sortDir = 'asc'; }
        } else {
          state.sortKey = nextKey;
          state.sortDir = 'asc';
        }
        state.page = 1;
        renderListRoot();
        return;
      }

      // Expand row
      var expBtn = target.closest('[data-afl-exp]');
      if (expBtn) {
        var ek = expBtn.getAttribute('data-afl-exp');
        if (state.expanded[ek]) {
          delete state.expanded[ek];
        } else {
          state.expanded[ek] = true;
          var ef = findFileByKey(ek);
          if (ef && !isRuntimeOnly(ef)) loadFileDetailJSON(ef.name);
        }
        renderListRoot();
        return;
      }

      // Batch actions
      var batchBtn = target.closest('[data-afl-batch]');
      if (batchBtn) {
        var bAct = batchBtn.getAttribute('data-afl-batch');
        var filtered = getFilteredAndSorted();
        var start = (state.page - 1) * state.pageSize;
        var pageItems = state.grouped ? filtered : filtered.slice(start, start + state.pageSize);
        if (bAct === 'select-page') {
          pageItems.forEach(function (f) { if (!isRuntimeOnly(f)) state.selected[f.name] = true; });
          renderListRoot();
        } else if (bAct === 'select-filtered') {
          filtered.forEach(function (f) { if (!isRuntimeOnly(f)) state.selected[f.name] = true; });
          renderListRoot();
        } else if (bAct === 'select-problem') {
          var cnt = 0;
          filtered.forEach(function (f) {
            if (!isRuntimeOnly(f) && isProblemFile(f)) {
              state.selected[f.name] = true;
              cnt++;
            }
          });
          if (cnt === 0) addToast('当前列表中无异常或冷却中的账号', 'info');
          renderListRoot();
        } else if (bAct === 'invert-page') {
          pageItems.forEach(function (f) {
            if (isRuntimeOnly(f)) return;
            if (state.selected[f.name]) delete state.selected[f.name];
            else state.selected[f.name] = true;
          });
          renderListRoot();
        } else if (bAct === 'clear') {
          state.selected = {};
          renderListRoot();
        } else if (bAct === 'enable') {
          batchToggleStatus(Object.keys(state.selected), false);
        } else if (bAct === 'disable') {
          batchToggleStatus(Object.keys(state.selected), true);
        } else if (bAct === 'reset-cooldown') {
          batchResetCooldown(Object.keys(state.selected));
        } else if (bAct === 'probe-quota') {
          batchProbeQuota(Object.keys(state.selected));
        } else if (bAct === 'download') {
          var names = Object.keys(state.selected);
          var dlSeq = Promise.resolve();
          names.forEach(function (n) { dlSeq = dlSeq.then(function () { return downloadFile(n); }); });
        } else if (bAct === 'delete') {
          state.modal = { type: 'confirm-delete', names: Object.keys(state.selected) };
          renderModal();
        }
        return;
      }

      // Row actions
      var actBtn = target.closest('[data-afl-act]');
      if (actBtn) {
        e.stopPropagation();
        var act = actBtn.getAttribute('data-afl-act');
        var f = findFileByKey(actBtn.getAttribute('data-key'));
        if (!f) return;
        if (act === 'toggle') toggleEnableFile(f);
        else if (act === 'verify') verifyLivenessFile(f);
        else if (act === 'models') openModelsModal(f);
        else if (act === 'charges') openCharges(f);
        else if (act === 'edit') openEditModal(f);
        else if (act === 'refresh') manualRefreshFile(f);
        else if (act === 'reset-cd') resetCooldownFile(f);
        else if (act === 'probe-quota') probeLiveQuota(f);
        else if (act === 'consume-reset') {
          state.modal = { type: 'confirm-reset-credit', file: f };
          renderModal();
        } else if (act === 'relogin') startReloginFlow(f);
        else if (act === 'more') {
          var fk = fileKey(f);
          if (state.openMenuKey === fk) {
            state.openMenuKey = '';
            state.openMenuRect = null;
          } else {
            state.openMenuKey = fk;
            state.openMenuRect = actBtn.getBoundingClientRect();
          }
          renderOverflowMenu();
        }
      }
    });

    root.addEventListener('change', function (e) {
      var target = e.target;
      if (!target) return;

      // Sort dropdown
      if (target.getAttribute('data-afl-sort-select') === '1') {
        state.sortKey = target.value || 'default';
        state.sortDir = 'asc';
        state.page = 1;
        renderListRoot();
        return;
      }

      // Column toggle
      var colKey = target.getAttribute('data-afl-col');
      if (colKey) {
        state.columns[colKey] = Boolean(target.checked);
        savePrefs();
        renderListRoot();
        return;
      }

      // Select all on page
      if (target.getAttribute('data-afl-sel-all') === '1') {
        var filtered = getFilteredAndSorted();
        var start = (state.page - 1) * state.pageSize;
        var pageItems = state.grouped ? filtered : filtered.slice(start, start + state.pageSize);
        pageItems.forEach(function (f) {
          if (isRuntimeOnly(f)) return;
          if (target.checked) state.selected[f.name] = true;
          else delete state.selected[f.name];
        });
        renderListRoot();
        return;
      }

      // Single checkbox (with Shift range selection)
      var selName = target.getAttribute('data-afl-sel');
      if (selName) {
        var shiftPressed = window.__cpaAflLastShift === true;
        if (shiftPressed && state.lastClickedKey) {
          var all = getFilteredAndSorted();
          var idxA = -1;
          var idxB = -1;
          for (var i = 0; i < all.length; i++) {
            if (all[i].name === state.lastClickedKey) idxA = i;
            if (all[i].name === selName) idxB = i;
          }
          if (idxA >= 0 && idxB >= 0) {
            var lo = Math.min(idxA, idxB);
            var hi = Math.max(idxA, idxB);
            for (var j = lo; j <= hi; j++) {
              if (!isRuntimeOnly(all[j])) state.selected[all[j].name] = true;
            }
            state.lastClickedKey = selName;
            renderListRoot();
            return;
          }
        }
        if (target.checked) state.selected[selName] = true;
        else delete state.selected[selName];
        state.lastClickedKey = selName;
        renderListRoot();
      }
    });

    root.addEventListener('mousedown', function (e) {
      window.__cpaAflLastShift = Boolean(e.shiftKey);
    });
  }

  // Global delegated handlers for overflow menu & modal
  document.addEventListener('click', function (e) {
    var target = e.target;
    if (!target || !target.closest) return;

    var menuItem = target.closest('[data-afl-menu-act]');
    if (menuItem) {
      var mAct = menuItem.getAttribute('data-afl-menu-act');
      var mf = findFileByKey(menuItem.getAttribute('data-key'));
      state.openMenuKey = '';
      state.openMenuRect = null;
      renderOverflowMenu();
      if (!mf) return;
      if (mAct === 'download') downloadFile(mf.name);
      else if (mAct === 'verify') verifyLivenessFile(mf);
      else if (mAct === 'models') openModelsModal(mf);
      else if (mAct === 'edit') openEditModal(mf);
      else if (mAct === 'refresh') manualRefreshFile(mf);
      else if (mAct === 'probe-quota') probeLiveQuota(mf);
      else if (mAct === 'consume-reset') {
        state.modal = { type: 'confirm-reset-credit', file: mf };
        renderModal();
      } else if (mAct === 'reset-cd') resetCooldownFile(mf);
      else if (mAct === 'relogin') startReloginFlow(mf);
      else if (mAct === 'delete') {
        state.modal = { type: 'confirm-delete', names: [mf.name] };
        renderModal();
      }
      return;
    }

    if (target.id === 'cpa-afl-modal-bg' || target.closest('[data-afl-modal-close="1"]')) {
      closeModal();
      return;
    }
    var reloginModeBtn = target.closest('[data-afl-relogin-mode]');
    if (reloginModeBtn && state.modal && state.modal.type === 'relogin') {
      var nextMode = reloginModeBtn.getAttribute('data-afl-relogin-mode');
      if (nextMode && state.modal.mode !== nextMode) {
        stopReloginPoll();
        state.modal.mode = nextMode;
        if (nextMode === 'browser' && !state.modal.browserUrl && !state.modal.browserLoading) {
          loadBrowserReloginURL();
        } else {
          renderModal();
        }
      }
      return;
    }
    var reloginActBtn = target.closest('[data-afl-relogin-act]');
    if (reloginActBtn && state.modal && state.modal.type === 'relogin') {
      var rAct = reloginActBtn.getAttribute('data-afl-relogin-act');
      if (rAct === 'vault-go') triggerVaultRelogin();
      else if (rAct === 'auto-start') startAutoRelogin();
      else if (rAct === 'auto-cancel') cancelAutoRelogin();
      else if (rAct === 'browser-regen') loadBrowserReloginURL();
      else if (rAct === 'browser-cb-submit') submitBrowserReloginCallback();
      return;
    }
    var copyBtn = target.closest('[data-afl-copy]');
    if (copyBtn) {
      var text = copyBtn.getAttribute('data-afl-copy') || '';
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(function () { addToast('已复制到剪贴板', 'success'); }).catch(function () {});
      }
      return;
    }
    if (target.closest('[data-afl-edit-save="1"]')) {
      saveEditModal();
      return;
    }
    if (target.closest('[data-afl-confirm-del="1"]') && state.modal && state.modal.type === 'confirm-delete') {
      var namesToDel = state.modal.names.slice();
      closeModal();
      deleteFilesByNames(namesToDel);
      return;
    }
    if (target.closest('[data-afl-confirm-reset-credit="1"]') && state.modal && state.modal.type === 'confirm-reset-credit') {
      var targetFile = state.modal.file;
      closeModal();
      consumeResetCreditFile(targetFile);
      return;
    }

    if (state.openMenuKey && !target.closest('#cpa-afl-overflow-menu')) {
      state.openMenuKey = '';
      state.openMenuRect = null;
      renderOverflowMenu();
    }
    if (state.colMenuOpen && !target.closest('.cpa-afl-col-wrap')) {
      state.colMenuOpen = false;
      renderListRoot();
    }
  });

  document.addEventListener('input', function (e) {
    var field = e.target && e.target.getAttribute ? e.target.getAttribute('data-afl-edit-field') : '';
    if (field && state.modal && state.modal.type === 'edit') {
      state.modal.form[field] = e.target.value;
      return;
    }
    var rField = e.target && e.target.getAttribute ? e.target.getAttribute('data-afl-relogin-field') : '';
    if (rField && state.modal && state.modal.type === 'relogin') {
      if (rField === 'browserCallbackUrl') state.modal.browserCallbackUrl = e.target.value;
      else if (rField === 'vaultMode') state.modal.vaultMode = e.target.value;
      else state.modal.autoForm[rField] = e.target.value;
    }
  });

  document.addEventListener('change', function (e) {
    if (!e.target || !e.target.getAttribute) return;
    var rField = e.target.getAttribute('data-afl-relogin-field');
    if (rField && state.modal && state.modal.type === 'relogin') {
      if (rField === 'vaultMode') state.modal.vaultMode = e.target.value;
      else if (rField === 'workspace_policy') state.modal.autoForm.workspace_policy = e.target.value;
      return;
    }
    var rChk = e.target.getAttribute('data-afl-relogin-check');
    if (rChk && state.modal && state.modal.type === 'relogin') {
      state.modal.autoForm[rChk] = Boolean(e.target.checked);
    }
  });

  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape') {
      if (state.modal) { closeModal(); }
      if (state.openMenuKey) { state.openMenuKey = ''; state.openMenuRect = null; renderOverflowMenu(); }
      if (state.colMenuOpen) { state.colMenuOpen = false; renderListRoot(); }
    }
  });

  function renderAll() {
    ensureStyles();
    var workbench = getWorkbench();
    if (!workbench) return;
    bindNativeListeners(workbench);
    readFiltersFromNativeDOM(workbench);
    renderToolbarSwitch(workbench);
    renderListRoot();
    renderOverflowMenu();
    renderModal();
  }

  var rafScheduled = false;
  function scheduleSync() {
    if (rafScheduled) return;
    rafScheduled = true;
    var run = function () {
      rafScheduled = false;
      renderAll();
    };
    if (typeof window.requestAnimationFrame === 'function') {
      window.requestAnimationFrame(run);
    } else {
      setTimeout(run, 16);
    }
  }

  function startObserver() {
    if (!document.body) {
      document.addEventListener('DOMContentLoaded', startObserver, { once: true });
      return;
    }
    renderAll();
    if (typeof MutationObserver === 'function') {
      new MutationObserver(function (records) {
        for (var i = 0; i < records.length; i++) {
          var t = records[i].target;
          if (t && t.closest && (t.closest('.cpa-afl-root') || t.closest('#cpa-afl-modal-bg') || t.closest('#cpa-afl-overflow-menu') || t.closest('#cpa-afl-toasts'))) {
            continue;
          }
          scheduleSync();
          return;
        }
      }).observe(document.body, { childList: true, subtree: true });
    }
  }

  startObserver();
})();
</script>`

// injectManagementAuthFilesListControls injects the Auth Files list-view toggle and table UI
// right after <head> so XHR/fetch hooks install before the management control panel bundle executes.
func injectManagementAuthFilesListControls(html []byte) []byte {
	if len(html) == 0 || bytes.Contains(html, []byte(managementAuthFilesListUIScriptMarker)) {
		return html
	}
	lower := strings.ToLower(string(html))
	if headIdx := strings.Index(lower, "<head>"); headIdx >= 0 {
		insertAt := headIdx + len("<head>")
		out := make([]byte, 0, len(html)+len(managementAuthFilesListUIScript)+2)
		out = append(out, html[:insertAt]...)
		out = append(out, '\n')
		out = append(out, managementAuthFilesListUIScript...)
		out = append(out, '\n')
		out = append(out, html[insertAt:]...)
		return out
	}
	if bodyIdx := strings.LastIndex(lower, "</body>"); bodyIdx >= 0 {
		out := make([]byte, 0, len(html)+len(managementAuthFilesListUIScript)+1)
		out = append(out, html[:bodyIdx]...)
		out = append(out, managementAuthFilesListUIScript...)
		out = append(out, '\n')
		out = append(out, html[bodyIdx:]...)
		return out
	}
	out := make([]byte, 0, len(html)+len(managementAuthFilesListUIScript)+1)
	out = append(out, html...)
	out = append(out, '\n')
	out = append(out, managementAuthFilesListUIScript...)
	return out
}
