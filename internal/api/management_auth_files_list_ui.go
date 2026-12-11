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

  function loadPrefs() {
    var fallback = {
      viewMode: 'card',
      density: 'standard',
      pageSize: 50,
      columns: { quota: true, health: true, schedule: true, updated: true }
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
        columns: {
          quota: cols.quota !== false,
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
    columns: initialPrefs.columns,
    colMenuOpen: false,

    // Synced filters from native AuthFilesPage controls
    providerFilter: 'all',
    statusFilter: 'all', // 'all' | 'enabled' | 'disabled' | 'problem'
    search: '',
    sortKey: 'default',  // 'default' | 'az' | 'problem' | 'quota' | 'priority' | 'updated'
    sortDir: 'asc',      // 'asc' | 'desc'
    page: 1,

    // Selection & expansion
    selected: {},        // name -> true
    lastClickedKey: '',
    expanded: {},        // key -> true

    // Async trackers & caches
    statusBusy: {},      // key -> true
    refreshBusy: {},     // key -> true
    cooldownBusy: {},    // authIndex -> true
    quotaBusy: {},       // authIndex -> true
    quotaCache: {},      // authIndex -> { plan, primaryLabel, primaryPct, secondaryLabel, secondaryPct, rawSummary, error }
    detailCache: {},     // name -> { loading, data, error }
    batchBusy: false,
    dirtyForCardSync: false,

    // Active overflow menu & modal
    openMenuKey: '',
    openMenuRect: null,
    modal: null,         // null | { type: 'models'|'edit'|'confirm-delete'|'relogin', ... }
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

  function parseCodexQuotaBody(bodyObj) {
    if (!bodyObj || typeof bodyObj !== 'object') return null;
    var plan = bodyObj.plan_type || bodyObj.planType || '';
    var rl = bodyObj.rate_limit || bodyObj.rateLimit || null;
    var primaryPct = null;
    var primaryLabel = '5h';
    var secondaryPct = null;
    var secondaryLabel = '周';
    if (rl && typeof rl === 'object') {
      var pw = rl.primary_window || rl.primaryWindow;
      var sw = rl.secondary_window || rl.secondaryWindow;
      if (pw && typeof pw.used_percent === 'number') {
        primaryPct = Math.max(0, Math.min(100, Math.round(100 - pw.used_percent)));
        if (typeof pw.limit_window_seconds === 'number') {
          primaryLabel = formatWindowMinutes(Math.round(pw.limit_window_seconds / 60));
        }
      }
      if (sw && typeof sw.used_percent === 'number') {
        secondaryPct = Math.max(0, Math.min(100, Math.round(100 - sw.used_percent)));
        if (typeof sw.limit_window_seconds === 'number') {
          secondaryLabel = formatWindowMinutes(Math.round(sw.limit_window_seconds / 60));
        }
      }
    }
    if (!plan && primaryPct === null && secondaryPct === null) return null;
    return {
      plan: normalizePlanLabel(plan),
      primaryLabel: primaryLabel,
      primaryPct: primaryPct,
      secondaryLabel: secondaryLabel,
      secondaryPct: secondaryPct
    };
  }

  function parseClaudeQuotaBody(bodyObj) {
    if (!bodyObj || typeof bodyObj !== 'object') return null;
    var five = bodyObj.five_hour;
    var seven = bodyObj.seven_day;
    var primaryPct = null;
    var secondaryPct = null;
    if (five && typeof five.utilization === 'number') {
      primaryPct = Math.max(0, Math.min(100, Math.round(100 - five.utilization)));
    }
    if (seven && typeof seven.utilization === 'number') {
      secondaryPct = Math.max(0, Math.min(100, Math.round(100 - seven.utilization)));
    }
    if (primaryPct === null && secondaryPct === null) return null;
    return {
      plan: '',
      primaryLabel: '5h',
      primaryPct: primaryPct,
      secondaryLabel: '7d',
      secondaryPct: secondaryPct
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

  function isProblemFile(f) {
    if (!f) return false;
    if (needsSignIn(f)) return true;
    if (getActiveCooldowns(f).length > 0) return true;
    if (f.unavailable === true && !f.disabled) return true;
    if (String(f.status || '').toLowerCase() === 'error' && !f.disabled) return true;
    if (f.quota_blocked === true && !f.disabled) return true;
    return false;
  }

  function statusSeverity(f) {
    if (needsSignIn(f)) return 0;
    if (!f.disabled && (f.unavailable === true || String(f.status || '').toLowerCase() === 'error')) return 1;
    if (getActiveCooldowns(f).length > 0) return 2;
    if (f.disabled === true) return 4;
    return 3;
  }

  function normalizePlanLabel(raw) {
    var s = String(raw || '').trim();
    if (!s) return '';
    var lower = s.toLowerCase();
    if (lower === 'plus' || lower.indexOf('plus') >= 0) return 'Plus';
    if (lower === 'team' || lower.indexOf('team') >= 0) return 'Team';
    if (lower === 'pro' || lower.indexOf('pro') >= 0) return 'Pro';
    if (lower.indexOf('max_20x') >= 0 || lower.indexOf('20x') >= 0) return 'Max 20x';
    if (lower.indexOf('max_5x') >= 0 || lower.indexOf('5x') >= 0) return 'Max 5x';
    if (lower.indexOf('max') >= 0) return 'Max';
    if (lower.indexOf('ultra') >= 0) return 'Ultra';
    if (lower.indexOf('enterprise') >= 0) return 'Enterprise';
    if (lower === 'free' || lower.indexOf('free') >= 0) return 'Free';
    return s.length > 14 ? s.slice(0, 14) : s;
  }

  function formatWindowMinutes(mins) {
    if (!isFinite(mins) || mins <= 0) return '主窗口';
    if (mins >= 10000) return '周';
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

  function extractQuotaSummary(f) {
    if (!f) return null;
    var prov = normalizeProvider(f.type || f.provider);
    var authIdx = String(f.auth_index || '');
    var cached = authIdx && state.quotaCache[authIdx] ? state.quotaCache[authIdx] : null;

    var plan = '';
    if (cached && cached.plan) plan = cached.plan;
    if (!plan && f.id_token && typeof f.id_token === 'object') {
      plan = normalizePlanLabel(f.id_token.chatgpt_plan_type || f.id_token.plan_type || '');
    }
    var sig = f.quota && f.quota.signals && typeof f.quota.signals === 'object' ? f.quota.signals : null;
    if (!plan && sig) {
      plan = normalizePlanLabel(getSignalCI(sig, 'X-Codex-Plan-Type') || getSignalCI(sig, 'plan') || '');
    }
    if (!plan && (f.rate_limit_tier || f.organization_type)) {
      plan = normalizePlanLabel(f.rate_limit_tier || f.organization_type);
    }

    if (cached && (cached.primaryPct !== null || cached.secondaryPct !== null)) {
      return {
        plan: plan,
        primaryLabel: cached.primaryLabel || '5h',
        primaryPct: cached.primaryPct,
        secondaryLabel: cached.secondaryLabel || '周',
        secondaryPct: cached.secondaryPct,
        live: true
      };
    }

    // Passive signal extraction
    if (sig) {
      if (prov === 'codex') {
        var pu = parseFloat(getSignalCI(sig, 'X-Codex-Primary-Used-Percent'));
        var su = parseFloat(getSignalCI(sig, 'X-Codex-Secondary-Used-Percent'));
        var pm = parseFloat(getSignalCI(sig, 'X-Codex-Primary-Window-Minutes'));
        var sm = parseFloat(getSignalCI(sig, 'X-Codex-Secondary-Window-Minutes'));
        var pRem = isFinite(pu) ? Math.max(0, Math.min(100, Math.round(100 - pu))) : null;
        var sRem = isFinite(su) ? Math.max(0, Math.min(100, Math.round(100 - su))) : null;
        if (plan || pRem !== null || sRem !== null) {
          return {
            plan: plan,
            primaryLabel: isFinite(pm) ? formatWindowMinutes(pm) : '5h',
            primaryPct: pRem,
            secondaryLabel: isFinite(sm) ? formatWindowMinutes(sm) : '周',
            secondaryPct: sRem,
            live: false
          };
        }
      } else if (prov === 'claude') {
        var u5 = parseFloat(getSignalCI(sig, 'Anthropic-Ratelimit-Unified-5h-Utilization'));
        var u7 = parseFloat(getSignalCI(sig, 'Anthropic-Ratelimit-Unified-7d-Utilization'));
        var r5 = isFinite(u5) ? Math.max(0, Math.min(100, Math.round((1 - (u5 > 1 ? u5 / 100 : u5)) * 100))) : null;
        var r7 = isFinite(u7) ? Math.max(0, Math.min(100, Math.round((1 - (u7 > 1 ? u7 / 100 : u7)) * 100))) : null;
        if (plan || r5 !== null || r7 !== null) {
          return {
            plan: plan,
            primaryLabel: '5h',
            primaryPct: r5,
            secondaryLabel: '7d',
            secondaryPct: r7,
            live: false
          };
        }
      } else if (prov === 'devin') {
        var dr = parseFloat(getSignalCI(sig, 'daily_quota_remaining_percent'));
        var wr = parseFloat(getSignalCI(sig, 'weekly_quota_remaining_percent'));
        var dRem = isFinite(dr) ? Math.max(0, Math.min(100, Math.round(dr))) : null;
        var wRem = isFinite(wr) ? Math.max(0, Math.min(100, Math.round(wr))) : null;
        if (plan || dRem !== null || wRem !== null) {
          return {
            plan: plan,
            primaryLabel: '日',
            primaryPct: dRem,
            secondaryLabel: '周',
            secondaryPct: wRem,
            live: false
          };
        }
      }
    }

    if (plan) {
      return { plan: plan, primaryLabel: '', primaryPct: null, secondaryLabel: '', secondaryPct: null, live: false };
    }
    return null;
  }

  function supportsLiveQuotaProbe(f) {
    if (!f || isRuntimeOnly(f) || f.disabled || !f.auth_index) return false;
    var p = normalizeProvider(f.type || f.provider);
    return p === 'codex' || p === 'claude';
  }

  function formatDurationShort(sec) {
    if (!isFinite(sec) || sec <= 0) return '0s';
    if (sec < 60) return sec + 's';
    if (sec < 3600) return Math.ceil(sec / 60) + 'm';
    var h = Math.floor(sec / 3600);
    var m = Math.round((sec % 3600) / 60);
    return m > 0 ? (h + 'h' + m + 'm') : (h + 'h');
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
    }, 2600);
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

  function resetCooldownFile(f) {
    if (!f || !f.auth_index) return;
    var idx = String(f.auth_index);
    if (state.cooldownBusy[idx]) return;
    state.cooldownBusy[idx] = true;
    renderAll();

    rawFetch('/v8/management/routing/cooldown/reset', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ auth_index: idx })
    }).then(function (resp) {
      if (!resp.ok) return resp.text().then(function (t) { throw new Error(t || ('HTTP ' + resp.status)); });
      state.dirtyForCardSync = true;
      addToast('已重置 ' + getPrimaryIdentity(f).primary + ' 的冷却状态', 'success');
      return fetchCredentials(true);
    }).catch(function (err) {
      addToast('重置冷却失败: ' + (err.message || err), 'error');
    }).finally(function () {
      delete state.cooldownBusy[idx];
      renderAll();
    });
  }

  function probeLiveQuota(f) {
    if (!supportsLiveQuotaProbe(f)) return;
    var authIdx = String(f.auth_index);
    if (state.quotaBusy[authIdx]) return;
    var prov = normalizeProvider(f.type || f.provider);
    var reqBody = null;
    if (prov === 'codex') {
      var headers = {
        Authorization: 'Bearer $TOKEN$',
        'Content-Type': 'application/json',
        'User-Agent': 'codex-tui/0.149.1 (Mac OS 26.5.2; arm64)'
      };
      if (f.id_token && f.id_token.chatgpt_account_id) {
        headers['Chatgpt-Account-Id'] = String(f.id_token.chatgpt_account_id);
      }
      reqBody = {
        auth_index: authIdx,
        method: 'GET',
        url: 'https://chatgpt.com/backend-api/wham/usage',
        header: headers
      };
    } else if (prov === 'claude') {
      reqBody = {
        auth_index: authIdx,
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
    }
    if (!reqBody) return;

    state.quotaBusy[authIdx] = true;
    renderAll();

    rawFetch('/v8/management/requests/api-call', {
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
      var q = prov === 'codex' ? parseCodexQuotaBody(parsed) : parseClaudeQuotaBody(parsed);
      if (!q) throw new Error('未解析到配额窗口');
      state.quotaCache[authIdx] = q;
      addToast('已更新 ' + getPrimaryIdentity(f).primary + ' 配额', 'success');
    }).catch(function (err) {
      addToast('查询配额失败: ' + (err.message || err), 'error');
    }).finally(function () {
      delete state.quotaBusy[authIdx];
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

  function batchToggleStatus(names, nextDisabled) {
    if (!names || !names.length || state.batchBusy) return;
    state.batchBusy = true;
    renderAll();
    var okCount = 0;
    var failCount = 0;
    var seq = Promise.resolve();
    names.forEach(function (name) {
      seq = seq.then(function () {
        var f = findFileByName(name);
        if (!f || isRuntimeOnly(f) || f.disabled === nextDisabled) return;
        var payload = { name: f.name, disabled: nextDisabled };
        if (f.auth_index) payload.auth_index = f.auth_index;
        return rawFetch('/v8/management/credentials/status', {
          method: 'PATCH',
          headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
          body: JSON.stringify(payload)
        }).then(function (resp) {
          if (!resp.ok) throw new Error('HTTP ' + resp.status);
          f.disabled = nextDisabled;
          okCount++;
        }).catch(function () {
          failCount++;
        });
      });
    });
    seq.then(function () {
      state.dirtyForCardSync = true;
      var verb = nextDisabled ? '禁用' : '启用';
      if (failCount > 0) {
        addToast('批量' + verb + '完成：成功 ' + okCount + '，失败 ' + failCount, 'warning');
      } else {
        addToast('已批量' + verb + ' ' + okCount + ' 个账号', 'success');
      }
      return fetchCredentials(true);
    }).finally(function () {
      state.batchBusy = false;
      renderAll();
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
    state.modal = {
      type: 'edit',
      file: f,
      loading: true,
      saving: false,
      error: '',
      form: {
        prefix: '',
        proxy_url: '',
        priority: f.priority !== undefined && f.priority !== null ? String(f.priority) : '',
        weight: f.weight !== undefined && f.weight !== null ? String(f.weight) : '',
        note: typeof f.note === 'string' ? f.note : ''
      }
    };
    renderModal();
    loadFileDetailJSON(f.name).then(function (jsonData) {
      if (!state.modal || state.modal.type !== 'edit' || state.modal.file.name !== f.name) return;
      state.modal.loading = false;
      if (jsonData && typeof jsonData === 'object') {
        state.modal.form.prefix = typeof jsonData.prefix === 'string' ? jsonData.prefix : '';
        state.modal.form.proxy_url = typeof jsonData.proxy_url === 'string' ? jsonData.proxy_url : '';
        if (jsonData.priority !== undefined && jsonData.priority !== null && String(jsonData.priority) !== '') {
          state.modal.form.priority = String(jsonData.priority);
        }
        if (jsonData.weight !== undefined && jsonData.weight !== null && String(jsonData.weight) !== '') {
          state.modal.form.weight = String(jsonData.weight);
        }
        if (typeof jsonData.note === 'string') {
          state.modal.form.note = jsonData.note;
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
      note: String(form.note || '').trim()
    };
    var pStr = String(form.priority || '').trim();
    if (pStr === '') {
      payload.priority = null;
    } else {
      var pNum = parseInt(pStr, 10);
      if (isNaN(pNum)) {
        state.modal.error = '优先级必须为整数';
        renderModal();
        return;
      }
      payload.priority = pNum;
    }
    var wStr = String(form.weight || '').trim();
    if (wStr === '') {
      payload.weight = null;
    } else {
      var wNum = parseInt(wStr, 10);
      if (isNaN(wNum) || wNum < 1) {
        state.modal.error = '权重必须为正整数';
        renderModal();
        return;
      }
      payload.weight = wNum;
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

  function startReloginFlow(f) {
    if (!f) return;
    var prov = normalizeProvider(f.oauth_provider || f.type || f.provider);
    if (prov === 'anthropic') prov = 'claude';
    state.modal = {
      type: 'relogin',
      file: f,
      loading: true,
      url: '',
      error: ''
    };
    renderModal();
    var q = 'provider=' + encodeURIComponent(prov) + '&is_webui=true&name=' + encodeURIComponent(f.name || '');
    if (f.auth_index) q += '&auth_index=' + encodeURIComponent(f.auth_index);
    rawFetch('/v8/management/oauth/auth-url?' + q, {
      method: 'GET',
      headers: { Accept: 'application/json' }
    }).then(function (resp) {
      if (!resp.ok) return resp.text().then(function (t) { throw new Error(t || ('HTTP ' + resp.status)); });
      return resp.json();
    }).then(function (data) {
      if (!state.modal || state.modal.type !== 'relogin') return;
      state.modal.loading = false;
      state.modal.url = (data && (data.url || data.auth_url)) || '';
      if (!state.modal.url) state.modal.error = '未获取到 OAuth 授权链接';
      renderModal();
    }).catch(function (err) {
      if (!state.modal || state.modal.type !== 'relogin') return;
      state.modal.loading = false;
      state.modal.error = err && err.message ? err.message : '发起重登失败';
      renderModal();
    });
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

  function getFilteredAndSorted() {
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
        var hay = [
          f.email || '',
          f.account || '',
          f.label || '',
          f.name || '',
          f.note || '',
          f.provider || '',
          f.type || '',
          f.project_id || ''
        ].join(' ').toLowerCase();
        if (hay.indexOf(q) < 0) continue;
      }
      list.push(f);
    }

    var dir = state.sortDir === 'desc' ? -1 : 1;
    if (state.sortKey === 'az') {
      list.sort(function (a, b) {
        return getPrimaryIdentity(a).primary.toLowerCase().localeCompare(getPrimaryIdentity(b).primary.toLowerCase()) * dir;
      });
    } else if (state.sortKey === 'problem') {
      list.sort(function (a, b) {
        var diff = statusSeverity(a) - statusSeverity(b);
        if (diff !== 0) return diff * dir;
        return getPrimaryIdentity(a).primary.toLowerCase().localeCompare(getPrimaryIdentity(b).primary.toLowerCase());
      });
    } else if (state.sortKey === 'priority') {
      list.sort(function (a, b) {
        var pa = typeof a.priority === 'number' ? a.priority : 0;
        var pb = typeof b.priority === 'number' ? b.priority : 0;
        if (pa !== pb) return (pb - pa) * dir;
        var wa = typeof a.weight === 'number' ? a.weight : 1;
        var wb = typeof b.weight === 'number' ? b.weight : 1;
        if (wa !== wb) return (wb - wa) * dir;
        return getPrimaryIdentity(a).primary.toLowerCase().localeCompare(getPrimaryIdentity(b).primary.toLowerCase());
      });
    } else if (state.sortKey === 'quota') {
      list.sort(function (a, b) {
        var qa = extractQuotaSummary(a);
        var qb = extractQuotaSummary(b);
        var va = qa && qa.primaryPct !== null ? qa.primaryPct : -1;
        var vb = qb && qb.primaryPct !== null ? qb.primaryPct : -1;
        if (va !== vb) return (vb - va) * dir;
        return getPrimaryIdentity(a).primary.toLowerCase().localeCompare(getPrimaryIdentity(b).primary.toLowerCase());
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
      '.cpa-afl-subbar{display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;padding:8px 14px;border-bottom:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);border-radius:14px 14px 0 0;font-size:12px;color:var(--text-secondary,#4d4c52);}',
      '.cpa-afl-subbar-group{display:flex;align-items:center;gap:8px;flex-wrap:wrap;}',
      '.cpa-afl-pill-group{display:inline-flex;align-items:center;gap:2px;padding:2px;border-radius:8px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-tertiary,#e9e6de);}',
      '.cpa-afl-pill{border:0;background:transparent;color:var(--text-secondary,#4d4c52);padding:3px 8px;border-radius:6px;font-size:12px;font-weight:500;cursor:pointer;white-space:nowrap;}',
      '.cpa-afl-pill.active{background:var(--floating-surface,var(--bg-primary,#fbfaf6));color:var(--text-primary,#16161a);font-weight:600;box-shadow:0 1px 2px rgba(0,0,0,.08);}',
      '.cpa-afl-col-wrap{position:relative;}',
      '.cpa-afl-col-btn{display:inline-flex;align-items:center;gap:5px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-primary,#fbfaf6);color:var(--text-secondary,#4d4c52);border-radius:8px;padding:4px 9px;font-size:12px;font-weight:550;cursor:pointer;}',
      '.cpa-afl-col-btn:hover{color:var(--text-primary,#16161a);border-color:var(--border-hover,#bdb7aa);}',
      '.cpa-afl-col-pop{position:absolute;right:0;top:calc(100% + 6px);z-index:40;min-width:176px;padding:10px 12px;border-radius:12px;border:1px solid var(--border-color,#e0dcd2);background:var(--floating-surface,var(--bg-primary,#fbfaf6));box-shadow:var(--floating-shadow,0 12px 28px rgba(0,0,0,.16));display:flex;flex-direction:column;gap:8px;}',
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
      '.cpa-afl-id-cell{min-width:220px;max-width:360px;}',
      '.cpa-afl-id-top{display:flex;align-items:center;gap:6px;min-width:0;}',
      '.cpa-afl-badge{display:inline-flex;align-items:center;padding:2px 6px;border-radius:6px;border:1px solid transparent;font-size:11.5px;font-weight:600;line-height:1.15;flex-shrink:0;}',
      '.cpa-afl-account{font-size:13px;font-weight:600;color:var(--text-primary,#16161a);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;}',
      '.cpa-afl-mono{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-variant-numeric:tabular-nums;}',
      '.cpa-afl-subline{display:flex;align-items:center;gap:5px;margin-top:2px;font-size:12px;color:var(--text-tertiary,#6a6970);min-width:0;}',
      '.cpa-afl-filename{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;}',
      '.cpa-afl-note-inline{color:var(--text-secondary,#4d4c52);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;}',
      '.cpa-afl-status-pill{display:inline-flex;align-items:center;gap:5px;padding:2px 8px;border-radius:9999px;font-size:12px;font-weight:600;border:1px solid transparent;white-space:nowrap;}',
      '.cpa-afl-status-pill.ok{color:var(--text-primary,#16161a);background:transparent;padding-left:0;}',
      '.cpa-afl-status-pill.warn{background:var(--warning-bg,#b453091a);color:var(--warning-text,#8a4005);border-color:var(--warning-border,#b4530952);}',
      '.cpa-afl-status-pill.err{background:var(--failure-badge-bg,#c43a2c1a);color:var(--failure-badge-text,#9e2e22);border-color:var(--failure-badge-border,#c43a2c52);}',
      '.cpa-afl-status-pill.muted{background:var(--bg-tertiary,#e9e6de);color:var(--text-tertiary,#6a6970);border-color:var(--border-color,#e0dcd2);}',
      '.cpa-afl-dot{width:7px;height:7px;border-radius:9999px;flex-shrink:0;}',
      '.cpa-afl-link-btn{border:0;background:transparent;color:var(--primary-color,#0e3f66);font-size:12px;font-weight:600;cursor:pointer;padding:1px 3px;text-decoration:underline;text-underline-offset:2px;}',
      '.cpa-afl-siwc-tag{display:inline-flex;align-items:center;margin-top:3px;padding:1px 5px;border-radius:5px;font-size:11px;font-weight:600;border:1px solid var(--border-color,#e0dcd2);}',
      '.cpa-afl-siwc-tag.ok{background:var(--success-badge-bg,#1b7d521a);color:var(--success-badge-text,#165f3f);border-color:var(--success-badge-border,#1b7d5252);}',
      '.cpa-afl-siwc-tag.err{background:var(--failure-badge-bg,#c43a2c1a);color:var(--failure-badge-text,#9e2e22);border-color:var(--failure-badge-border,#c43a2c52);}',
      '.cpa-afl-quota-box{min-width:154px;max-width:196px;display:flex;flex-direction:column;gap:4px;}',
      '.cpa-afl-quota-head{display:flex;align-items:center;justify-content:space-between;gap:6px;font-size:12px;}',
      '.cpa-afl-plan-chip{padding:1px 6px;border-radius:5px;background:var(--bg-secondary,#efece5);border:1px solid var(--border-color,#e0dcd2);color:var(--text-primary,#16161a);font-size:11.5px;font-weight:600;white-space:nowrap;}',
      '.cpa-afl-quota-bars{display:grid;grid-template-columns:1fr 1fr;gap:5px;}',
      '.cpa-afl-quota-track{height:5px;border-radius:9999px;background:var(--bg-tertiary,#e9e6de);overflow:hidden;}',
      '.cpa-afl-quota-fill{height:100%;border-radius:9999px;transition:width .2s ease;}',
      '.cpa-afl-health{display:inline-flex;align-items:center;gap:8px;}',
      '.cpa-afl-bars{display:inline-flex;align-items:flex-end;gap:2px;height:16px;}',
      '.cpa-afl-bar{width:3px;border-radius:1px;}',
      '.cpa-afl-sched-chip{display:inline-flex;align-items:center;padding:2px 6px;border-radius:6px;background:var(--bg-secondary,#efece5);border:1px solid var(--border-color,#e0dcd2);color:var(--text-primary,#16161a);font-size:12px;}',
      '.cpa-afl-actions{display:inline-flex;align-items:center;justify-content:flex-end;gap:5px;}',
      '.cpa-afl-switch{position:relative;display:inline-flex;align-items:center;width:34px;height:19px;border-radius:9999px;border:1px solid var(--border-primary,#cdc8bc);background:var(--bg-tertiary,#e9e6de);cursor:pointer;padding:0;margin-right:4px;transition:background-color .15s,border-color .15s;flex-shrink:0;}',
      '.cpa-afl-switch[aria-checked="true"]{background:var(--primary-solid,#0e3f66);border-color:var(--primary-solid,#0e3f66);}',
      '.cpa-afl-switch:disabled{opacity:.5;cursor:not-allowed;}',
      '.cpa-afl-switch-thumb{width:13px;height:13px;border-radius:9999px;background:var(--primary-contrast,#fff);transform:translateX(2px);transition:transform .15s;box-shadow:0 1px 2px rgba(0,0,0,.22);}',
      '.cpa-afl-switch[aria-checked="true"] .cpa-afl-switch-thumb{transform:translateX(17px);}',
      '.cpa-afl-icon-btn{width:28px;height:28px;border-radius:7px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);color:var(--text-primary,#16161a);display:inline-flex;align-items:center;justify-content:center;cursor:pointer;padding:0;transition:background-color .12s,border-color .12s;}',
      '.cpa-afl-icon-btn:hover:not(:disabled){background:var(--bg-hover,#e3dfd6);border-color:var(--border-hover,#bdb7aa);}',
      '.cpa-afl-icon-btn:disabled{opacity:.42;cursor:not-allowed;}',
      '.cpa-afl-mini-btn{border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);color:var(--text-secondary,#4d4c52);border-radius:6px;padding:2px 7px;font-size:11.5px;font-weight:550;cursor:pointer;white-space:nowrap;}',
      '.cpa-afl-mini-btn:hover:not(:disabled){color:var(--text-primary,#16161a);border-color:var(--border-hover,#bdb7aa);}',
      '.cpa-afl-exp-row td{background:var(--bg-secondary,#efece5);border-bottom:1px solid var(--border-color,#e0dcd2);padding:12px 16px;}',
      '.cpa-afl-exp-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(230px,1fr));gap:14px;font-size:12px;}',
      '.cpa-afl-exp-card{background:var(--bg-primary,#fbfaf6);border:1px solid var(--border-color,#e0dcd2);border-radius:10px;padding:10px 12px;display:flex;flex-direction:column;gap:6px;}',
      '.cpa-afl-exp-title{font-weight:650;color:var(--text-primary,#16161a);display:flex;align-items:center;justify-content:space-between;gap:8px;}',
      '.cpa-afl-kv{display:grid;grid-template-columns:76px 1fr;gap:4px 8px;font-size:12px;}',
      '.cpa-afl-kv-k{color:var(--text-tertiary,#6a6970);}',
      '.cpa-afl-kv-v{color:var(--text-primary,#16161a);word-break:break-all;}',
      '.cpa-afl-exp-banner{padding:8px 10px;border-radius:8px;border:1px solid var(--failure-badge-border,#c43a2c52);background:var(--failure-badge-bg,#c43a2c1a);color:var(--failure-badge-text,#9e2e22);display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;margin-bottom:10px;font-size:12px;}',
      '.cpa-afl-foot{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap;padding:10px 14px;border-top:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);border-radius:0 0 14px 14px;font-size:12px;color:var(--text-tertiary,#6a6970);}',
      '.cpa-afl-btn{border:1px solid var(--border-primary,#cdc8bc);background:var(--bg-primary,#fbfaf6);color:var(--text-primary,#16161a);border-radius:8px;padding:5px 11px;font-size:12px;font-weight:600;cursor:pointer;display:inline-flex;align-items:center;gap:5px;}',
      '.cpa-afl-btn:hover:not(:disabled){background:var(--bg-hover,#e3dfd6);}',
      '.cpa-afl-btn:disabled{opacity:.45;cursor:not-allowed;}',
      '.cpa-afl-btn.primary{background:var(--primary-solid,#0e3f66);border-color:var(--primary-solid,#0e3f66);color:var(--primary-contrast,#fff);}',
      '.cpa-afl-btn.danger{background:var(--failure-badge-bg,#c43a2c1a);border-color:var(--failure-badge-border,#c43a2c52);color:var(--failure-badge-text,#9e2e22);}',
      '.cpa-afl-btn.ok{background:var(--success-badge-bg,#1b7d521a);border-color:var(--success-badge-border,#1b7d5252);color:var(--success-badge-text,#165f3f);}',
      '.cpa-afl-batch{position:sticky;bottom:10px;z-index:25;margin:10px 12px 12px;padding:9px 14px;border-radius:12px;border:1px solid var(--border-primary,#cdc8bc);background:var(--floating-surface,var(--bg-primary,#fbfaf6));box-shadow:var(--floating-shadow,0 12px 28px rgba(0,0,0,.18));display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;font-size:12px;}',
      '.cpa-afl-menu{position:fixed;z-index:1200;min-width:154px;padding:5px;border-radius:11px;border:1px solid var(--border-color,#e0dcd2);background:var(--floating-surface,var(--bg-primary,#fbfaf6));box-shadow:var(--floating-shadow,0 12px 28px rgba(0,0,0,.18));display:flex;flex-direction:column;gap:2px;}',
      '.cpa-afl-menu-item{border:0;background:transparent;color:var(--text-primary,#16161a);text-align:left;padding:7px 10px;border-radius:7px;font-size:12px;font-weight:550;cursor:pointer;white-space:nowrap;}',
      '.cpa-afl-menu-item:hover{background:var(--bg-hover,#e3dfd6);}',
      '.cpa-afl-menu-item.danger{color:var(--error-color,#c43a2c);}',
      '.cpa-afl-menu-sep{height:1px;background:var(--border-color,#e0dcd2);margin:3px 4px;}',
      '.cpa-afl-modal-bg{position:fixed;inset:0;z-index:1300;background:rgba(0,0,0,.48);display:flex;align-items:center;justify-content:center;padding:16px;}',
      '.cpa-afl-modal{width:min(520px,100%);max-height:84vh;display:flex;flex-direction:column;border-radius:14px;border:1px solid var(--border-color,#e0dcd2);background:var(--floating-surface,var(--bg-primary,#fbfaf6));box-shadow:var(--floating-shadow,0 18px 42px rgba(0,0,0,.28));overflow:hidden;}',
      '.cpa-afl-modal-head{padding:14px 18px;border-bottom:1px solid var(--border-color,#e0dcd2);display:flex;align-items:center;justify-content:space-between;gap:12px;}',
      '.cpa-afl-modal-body{padding:16px 18px;overflow-y:auto;display:flex;flex-direction:column;gap:12px;font-size:12.5px;}',
      '.cpa-afl-modal-foot{padding:12px 18px;border-top:1px solid var(--border-color,#e0dcd2);display:flex;justify-content:flex-end;gap:8px;}',
      '.cpa-afl-input{width:100%;padding:7px 10px;border-radius:8px;border:1px solid var(--border-primary,#cdc8bc);background:var(--bg-primary,#fbfaf6);color:var(--text-primary,#16161a);font-size:12.5px;outline:none;}',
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

    // 1. Search input
    var searchInput = workbench.querySelector('[class*="AuthFilesToolbar-module__search___"] input');
    if (searchInput && searchInput.value !== state.search) {
      state.search = searchInput.value;
      state.page = 1;
      changed = true;
    }

    // 2. Status segmented buttons (all, enabled, disabled, problem)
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

    // 3. Provider tabs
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

  function renderStatusCell(f, compact) {
    var key = fileKey(f);
    var siwcHtml = '';
    if (f.siwc_bound === true || (f.siwc_status && f.siwc_status !== 'off')) {
      var isOk = f.siwc_status === 'valid';
      if (!compact) {
        siwcHtml = '<div><span class="cpa-afl-siwc-tag ' + (isOk ? 'ok' : 'err') + '">SIWC ' + (isOk ? '有效' : escapeHtml(f.siwc_status || '失效')) + '</span></div>';
      }
    }

    if (needsSignIn(f)) {
      var tip = f.status_message || f.recovery_hint || '需要重新登录恢复';
      return '<div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">' +
        '<span class="cpa-afl-status-pill err" title="' + escapeHtml(tip) + '"><span class="cpa-afl-dot" style="background:var(--error-color,#c43a2c);"></span>需重登</span>' +
        '<button type="button" class="cpa-afl-link-btn" data-afl-act="relogin" data-key="' + escapeHtml(key) + '">重登</button>' +
        '</div>' + siwcHtml;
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
        '</div>' + siwcHtml;
    }

    if (f.disabled === true) {
      return '<span class="cpa-afl-status-pill muted">已禁用</span>';
    }

    if (f.unavailable === true || String(f.status || '').toLowerCase() === 'error' || f.quota_blocked === true) {
      var errTip = f.status_message || '凭据当前异常不可用';
      return '<span class="cpa-afl-status-pill warn" title="' + escapeHtml(errTip) + '"><span class="cpa-afl-dot" style="background:var(--warning-color,#b45309);"></span>异常</span>' + siwcHtml;
    }

    return '<div style="display:flex;align-items:center;gap:6px;">' +
      '<span class="cpa-afl-status-pill ok"><span class="cpa-afl-dot" style="background:var(--success-color,#1b7d52);"></span>正常</span>' +
      '</div>' + siwcHtml;
  }

  function renderQuotaCell(f, compact) {
    var q = extractQuotaSummary(f);
    var canProbe = supportsLiveQuotaProbe(f);
    var key = fileKey(f);
    var busy = f.auth_index && state.quotaBusy[String(f.auth_index)];

    if (!q) {
      if (canProbe) {
        return '<button type="button" class="cpa-afl-mini-btn" ' + (busy ? 'disabled' : '') + ' data-afl-act="probe-quota" data-key="' + escapeHtml(key) + '">' + (busy ? '查询中...' : '查询配额') + '</button>';
      }
      return '<span style="color:var(--text-tertiary,#6a6970);">—</span>';
    }

    var probeBtn = canProbe
      ? '<button type="button" class="cpa-afl-exp-btn" style="width:20px;height:20px;" ' + (busy ? 'disabled' : '') + ' data-afl-act="probe-quota" data-key="' + escapeHtml(key) + '" title="刷新实时配额">' +
        '<span class="' + (busy ? 'cpa-afl-spin' : '') + '" style="display:inline-flex;">' + ICON_REFRESH + '</span></button>'
      : '';

    if (q.primaryPct === null && q.secondaryPct === null) {
      return '<div style="display:flex;align-items:center;gap:6px;">' +
        (q.plan ? '<span class="cpa-afl-plan-chip">' + escapeHtml(q.plan) + '</span>' : '') +
        (canProbe ? '<button type="button" class="cpa-afl-mini-btn" ' + (busy ? 'disabled' : '') + ' data-afl-act="probe-quota" data-key="' + escapeHtml(key) + '">' + (busy ? '查询中...' : '查配额') + '</button>' : '') +
        '</div>';
    }

    if (compact) {
      var pct = q.primaryPct !== null ? q.primaryPct : q.secondaryPct;
      return '<div style="display:flex;align-items:center;gap:6px;min-width:136px;">' +
        (q.plan ? '<span class="cpa-afl-plan-chip">' + escapeHtml(q.plan) + '</span>' : '') +
        '<div class="cpa-afl-quota-track" style="flex:1;min-width:48px;"><div class="cpa-afl-quota-fill" style="width:' + pct + '%;background:' + quotaBarColor(pct) + ';"></div></div>' +
        '<span class="cpa-afl-mono" style="font-size:12px;width:34px;text-align:right;">' + pct + '%</span>' +
        probeBtn +
        '</div>';
    }

    var pctText = [];
    if (q.primaryPct !== null) pctText.push(escapeHtml(q.primaryLabel) + ' <strong>' + q.primaryPct + '%</strong>');
    if (q.secondaryPct !== null) pctText.push(escapeHtml(q.secondaryLabel) + ' ' + q.secondaryPct + '%');

    var barsHtml = '';
    if (q.primaryPct !== null && q.secondaryPct !== null) {
      barsHtml = '<div class="cpa-afl-quota-bars">' +
        '<div class="cpa-afl-quota-track" title="' + escapeHtml(q.primaryLabel) + ' 剩余 ' + q.primaryPct + '%"><div class="cpa-afl-quota-fill" style="width:' + q.primaryPct + '%;background:' + quotaBarColor(q.primaryPct) + ';"></div></div>' +
        '<div class="cpa-afl-quota-track" title="' + escapeHtml(q.secondaryLabel) + ' 剩余 ' + q.secondaryPct + '%"><div class="cpa-afl-quota-fill" style="width:' + q.secondaryPct + '%;background:' + quotaBarColor(q.secondaryPct) + ';"></div></div>' +
        '</div>';
    } else {
      var onlyPct = q.primaryPct !== null ? q.primaryPct : q.secondaryPct;
      barsHtml = '<div class="cpa-afl-quota-track"><div class="cpa-afl-quota-fill" style="width:' + onlyPct + '%;background:' + quotaBarColor(onlyPct) + ';"></div></div>';
    }

    return '<div class="cpa-afl-quota-box">' +
      '<div class="cpa-afl-quota-head">' +
        (q.plan ? '<span class="cpa-afl-plan-chip">' + escapeHtml(q.plan) + '</span>' : '<span></span>') +
        '<span class="cpa-afl-mono" style="color:var(--text-secondary,#4d4c52);font-size:11.5px;display:inline-flex;align-items:center;gap:3px;">' + pctText.join(' · ') + probeBtn + '</span>' +
      '</div>' +
      barsHtml +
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
    return '<div class="cpa-afl-health">' +
      '<div class="cpa-afl-bars">' + bars + '</div>' +
      '<span class="cpa-afl-mono" style="font-size:12px;white-space:nowrap;">' +
        '<span style="color:' + (ok > 0 ? 'var(--success-color,#1b7d52)' : 'var(--text-tertiary,#6a6970)') + ';">' + ok + '</span>' +
        '<span style="color:var(--text-tertiary,#6a6970);"> / </span>' +
        '<span style="color:' + (fail > 0 ? 'var(--error-color,#c43a2c)' : 'var(--text-tertiary,#6a6970)') + ';">' + fail + '</span>' +
      '</span></div>';
  }

  function renderExpandedDetail(f, colSpan) {
    var key = fileKey(f);
    var det = state.detailCache[f.name];
    var proxyVal = det && det.data && det.data.proxy_url ? det.data.proxy_url : (det && det.loading ? '读取中...' : '继承全局代理');
    var prefixVal = det && det.data && det.data.prefix ? det.data.prefix : (det && det.loading ? '读取中...' : '—');
    var cds = getActiveCooldowns(f);
    var q = extractQuotaSummary(f);

    var bannerHtml = '';
    if (f.status_message || needsSignIn(f)) {
      bannerHtml = '<div class="cpa-afl-exp-banner">' +
        '<span class="cpa-afl-mono" style="word-break:break-all;">' + escapeHtml(f.status_message || f.recovery_hint || '凭据需要重新登录') + '</span>' +
        '<div style="display:flex;gap:6px;">' +
          (f.tos_appeal_url ? '<a href="' + escapeHtml(f.tos_appeal_url) + '" target="_blank" rel="noopener" class="cpa-afl-btn">' + escapeHtml(f.tos_appeal_url_text || '申诉链接') + '</a>' : '') +
          (needsSignIn(f) ? '<button type="button" class="cpa-afl-btn primary" data-afl-act="relogin" data-key="' + escapeHtml(key) + '">重新登录恢复</button>' : '') +
        '</div></div>';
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

    var quotaDetailHtml = '';
    if (q && (q.primaryPct !== null || q.secondaryPct !== null)) {
      quotaDetailHtml = '<div style="display:flex;flex-direction:column;gap:8px;">' +
        (q.primaryPct !== null ? '<div><div style="display:flex;justify-content:space-between;margin-bottom:3px;"><span>' + escapeHtml(q.primaryLabel) + ' 窗口</span><strong class="cpa-afl-mono">' + q.primaryPct + '%</strong></div><div class="cpa-afl-quota-track"><div class="cpa-afl-quota-fill" style="width:' + q.primaryPct + '%;background:' + quotaBarColor(q.primaryPct) + ';"></div></div></div>' : '') +
        (q.secondaryPct !== null ? '<div><div style="display:flex;justify-content:space-between;margin-bottom:3px;"><span>' + escapeHtml(q.secondaryLabel) + ' 窗口</span><strong class="cpa-afl-mono">' + q.secondaryPct + '%</strong></div><div class="cpa-afl-quota-track"><div class="cpa-afl-quota-fill" style="width:' + q.secondaryPct + '%;background:' + quotaBarColor(q.secondaryPct) + ';"></div></div></div>' : '') +
        '</div>';
    } else {
      quotaDetailHtml = '<div style="color:var(--text-tertiary,#6a6970);">暂无已观测配额数据。</div>';
    }

    return '<tr class="cpa-afl-exp-row"><td colspan="' + colSpan + '">' +
      bannerHtml +
      '<div class="cpa-afl-exp-grid">' +
        '<div class="cpa-afl-exp-card">' +
          '<div class="cpa-afl-exp-title"><span>文件与路由配置</span>' +
            (!isRuntimeOnly(f) ? '<button type="button" class="cpa-afl-mini-btn" data-afl-act="edit" data-key="' + escapeHtml(key) + '">编辑属性</button>' : '') +
          '</div>' +
          '<div class="cpa-afl-kv">' +
            '<span class="cpa-afl-kv-k">文件名</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(f.name || '—') + ' (' + formatSize(f.size) + ')</span>' +
            '<span class="cpa-afl-kv-k">代理地址</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(proxyVal) + '</span>' +
            '<span class="cpa-afl-kv-k">模型前缀</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(prefixVal) + '</span>' +
            '<span class="cpa-afl-kv-k">完整备注</span><span class="cpa-afl-kv-v">' + escapeHtml(f.note || '—') + '</span>' +
            (f.project_id ? '<span class="cpa-afl-kv-k">Project ID</span><span class="cpa-afl-kv-v cpa-afl-mono">' + escapeHtml(f.project_id) + '</span>' : '') +
            (f.siwc_status && f.siwc_status !== 'off' ? '<span class="cpa-afl-kv-k">SIWC</span><span class="cpa-afl-kv-v">' + escapeHtml(f.siwc_status) + (f.siwc_expires_at ? ' · 到期 ' + escapeHtml(formatFullTime(f.siwc_expires_at)) : '') + '</span>' : '') +
            (f.last_refresh ? '<span class="cpa-afl-kv-k">上次刷新</span><span class="cpa-afl-kv-v">' + escapeHtml(formatFullTime(f.last_refresh)) + '</span>' : '') +
          '</div>' +
        '</div>' +
        '<div class="cpa-afl-exp-card">' +
          '<div class="cpa-afl-exp-title"><span>配额概览' + (q && q.plan ? ' (' + escapeHtml(q.plan) + ')' : '') + '</span>' +
            (supportsLiveQuotaProbe(f) ? '<button type="button" class="cpa-afl-mini-btn" data-afl-act="probe-quota" data-key="' + escapeHtml(key) + '">查询实时配额</button>' : '') +
          '</div>' +
          quotaDetailHtml +
        '</div>' +
        '<div class="cpa-afl-exp-card">' +
          '<div class="cpa-afl-exp-title"><span>冷却明细 (' + cds.length + ')</span>' +
            (cds.length > 0 && f.auth_index ? '<button type="button" class="cpa-afl-mini-btn" data-afl-act="reset-cd" data-key="' + escapeHtml(key) + '">一键重置</button>' : '') +
          '</div>' +
          cooldownListHtml +
        '</div>' +
      '</div>' +
      '</td></tr>';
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

    var filtered = getFilteredAndSorted();
    var totalPages = Math.max(1, Math.ceil(filtered.length / state.pageSize));
    if (state.page > totalPages) state.page = totalPages;
    var start = (state.page - 1) * state.pageSize;
    var pageItems = filtered.slice(start, start + state.pageSize);
    var compact = state.density === 'compact';
    var cols = state.columns;

    var colSpan = 4; // select+expand, account, status, actions
    if (cols.quota) colSpan++;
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

    var subbarHtml = '<div class="cpa-afl-subbar">' +
      '<div class="cpa-afl-subbar-group">' +
        '<span class="cpa-afl-mono">共 <strong>' + filtered.length + '</strong> 个账号' + (filtered.length !== state.files.length ? '（总计 ' + state.files.length + '）' : '') + '</span>' +
        '<span style="opacity:.5;">·</span>' +
        '<span>点击 ▸ 展开代理/配额/冷却详情，勾选支持 Shift 连选</span>' +
      '</div>' +
      '<div class="cpa-afl-subbar-group">' +
        '<div class="cpa-afl-pill-group" role="group" aria-label="行密度">' +
          '<button type="button" class="cpa-afl-pill ' + (state.density === 'standard' ? 'active' : '') + '" data-afl-density="standard">标准行</button>' +
          '<button type="button" class="cpa-afl-pill ' + (state.density === 'compact' ? 'active' : '') + '" data-afl-density="compact">超紧凑</button>' +
        '</div>' +
        '<div class="cpa-afl-col-wrap">' +
          '<button type="button" class="cpa-afl-col-btn" data-afl-col-menu="toggle">' + ICON_COLS + '<span>列设置</span></button>' +
          (state.colMenuOpen ? '<div class="cpa-afl-col-pop">' +
            '<label class="cpa-afl-col-item"><span>配额 / 套餐</span><input type="checkbox" class="cpa-afl-chk" data-afl-col="quota" ' + (cols.quota ? 'checked' : '') + '></label>' +
            '<label class="cpa-afl-col-item"><span>近期健康度</span><input type="checkbox" class="cpa-afl-chk" data-afl-col="health" ' + (cols.health ? 'checked' : '') + '></label>' +
            '<label class="cpa-afl-col-item"><span>调度 (优先/权重)</span><input type="checkbox" class="cpa-afl-chk" data-afl-col="schedule" ' + (cols.schedule ? 'checked' : '') + '></label>' +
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
      for (var r = 0; r < pageItems.length; r++) {
        var f = pageItems[r];
        var key = fileKey(f);
        var virtual = isRuntimeOnly(f);
        var isSel = !virtual && state.selected[f.name] === true;
        var isExp = state.expanded[key] === true;
        var id = getPrimaryIdentity(f);
        var prov = normalizeProvider(f.type || f.provider);
        var note = typeof f.note === 'string' ? f.note.trim() : '';
        var cds = getActiveCooldowns(f);
        var accent = isSel
          ? 'cpa-afl-accent-sel'
          : (needsSignIn(f) ? 'cpa-afl-accent-err' : ((cds.length > 0 || (f.unavailable && !f.disabled)) ? 'cpa-afl-accent-warn' : ''));

        var rowCls = 'cpa-afl-row' + (isSel ? ' is-selected' : '') + (f.disabled ? ' is-disabled' : '') + (accent ? ' ' + accent : '');
        var hasSched = (typeof f.priority === 'number' && f.priority !== 0) || (typeof f.weight === 'number' && f.weight !== 1);
        var pVal = typeof f.priority === 'number' ? f.priority : 0;
        var wVal = typeof f.weight === 'number' ? f.weight : 1;
        var tsRaw = f.modtime || f.updated_at || '';

        rowsHtml += '<tr class="' + rowCls + '" data-row-key="' + escapeHtml(key) + '">';

        // 1. Select + Expand
        rowsHtml += '<td class="no-dim" style="white-space:nowrap;width:58px;">' +
          '<div class="cpa-afl-sel-cell">' +
            (virtual
              ? '<span style="width:15px;text-align:center;color:var(--text-tertiary,#6a6970);" title="虚拟凭据不可勾选">—</span>'
              : '<input type="checkbox" class="cpa-afl-chk" data-afl-sel="' + escapeHtml(f.name) + '" ' + (isSel ? 'checked' : '') + ' aria-label="选择 ' + escapeHtml(f.name) + '">') +
            '<button type="button" class="cpa-afl-exp-btn" data-afl-exp="' + escapeHtml(key) + '" title="' + (isExp ? '收起详情' : '展开详情') + '">' +
              '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" style="transform:rotate(' + (isExp ? 90 : 0) + 'deg);transition:transform .14s ease;"><polyline points="9 18 15 12 9 6"/></svg>' +
            '</button>' +
          '</div></td>';

        // 2. Account / File (+ inline note on line 2)
        rowsHtml += '<td class="cpa-afl-id-cell">' +
          '<div class="cpa-afl-id-top">' +
            '<span class="cpa-afl-badge" style="' + providerStyle(prov) + '">' + escapeHtml(providerDisplay(prov)) + '</span>' +
            '<span class="cpa-afl-account' + (id.mono ? ' cpa-afl-mono' : '') + '" title="' + escapeHtml(id.primary) + '">' + escapeHtml(id.primary) + '</span>' +
            (virtual ? '<span class="cpa-afl-plan-chip">虚拟</span>' : '') +
            (compact && note ? '<span class="cpa-afl-note-inline" style="max-width:110px;" title="' + escapeHtml(note) + '">· ' + escapeHtml(note) + '</span>' : '') +
          '</div>' +
          (!compact && (id.secondary || note)
            ? '<div class="cpa-afl-subline">' +
                (id.secondary ? '<span class="cpa-afl-filename cpa-afl-mono" title="' + escapeHtml(f.name) + '">' + escapeHtml(id.secondary) + '</span>' : '') +
                (id.secondary && note ? '<span style="flex-shrink:0;">·</span>' : '') +
                (note ? '<span class="cpa-afl-note-inline" title="' + escapeHtml(note) + '">' + escapeHtml(note) + '</span>' : '') +
              '</div>'
            : '') +
          '</td>';

        // 3. Status
        rowsHtml += '<td style="white-space:nowrap;">' + renderStatusCell(f, compact) + '</td>';

        // 4. Quota
        if (cols.quota) {
          rowsHtml += '<td style="white-space:nowrap;">' + renderQuotaCell(f, compact) + '</td>';
        }

        // 5. Health
        if (cols.health) {
          rowsHtml += '<td style="white-space:nowrap;">' + renderHealthCell(f) + '</td>';
        }

        // 6. Schedule
        if (cols.schedule) {
          rowsHtml += '<td class="right cpa-afl-mono" style="white-space:nowrap;">' +
            (hasSched
              ? '<span class="cpa-afl-sched-chip">P' + pVal + ' · W' + wVal + '</span>'
              : '<span style="color:var(--text-tertiary,#6a6970);">P' + pVal + ' · W' + wVal + '</span>') +
            '</td>';
        }

        // 7. Updated
        if (cols.updated) {
          rowsHtml += '<td class="right cpa-afl-mono" style="white-space:nowrap;color:var(--text-tertiary,#6a6970);" title="' + escapeHtml(formatFullTime(tsRaw) + ' · ' + formatSize(f.size)) + '">' +
            escapeHtml(formatRelativeTime(tsRaw)) + '</td>';
        }

        // 8. Sticky Actions
        var stBusy = state.statusBusy[key] === true;
        var rfBusy = state.refreshBusy[key] === true;
        rowsHtml += '<td class="right sticky-right no-dim" style="white-space:nowrap;">' +
          '<div class="cpa-afl-actions">' +
            (!virtual
              ? '<button type="button" role="switch" aria-checked="' + (!f.disabled ? 'true' : 'false') + '" class="cpa-afl-switch" ' + (stBusy ? 'disabled' : '') + ' data-afl-act="toggle" data-key="' + escapeHtml(key) + '" title="' + (f.disabled ? '点击启用' : '点击禁用') + '"><span class="cpa-afl-switch-thumb"></span></button>'
              : '') +
            '<button type="button" class="cpa-afl-icon-btn" data-afl-act="models" data-key="' + escapeHtml(key) + '" title="查看支持模型">' + ICON_MODELS + '</button>' +
            (!virtual
              ? '<button type="button" class="cpa-afl-icon-btn" data-afl-act="edit" data-key="' + escapeHtml(key) + '" title="编辑前缀 / 代理 / 调度 / 备注">' + ICON_EDIT + '</button>' +
                '<button type="button" class="cpa-afl-icon-btn" ' + (f.disabled || rfBusy ? 'disabled' : '') + ' data-afl-act="refresh" data-key="' + escapeHtml(key) + '" title="手动刷新凭据"><span class="' + (rfBusy ? 'cpa-afl-spin' : '') + '" style="display:inline-flex;">' + ICON_REFRESH + '</span></button>' +
                '<button type="button" class="cpa-afl-icon-btn" data-afl-act="more" data-key="' + escapeHtml(key) + '" title="更多操作">' + ICON_MORE + '</button>'
              : '') +
          '</div></td>';

        rowsHtml += '</tr>';

        if (isExp) {
          rowsHtml += renderExpandedDetail(f, colSpan);
        }
      }

      bodyHtml = '<div class="cpa-afl-table-wrap"><table class="cpa-afl-table' + (compact ? ' is-compact' : '') + '">' +
        '<thead><tr>' +
          '<th style="width:58px;"><input type="checkbox" class="cpa-afl-chk" data-afl-sel-all="1" ' + (allPageChecked ? 'checked' : '') + ' aria-label="全选本页"></th>' +
          '<th class="sortable" data-afl-sort="az">账号 / 文件' + sortIndicator('az') + '</th>' +
          '<th class="sortable" data-afl-sort="problem">状态' + sortIndicator('problem') + '</th>' +
          (cols.quota ? '<th class="sortable" data-afl-sort="quota">配额 / 套餐' + sortIndicator('quota') + '</th>' : '') +
          (cols.health ? '<th>近期健康度</th>' : '') +
          (cols.schedule ? '<th class="right sortable" data-afl-sort="priority">调度' + sortIndicator('priority') + '</th>' : '') +
          (cols.updated ? '<th class="right sortable" data-afl-sort="updated">更新' + sortIndicator('updated') + '</th>' : '') +
          '<th class="right sticky-right">启用 &amp; 操作</th>' +
        '</tr></thead>' +
        '<tbody>' + rowsHtml + '</tbody>' +
        '</table></div>';
    }

    // Sticky batch bar inside list root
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
          '<button type="button" class="cpa-afl-btn" ' + (state.batchBusy ? 'disabled' : '') + ' data-afl-batch="download">批量下载</button>' +
          '<button type="button" class="cpa-afl-btn danger" ' + (state.batchBusy ? 'disabled' : '') + ' data-afl-batch="delete">批量删除</button>' +
        '</div></div>';
    }

    // Pagination footer
    var fromNum = filtered.length === 0 ? 0 : start + 1;
    var toNum = start + pageItems.length;
    var pageSizes = [20, 50, 100, 200];
    var footHtml = '<div class="cpa-afl-foot">' +
      '<div class="cpa-afl-subbar-group">' +
        '<span class="cpa-afl-mono">第 ' + fromNum + '–' + toNum + ' 条 / 共 ' + filtered.length + ' 条</span>' +
        '<div class="cpa-afl-pill-group">' +
          pageSizes.map(function (sz) {
            return '<button type="button" class="cpa-afl-pill cpa-afl-mono ' + (state.pageSize === sz ? 'active' : '') + '" data-afl-ps="' + sz + '">' + sz + '</button>';
          }).join('') +
        '</div>' +
      '</div>' +
      '<div class="cpa-afl-subbar-group">' +
        '<button type="button" class="cpa-afl-btn" ' + (state.page <= 1 ? 'disabled' : '') + ' data-afl-page="' + (state.page - 1) + '">上一页</button>' +
        '<span class="cpa-afl-mono">' + state.page + ' / ' + totalPages + '</span>' +
        '<button type="button" class="cpa-afl-btn" ' + (state.page >= totalPages ? 'disabled' : '') + ' data-afl-page="' + (state.page + 1) + '">下一页</button>' +
      '</div></div>';

    root.innerHTML = subbarHtml + bodyHtml + batchHtml + footHtml;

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
    var key = fileKey(f);
    el.innerHTML =
      '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="download" data-key="' + escapeHtml(key) + '">下载 JSON</button>' +
      (cds.length > 0 && f.auth_index ? '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="reset-cd" data-key="' + escapeHtml(key) + '">重置冷却</button>' : '') +
      (needsSignIn(f) ? '<button type="button" class="cpa-afl-menu-item" data-afl-menu-act="relogin" data-key="' + escapeHtml(key) + '">重新登录</button>' : '') +
      '<div class="cpa-afl-menu-sep"></div>' +
      '<button type="button" class="cpa-afl-menu-item danger" data-afl-menu-act="delete" data-key="' + escapeHtml(key) + '">删除认证文件</button>';

    var top = Math.min(window.innerHeight - el.offsetHeight - 12, state.openMenuRect.bottom + 4);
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

    if (m.type === 'models') {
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
      title = '编辑凭据属性';
      if (m.loading) {
        body = '<div style="color:var(--text-tertiary,#6a6970);">正在读取当前配置...</div>';
      } else {
        body = (m.error ? '<div class="cpa-afl-exp-banner" style="margin-bottom:0;">' + escapeHtml(m.error) + '</div>' : '') +
          '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px;">' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">优先级 (priority)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="priority" type="number" placeholder="留空清除" value="' + escapeHtml(m.form.priority) + '"></label>' +
            '<label style="display:flex;flex-direction:column;gap:4px;"><span style="font-weight:600;">权重 (weight)</span><input class="cpa-afl-input cpa-afl-mono" data-afl-edit-field="weight" type="number" min="1" placeholder="默认 1" value="' + escapeHtml(m.form.weight) + '"></label>' +
          '</div>' +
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
    } else if (m.type === 'relogin') {
      title = 'OAuth 重新登录恢复';
      if (m.loading) {
        body = '<div style="color:var(--text-tertiary,#6a6970);">正在生成授权链接...</div>';
      } else if (m.error) {
        body = '<div style="color:var(--error-color,#c43a2c);">' + escapeHtml(m.error) + '</div>';
      } else {
        body = '<div>请在新窗口打开以下 OAuth 链接完成重新登录，完成后刷新列表即可恢复：</div>' +
          '<div class="cpa-afl-mono" style="padding:8px 10px;border-radius:8px;background:var(--bg-secondary,#efece5);word-break:break-all;font-size:11.5px;">' + escapeHtml(m.url) + '</div>';
        foot = '<button type="button" class="cpa-afl-btn" data-afl-copy="' + escapeHtml(m.url) + '">复制链接</button>' +
          '<a class="cpa-afl-btn primary" href="' + escapeHtml(m.url) + '" target="_blank" rel="noopener">打开登录页</a>' +
          '<button type="button" class="cpa-afl-btn" data-afl-modal-close="1">关闭</button>';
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
        var pageItems = filtered.slice(start, start + state.pageSize);
        if (bAct === 'select-page') {
          pageItems.forEach(function (f) { if (!isRuntimeOnly(f)) state.selected[f.name] = true; });
          renderListRoot();
        } else if (bAct === 'select-filtered') {
          filtered.forEach(function (f) { if (!isRuntimeOnly(f)) state.selected[f.name] = true; });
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
        else if (act === 'models') openModelsModal(f);
        else if (act === 'edit') openEditModal(f);
        else if (act === 'refresh') manualRefreshFile(f);
        else if (act === 'reset-cd') resetCooldownFile(f);
        else if (act === 'probe-quota') probeLiveQuota(f);
        else if (act === 'relogin') startReloginFlow(f);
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
        var pageItems = filtered.slice(start, start + state.pageSize);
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

    // Overflow menu click
    var menuItem = target.closest('[data-afl-menu-act]');
    if (menuItem) {
      var mAct = menuItem.getAttribute('data-afl-menu-act');
      var mf = findFileByKey(menuItem.getAttribute('data-key'));
      state.openMenuKey = '';
      state.openMenuRect = null;
      renderOverflowMenu();
      if (!mf) return;
      if (mAct === 'download') downloadFile(mf.name);
      else if (mAct === 'reset-cd') resetCooldownFile(mf);
      else if (mAct === 'relogin') startReloginFlow(mf);
      else if (mAct === 'delete') {
        state.modal = { type: 'confirm-delete', names: [mf.name] };
        renderModal();
      }
      return;
    }

    // Modal clicks
    if (target.id === 'cpa-afl-modal-bg' || target.closest('[data-afl-modal-close="1"]')) {
      state.modal = null;
      renderModal();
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
      state.modal = null;
      renderModal();
      deleteFilesByNames(namesToDel);
      return;
    }

    // Close popovers on outside click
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
    }
  });

  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape') {
      if (state.modal) { state.modal = null; renderModal(); }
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
