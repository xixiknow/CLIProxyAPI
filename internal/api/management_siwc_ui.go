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

  var MARKER_ATTR = 'data-cpa-siwc-field';
  var ITEMS = [
    {
      field: 'allow-siwc-for-codex-clients',
      prop: 'allowCodexClients',
      id: 'cfg-field-codexAllowSIWCForCodexClients',
      title: '允许 Codex 客户端走 SIWC',
      desc: '开启后 Codex CLI / TUI / Desktop / ACP 请求也会走 SIWC（图片接口除外）。对应配置：oauth.providers.codex.allow-siwc-for-codex-clients。'
    },
    {
      field: 'estimate-siwc-cache-write-tokens',
      prop: 'estimateCacheWrite',
      id: 'cfg-field-codexEstimateSIWCCacheWriteTokens',
      title: 'SIWC 估算写缓存 Token',
      desc: '上游返回 0 时按 prompt_cache_key 估算 cache_write_tokens。对应配置：oauth.providers.codex.estimate-siwc-cache-write-tokens。'
    }
  ];

  var state = {
    apiBase: '',
    authHeader: '',
    authValue: '',
    loaded: false,
    loading: false,
    saving: {},
    allowCodexClients: false,
    estimateCacheWrite: false,
    statusByField: {}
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
    if (changed || !state.loaded) {
      loadConfig();
    }
    scheduleMount();
  }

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

  var styleEl = null;
  function ensureStyles() {
    if (styleEl || !document.head) return;
    styleEl = document.createElement('style');
    styleEl.id = 'cpa-codex-siwc-ui-style';
    styleEl.textContent = [
      '.cpa-siwc-status{margin-top:4px;font-size:12px;color:var(--text-tertiary,#6a6970);}',
      '.cpa-siwc-status.ok{color:var(--success-color,#1b7d52);}',
      '.cpa-siwc-status.err{color:var(--error-color,#c43a2c);}'
    ].join('');
    document.head.appendChild(styleEl);
  }

  function loadConfig() {
    if (!state.authHeader || !state.authValue || !nativeFetch || state.loading) return;
    state.loading = true;
    syncMountedRows();
    nativeFetch(apiURL('/v8/management/config/oauth/providers/codex'), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      if (resp.status === 401 || resp.status === 403) {
        state.loaded = false;
        state.authValue = '';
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
      syncMountedRows();
    }).catch(function (err) {
      state.loading = false;
      ITEMS.forEach(function (item) {
        state.statusByField[item.field] = {
          text: '读取失败: ' + (err && err.message ? err.message : err),
          err: true
        };
      });
      syncMountedRows();
    });
  }

  function toggleSetting(field, stateProp, nextVal) {
    if (state.saving[field]) return;
    var prevVal = state[stateProp];
    state.saving[field] = true;
    state[stateProp] = nextVal;
    state.statusByField[field] = { text: '保存中...', err: false };
    syncMountedRows();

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
      state.statusByField[field] = { text: '已保存并即时生效', err: false };
      syncMountedRows();
    }).catch(function (err) {
      state.saving[field] = false;
      state[stateProp] = prevVal;
      state.statusByField[field] = {
        text: '保存失败: ' + (err && err.message ? err.message : err),
        err: true
      };
      syncMountedRows();
    });
  }

  function findCodexAnchorRow() {
    return document.getElementById('cfg-field-codexResponseSteering')
      || document.getElementById('cfg-field-codexOrphanDelegationCompatibility')
      || document.getElementById('cfg-field-codexDisableCloaking');
  }

  function buildNativeToggleRow(anchorRow, item) {
    var row = document.createElement('div');
    row.id = item.id;
    row.className = anchorRow.className;
    row.setAttribute(MARKER_ATTR, item.field);

    var anchorCopy = anchorRow.querySelector('[class*="Field-module__rowCopy___"]');
    var anchorLabelLine = anchorRow.querySelector('[class*="Field-module__rowLabelLine___"]');
    var anchorLabel = anchorRow.querySelector('[class*="Field-module__rowLabel___"]');
    var anchorDesc = anchorRow.querySelector('[class*="Field-module__rowDescription___"]');
    var anchorControl = anchorRow.querySelector('[class*="Field-module__rowControl___"]');
    var anchorSwitchRoot = anchorRow.querySelector('[class*="ToggleSwitch-module__root___"]');
    var anchorTrack = anchorRow.querySelector('[class*="ToggleSwitch-module__track___"]');
    var anchorThumb = anchorRow.querySelector('[class*="ToggleSwitch-module__thumb___"]');

    var copy = document.createElement('div');
    if (anchorCopy) copy.className = anchorCopy.className;

    var labelLine = document.createElement('div');
    if (anchorLabelLine) labelLine.className = anchorLabelLine.className;

    var inputId = 'cpa-siwc-input-' + item.field;
    var label = document.createElement('label');
    label.setAttribute('for', inputId);
    if (anchorLabel) label.className = anchorLabel.className;
    label.textContent = item.title;
    labelLine.appendChild(label);
    copy.appendChild(labelLine);

    var desc = document.createElement('div');
    if (anchorDesc) {
      desc.className = anchorDesc.className.replace(/\bvisually-hidden-focusable\b/g, '').trim();
    } else {
      desc.style.fontSize = '12px';
      desc.style.color = 'var(--text-secondary, #4d4c52)';
      desc.style.marginTop = '4px';
    }
    desc.textContent = item.desc;
    copy.appendChild(desc);

    var statusEl = document.createElement('div');
    statusEl.className = 'cpa-siwc-status';
    statusEl.setAttribute('data-cpa-siwc-status', item.field);
    copy.appendChild(statusEl);

    var control = document.createElement('div');
    if (anchorControl) control.className = anchorControl.className;

    var swLabel = document.createElement('label');
    if (anchorSwitchRoot) {
      swLabel.className = anchorSwitchRoot.className.replace(/\S*ToggleSwitch-module__disabled___\S*/g, '').trim();
    }
    swLabel.setAttribute('data-cpa-siwc-switch-root', item.field);

    var checkbox = document.createElement('input');
    checkbox.id = inputId;
    checkbox.type = 'checkbox';
    checkbox.setAttribute('data-siwc-field', item.field);
    checkbox.checked = Boolean(state[item.prop]);
    checkbox.disabled = Boolean(state.loading || state.saving[item.field] || !state.authValue);
    checkbox.addEventListener('change', function (e) {
      toggleSetting(item.field, item.prop, Boolean(e.target.checked));
    });

    var track = document.createElement('span');
    if (anchorTrack) track.className = anchorTrack.className;
    var thumb = document.createElement('span');
    if (anchorThumb) thumb.className = anchorThumb.className;
    track.appendChild(thumb);

    swLabel.appendChild(checkbox);
    swLabel.appendChild(track);
    control.appendChild(swLabel);

    row.appendChild(copy);
    row.appendChild(control);
    return row;
  }

  function syncMountedRows() {
    ITEMS.forEach(function (item) {
      var input = document.querySelector('input[data-siwc-field="' + item.field + '"]');
      if (input) {
        input.checked = Boolean(state[item.prop]);
        input.disabled = Boolean(state.loading || state.saving[item.field] || !state.authValue);
      }
      var statusEl = document.querySelector('[data-cpa-siwc-status="' + item.field + '"]');
      if (statusEl) {
        var st = state.statusByField[item.field];
        statusEl.textContent = st && st.text ? st.text : '';
        statusEl.className = 'cpa-siwc-status' + (st && st.text ? (st.err ? ' err' : ' ok') : '');
      }
    });
  }

  function tryMount() {
    if (!document.body) return;
    var anchorRow = findCodexAnchorRow();
    if (!anchorRow || !anchorRow.parentElement) return;
    ensureStyles();

    var listEl = anchorRow.parentElement;
    var insertedAny = false;
    var insertAfter = anchorRow;
    ITEMS.forEach(function (item) {
      var existing = listEl.querySelector('[' + MARKER_ATTR + '="' + item.field + '"]');
      if (existing) {
        insertAfter = existing;
        return;
      }
      var row = buildNativeToggleRow(anchorRow, item);
      if (insertAfter.nextSibling) {
        listEl.insertBefore(row, insertAfter.nextSibling);
      } else {
        listEl.appendChild(row);
      }
      insertAfter = row;
      insertedAny = true;
    });

    if (insertedAny && state.authValue && !state.loaded && !state.loading) {
      loadConfig();
    }
    syncMountedRows();
  }

  var rafScheduled = false;
  function scheduleMount() {
    if (rafScheduled) return;
    rafScheduled = true;
    var run = function () {
      rafScheduled = false;
      tryMount();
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
    tryMount();
    if (typeof MutationObserver === 'function') {
      new MutationObserver(scheduleMount).observe(document.body, { childList: true, subtree: true });
    }
  }

  startObserver();
})();
</script>`

// injectManagementSIWCControls injects the Codex SIWC toggle rows into the /config
// visual editor's Codex section right after <head> so XHR/fetch hooks install before app scripts run.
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
