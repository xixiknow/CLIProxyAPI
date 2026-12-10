package api

import (
	"bytes"
	"strings"
)

const managementSIWCUIScriptMarker = `id="cpa-codex-siwc-ui"`

const managementSIWCUIScript = `<script id="cpa-codex-siwc-ui">
(function () {
  if (window.__cpaCodexSIWCUILoaded) return;
  window.__cpaCodexSIWCUILoaded = true;

  var STORAGE_KEY_OPEN = 'cpa_codex_siwc_panel_open';
  var state = {
    apiBase: '',
    authHeader: '',
    authValue: '',
    loaded: false,
    loading: false,
    saving: {},
    allowCodexClients: false,
    estimateCacheWrite: false,
    statusText: '',
    statusError: false,
    open: false
  };

  try {
    state.open = localStorage.getItem(STORAGE_KEY_OPEN) === '1';
  } catch (e) {}

  function extractBaseFromURL(rawUrl) {
    if (!rawUrl || typeof rawUrl !== 'string') return null;
    var m = rawUrl.match(/^(https?:\/\/[^\/]+)?(.*?)(\/v(?:0|8)\/management(?:\/|$))/i);
    if (!m) return null;
    return (m[1] || '') + (m[2] || '');
  }

  function isManagementURL(rawUrl) {
    return extractBaseFromURL(rawUrl) !== null;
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
    ensureMounted();
    if (changed || !state.loaded) {
      loadConfig();
    }
  }

  // Intercept XMLHttpRequest (used by Axios in Management Center)
  var origOpen = XMLHttpRequest.prototype.open;
  var origSetHeader = XMLHttpRequest.prototype.setRequestHeader;
  XMLHttpRequest.prototype.open = function (method, url) {
    this.__cpaUrl = typeof url === 'string' ? url : '';
    return origOpen.apply(this, arguments);
  };
  XMLHttpRequest.prototype.setRequestHeader = function (name, value) {
    try {
      if (this.__cpaUrl && isManagementURL(this.__cpaUrl)) {
        captureAuth(this.__cpaUrl, name, value);
      }
    } catch (e) {}
    return origSetHeader.apply(this, arguments);
  };

  // Intercept fetch as well
  var nativeFetch = typeof window.fetch === 'function' ? window.fetch.bind(window) : null;
  if (nativeFetch) {
    window.fetch = function (input, init) {
      try {
        var url = typeof input === 'string' ? input : (input && input.url ? input.url : '');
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
      return nativeFetch.apply(window, arguments);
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

  function isDarkTheme() {
    var root = document.documentElement;
    var body = document.body;
    var attr = (root && (root.getAttribute('data-theme') || root.getAttribute('data-color-scheme'))) || '';
    if (attr) return attr.toLowerCase().indexOf('dark') !== -1;
    if (root && root.classList && root.classList.contains('dark')) return true;
    if (body && body.classList && body.classList.contains('dark')) return true;
    if (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) return true;
    return false;
  }

  var rootEl = null;
  var styleEl = null;

  function ensureStyles() {
    if (styleEl) return;
    styleEl = document.createElement('style');
    styleEl.id = 'cpa-codex-siwc-ui-style';
    styleEl.textContent = [
      '#cpa-siwc-root{position:fixed;right:20px;bottom:20px;z-index:9999;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;font-size:13px;}',
      '#cpa-siwc-root .siwc-fab{display:inline-flex;align-items:center;gap:8px;padding:8px 14px;border-radius:999px;border:1px solid var(--siwc-border);background:var(--siwc-bg);color:var(--siwc-fg);box-shadow:0 6px 20px rgba(0,0,0,.16);cursor:pointer;font-weight:600;transition:transform .12s ease,box-shadow .12s ease;}',
      '#cpa-siwc-root .siwc-fab:hover{transform:translateY(-1px);box-shadow:0 8px 24px rgba(0,0,0,.22);}',
      '#cpa-siwc-root .siwc-dot{width:8px;height:8px;border-radius:50%;background:#9ca3af;}',
      '#cpa-siwc-root .siwc-dot.on{background:#10b981;box-shadow:0 0 0 3px rgba(16,185,129,.22);}',
      '#cpa-siwc-root .siwc-card{width:340px;max-width:calc(100vw - 32px);border-radius:12px;border:1px solid var(--siwc-border);background:var(--siwc-bg);color:var(--siwc-fg);box-shadow:0 12px 32px rgba(0,0,0,.24);overflow:hidden;}',
      '#cpa-siwc-root .siwc-hdr{display:flex;align-items:center;justify-content:space-between;padding:12px 14px;border-bottom:1px solid var(--siwc-border);font-weight:600;font-size:14px;}',
      '#cpa-siwc-root .siwc-hdr-actions{display:flex;align-items:center;gap:6px;}',
      '#cpa-siwc-root .siwc-icon-btn{border:none;background:transparent;color:var(--siwc-muted);cursor:pointer;padding:2px 6px;border-radius:6px;font-size:14px;line-height:1;}',
      '#cpa-siwc-root .siwc-icon-btn:hover{background:var(--siwc-hover);color:var(--siwc-fg);}',
      '#cpa-siwc-root .siwc-body{padding:12px 14px;display:flex;flex-direction:column;gap:12px;}',
      '#cpa-siwc-root .siwc-row{display:flex;align-items:flex-start;justify-content:space-between;gap:12px;}',
      '#cpa-siwc-root .siwc-meta{flex:1;min-width:0;}',
      '#cpa-siwc-root .siwc-title{font-weight:600;line-height:1.35;}',
      '#cpa-siwc-root .siwc-key{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:11px;color:var(--siwc-muted);margin-top:2px;word-break:break-all;}',
      '#cpa-siwc-root .siwc-desc{font-size:12px;color:var(--siwc-muted);margin-top:3px;line-height:1.4;}',
      '#cpa-siwc-root .siwc-switch{position:relative;width:42px;height:24px;flex:0 0 42px;border-radius:999px;border:none;background:#9ca3af;cursor:pointer;transition:background .15s ease;padding:0;margin-top:2px;}',
      '#cpa-siwc-root .siwc-switch.on{background:#10b981;}',
      '#cpa-siwc-root .siwc-switch:disabled{opacity:.55;cursor:wait;}',
      '#cpa-siwc-root .siwc-switch::after{content:"";position:absolute;top:3px;left:3px;width:18px;height:18px;border-radius:50%;background:#fff;box-shadow:0 1px 3px rgba(0,0,0,.28);transition:transform .15s ease;}',
      '#cpa-siwc-root .siwc-switch.on::after{transform:translateX(18px);}',
      '#cpa-siwc-root .siwc-foot{padding:8px 14px;border-top:1px solid var(--siwc-border);font-size:12px;min-height:18px;color:var(--siwc-muted);display:flex;align-items:center;justify-content:space-between;}',
      '#cpa-siwc-root .siwc-foot.err{color:#ef4444;}',
      '#cpa-siwc-root .siwc-foot.ok{color:#10b981;}'
    ].join('');
    document.head.appendChild(styleEl);
  }

  function applyThemeVars() {
    if (!rootEl) return;
    if (isDarkTheme()) {
      rootEl.style.setProperty('--siwc-bg', '#18181b');
      rootEl.style.setProperty('--siwc-fg', '#f4f4f5');
      rootEl.style.setProperty('--siwc-muted', '#a1a1aa');
      rootEl.style.setProperty('--siwc-border', '#27272a');
      rootEl.style.setProperty('--siwc-hover', '#27272a');
    } else {
      rootEl.style.setProperty('--siwc-bg', '#ffffff');
      rootEl.style.setProperty('--siwc-fg', '#18181b');
      rootEl.style.setProperty('--siwc-muted', '#71717a');
      rootEl.style.setProperty('--siwc-border', '#e4e4e7');
      rootEl.style.setProperty('--siwc-hover', '#f4f4f5');
    }
  }

  function ensureMounted() {
    if (!document.body) {
      document.addEventListener('DOMContentLoaded', ensureMounted, { once: true });
      return;
    }
    ensureStyles();
    if (!rootEl) {
      rootEl = document.createElement('div');
      rootEl.id = 'cpa-siwc-root';
      document.body.appendChild(rootEl);
      if (typeof MutationObserver === 'function' && document.documentElement) {
        new MutationObserver(function () { applyThemeVars(); }).observe(document.documentElement, {
          attributes: true,
          attributeFilter: ['class', 'data-theme', 'data-color-scheme']
        });
      }
    }
    render();
  }

  function setStatus(msg, isErr) {
    state.statusText = msg || '';
    state.statusError = !!isErr;
    render();
  }

  function loadConfig() {
    if (!state.authHeader || !state.authValue || !nativeFetch || state.loading) return;
    state.loading = true;
    render();
    nativeFetch(apiURL('/v8/management/config/oauth/providers/codex'), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      if (resp.status === 401 || resp.status === 403) {
        state.loaded = false;
        state.authValue = '';
        if (rootEl) rootEl.style.display = 'none';
        return null;
      }
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      state.loading = false;
      if (!data) return;
      state.allowCodexClients = Boolean(data['allow-siwc-for-codex-clients']);
      state.estimateCacheWrite = Boolean(data['estimate-siwc-cache-write-tokens']);
      state.loaded = true;
      if (rootEl) rootEl.style.display = '';
      setStatus('已同步配置', false);
    }).catch(function (err) {
      state.loading = false;
      setStatus('读取失败: ' + (err && err.message ? err.message : err), true);
    });
  }

  function toggleSetting(field, stateProp) {
    if (state.saving[field]) return;
    var nextVal = !state[stateProp];
    state.saving[field] = true;
    state[stateProp] = nextVal;
    setStatus('保存中...', false);

    nativeFetch(apiURL('/v8/management/config/oauth/providers/codex/' + field), {
      method: 'PUT',
      headers: authHeaders({
        'Content-Type': 'application/json',
        'Accept': 'application/json'
      }),
      body: JSON.stringify(nextVal)
    }).then(function (resp) {
      if (!resp.ok) {
        return resp.text().then(function (t) {
          throw new Error('HTTP ' + resp.status + (t ? ' ' + t.slice(0, 120) : ''));
        });
      }
      return resp.json();
    }).then(function () {
      state.saving[field] = false;
      setStatus('已保存并生效', false);
    }).catch(function (err) {
      state.saving[field] = false;
      state[stateProp] = !nextVal;
      setStatus('保存失败: ' + (err && err.message ? err.message : err), true);
    });
  }

  function setOpen(open) {
    state.open = !!open;
    try { localStorage.setItem(STORAGE_KEY_OPEN, state.open ? '1' : '0'); } catch (e) {}
    if (state.open) loadConfig();
    render();
  }

  function render() {
    if (!rootEl || !state.authValue) return;
    applyThemeVars();
    rootEl.style.display = '';

    if (!state.open) {
      var anyOn = state.allowCodexClients || state.estimateCacheWrite;
      rootEl.innerHTML = '';
      var fab = document.createElement('button');
      fab.type = 'button';
      fab.className = 'siwc-fab';
      fab.setAttribute('aria-label', 'Open Codex SIWC Settings');
      fab.innerHTML = '<span class="siwc-dot' + (anyOn ? ' on' : '') + '"></span><span>Codex SIWC 开关</span>';
      fab.addEventListener('click', function () { setOpen(true); });
      rootEl.appendChild(fab);
      return;
    }

    rootEl.innerHTML = '';
    var card = document.createElement('div');
    card.className = 'siwc-card';

    var hdr = document.createElement('div');
    hdr.className = 'siwc-hdr';
    var title = document.createElement('span');
    title.textContent = 'Codex SIWC 开关';
    var actions = document.createElement('div');
    actions.className = 'siwc-hdr-actions';

    var refreshBtn = document.createElement('button');
    refreshBtn.type = 'button';
    refreshBtn.className = 'siwc-icon-btn';
    refreshBtn.title = '刷新';
    refreshBtn.textContent = '↻';
    refreshBtn.addEventListener('click', function () { loadConfig(); });

    var closeBtn = document.createElement('button');
    closeBtn.type = 'button';
    closeBtn.className = 'siwc-icon-btn';
    closeBtn.title = '收起';
    closeBtn.textContent = '✕';
    closeBtn.addEventListener('click', function () { setOpen(false); });

    actions.appendChild(refreshBtn);
    actions.appendChild(closeBtn);
    hdr.appendChild(title);
    hdr.appendChild(actions);
    card.appendChild(hdr);

    var body = document.createElement('div');
    body.className = 'siwc-body';

    var items = [
      {
        field: 'allow-siwc-for-codex-clients',
        prop: 'allowCodexClients',
        title: '允许 Codex 客户端走 SIWC',
        desc: '开启后 Codex CLI / TUI / Desktop / ACP 请求也会走 SIWC（图片接口除外）'
      },
      {
        field: 'estimate-siwc-cache-write-tokens',
        prop: 'estimateCacheWrite',
        title: 'SIWC 估算写缓存 Token',
        desc: '上游返回 0 时按 prompt_cache_key 估算 cache_write_tokens'
      }
    ];

    items.forEach(function (item) {
      var row = document.createElement('div');
      row.className = 'siwc-row';

      var meta = document.createElement('div');
      meta.className = 'siwc-meta';

      var t = document.createElement('div');
      t.className = 'siwc-title';
      t.textContent = item.title;

      var k = document.createElement('div');
      k.className = 'siwc-key';
      k.textContent = item.field;

      var d = document.createElement('div');
      d.className = 'siwc-desc';
      d.textContent = item.desc;

      meta.appendChild(t);
      meta.appendChild(k);
      meta.appendChild(d);

      var sw = document.createElement('button');
      sw.type = 'button';
      sw.role = 'switch';
      sw.setAttribute('aria-checked', state[item.prop] ? 'true' : 'false');
      sw.setAttribute('data-siwc-field', item.field);
      sw.className = 'siwc-switch' + (state[item.prop] ? ' on' : '');
      sw.disabled = Boolean(state.loading || state.saving[item.field]);
      sw.addEventListener('click', function () {
        toggleSetting(item.field, item.prop);
      });

      row.appendChild(meta);
      row.appendChild(sw);
      body.appendChild(row);
    });

    card.appendChild(body);

    var foot = document.createElement('div');
    foot.className = 'siwc-foot' + (state.statusError ? ' err' : (state.statusText ? ' ok' : ''));
    foot.textContent = state.statusText || 'oauth.providers.codex';
    card.appendChild(foot);

    rootEl.appendChild(card);
  }
})();
</script>`

// injectManagementSIWCControls injects the Codex SIWC toggle widget into management.html
// right after <head> (falling back to before the final </body> or appending) so XHR/fetch hooks
// install before app scripts run and cannot match literal "</head>" strings inside JS/CSS bundles.
func injectManagementSIWCControls(html []byte) []byte {
	if len(html) == 0 || bytes.Contains(html, []byte(managementSIWCUIScriptMarker)) {
		return html
	}
	lower := strings.ToLower(string(html))
	if headIdx := strings.Index(lower, "<head>"); headIdx >= 0 {
		insertAt := headIdx + len("<head>")
		out := make([]byte, 0, len(html)+len(managementSIWCUIScript)+2)
		out = append(out, html[:insertAt]...)
		out = append(out, '\n')
		out = append(out, managementSIWCUIScript...)
		out = append(out, '\n')
		out = append(out, html[insertAt:]...)
		return out
	}
	if bodyIdx := strings.LastIndex(lower, "</body>"); bodyIdx >= 0 {
		out := make([]byte, 0, len(html)+len(managementSIWCUIScript)+1)
		out = append(out, html[:bodyIdx]...)
		out = append(out, managementSIWCUIScript...)
		out = append(out, '\n')
		out = append(out, html[bodyIdx:]...)
		return out
	}
	out := make([]byte, 0, len(html)+len(managementSIWCUIScript)+1)
	out = append(out, html...)
	out = append(out, '\n')
	out = append(out, managementSIWCUIScript...)
	return out
}
