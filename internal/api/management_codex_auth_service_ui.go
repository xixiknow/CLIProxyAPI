package api

import (
	"bytes"
	"strings"
)

const managementCodexAuthServiceUIScriptMarker = `id="cpa-codex-auth-service-ui"`

const managementCodexAuthServiceUIScript = `<script id="cpa-codex-auth-service-ui">
(function () {
  if (window.__cpaCodexAuthServiceUILoaded) return;
  window.__cpaCodexAuthServiceUILoaded = true;

  var STAGE_LABELS = {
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
    verifying_identity: 'OIDC/JWKS 验签与身份核对',
    saving_credential: '保存凭据并加载',
    binding_siwc: '写入 SIWC 绑定',
    siwc_authorizing: 'SIWC：初始化授权',
    siwc_identifying: 'SIWC：提交账号',
    siwc_verifying_password: 'SIWC：验证密码',
    siwc_issuing_mfa: 'SIWC：发起 MFA',
    siwc_verifying_mfa: 'SIWC：验证 TOTP',
    siwc_selecting_workspace: 'SIWC：选择工作区',
    siwc_granting_consent: 'SIWC：确认 Agent 授权',
    siwc_capturing_callback: 'SIWC：捕获回调',
    siwc_exchanging_token: 'SIWC：换取 Token',
    siwc_verifying_identity: 'SIWC：验签核对身份',
    siwc_binding_siwc: 'SIWC：写入绑定'
  };
  var PROXY_MODE_LABELS = {
    direct: '直连 (proxy: null)',
    global_proxy: '全局 proxy-url',
    credential_proxy: '凭证绑定代理',
    session_proxy: '本次登录代理'
  };

  var state = {
    apiBase: '',
    authHeader: '',
    authValue: '',
    configLoaded: false,
    loadingConfig: false,
    savingConfig: false,
    checkingHealth: false,
    configured: false,
    globalProxyConfigured: false,
    configForm: {
      base_url: 'http://127.0.0.1:8788',
      service_token: '',
      clear_service_token: false,
      service_token_file: '',
      workspace_policy: 'auto',
      auto_relogin_enabled: false,
      auto_relogin_interval_seconds: 60,
      auto_relogin_max_concurrency: 2,
      has_service_token: false
    },
    configStatusText: '',
    configStatusErr: false,
    healthText: '',
    healthOk: null,

    // Managed auto-relogin accounts state
    accountsLoaded: false,
    accountsLoading: false,
    accounts: [],
    accountsError: '',
    accountsGlobalPausedUntil: '',
    accountsNotice: '',
    accountsNoticeErr: false,
    accountsTriggeringSweep: false,
    editingAccountId: '',
    editAccountForm: {
      password: '',
      mfa_secret: ''
    },
    showVaultBatchImport: false,
    vaultBatchText: '',
    vaultBatchBusy: false,
    vaultBatchStatusText: '',
    vaultBatchStatusErr: false,

    // Codex OAuth modal state
    modalMode: 'browser', // 'browser' | 'auto'
    autoSubTab: 'single', // 'single' | 'batch'
    showInlineConfig: false,

    // Single login state
    singleForm: {
      email: '',
      password: '',
      mfa_secret: '',
      workspace_policy: 'auto',
      expected_account_id: '',
      login_codex: true,
      bind_siwc: false,
      save_for_auto_relogin: true
    },
    singleBusy: false,
    singleState: '',
    singleTaskId: '',
    singleStage: '',
    singleProxyMode: '',
    singleResult: null,
    singleStatusText: '',
    singleStatusErr: false,

    // Batch login state
    batchText: '',
    batchConcurrency: 3,
    batchWorkspacePolicy: 'auto',
    batchLoginCodex: true,
    batchBindSIWC: false,
    batchSaveForAutoRelogin: true,
    batchRunning: false,
    batchStopped: false,
    batchItems: [], // { id, lineNo, email, password, mfa_secret, expected_account_id, status, stage, state, taskId, proxyMode, authId, accountId, planType, siwcBound, siwcError, error }

    // SIWC Bind modal state (existing Codex credentials or standalone SIWC)
    siwcModalMode: 'browser', // 'browser' | 'browser_standalone' | 'auto'
    siwcSubTab: 'single',     // 'single' | 'batch'
    siwcShowInlineConfig: false,
    siwcTargets: [],
    siwcTargetsLoaded: false,
    siwcTargetsLoading: false,
    siwcSingleForm: {
      name: '',
      email: '',
      password: '',
      mfa_secret: '',
      workspace_policy: 'auto',
      agent_name: '',
      save_for_auto_relogin: true
    },
    siwcBrowserStandalone: {
      loading: false,
      url: '',
      state: '',
      callbackUrl: '',
      submitting: false,
      result: null,
      statusText: '',
      statusErr: false
    },
    siwcSingleBusy: false,
    siwcSingleState: '',
    siwcSingleTaskId: '',
    siwcSingleStage: '',
    siwcSingleProxyMode: '',
    siwcSingleResult: null,
    siwcSingleStatusText: '',
    siwcSingleStatusErr: false,
    siwcBatchText: '',
    siwcBatchConcurrency: 3,
    siwcBatchAgentName: '',
    siwcBatchSaveForAutoRelogin: true,
    siwcBatchRunning: false,
    siwcBatchStopped: false,
    siwcBatchItems: []
  };

  var singlePollTimer = null;
  var batchPollTimers = {};
  var batchSeq = 0;
  var siwcSinglePollTimer = null;
  var siwcStandaloneBrowserPollTimer = null;
  var siwcBatchPollTimers = {};
  var siwcBatchSeq = 0;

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
    if (changed || !state.configLoaded) {
      loadConfig();
    }
    scheduleSync();
  }

  var origOpen = XMLHttpRequest.prototype.open;
  var origSetHeader = XMLHttpRequest.prototype.setRequestHeader;
  XMLHttpRequest.prototype.open = function (method, url) {
    this.__cpaAuthSvcUrl = typeof url === 'string' ? url : '';
    return origOpen.apply(this, arguments);
  };
  XMLHttpRequest.prototype.setRequestHeader = function (name, value) {
    try {
      if (this.__cpaAuthSvcUrl && isManagementURL(this.__cpaAuthSvcUrl)) {
        captureAuth(this.__cpaAuthSvcUrl, name, value);
      }
    } catch (e) {}
    return origSetHeader.apply(this, arguments);
  };

  var prevFetch = typeof window.fetch === 'function' ? window.fetch.bind(window) : null;
  if (prevFetch) {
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
      return prevFetch.apply(window, arguments);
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

  function getOAuthPageLoginProxy() {
    var input = document.querySelector('[class*="LoginProxyField-module__root___"] input[inputmode="url"]')
      || document.querySelector('[class*="OAuthPage-module__page___"] input[inputmode="url"]');
    if (!input || typeof input.value !== 'string') return '';
    return input.value.trim();
  }

  var styleEl = null;
  function ensureStyles() {
    if (styleEl || !document.head) return;
    styleEl = document.createElement('style');
    styleEl.id = 'cpa-codex-auth-service-ui-style';
    styleEl.textContent = [
      '.cpa-cas-seg{display:flex;gap:4px;padding:4px;border-radius:10px;background:var(--bg-secondary,#efece5);border:1px solid var(--border-color,#e0dcd2);margin-bottom:14px;}',
      '.cpa-cas-seg-btn{flex:1;border:none;background:transparent;color:var(--text-secondary,#4d4c52);padding:7px 10px;border-radius:7px;font-size:12px;font-weight:600;cursor:pointer;transition:all .15s ease;}',
      '.cpa-cas-seg-btn.active{background:var(--bg-primary,#fbfaf6);color:var(--text-primary,#16161a);box-shadow:0 1px 2px rgba(0,0,0,.08);}',
      '.cpa-cas-subtabs{display:inline-flex;gap:4px;padding:3px;border-radius:8px;background:var(--bg-secondary,#efece5);border:1px solid var(--border-color,#e0dcd2);}',
      '.cpa-cas-subtab{border:none;background:transparent;color:var(--text-secondary,#4d4c52);padding:4px 10px;border-radius:6px;font-size:12px;font-weight:600;cursor:pointer;}',
      '.cpa-cas-subtab.active{background:var(--bg-primary,#fbfaf6);color:var(--text-primary,#16161a);}',
      '.cpa-cas-stack{display:flex;flex-direction:column;gap:12px;}',
      '.cpa-cas-topbar{display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;}',
      '.cpa-cas-link-btn{border:none;background:transparent;color:var(--primary-color,#0e3f66);cursor:pointer;font-size:12px;font-weight:600;padding:2px 4px;text-decoration:underline;text-underline-offset:2px;}',
      '.cpa-cas-field{display:flex;flex-direction:column;gap:4px;}',
      '.cpa-cas-grid2{display:grid;grid-template-columns:1fr 1fr;gap:10px;}',
      '.cpa-cas-label{font-size:12px;font-weight:600;color:var(--text-primary,#16161a);display:flex;align-items:center;justify-content:space-between;gap:6px;}',
      '.cpa-cas-hint{font-size:11px;color:var(--text-secondary,#4d4c52);line-height:1.45;}',
      '.cpa-cas-input,.cpa-cas-select,.cpa-cas-textarea{width:100%;padding:8px 10px;border-radius:8px;border:1px solid var(--border-primary,#cdc8bc);background:var(--bg-primary,#fbfaf6);color:var(--text-primary,#16161a);font-size:13px;outline:none;font-family:inherit;}',
      '.cpa-cas-textarea{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:12px;min-height:108px;resize:vertical;line-height:1.45;}',
      '.cpa-cas-input:focus,.cpa-cas-select:focus,.cpa-cas-textarea:focus{border-color:var(--primary-color,#0e3f66);}',
      '.cpa-cas-proxy-note{display:flex;align-items:center;gap:6px;flex-wrap:wrap;padding:7px 10px;border-radius:8px;font-size:12px;background:var(--bg-secondary,#efece5);border:1px solid var(--border-color,#e0dcd2);color:var(--text-secondary,#4d4c52);}',
      '.cpa-cas-code{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:11px;color:var(--text-primary,#16161a);word-break:break-all;}',
      '.cpa-cas-banner{padding:9px 11px;border-radius:8px;font-size:12px;line-height:1.45;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);color:var(--text-primary,#16161a);}',
      '.cpa-cas-banner.warn{border-color:var(--warning-border,#b4530952);background:var(--warning-bg,#b453091a);color:var(--warning-text,#8a4005);}',
      '.cpa-cas-banner.ok{border-color:var(--success-badge-border,#1b7d5252);background:var(--success-badge-bg,#1b7d521a);color:var(--success-badge-text,#165f3f);}',
      '.cpa-cas-banner.err{border-color:var(--failure-badge-border,#c43a2c52);background:var(--failure-badge-bg,#c43a2c1a);color:var(--failure-badge-text,#9e2e22);}',
      '.cpa-cas-actions{display:flex;gap:8px;align-items:center;flex-wrap:wrap;}',
      '.cpa-cas-btn{border:1px solid var(--border-primary,#cdc8bc);background:var(--bg-secondary,#efece5);color:var(--text-primary,#16161a);border-radius:8px;padding:8px 14px;font-size:13px;font-weight:600;cursor:pointer;display:inline-flex;align-items:center;justify-content:center;gap:6px;transition:all .15s ease;}',
      '.cpa-cas-btn:hover:not(:disabled){background:var(--bg-hover,#e3dfd6);}',
      '.cpa-cas-btn.primary{background:var(--primary-solid,#0e3f66);border-color:var(--primary-solid,#0e3f66);color:var(--primary-contrast,#fff);}',
      '.cpa-cas-btn.primary:hover:not(:disabled){background:var(--primary-solid-hover,#15507f);border-color:var(--primary-solid-hover,#15507f);}',
      '.cpa-cas-btn.danger{background:var(--error-color,#c43a2c);border-color:var(--error-color,#c43a2c);color:#fff;}',
      '.cpa-cas-btn:disabled{opacity:.55;cursor:not-allowed;}',
      '.cpa-cas-check{display:inline-flex;align-items:center;gap:6px;font-size:12px;color:var(--text-secondary,#4d4c52);cursor:pointer;}',
      '.cpa-cas-batch-summary{display:flex;gap:10px;flex-wrap:wrap;font-size:12px;color:var(--text-secondary,#4d4c52);}',
      '.cpa-cas-batch-list{display:flex;flex-direction:column;gap:6px;max-height:190px;overflow-y:auto;padding-right:2px;}',
      '.cpa-cas-batch-item{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:6px 9px;border-radius:7px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-primary,#fbfaf6);font-size:12px;}',
      '.cpa-cas-batch-email{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:11px;color:var(--text-primary,#16161a);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:52%;}',
      '.cpa-cas-batch-status{font-size:11px;font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;max-width:46%;text-align:right;color:var(--text-secondary,#4d4c52);}',
      '.cpa-cas-batch-status.ok{color:var(--success-color,#1b7d52);}',
      '.cpa-cas-batch-status.err{color:var(--error-color,#c43a2c);}',
      '.cpa-cas-batch-status.run{color:var(--primary-color,#0e3f66);}',
      '.cpa-cas-cfg-box{display:flex;flex-direction:column;gap:10px;padding-top:6px;width:100%;}',
      '.cpa-cas-cfg-inline{padding:10px 12px;border-radius:9px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);display:flex;flex-direction:column;gap:10px;}',
      '.cpa-cas-btn.sm{padding:4px 9px;font-size:11px;border-radius:6px;}',
      '.cpa-cas-maint-section{display:flex;flex-direction:column;gap:10px;margin-top:14px;padding-top:14px;border-top:1px solid var(--border-color,#e0dcd2);}',
      '.cpa-cas-maint-head{display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;}',
      '.cpa-cas-maint-title{font-size:13px;font-weight:700;color:var(--text-primary,#16161a);}',
      '.cpa-cas-maint-list{display:flex;flex-direction:column;gap:8px;}',
      '.cpa-cas-maint-row{display:flex;flex-direction:column;gap:7px;padding:10px 12px;border-radius:9px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-primary,#fbfaf6);}',
      '.cpa-cas-maint-row-top{display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;}',
      '.cpa-cas-maint-badges{display:flex;align-items:center;gap:6px;flex-wrap:wrap;}',
      '.cpa-cas-badge{display:inline-flex;align-items:center;padding:2px 7px;border-radius:999px;font-size:11px;font-weight:600;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);color:var(--text-secondary,#4d4c52);}',
      '.cpa-cas-badge.ok{border-color:var(--success-badge-border,#1b7d5252);background:var(--success-badge-bg,#1b7d521a);color:var(--success-badge-text,#165f3f);}',
      '.cpa-cas-badge.warn{border-color:var(--warning-border,#b4530952);background:var(--warning-bg,#b453091a);color:var(--warning-text,#8a4005);}',
      '.cpa-cas-badge.err{border-color:var(--failure-badge-border,#c43a2c52);background:var(--failure-badge-bg,#c43a2c1a);color:var(--failure-badge-text,#9e2e22);}',
      '.cpa-cas-maint-toggles{display:flex;align-items:center;gap:12px;flex-wrap:wrap;}',
      '.cpa-cas-maint-meta{font-size:11px;color:var(--text-secondary,#4d4c52);line-height:1.4;word-break:break-word;}',
      '.cpa-cas-inline-edit{display:flex;flex-direction:column;gap:8px;padding:8px 10px;border-radius:8px;border:1px solid var(--border-color,#e0dcd2);background:var(--bg-secondary,#efece5);}'
    ].join('');
    document.head.appendChild(styleEl);
  }

  function loadConfig() {
    if (!state.authHeader || !state.authValue || !prevFetch || state.loadingConfig) return;
    state.loadingConfig = true;
    renderAll();
    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/config'), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      if (resp.status === 401 || resp.status === 403) {
        state.configLoaded = false;
        state.authValue = '';
        return null;
      }
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      state.loadingConfig = false;
      if (!data) return;
      state.configLoaded = true;
      state.configured = Boolean(data.configured);
      state.globalProxyConfigured = Boolean(data.global_proxy_configured);
      state.configForm.base_url = data.base_url || 'http://127.0.0.1:8788';
      state.configForm.service_token = '';
      state.configForm.clear_service_token = false;
      state.configForm.service_token_file = data.service_token_file || '';
      state.configForm.workspace_policy = data.workspace_policy || 'auto';
      state.configForm.auto_relogin_enabled = Boolean(data.auto_relogin_enabled);
      state.configForm.auto_relogin_interval_seconds = Number(data.auto_relogin_interval_seconds) || 60;
      state.configForm.auto_relogin_max_concurrency = Number(data.auto_relogin_max_concurrency) || 2;
      state.configForm.has_service_token = Boolean(data.has_service_token);
      state.singleForm.workspace_policy = state.configForm.workspace_policy;
      state.batchWorkspacePolicy = state.configForm.workspace_policy;
      renderAll();
      if (!state.accountsLoaded && !state.accountsLoading) {
        loadAccounts();
      }
    }).catch(function (err) {
      state.loadingConfig = false;
      state.configStatusText = '读取配置失败: ' + (err && err.message ? err.message : err);
      state.configStatusErr = true;
      renderAll();
    });
  }

  function saveConfig() {
    if (!prevFetch || state.savingConfig) return;
    state.savingConfig = true;
    state.configStatusText = '保存配置中...';
    state.configStatusErr = false;
    renderAll();
    var intervalSecs = parseInt(state.configForm.auto_relogin_interval_seconds, 10);
    if (isNaN(intervalSecs)) intervalSecs = 60;
    intervalSecs = Math.max(15, Math.min(3600, intervalSecs));
    var maxConc = parseInt(state.configForm.auto_relogin_max_concurrency, 10);
    if (isNaN(maxConc)) maxConc = 2;
    maxConc = Math.max(1, Math.min(16, maxConc));
    var payload = {
      base_url: state.configForm.base_url.trim(),
      service_token: state.configForm.service_token.trim(),
      clear_service_token: Boolean(state.configForm.clear_service_token),
      service_token_file: state.configForm.service_token_file.trim(),
      workspace_policy: state.configForm.workspace_policy || 'auto',
      auto_relogin_enabled: Boolean(state.configForm.auto_relogin_enabled),
      auto_relogin_interval_seconds: intervalSecs,
      auto_relogin_max_concurrency: maxConc
    };
    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/config'), {
      method: 'PUT',
      headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function (data) {
      state.savingConfig = false;
      state.configured = Boolean(data.configured);
      state.globalProxyConfigured = Boolean(data.global_proxy_configured);
      state.configForm.base_url = data.base_url || 'http://127.0.0.1:8788';
      state.configForm.service_token = '';
      state.configForm.clear_service_token = false;
      state.configForm.service_token_file = data.service_token_file || '';
      state.configForm.workspace_policy = data.workspace_policy || 'auto';
      state.configForm.auto_relogin_enabled = Boolean(data.auto_relogin_enabled);
      state.configForm.auto_relogin_interval_seconds = Number(data.auto_relogin_interval_seconds) || 60;
      state.configForm.auto_relogin_max_concurrency = Number(data.auto_relogin_max_concurrency) || 2;
      state.configForm.has_service_token = Boolean(data.has_service_token);
      state.singleForm.workspace_policy = state.configForm.workspace_policy;
      state.batchWorkspacePolicy = state.configForm.workspace_policy;
      state.configStatusText = '配置已保存并生效';
      state.configStatusErr = false;
      if (state.configured) {
        state.showInlineConfig = false;
        state.siwcShowInlineConfig = false;
      }
      renderAll();
    }).catch(function (err) {
      state.savingConfig = false;
      state.configStatusText = '保存失败: ' + (err && err.message ? err.message : err);
      state.configStatusErr = true;
      renderAll();
    });
  }

  function checkHealth() {
    if (!prevFetch || state.checkingHealth) return;
    state.checkingHealth = true;
    state.healthText = '检测连接中...';
    state.healthOk = null;
    renderAll();
    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/health'), {
      method: 'POST',
      headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
      body: JSON.stringify({ base_url: state.configForm.base_url.trim() })
    }).then(function (resp) {
      return resp.json().then(function (body) {
        if (!resp.ok && (!body || body.ok === undefined)) {
          throw new Error((body && body.error) || ('HTTP ' + resp.status));
        }
        return body;
      });
    }).then(function (data) {
      state.checkingHealth = false;
      if (data && data.ok && data.ready) {
        state.healthOk = true;
        state.healthText = '连接正常 (engine=' + (data.engine || 'http') + ')';
      } else {
        state.healthOk = false;
        state.healthText = '服务未就绪: ' + ((data && data.error) || 'not ready');
      }
      renderAll();
    }).catch(function (err) {
      state.checkingHealth = false;
      state.healthOk = false;
      state.healthText = '连接失败: ' + (err && err.message ? err.message : err);
      renderAll();
    });
  }

  // ---- Managed auto-relogin accounts APIs ----
  function formatTimeShort(iso) {
    if (!iso) return '';
    try {
      var d = new Date(iso);
      if (isNaN(d.getTime())) return iso;
      return d.toLocaleString();
    } catch (e) {
      return iso;
    }
  }

  function findVaultAccountForTarget(name, email) {
    if (!Array.isArray(state.accounts) || state.accounts.length === 0) return null;
    var n = String(name || '').trim();
    var e = String(email || '').trim().toLowerCase();
    for (var i = 0; i < state.accounts.length; i++) {
      var a = state.accounts[i];
      if (a && n && a.auth_id === n) return a;
    }
    var nLow = n.toLowerCase();
    for (var j = 0; j < state.accounts.length; j++) {
      var a2 = state.accounts[j];
      if (a2 && nLow && String(a2.auth_id || '').trim().toLowerCase() === nLow) return a2;
    }
    if (e) {
      for (var k = 0; k < state.accounts.length; k++) {
        var a3 = state.accounts[k];
        if (a3 && String(a3.email || '').trim().toLowerCase() === e && a3.has_password) return a3;
      }
    }
    return null;
  }

  function loadAccounts() {
    if (!state.authHeader || !state.authValue || !prevFetch || state.accountsLoading) return;
    state.accountsLoading = true;
    state.accountsError = '';
    renderConfigSection();
    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/accounts'), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      return resp.json().then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function (data) {
      state.accountsLoading = false;
      state.accountsLoaded = true;
      state.accounts = (data && Array.isArray(data.accounts)) ? data.accounts : [];
      state.accountsGlobalPausedUntil = (data && data.global_paused_until) ? data.global_paused_until : '';
      renderConfigSection();
      renderSIWCModalPanel();
    }).catch(function (err) {
      state.accountsLoading = false;
      state.accountsError = '加载维护列表失败: ' + (err && err.message ? err.message : err);
      renderConfigSection();
    });
  }

  function parseVaultBatchEnrollText(raw) {
    var lines = String(raw || '').split(/\r?\n/);
    var entries = [];
    var errors = [];
    for (var i = 0; i < lines.length; i++) {
      var line = lines[i];
      var trimmed = line.trim();
      if (!trimmed || trimmed.charAt(0) === '#') continue;
      var parts;
      if (line.indexOf('----') !== -1) parts = line.split('----');
      else if (line.indexOf('\t') !== -1) parts = line.split('\t');
      else if (line.indexOf('|') !== -1) parts = line.split('|');
      else if (line.indexOf(',') !== -1) parts = line.split(',');
      else {
        errors.push('第 ' + (i + 1) + ' 行缺少分隔符');
        continue;
      }
      var ident = (parts[0] || '').trim();
      var password = parts[1] !== undefined ? parts[1] : '';
      var mfa = parts[2] !== undefined ? parts[2].trim() : '';
      if (!ident || !password) {
        errors.push('第 ' + (i + 1) + ' 行缺少账号/文件名或密码');
        continue;
      }
      entries.push({ lineNo: i + 1, ident: ident, password: password, mfa_secret: mfa });
    }
    return { entries: entries, errors: errors };
  }

  function runVaultBatchEnroll() {
    if (!prevFetch || state.vaultBatchBusy) return;
    var parsed = parseVaultBatchEnrollText(state.vaultBatchText);
    if (parsed.entries.length === 0) {
      state.vaultBatchStatusText = parsed.errors.length ? parsed.errors[0] : '请先输入要录入的账号密码列表';
      state.vaultBatchStatusErr = true;
      renderConfigSection();
      return;
    }
    state.vaultBatchBusy = true;
    state.vaultBatchStatusText = '正在匹配现有 Codex 凭证并加密写入保险库...';
    state.vaultBatchStatusErr = false;
    renderConfigSection();

    prevFetch(apiURL('/v8/management/credentials'), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      var files = (data && Array.isArray(data.files)) ? data.files : [];
      var codexFiles = files.filter(function (f) {
        if (!f || f.runtime_only === true) return false;
        var p = String(f.provider || f.type || '').toLowerCase();
        return p === 'codex';
      });
      var tasks = [];
      var unmatched = [];
      parsed.entries.forEach(function (entry) {
        var needle = entry.ident.toLowerCase();
        var matches = codexFiles.filter(function (f) {
          var fName = String(f.name || '').trim().toLowerCase();
          var fId = String(f.id || '').trim().toLowerCase();
          var fEmail = String(f.email || '').trim().toLowerCase();
          return (fName && fName === needle) || (fId && fId === needle) || (fEmail && fEmail === needle);
        });
        if (matches.length === 0) {
          unmatched.push(entry.ident);
          return;
        }
        matches.forEach(function (f) {
          var payload = {
            auth_id: f.id || f.name,
            email: f.email || (entry.ident.indexOf('@') !== -1 ? entry.ident : ''),
            password: entry.password,
            maintain_codex: true,
            maintain_siwc: Boolean(f.siwc_bound || f.use_siwc),
            enabled: true,
            reset_failure: true
          };
          if (entry.mfa_secret) payload.mfa_secret = entry.mfa_secret;
          tasks.push(payload);
        });
      });
      if (tasks.length === 0) {
        throw new Error('未匹配到任何已导入的 Codex 凭证' + (unmatched.length ? '（例如 ' + unmatched[0] + '）' : ''));
      }
      var okCount = 0;
      var failMsgs = [];
      var seq = Promise.resolve();
      tasks.forEach(function (payload) {
        seq = seq.then(function () {
          return prevFetch(apiURL('/v8/management/oauth/codex-auth-service/accounts'), {
            method: 'PUT',
            headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
            body: JSON.stringify(payload)
          }).then(function (resp) {
            return resp.json().catch(function () { return {}; }).then(function (body) {
              if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
              okCount++;
            });
          }).catch(function (err) {
            failMsgs.push((payload.email || payload.auth_id) + ': ' + (err && err.message ? err.message : err));
          });
        });
      });
      return seq.then(function () {
        state.vaultBatchBusy = false;
        if (okCount > 0 && failMsgs.length === 0 && unmatched.length === 0) {
          state.vaultBatchText = '';
          state.vaultBatchStatusText = '已加密录入 ' + okCount + ' 个账号的密码/MFA，后续重登无需再次输入';
          state.vaultBatchStatusErr = false;
        } else {
          var parts = ['已录入 ' + okCount + ' 个'];
          if (unmatched.length) parts.push('未匹配 ' + unmatched.length + ' 个（' + unmatched.slice(0, 3).join(', ') + '）');
          if (failMsgs.length) parts.push('失败 ' + failMsgs.length + ' 个（' + failMsgs[0] + '）');
          state.vaultBatchStatusText = parts.join(' · ');
          state.vaultBatchStatusErr = failMsgs.length > 0 || okCount === 0;
        }
        loadAccounts();
        renderConfigSection();
      });
    }).catch(function (err) {
      state.vaultBatchBusy = false;
      state.vaultBatchStatusText = '批量录入失败: ' + (err && err.message ? err.message : err);
      state.vaultBatchStatusErr = true;
      renderConfigSection();
    });
  }

  function updateAccountProfile(authId, patch) {
    if (!prevFetch || !authId) return;
    var payload = { auth_id: authId };
    Object.keys(patch || {}).forEach(function (k) { payload[k] = patch[k]; });
    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/accounts'), {
      method: 'PUT',
      headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function (updated) {
      state.accountsNotice = '已更新维护配置：' + (updated.email || authId);
      state.accountsNoticeErr = false;
      if (state.editingAccountId === authId) {
        state.editingAccountId = '';
        state.editAccountForm.password = '';
        state.editAccountForm.mfa_secret = '';
      }
      var replaced = false;
      state.accounts = state.accounts.map(function (it) {
        if (it.auth_id === authId) {
          replaced = true;
          return updated;
        }
        return it;
      });
      if (!replaced) loadAccounts();
      renderConfigSection();
    }).catch(function (err) {
      state.accountsNotice = '更新失败: ' + (err && err.message ? err.message : err);
      state.accountsNoticeErr = true;
      renderConfigSection();
    });
  }

  function deleteAccountProfile(authId) {
    if (!prevFetch || !authId) return;
    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/accounts?auth_id=' + encodeURIComponent(authId)), {
      method: 'DELETE',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      return resp.json().then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function () {
      state.accounts = state.accounts.filter(function (it) { return it.auth_id !== authId; });
      if (state.editingAccountId === authId) {
        state.editingAccountId = '';
        state.editAccountForm.password = '';
        state.editAccountForm.mfa_secret = '';
      }
      state.accountsNotice = '已移除托管账号：' + authId;
      state.accountsNoticeErr = false;
      renderConfigSection();
    }).catch(function (err) {
      state.accountsNotice = '移除失败: ' + (err && err.message ? err.message : err);
      state.accountsNoticeErr = true;
      renderConfigSection();
    });
  }

  function triggerAccountRelogin(authId, mode) {
    if (!prevFetch) return;
    var payload = {};
    if (authId) {
      payload.auth_id = authId;
      payload.mode = mode || 'auto';
    } else {
      state.accountsTriggeringSweep = true;
      renderConfigSection();
    }
    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/accounts/relogin'), {
      method: 'POST',
      headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function () {
      state.accountsTriggeringSweep = false;
      state.accountsNotice = authId
        ? ('已触发后台重登（' + authId + '，模式: ' + (mode || 'auto') + '），稍后可刷新查看结果')
        : '已触发全量掉线巡检，检测到掉线账号将自动后台重登';
      state.accountsNoticeErr = false;
      renderConfigSection();
      setTimeout(loadAccounts, 1500);
    }).catch(function (err) {
      state.accountsTriggeringSweep = false;
      state.accountsNotice = '触发重登失败: ' + (err && err.message ? err.message : err);
      state.accountsNoticeErr = true;
      renderConfigSection();
    });
  }

  function navigateTo(hashPath) {
    try {
      window.location.hash = '#' + hashPath;
    } catch (e) {}
  }

  // ---- Single account login ----
  function stopSinglePoll() {
    if (singlePollTimer) {
      clearTimeout(singlePollTimer);
      singlePollTimer = null;
    }
  }

  function startSingleLogin() {
    if (!prevFetch || state.singleBusy) return;
    if (!state.singleForm.login_codex && !state.singleForm.bind_siwc) {
      state.singleStatusText = '请至少勾选一项登录目标（Codex 或 SIWC）';
      state.singleStatusErr = true;
      renderModalPanel();
      return;
    }
    if (!state.singleForm.email.trim() || !state.singleForm.password) {
      state.singleStatusText = '请填写账号邮箱和密码';
      state.singleStatusErr = true;
      renderModalPanel();
      return;
    }
    var loginProxy = getOAuthPageLoginProxy();
    state.singleBusy = true;
    state.singleResult = null;
    state.singleState = '';
    state.singleTaskId = '';
    state.singleStage = 'submitting';
    state.singleProxyMode = '';
    state.singleStatusText = '正在提交认证任务...';
    state.singleStatusErr = false;
    renderModalPanel();

    var payload = {
      email: state.singleForm.email.trim(),
      password: state.singleForm.password,
      mfa_secret: state.singleForm.mfa_secret.trim(),
      workspace_policy: state.singleForm.workspace_policy || state.configForm.workspace_policy || 'auto',
      expected_account_id: state.singleForm.expected_account_id.trim(),
      login_codex: Boolean(state.singleForm.login_codex),
      bind_siwc: Boolean(state.singleForm.bind_siwc),
      save_for_auto_relogin: Boolean(state.singleForm.save_for_auto_relogin)
    };
    if (loginProxy) {
      payload.proxy_url = loginProxy;
    }

    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/login'), {
      method: 'POST',
      headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function (data) {
      state.singleState = data.state || '';
      state.singleTaskId = data.task_id || '';
      state.singleStage = data.stage || 'authorizing';
      state.singleProxyMode = data.proxy_mode || '';
      state.singleStatusText = '认证进行中...';
      state.singleStatusErr = false;
      renderModalPanel();
      scheduleSinglePoll();
    }).catch(function (err) {
      state.singleBusy = false;
      state.singleStage = '';
      state.singleStatusText = '启动失败: ' + (err && err.message ? err.message : err);
      state.singleStatusErr = true;
      renderModalPanel();
    });
  }

  function scheduleSinglePoll() {
    if (!state.singleBusy || !state.singleState) return;
    singlePollTimer = setTimeout(pollSingleStatus, 1000);
  }

  function pollSingleStatus() {
    if (!state.singleBusy || !state.singleState || !prevFetch) return;
    var activeState = state.singleState;
    prevFetch(apiURL('/v8/management/oauth/status?state=' + encodeURIComponent(activeState)), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      if (state.singleState !== activeState) return;
      if (data.stage) state.singleStage = data.stage;
      if (data.proxy_mode) state.singleProxyMode = data.proxy_mode;
      if (data.status === 'wait') {
        renderModalPanel();
        scheduleSinglePoll();
        return;
      }
      stopSinglePoll();
      state.singleBusy = false;
      if (data.status === 'ok') {
        state.singleResult = data;
        state.singleForm.password = '';
        state.singleForm.mfa_secret = '';
        state.singleStatusText = '认证成功，凭据已保存';
        state.singleStatusErr = false;
        if (state.singleForm.save_for_auto_relogin) {
          loadAccounts();
        }
      } else {
        state.singleStatusText = '认证失败: ' + (data.error || 'unknown error');
        state.singleStatusErr = true;
      }
      renderModalPanel();
    }).catch(function (err) {
      if (state.singleState !== activeState) return;
      stopSinglePoll();
      state.singleBusy = false;
      state.singleStatusText = '状态轮询失败: ' + (err && err.message ? err.message : err);
      state.singleStatusErr = true;
      renderModalPanel();
    });
  }

  function cancelSingleLogin() {
    if (!state.singleState || !prevFetch) return;
    var targetState = state.singleState;
    stopSinglePoll();
    state.singleBusy = false;
    state.singleState = '';
    state.singleStage = '';
    state.singleStatusText = '已取消认证任务';
    state.singleStatusErr = false;
    renderModalPanel();
    prevFetch(apiURL('/v8/management/oauth/session?state=' + encodeURIComponent(targetState)), {
      method: 'DELETE',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).catch(function () {});
  }

  // ---- Batch login parser & bounded queue runner ----
  function parseBatchText(raw) {
    var lines = String(raw || '').split(/\r?\n/);
    var valid = [];
    var errors = [];
    for (var i = 0; i < lines.length; i++) {
      var line = lines[i];
      var trimmed = line.trim();
      if (!trimmed || trimmed.charAt(0) === '#') continue;
      var parts;
      if (line.indexOf('----') !== -1) {
        parts = line.split('----');
      } else if (line.indexOf('\t') !== -1) {
        parts = line.split('\t');
      } else if (line.indexOf('|') !== -1) {
        parts = line.split('|');
      } else if (line.indexOf(',') !== -1) {
        parts = line.split(',');
      } else {
        errors.push('第 ' + (i + 1) + ' 行缺少分隔符（支持 ---- / | / Tab / ,）');
        continue;
      }
      var email = (parts[0] || '').trim();
      var password = parts[1] !== undefined ? parts[1] : '';
      var mfa = parts[2] !== undefined ? parts[2].trim() : '';
      var acctId = parts[3] !== undefined ? parts[3].trim() : '';
      if (!email || email.indexOf('@') === -1) {
        errors.push('第 ' + (i + 1) + ' 行邮箱格式无效');
        continue;
      }
      if (!password) {
        errors.push('第 ' + (i + 1) + ' 行缺少密码');
        continue;
      }
      valid.push({
        id: ++batchSeq,
        lineNo: i + 1,
        email: email,
        password: password,
        mfa_secret: mfa,
        expected_account_id: acctId,
        status: 'queued',
        stage: 'queued',
        state: '',
        taskId: '',
        proxyMode: '',
        authId: '',
        accountId: '',
        planType: '',
        error: ''
      });
    }
    return { valid: valid, errors: errors };
  }

  function startBatchLogin(itemsOverride) {
    if (!prevFetch || state.batchRunning) return;
    if (!state.batchLoginCodex && !state.batchBindSIWC) {
      renderModalPanel();
      return;
    }
    var items = itemsOverride;
    if (!items) {
      var parsed = parseBatchText(state.batchText);
      if (parsed.valid.length === 0) {
        state.batchItems = [];
        renderModalPanel();
        return;
      }
      items = parsed.valid;
    }
    state.batchItems = items;
    state.batchRunning = true;
    state.batchStopped = false;
    renderModalPanel();
    pumpBatchQueue();
  }

  function retryFailedBatchItems() {
    if (state.batchRunning) return;
    var failed = state.batchItems.filter(function (it) {
      return (it.status === 'error' || it.status === 'canceled') && it.password;
    });
    if (failed.length === 0) return;
    failed.forEach(function (it) {
      it.status = 'queued';
      it.stage = 'queued';
      it.state = '';
      it.taskId = '';
      it.error = '';
    });
    state.batchRunning = true;
    state.batchStopped = false;
    renderModalPanel();
    pumpBatchQueue();
  }

  function pumpBatchQueue() {
    if (!state.batchRunning || state.batchStopped) {
      checkBatchDone();
      return;
    }
    var limit = Math.max(1, Math.min(16, Number(state.batchConcurrency) || 3));
    var runningCount = 0;
    for (var i = 0; i < state.batchItems.length; i++) {
      if (state.batchItems[i].status === 'running') runningCount++;
    }
    for (var j = 0; j < state.batchItems.length && runningCount < limit; j++) {
      var item = state.batchItems[j];
      if (item.status === 'queued') {
        runningCount++;
        runBatchItem(item);
      }
    }
    checkBatchDone();
  }

  function checkBatchDone() {
    var hasActive = state.batchItems.some(function (it) {
      return it.status === 'running' || (!state.batchStopped && it.status === 'queued');
    });
    if (!hasActive && state.batchRunning) {
      state.batchRunning = false;
      if (state.batchSaveForAutoRelogin) {
        loadAccounts();
      }
      renderModalPanel();
    }
  }

  function runBatchItem(item) {
    item.status = 'running';
    item.stage = 'submitting';
    item.error = '';
    renderModalPanel();

    var loginProxy = getOAuthPageLoginProxy();
    var payload = {
      email: item.email,
      password: item.password,
      mfa_secret: item.mfa_secret || '',
      workspace_policy: state.batchWorkspacePolicy || state.configForm.workspace_policy || 'auto',
      expected_account_id: item.expected_account_id || '',
      login_codex: Boolean(state.batchLoginCodex),
      bind_siwc: Boolean(state.batchBindSIWC),
      save_for_auto_relogin: Boolean(state.batchSaveForAutoRelogin)
    };
    if (loginProxy) {
      payload.proxy_url = loginProxy;
    }

    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/login'), {
      method: 'POST',
      headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function (data) {
      if (state.batchStopped) {
        item.status = 'canceled';
        item.stage = '';
        if (data && data.state) {
          prevFetch(apiURL('/v8/management/oauth/session?state=' + encodeURIComponent(data.state)), {
            method: 'DELETE',
            headers: authHeaders({ 'Accept': 'application/json' })
          }).catch(function () {});
        }
        renderModalPanel();
        pumpBatchQueue();
        return;
      }
      item.state = data.state || '';
      item.taskId = data.task_id || '';
      item.stage = data.stage || 'authorizing';
      item.proxyMode = data.proxy_mode || '';
      renderModalPanel();
      scheduleBatchItemPoll(item);
    }).catch(function (err) {
      item.status = 'error';
      item.stage = '';
      item.error = err && err.message ? err.message : String(err);
      renderModalPanel();
      pumpBatchQueue();
    });
  }

  function scheduleBatchItemPoll(item) {
    if (state.batchStopped || item.status !== 'running' || !item.state) return;
    batchPollTimers[item.id] = setTimeout(function () { pollBatchItem(item); }, 1000);
  }

  function pollBatchItem(item) {
    delete batchPollTimers[item.id];
    if (state.batchStopped || item.status !== 'running' || !item.state || !prevFetch) return;
    var activeState = item.state;
    prevFetch(apiURL('/v8/management/oauth/status?state=' + encodeURIComponent(activeState)), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      if (item.state !== activeState || item.status !== 'running') return;
      if (data.stage) item.stage = data.stage;
      if (data.proxy_mode) item.proxyMode = data.proxy_mode;
      if (data.status === 'wait') {
        renderModalPanel();
        scheduleBatchItemPoll(item);
        return;
      }
      if (data.status === 'ok') {
        item.status = 'ok';
        item.stage = '';
        item.authId = data.auth_id || '';
        item.accountId = data.account_id || '';
        item.planType = data.plan_type || '';
        item.siwcBound = data.siwc_bound === true;
        item.siwcError = data.siwc_error || '';
        item.vaultSaved = data.vault_saved === true;
        item.vaultError = data.vault_error || '';
        // Clear secrets in memory once imported.
        item.password = '';
        item.mfa_secret = '';
      } else {
        item.status = 'error';
        item.stage = '';
        item.error = data.error || 'unknown error';
      }
      renderModalPanel();
      pumpBatchQueue();
    }).catch(function (err) {
      if (item.state !== activeState || item.status !== 'running') return;
      item.status = 'error';
      item.stage = '';
      item.error = '轮询失败: ' + (err && err.message ? err.message : err);
      renderModalPanel();
      pumpBatchQueue();
    });
  }

  function stopBatchLogin() {
    state.batchStopped = true;
    Object.keys(batchPollTimers).forEach(function (k) {
      clearTimeout(batchPollTimers[k]);
      delete batchPollTimers[k];
    });
    state.batchItems.forEach(function (item) {
      if (item.status === 'queued') {
        item.status = 'canceled';
        item.stage = '';
      } else if (item.status === 'running') {
        var st = item.state;
        item.status = 'canceled';
        item.stage = '';
        if (st && prevFetch) {
          prevFetch(apiURL('/v8/management/oauth/session?state=' + encodeURIComponent(st)), {
            method: 'DELETE',
            headers: authHeaders({ 'Accept': 'application/json' })
          }).catch(function () {});
        }
      }
    });
    state.batchRunning = false;
    renderModalPanel();
  }

  // ---- Shared config form builder (used in /config Codex section AND optional inline quick-config) ----
  function buildConfigFormContent() {
    var box = document.createElement('div');
    box.className = 'cpa-cas-cfg-box';

    var grid = document.createElement('div');
    grid.className = 'cpa-cas-grid2';

    var baseWrap = document.createElement('div');
    baseWrap.className = 'cpa-cas-field';
    var baseLbl = document.createElement('label');
    baseLbl.className = 'cpa-cas-label';
    baseLbl.textContent = '服务地址 (base-url)';
    var baseInput = document.createElement('input');
    baseInput.type = 'text';
    baseInput.className = 'cpa-cas-input';
    baseInput.placeholder = 'http://127.0.0.1:8788';
    baseInput.value = state.configForm.base_url;
    baseInput.addEventListener('input', function (e) { state.configForm.base_url = e.target.value; });
    baseWrap.appendChild(baseLbl);
    baseWrap.appendChild(baseInput);

    var policyWrap = document.createElement('div');
    policyWrap.className = 'cpa-cas-field';
    var policyLbl = document.createElement('label');
    policyLbl.className = 'cpa-cas-label';
    policyLbl.textContent = '默认工作区策略';
    var policySel = document.createElement('select');
    policySel.className = 'cpa-cas-select';
    [
      { v: 'auto', t: 'auto（历史→组织→个人）' },
      { v: 'prefer_organization', t: 'prefer_organization（组织优先）' },
      { v: 'prefer_personal', t: 'prefer_personal（个人优先）' }
    ].forEach(function (opt) {
      var o = document.createElement('option');
      o.value = opt.v;
      o.textContent = opt.t;
      if ((state.configForm.workspace_policy || 'auto') === opt.v) o.selected = true;
      policySel.appendChild(o);
    });
    policySel.addEventListener('change', function (e) { state.configForm.workspace_policy = e.target.value; });
    policyWrap.appendChild(policyLbl);
    policyWrap.appendChild(policySel);

    grid.appendChild(baseWrap);
    grid.appendChild(policyWrap);
    box.appendChild(grid);

    var tokenWrap = document.createElement('div');
    tokenWrap.className = 'cpa-cas-field';
    var tokenLbl = document.createElement('label');
    tokenLbl.className = 'cpa-cas-label';
    tokenLbl.textContent = '服务密钥 (service-token)';
    var tokenInput = document.createElement('input');
    tokenInput.type = 'password';
    tokenInput.autocomplete = 'off';
    tokenInput.className = 'cpa-cas-input';
    tokenInput.placeholder = state.configForm.has_service_token ? '已保存密钥，留空保持不变' : '填写 SERVICE_TOKEN';
    tokenInput.value = state.configForm.service_token;
    tokenInput.addEventListener('input', function (e) { state.configForm.service_token = e.target.value; });
    tokenWrap.appendChild(tokenLbl);
    tokenWrap.appendChild(tokenInput);
    if (state.configForm.has_service_token) {
      var clearLbl = document.createElement('label');
      clearLbl.className = 'cpa-cas-check';
      var cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.checked = state.configForm.clear_service_token;
      cb.addEventListener('change', function (e) { state.configForm.clear_service_token = e.target.checked; });
      clearLbl.appendChild(cb);
      clearLbl.appendChild(document.createTextNode('清除已保存的内联 service-token'));
      tokenWrap.appendChild(clearLbl);
    }
    box.appendChild(tokenWrap);

    var fileWrap = document.createElement('div');
    fileWrap.className = 'cpa-cas-field';
    var fileLbl = document.createElement('label');
    fileLbl.className = 'cpa-cas-label';
    fileLbl.textContent = '密钥文件路径 (service-token-file，可选)';
    var fileInput = document.createElement('input');
    fileInput.type = 'text';
    fileInput.className = 'cpa-cas-input';
    fileInput.placeholder = '例如 D:\\C-代码\\C-011-OpenProject\\codex-auth-service\\.local\\service-token';
    fileInput.value = state.configForm.service_token_file;
    fileInput.addEventListener('input', function (e) { state.configForm.service_token_file = e.target.value; });
    var fileHint = document.createElement('div');
    fileHint.className = 'cpa-cas-hint';
    fileHint.textContent = '无代理直连场景（OAuth 页面不填登录代理且全局无 proxy-url）会发送 proxy: null，需确保 codex-auth-service 启动时已设置 AUTH_ALLOW_DIRECT=true。';
    fileWrap.appendChild(fileLbl);
    fileWrap.appendChild(fileInput);
    fileWrap.appendChild(fileHint);
    box.appendChild(fileWrap);

    var autoReloginLbl = document.createElement('label');
    autoReloginLbl.className = 'cpa-cas-check';
    var autoReloginCb = document.createElement('input');
    autoReloginCb.type = 'checkbox';
    autoReloginCb.checked = Boolean(state.configForm.auto_relogin_enabled);
    autoReloginCb.setAttribute('data-cpa-cas-auto-relogin-enabled', '1');
    autoReloginCb.addEventListener('change', function (e) {
      state.configForm.auto_relogin_enabled = Boolean(e.target.checked);
    });
    autoReloginLbl.appendChild(autoReloginCb);
    autoReloginLbl.appendChild(document.createTextNode('启用掉线自动重登维护（定期检测 Codex / SIWC 掉线并自动重新登录）'));
    box.appendChild(autoReloginLbl);

    var maintGrid = document.createElement('div');
    maintGrid.className = 'cpa-cas-grid2';

    var intWrap = document.createElement('div');
    intWrap.className = 'cpa-cas-field';
    var intLbl = document.createElement('label');
    intLbl.className = 'cpa-cas-label';
    intLbl.textContent = '掉线巡检间隔（秒，15–3600）';
    var intIn = document.createElement('input');
    intIn.type = 'number';
    intIn.min = '15';
    intIn.max = '3600';
    intIn.className = 'cpa-cas-input';
    intIn.value = String(state.configForm.auto_relogin_interval_seconds || 60);
    intIn.addEventListener('change', function (e) {
      var v = parseInt(e.target.value, 10);
      state.configForm.auto_relogin_interval_seconds = isNaN(v) ? 60 : Math.max(15, Math.min(3600, v));
      e.target.value = String(state.configForm.auto_relogin_interval_seconds);
    });
    intWrap.appendChild(intLbl);
    intWrap.appendChild(intIn);

    var mConcWrap = document.createElement('div');
    mConcWrap.className = 'cpa-cas-field';
    var mConcLbl = document.createElement('label');
    mConcLbl.className = 'cpa-cas-label';
    mConcLbl.textContent = '自动重登最大并发（1–16）';
    var mConcIn = document.createElement('input');
    mConcIn.type = 'number';
    mConcIn.min = '1';
    mConcIn.max = '16';
    mConcIn.className = 'cpa-cas-input';
    mConcIn.value = String(state.configForm.auto_relogin_max_concurrency || 2);
    mConcIn.addEventListener('change', function (e) {
      var v = parseInt(e.target.value, 10);
      state.configForm.auto_relogin_max_concurrency = isNaN(v) ? 2 : Math.max(1, Math.min(16, v));
      e.target.value = String(state.configForm.auto_relogin_max_concurrency);
    });
    mConcWrap.appendChild(mConcLbl);
    mConcWrap.appendChild(mConcIn);

    maintGrid.appendChild(intWrap);
    maintGrid.appendChild(mConcWrap);
    box.appendChild(maintGrid);

    if (state.healthText) {
      var hBox = document.createElement('div');
      hBox.className = 'cpa-cas-banner ' + (state.healthOk === true ? 'ok' : (state.healthOk === false ? 'err' : ''));
      hBox.textContent = state.healthText;
      box.appendChild(hBox);
    }
    if (state.configStatusText) {
      var sBox = document.createElement('div');
      sBox.className = 'cpa-cas-banner ' + (state.configStatusErr ? 'err' : 'ok');
      sBox.textContent = state.configStatusText;
      box.appendChild(sBox);
    }

    var actions = document.createElement('div');
    actions.className = 'cpa-cas-actions';
    var testBtn = document.createElement('button');
    testBtn.type = 'button';
    testBtn.className = 'cpa-cas-btn';
    testBtn.disabled = state.checkingHealth || !state.authValue;
    testBtn.textContent = state.checkingHealth ? '检测中...' : '测试连接';
    testBtn.addEventListener('click', checkHealth);

    var saveBtn = document.createElement('button');
    saveBtn.type = 'button';
    saveBtn.className = 'cpa-cas-btn primary';
    saveBtn.disabled = state.savingConfig || !state.authValue;
    saveBtn.textContent = state.savingConfig ? '保存中...' : '保存配置';
    saveBtn.addEventListener('click', saveConfig);

    actions.appendChild(testBtn);
    actions.appendChild(saveBtn);
    box.appendChild(actions);

    return box;
  }

  // ---- Mount 1: /config Codex visual section ----
  var configRowEl = null;
  function findCodexConfigAnchor() {
    return document.getElementById('cfg-field-codexEstimateSIWCCacheWriteTokens')
      || document.getElementById('cfg-field-codexAllowSIWCForCodexClients')
      || document.getElementById('cfg-field-codexResponseSteering')
      || document.getElementById('cfg-field-codexDisableCloaking');
  }

  function ensureConfigSectionMounted() {
    var anchor = findCodexConfigAnchor();
    if (!anchor || !anchor.parentElement) {
      configRowEl = null;
      return;
    }
    ensureStyles();
    var existing = document.getElementById('cfg-field-codexAuthService');
    if (existing) {
      configRowEl = existing;
      return;
    }
    var listEl = anchor.parentElement;
    var row = document.createElement('div');
    row.id = 'cfg-field-codexAuthService';
    row.setAttribute('data-cpa-codex-auth-service-config', '1');
    var rowBaseClass = anchor.className.replace(/\S*Field-module__rowToggle___\S*/g, '').trim();
    var wideSample = document.querySelector('[class*="Field-module__rowWide___"]');
    var wideClass = '';
    if (wideSample) {
      var wm = wideSample.className.match(/\S*Field-module__rowWide___\S*/);
      if (wm) wideClass = wm[0];
    }
    var blockSample = document.querySelector('[class*="Field-module__rowBlock___"]');
    var blockClass = '';
    if (blockSample) {
      var bm = blockSample.className.match(/\S*Field-module__rowBlock___\S*/);
      if (bm) blockClass = bm[0];
    }
    row.className = [rowBaseClass, wideClass, blockClass].filter(Boolean).join(' ');
    row.style.flexDirection = 'column';
    row.style.alignItems = 'stretch';

    var copy = document.createElement('div');
    var anchorCopy = anchor.querySelector('[class*="Field-module__rowCopy___"]');
    if (anchorCopy) copy.className = anchorCopy.className;

    var labelLine = document.createElement('div');
    var anchorLabelLine = anchor.querySelector('[class*="Field-module__rowLabelLine___"]');
    if (anchorLabelLine) labelLine.className = anchorLabelLine.className;

    var title = document.createElement('span');
    var anchorLabel = anchor.querySelector('[class*="Field-module__rowLabel___"]');
    if (anchorLabel) title.className = anchorLabel.className;
    title.textContent = 'Codex 自动登录服务 (Auth Service)';
    labelLine.appendChild(title);
    copy.appendChild(labelLine);

    var desc = document.createElement('div');
    var anchorDesc = anchor.querySelector('[class*="Field-module__rowDescription___"]');
    if (anchorDesc) {
      desc.className = anchorDesc.className.replace(/\bvisually-hidden-focusable\b/g, '').trim();
    } else {
      desc.className = 'cpa-cas-hint';
    }
    desc.textContent = '配置外部 codex-auth-service（Callback v2），用于在 OAuth 页面通过账号密码/TOTP 执行单个或批量自动登录。对应配置：oauth.providers.codex.auth-service。';
    copy.appendChild(desc);

    var bodyHost = document.createElement('div');
    bodyHost.setAttribute('data-cpa-cas-config-body', '1');
    bodyHost.style.width = '100%';
    bodyHost.style.marginTop = '8px';

    row.appendChild(copy);
    row.appendChild(bodyHost);

    if (anchor.nextSibling) {
      listEl.insertBefore(row, anchor.nextSibling);
    } else {
      listEl.appendChild(row);
    }
    configRowEl = row;
    if (state.authValue && !state.configLoaded && !state.loadingConfig) {
      loadConfig();
    }
    if (state.authValue && !state.accountsLoaded && !state.accountsLoading) {
      loadAccounts();
    }
    renderConfigSection();
  }

  function buildStatusBadge(text, kind) {
    var span = document.createElement('span');
    span.className = 'cpa-cas-badge' + (kind ? (' ' + kind) : '');
    span.textContent = text;
    return span;
  }

  function buildAccountsMaintenanceSection() {
    var sec = document.createElement('div');
    sec.className = 'cpa-cas-maint-section';
    sec.setAttribute('data-cpa-cas-maint-section', '1');

    var head = document.createElement('div');
    head.className = 'cpa-cas-maint-head';

    var title = document.createElement('div');
    title.className = 'cpa-cas-maint-title';
    title.textContent = '登录状态维护列表（' + state.accounts.length + '）';
    head.appendChild(title);

    var headActions = document.createElement('div');
    headActions.className = 'cpa-cas-actions';

    var enrollBtn = document.createElement('button');
    enrollBtn.type = 'button';
    enrollBtn.className = 'cpa-cas-btn sm';
    enrollBtn.disabled = !state.authValue;
    enrollBtn.textContent = state.showVaultBatchImport ? '收起批量录入' : '批量录入账密/MFA';
    enrollBtn.addEventListener('click', function () {
      state.showVaultBatchImport = !state.showVaultBatchImport;
      renderConfigSection();
    });
    headActions.appendChild(enrollBtn);

    var refreshBtn = document.createElement('button');
    refreshBtn.type = 'button';
    refreshBtn.className = 'cpa-cas-btn sm';
    refreshBtn.disabled = state.accountsLoading || !state.authValue;
    refreshBtn.textContent = state.accountsLoading ? '刷新中...' : '刷新状态';
    refreshBtn.addEventListener('click', loadAccounts);
    headActions.appendChild(refreshBtn);

    var sweepBtn = document.createElement('button');
    sweepBtn.type = 'button';
    sweepBtn.className = 'cpa-cas-btn sm primary';
    sweepBtn.disabled = state.accountsTriggeringSweep || !state.configured || state.accounts.length === 0;
    sweepBtn.textContent = state.accountsTriggeringSweep ? '触发中...' : '立即巡检掉线账号';
    sweepBtn.addEventListener('click', function () { triggerAccountRelogin('', ''); });
    headActions.appendChild(sweepBtn);

    head.appendChild(headActions);
    sec.appendChild(head);

    if (state.showVaultBatchImport) {
      var vbBox = document.createElement('div');
      vbBox.className = 'cpa-cas-inline-edit';
      var vbLbl = document.createElement('label');
      vbLbl.className = 'cpa-cas-label';
      vbLbl.textContent = '为已导入的 Codex 凭据批量补充账号密码/MFA（每行：邮箱或文件名----密码----TOTP密钥(可选)）';
      var vbTa = document.createElement('textarea');
      vbTa.className = 'cpa-cas-textarea';
      vbTa.autocomplete = 'off';
      vbTa.spellcheck = false;
      vbTa.disabled = state.vaultBatchBusy;
      vbTa.placeholder = 'alice@example.com----password----BASE32TOTPSECRET\ncodex-xxxx-bob@example.com-team.json----password';
      vbTa.value = state.vaultBatchText;
      vbTa.addEventListener('input', function (e) { state.vaultBatchText = e.target.value; });
      vbBox.appendChild(vbLbl);
      vbBox.appendChild(vbTa);
      if (state.vaultBatchStatusText) {
        var vbStatus = document.createElement('div');
        vbStatus.className = 'cpa-cas-banner ' + (state.vaultBatchStatusErr ? 'err' : 'ok');
        vbStatus.textContent = state.vaultBatchStatusText;
        vbBox.appendChild(vbStatus);
      }
      var vbActs = document.createElement('div');
      vbActs.className = 'cpa-cas-actions';
      var vbRunBtn = document.createElement('button');
      vbRunBtn.type = 'button';
      vbRunBtn.className = 'cpa-cas-btn sm primary';
      vbRunBtn.disabled = state.vaultBatchBusy || !state.authValue;
      vbRunBtn.textContent = state.vaultBatchBusy ? '录入中...' : '匹配并加密保存';
      vbRunBtn.addEventListener('click', runVaultBatchEnroll);
      vbActs.appendChild(vbRunBtn);
      vbBox.appendChild(vbActs);
      sec.appendChild(vbBox);
    }

    if (state.accountsGlobalPausedUntil) {
      var pauseBanner = document.createElement('div');
      pauseBanner.className = 'cpa-cas-banner warn';
      pauseBanner.textContent = 'Auth Service 暂时不可用，自动巡检已暂停至 ' + formatTimeShort(state.accountsGlobalPausedUntil) + '。';
      sec.appendChild(pauseBanner);
    }

    if (state.accountsError) {
      var errBanner = document.createElement('div');
      errBanner.className = 'cpa-cas-banner err';
      errBanner.textContent = state.accountsError;
      sec.appendChild(errBanner);
    }
    if (state.accountsNotice) {
      var noticeBanner = document.createElement('div');
      noticeBanner.className = 'cpa-cas-banner ' + (state.accountsNoticeErr ? 'err' : 'ok');
      noticeBanner.textContent = state.accountsNotice;
      sec.appendChild(noticeBanner);
    }

    if (state.accounts.length === 0) {
      var emptyHint = document.createElement('div');
      emptyHint.className = 'cpa-cas-hint';
      emptyHint.textContent = '暂无托管账号。在 OAuth 页面执行 Codex 自动登录或 SIWC 自动绑定时勾选「托管账号以便掉线后自动重登」，账号密钥将以本地 AES-256-GCM 加密写入保险库并在掉线时自动恢复。';
      sec.appendChild(emptyHint);
      return sec;
    }

    var list = document.createElement('div');
    list.className = 'cpa-cas-maint-list';

    state.accounts.forEach(function (acc) {
      var row = document.createElement('div');
      row.className = 'cpa-cas-maint-row';

      var top = document.createElement('div');
      top.className = 'cpa-cas-maint-row-top';

      var idWrap = document.createElement('div');
      var emailEl = document.createElement('strong');
      emailEl.style.fontSize = '12px';
      emailEl.textContent = acc.email || acc.auth_id;
      idWrap.appendChild(emailEl);
      if (acc.email && acc.auth_id) {
        var authCode = document.createElement('div');
        authCode.className = 'cpa-cas-code';
        authCode.textContent = acc.auth_id;
        idWrap.appendChild(authCode);
      }
      top.appendChild(idWrap);

      var badges = document.createElement('div');
      badges.className = 'cpa-cas-maint-badges';

      var codexLabel = 'Codex: ' + (acc.codex_status || 'unknown');
      var codexKind = '';
      if (acc.codex_status === 'healthy') { codexLabel = 'Codex: 正常'; codexKind = 'ok'; }
      else if (acc.codex_status === 'siwc_only') { codexLabel = 'Codex: 仅 SIWC'; codexKind = 'ok'; }
      else if (acc.codex_status === 'dropped') { codexLabel = 'Codex: 已掉线'; codexKind = 'err'; }
      else if (acc.codex_status === 'disabled') { codexLabel = 'Codex: 已禁用'; codexKind = ''; }
      else if (acc.codex_status === 'missing') { codexLabel = 'Codex: 凭证缺失'; codexKind = 'warn'; }
      badges.appendChild(buildStatusBadge(codexLabel, codexKind));

      var siwcLabel = 'SIWC: ' + (acc.siwc_status || 'off');
      var siwcKind = '';
      if (acc.siwc_status === 'valid' || acc.siwc_status === 'active' || acc.siwc_status === 'on' || acc.siwc_status === 'bound') {
        siwcLabel = 'SIWC: 正常'; siwcKind = 'ok';
      } else if (acc.siwc_status === 'invalid') {
        siwcLabel = 'SIWC: 已失效'; siwcKind = 'err';
      } else if (acc.siwc_status === 'off') {
        siwcLabel = 'SIWC: 未绑定'; siwcKind = '';
      } else if (acc.siwc_status === 'missing') {
        siwcLabel = 'SIWC: 缺失'; siwcKind = 'warn';
      }
      badges.appendChild(buildStatusBadge(siwcLabel, siwcKind));

      if (acc.in_flight) {
        badges.appendChild(buildStatusBadge('重登中...', 'warn'));
      }
      if (acc.stopped_reason) {
        badges.appendChild(buildStatusBadge('已熔断: ' + acc.stopped_reason, 'err'));
      }
      top.appendChild(badges);
      row.appendChild(top);

      var toggles = document.createElement('div');
      toggles.className = 'cpa-cas-maint-toggles';

      var addToggle = function (labelText, checked, fieldKey) {
        var l = document.createElement('label');
        l.className = 'cpa-cas-check';
        var c = document.createElement('input');
        c.type = 'checkbox';
        c.checked = Boolean(checked);
        c.addEventListener('change', function (e) {
          var patch = {};
          patch[fieldKey] = Boolean(e.target.checked);
          updateAccountProfile(acc.auth_id, patch);
        });
        l.appendChild(c);
        l.appendChild(document.createTextNode(labelText));
        toggles.appendChild(l);
      };
      addToggle('启用自动维护', acc.enabled, 'enabled');
      addToggle('维护 Codex', acc.maintain_codex, 'maintain_codex');
      addToggle('维护 SIWC', acc.maintain_siwc, 'maintain_siwc');
      row.appendChild(toggles);

      var metaParts = [];
      if (acc.last_relogin_at) {
        metaParts.push('上次重登: ' + formatTimeShort(acc.last_relogin_at) + (acc.last_relogin_target ? ' (' + acc.last_relogin_target + ')' : ''));
      }
      if (acc.next_retry_after) {
        metaParts.push('下次重试: ' + formatTimeShort(acc.next_retry_after));
      }
      if (acc.last_error) {
        metaParts.push('最近错误: ' + acc.last_error);
      }
      if (metaParts.length > 0) {
        var metaEl = document.createElement('div');
        metaEl.className = 'cpa-cas-maint-meta';
        metaEl.textContent = metaParts.join(' · ');
        row.appendChild(metaEl);
      }

      var rowActions = document.createElement('div');
      rowActions.className = 'cpa-cas-actions';

      var reloginBtn = document.createElement('button');
      reloginBtn.type = 'button';
      reloginBtn.className = 'cpa-cas-btn sm primary';
      reloginBtn.disabled = !state.configured || Boolean(acc.in_flight) || !acc.has_password;
      reloginBtn.textContent = acc.in_flight ? '重登中...' : '立即重登';
      reloginBtn.addEventListener('click', function () {
        var mode = 'auto';
        if (!acc.needs_relogin_codex && !acc.needs_relogin_siwc) {
          if (acc.maintain_codex && acc.maintain_siwc) mode = 'both';
          else if (acc.maintain_siwc) mode = 'siwc';
          else mode = 'codex';
        }
        triggerAccountRelogin(acc.auth_id, mode);
      });
      rowActions.appendChild(reloginBtn);

      var editBtn = document.createElement('button');
      editBtn.type = 'button';
      editBtn.className = 'cpa-cas-btn sm';
      editBtn.textContent = state.editingAccountId === acc.auth_id ? '取消编辑' : '更新密钥';
      editBtn.addEventListener('click', function () {
        if (state.editingAccountId === acc.auth_id) {
          state.editingAccountId = '';
        } else {
          state.editingAccountId = acc.auth_id;
        }
        state.editAccountForm.password = '';
        state.editAccountForm.mfa_secret = '';
        renderConfigSection();
      });
      rowActions.appendChild(editBtn);

      if (acc.stopped_reason || acc.consecutive_fails > 0) {
        var resetBtn = document.createElement('button');
        resetBtn.type = 'button';
        resetBtn.className = 'cpa-cas-btn sm';
        resetBtn.textContent = '重置熔断';
        resetBtn.addEventListener('click', function () {
          updateAccountProfile(acc.auth_id, { reset_failure: true });
        });
        rowActions.appendChild(resetBtn);
      }

      var delBtn = document.createElement('button');
      delBtn.type = 'button';
      delBtn.className = 'cpa-cas-btn sm danger';
      delBtn.textContent = '移除托管';
      delBtn.addEventListener('click', function () {
        deleteAccountProfile(acc.auth_id);
      });
      rowActions.appendChild(delBtn);

      row.appendChild(rowActions);

      if (state.editingAccountId === acc.auth_id) {
        var editBox = document.createElement('div');
        editBox.className = 'cpa-cas-inline-edit';
        var editGrid = document.createElement('div');
        editGrid.className = 'cpa-cas-grid2';

        var epWrap = document.createElement('div');
        epWrap.className = 'cpa-cas-field';
        var epLbl = document.createElement('label');
        epLbl.className = 'cpa-cas-label';
        epLbl.textContent = '新密码（留空保持不变）';
        var epIn = document.createElement('input');
        epIn.type = 'password';
        epIn.autocomplete = 'off';
        epIn.className = 'cpa-cas-input';
        epIn.value = state.editAccountForm.password;
        epIn.addEventListener('input', function (e) { state.editAccountForm.password = e.target.value; });
        epWrap.appendChild(epLbl);
        epWrap.appendChild(epIn);

        var emWrap = document.createElement('div');
        emWrap.className = 'cpa-cas-field';
        var emLbl = document.createElement('label');
        emLbl.className = 'cpa-cas-label';
        emLbl.textContent = '新 TOTP 密钥（留空保持不变）';
        var emIn = document.createElement('input');
        emIn.type = 'password';
        emIn.autocomplete = 'off';
        emIn.className = 'cpa-cas-input';
        emIn.value = state.editAccountForm.mfa_secret;
        emIn.addEventListener('input', function (e) { state.editAccountForm.mfa_secret = e.target.value; });
        emWrap.appendChild(emLbl);
        emWrap.appendChild(emIn);

        editGrid.appendChild(epWrap);
        editGrid.appendChild(emWrap);
        editBox.appendChild(editGrid);

        var editActions = document.createElement('div');
        editActions.className = 'cpa-cas-actions';
        var saveSecretBtn = document.createElement('button');
        saveSecretBtn.type = 'button';
        saveSecretBtn.className = 'cpa-cas-btn sm primary';
        saveSecretBtn.textContent = '保存密钥并清除熔断';
        saveSecretBtn.addEventListener('click', function () {
          var patch = { reset_failure: true };
          if (state.editAccountForm.password) patch.password = state.editAccountForm.password;
          if (state.editAccountForm.mfa_secret.trim()) patch.mfa_secret = state.editAccountForm.mfa_secret.trim();
          updateAccountProfile(acc.auth_id, patch);
        });
        editActions.appendChild(saveSecretBtn);
        editBox.appendChild(editActions);
        row.appendChild(editBox);
      }

      list.appendChild(row);
    });

    sec.appendChild(list);
    return sec;
  }

  function renderConfigSection() {
    if (!configRowEl || !document.body.contains(configRowEl)) return;
    var host = configRowEl.querySelector('[data-cpa-cas-config-body="1"]');
    if (!host) return;
    host.innerHTML = '';
    host.appendChild(buildConfigFormContent());
    host.appendChild(buildAccountsMaintenanceSection());
  }

  // ---- Mount 2: /oauth native Codex OAuth modal unification ----
  function findOpenCodexOAuthDialog() {
    var dialogs = document.querySelectorAll('[class*="OAuthFlowDialog-module__dialog___"]');
    for (var i = 0; i < dialogs.length; i++) {
      var titleEl = dialogs[i].querySelector('[class*="OAuthFlowDialog-module__headingTitle___"]');
      if (titleEl && titleEl.textContent && titleEl.textContent.trim() === 'Codex OAuth') {
        return dialogs[i];
      }
    }
    return null;
  }

  function ensureCodexModalMounted() {
    var dialog = findOpenCodexOAuthDialog();
    if (!dialog) return;
    ensureStyles();

    var nativeView = dialog.querySelector('[class*="OAuthFlowDialog-module__view___"]');
    if (!nativeView || !nativeView.parentElement) return;
    var modalBody = nativeView.parentElement;

    var needsRender = false;
    var switcher = modalBody.querySelector('[data-cpa-cas-mode-switcher="1"]');
    if (!switcher) {
      switcher = document.createElement('div');
      switcher.className = 'cpa-cas-seg';
      switcher.setAttribute('data-cpa-cas-mode-switcher', '1');
      modalBody.insertBefore(switcher, nativeView);
      needsRender = true;
    }

    var autoHost = modalBody.querySelector('[data-cpa-cas-auto-panel="1"]');
    if (!autoHost) {
      autoHost = document.createElement('div');
      autoHost.setAttribute('data-cpa-cas-auto-panel', '1');
      modalBody.appendChild(autoHost);
      needsRender = true;
      if (state.authValue && !state.configLoaded && !state.loadingConfig) {
        loadConfig();
      }
    }

    applyModalModeVisibility(dialog, nativeView, autoHost);
    if (needsRender) {
      renderModalSwitcher(switcher, dialog, nativeView, autoHost);
      if (state.modalMode === 'auto') {
        renderModalPanelInto(autoHost);
      }
    }
  }

  function applyModalModeVisibility(dialog, nativeView, autoHost) {
    var footer = dialog.querySelector('.modal-footer');
    var isAuto = state.modalMode === 'auto';
    if (nativeView) nativeView.style.display = isAuto ? 'none' : '';
    if (footer) footer.style.display = isAuto ? 'none' : '';
    if (autoHost) autoHost.style.display = isAuto ? '' : 'none';
  }

  function renderModalSwitcher(switcher, dialog, nativeView, autoHost) {
    switcher.innerHTML = '';
    [
      { id: 'browser', label: '浏览器授权登录' },
      { id: 'auto', label: '自动登录 (Auth Service)' }
    ].forEach(function (tab) {
      var btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'cpa-cas-seg-btn' + (state.modalMode === tab.id ? ' active' : '');
      btn.setAttribute('data-cpa-cas-mode', tab.id);
      btn.textContent = tab.label;
      btn.addEventListener('click', function () {
        state.modalMode = tab.id;
        applyModalModeVisibility(dialog, nativeView, autoHost);
        renderModalSwitcher(switcher, dialog, nativeView, autoHost);
        if (state.modalMode === 'auto') {
          if (state.authValue && !state.configLoaded && !state.loadingConfig) loadConfig();
          renderModalPanelInto(autoHost);
        }
      });
      switcher.appendChild(btn);
    });
  }

  function buildProxyStatusNote() {
    var loginProxy = getOAuthPageLoginProxy();
    var note = document.createElement('div');
    note.className = 'cpa-cas-proxy-note';
    if (loginProxy) {
      var lbl = document.createElement('span');
      lbl.textContent = '使用 OAuth 登录代理：';
      var code = document.createElement('code');
      code.className = 'cpa-cas-code';
      code.textContent = loginProxy;
      note.appendChild(lbl);
      note.appendChild(code);
    } else if (state.globalProxyConfigured) {
      note.textContent = '未填写登录代理：自动回退全局 proxy-url（在 OAuth 页顶部填写登录代理可覆盖）。';
    } else {
      note.textContent = '未填写登录代理：将以直连模式发送 proxy: null（需服务开启 AUTH_ALLOW_DIRECT=true）。';
    }
    return note;
  }

  function renderModalPanel() {
    var dialog = findOpenCodexOAuthDialog();
    if (!dialog) return;
    var autoHost = dialog.querySelector('[data-cpa-cas-auto-panel="1"]');
    if (!autoHost) return;
    if (state.modalMode === 'auto') {
      renderModalPanelInto(autoHost);
    }
  }

  function renderModalPanelInto(host) {
    host.innerHTML = '';
    var stack = document.createElement('div');
    stack.className = 'cpa-cas-stack';

    var topbar = document.createElement('div');
    topbar.className = 'cpa-cas-topbar';

    var subtabs = document.createElement('div');
    subtabs.className = 'cpa-cas-subtabs';
    [
      { id: 'single', label: '单个账号' },
      { id: 'batch', label: '批量导入' }
    ].forEach(function (t) {
      var b = document.createElement('button');
      b.type = 'button';
      b.className = 'cpa-cas-subtab' + (!state.showInlineConfig && state.autoSubTab === t.id ? ' active' : '');
      b.setAttribute('data-cpa-cas-subtab', t.id);
      b.textContent = t.label;
      b.addEventListener('click', function () {
        state.autoSubTab = t.id;
        state.showInlineConfig = false;
        renderModalPanelInto(host);
        if (host.parentNode && typeof host.parentNode.scrollTop === 'number') {
          host.parentNode.scrollTop = 0;
        }
      });
      subtabs.appendChild(b);
    });
    topbar.appendChild(subtabs);

    var cfgToggle = document.createElement('button');
    cfgToggle.type = 'button';
    cfgToggle.className = 'cpa-cas-link-btn';
    cfgToggle.textContent = state.showInlineConfig ? '收起服务配置' : (state.configured ? '服务配置' : '配置服务');
    cfgToggle.addEventListener('click', function () {
      state.showInlineConfig = !state.showInlineConfig;
      renderModalPanelInto(host);
    });
    topbar.appendChild(cfgToggle);
    stack.appendChild(topbar);

    if (state.configLoaded && !state.configured) {
      var warn = document.createElement('div');
      warn.className = 'cpa-cas-banner warn';
      warn.appendChild(document.createTextNode('尚未完成 codex-auth-service 配置（需填写服务地址与密钥）。'));
      if (!state.showInlineConfig) {
        var openCfgBtn = document.createElement('button');
        openCfgBtn.type = 'button';
        openCfgBtn.className = 'cpa-cas-link-btn';
        openCfgBtn.style.marginLeft = '6px';
        openCfgBtn.textContent = '立即展开配置';
        openCfgBtn.addEventListener('click', function () {
          state.showInlineConfig = true;
          renderModalPanelInto(host);
        });
        warn.appendChild(openCfgBtn);
      }
      var goCfgBtn = document.createElement('button');
      goCfgBtn.type = 'button';
      goCfgBtn.className = 'cpa-cas-link-btn';
      goCfgBtn.style.marginLeft = '6px';
      goCfgBtn.textContent = '前往配置页';
      goCfgBtn.addEventListener('click', function () { navigateTo('/config'); });
      warn.appendChild(goCfgBtn);
      stack.appendChild(warn);
    }

    if (state.showInlineConfig) {
      var inlineCfg = document.createElement('div');
      inlineCfg.className = 'cpa-cas-cfg-inline';
      inlineCfg.appendChild(buildConfigFormContent());
      stack.appendChild(inlineCfg);
      host.appendChild(stack);
      return;
    }

    if (state.configStatusText && !state.configStatusErr && state.configured) {
      var savedHint = document.createElement('div');
      savedHint.className = 'cpa-cas-banner ok';
      savedHint.textContent = state.configStatusText;
      stack.appendChild(savedHint);
    }

    stack.appendChild(buildProxyStatusNote());

    if (state.autoSubTab === 'batch') {
      renderBatchPane(stack);
    } else {
      renderSinglePane(stack);
    }

    host.appendChild(stack);
  }

  function renderSinglePane(stack) {
    var emailWrap = document.createElement('div');
    emailWrap.className = 'cpa-cas-field';
    var emailLbl = document.createElement('label');
    emailLbl.className = 'cpa-cas-label';
    emailLbl.textContent = '账号邮箱';
    var emailIn = document.createElement('input');
    emailIn.type = 'email';
    emailIn.className = 'cpa-cas-input';
    emailIn.placeholder = 'account@example.com';
    emailIn.value = state.singleForm.email;
    emailIn.disabled = state.singleBusy;
    emailIn.addEventListener('input', function (e) { state.singleForm.email = e.target.value; });
    emailWrap.appendChild(emailLbl);
    emailWrap.appendChild(emailIn);
    stack.appendChild(emailWrap);

    var gridCred = document.createElement('div');
    gridCred.className = 'cpa-cas-grid2';

    var pwdWrap = document.createElement('div');
    pwdWrap.className = 'cpa-cas-field';
    var pwdLbl = document.createElement('label');
    pwdLbl.className = 'cpa-cas-label';
    pwdLbl.textContent = '账号密码';
    var pwdIn = document.createElement('input');
    pwdIn.type = 'password';
    pwdIn.autocomplete = 'off';
    pwdIn.className = 'cpa-cas-input';
    pwdIn.placeholder = '登录密码（勾选托管时本地加密保存）';
    pwdIn.value = state.singleForm.password;
    pwdIn.disabled = state.singleBusy;
    pwdIn.addEventListener('input', function (e) { state.singleForm.password = e.target.value; });
    pwdWrap.appendChild(pwdLbl);
    pwdWrap.appendChild(pwdIn);

    var mfaWrap = document.createElement('div');
    mfaWrap.className = 'cpa-cas-field';
    var mfaLbl = document.createElement('label');
    mfaLbl.className = 'cpa-cas-label';
    mfaLbl.textContent = 'TOTP 密钥（可选）';
    var mfaIn = document.createElement('input');
    mfaIn.type = 'password';
    mfaIn.autocomplete = 'off';
    mfaIn.className = 'cpa-cas-input';
    mfaIn.placeholder = 'Base32 2FA 密钥，无则留空';
    mfaIn.value = state.singleForm.mfa_secret;
    mfaIn.disabled = state.singleBusy;
    mfaIn.addEventListener('input', function (e) { state.singleForm.mfa_secret = e.target.value; });
    mfaWrap.appendChild(mfaLbl);
    mfaWrap.appendChild(mfaIn);

    gridCred.appendChild(pwdWrap);
    gridCred.appendChild(mfaWrap);
    stack.appendChild(gridCred);

    var gridWs = document.createElement('div');
    gridWs.className = 'cpa-cas-grid2';

    var polWrap = document.createElement('div');
    polWrap.className = 'cpa-cas-field';
    var polLbl = document.createElement('label');
    polLbl.className = 'cpa-cas-label';
    polLbl.textContent = '工作区策略';
    var polSel = document.createElement('select');
    polSel.className = 'cpa-cas-select';
    polSel.disabled = state.singleBusy;
    [
      { v: 'auto', t: 'auto（默认）' },
      { v: 'prefer_organization', t: 'prefer_organization' },
      { v: 'prefer_personal', t: 'prefer_personal' }
    ].forEach(function (opt) {
      var o = document.createElement('option');
      o.value = opt.v;
      o.textContent = opt.t;
      if ((state.singleForm.workspace_policy || 'auto') === opt.v) o.selected = true;
      polSel.appendChild(o);
    });
    polSel.addEventListener('change', function (e) { state.singleForm.workspace_policy = e.target.value; });
    polWrap.appendChild(polLbl);
    polWrap.appendChild(polSel);

    var acctWrap = document.createElement('div');
    acctWrap.className = 'cpa-cas-field';
    var acctLbl = document.createElement('label');
    acctLbl.className = 'cpa-cas-label';
    acctLbl.textContent = '指定工作区 ID（可选）';
    var acctIn = document.createElement('input');
    acctIn.type = 'text';
    acctIn.className = 'cpa-cas-input';
    acctIn.placeholder = '留空自动选择';
    acctIn.value = state.singleForm.expected_account_id;
    acctIn.disabled = state.singleBusy;
    acctIn.addEventListener('input', function (e) { state.singleForm.expected_account_id = e.target.value; });
    acctWrap.appendChild(acctLbl);
    acctWrap.appendChild(acctIn);

    gridWs.appendChild(polWrap);
    gridWs.appendChild(acctWrap);
    stack.appendChild(gridWs);

    var loginModeRow = document.createElement('div');
    loginModeRow.className = 'cpa-cas-maint-toggles';

    var loginCodexLbl = document.createElement('label');
    loginCodexLbl.className = 'cpa-cas-check';
    var loginCodexCb = document.createElement('input');
    loginCodexCb.type = 'checkbox';
    loginCodexCb.checked = Boolean(state.singleForm.login_codex);
    loginCodexCb.disabled = state.singleBusy;
    loginCodexCb.setAttribute('data-cpa-cas-single-login-codex', '1');
    loginCodexCb.addEventListener('change', function (e) {
      state.singleForm.login_codex = Boolean(e.target.checked);
      renderModalPanel();
    });
    loginCodexLbl.appendChild(loginCodexCb);
    loginCodexLbl.appendChild(document.createTextNode('登录 Codex OAuth'));
    loginModeRow.appendChild(loginCodexLbl);

    var bindSIWCLbl = document.createElement('label');
    bindSIWCLbl.className = 'cpa-cas-check';
    var bindSIWCCb = document.createElement('input');
    bindSIWCCb.type = 'checkbox';
    bindSIWCCb.checked = Boolean(state.singleForm.bind_siwc);
    bindSIWCCb.disabled = state.singleBusy;
    bindSIWCCb.setAttribute('data-cpa-cas-single-bind-siwc', '1');
    bindSIWCCb.addEventListener('change', function (e) {
      state.singleForm.bind_siwc = Boolean(e.target.checked);
      renderModalPanel();
    });
    bindSIWCLbl.appendChild(bindSIWCCb);
    bindSIWCLbl.appendChild(document.createTextNode('登录 / 绑定 SIWC'));
    loginModeRow.appendChild(bindSIWCLbl);
    stack.appendChild(loginModeRow);

    if (!state.singleForm.login_codex && !state.singleForm.bind_siwc) {
      var modeWarn = document.createElement('div');
      modeWarn.className = 'cpa-cas-banner warn';
      modeWarn.textContent = '请至少勾选一项登录目标（可单独登录 Codex、单独登录 SIWC，或两者同时登录）。';
      stack.appendChild(modeWarn);
    }

    var saveAutoLbl = document.createElement('label');
    saveAutoLbl.className = 'cpa-cas-check';
    var saveAutoCb = document.createElement('input');
    saveAutoCb.type = 'checkbox';
    saveAutoCb.checked = Boolean(state.singleForm.save_for_auto_relogin);
    saveAutoCb.disabled = state.singleBusy;
    saveAutoCb.setAttribute('data-cpa-cas-single-save-auto-relogin', '1');
    saveAutoCb.addEventListener('change', function (e) { state.singleForm.save_for_auto_relogin = Boolean(e.target.checked); });
    saveAutoLbl.appendChild(saveAutoCb);
    saveAutoLbl.appendChild(document.createTextNode('导入时加密记录账号/密码/MFA（重登免再输入，支持掉线自动重登）'));
    stack.appendChild(saveAutoLbl);

    if (state.singleBusy) {
      var prog = document.createElement('div');
      prog.className = 'cpa-cas-banner';
      var stTitle = document.createElement('strong');
      stTitle.textContent = '当前阶段：';
      prog.appendChild(stTitle);
      prog.appendChild(document.createTextNode(STAGE_LABELS[state.singleStage] || state.singleStage || '处理中'));
      if (state.singleProxyMode) {
        var pm = document.createElement('div');
        pm.className = 'cpa-cas-code';
        pm.textContent = '出口模式: ' + (PROXY_MODE_LABELS[state.singleProxyMode] || state.singleProxyMode);
        prog.appendChild(pm);
      }
      stack.appendChild(prog);
    }

    if (state.singleResult) {
      var r = state.singleResult;
      var okBox = document.createElement('div');
      okBox.className = 'cpa-cas-banner ok';
      var okTitle = document.createElement('strong');
      okTitle.textContent = '认证成功，凭据已保存';
      okBox.appendChild(okTitle);
      var addInfo = function (text) {
        var d = document.createElement('div');
        d.className = 'cpa-cas-code';
        d.textContent = text;
        okBox.appendChild(d);
      };
      if (r.auth_id) addInfo('文件: ' + r.auth_id);
      if (r.email) addInfo('邮箱: ' + r.email);
      if (r.account_id) addInfo('工作区: ' + r.account_id + (r.plan_type ? ' (' + r.plan_type + ')' : ''));
      if (r.selection_reason) addInfo('选择原因: ' + r.selection_reason);
      if (r.siwc_bound === true) {
        addInfo('SIWC: 已绑定' + (r.siwc_client_id ? ' (' + r.siwc_client_id + ')' : ''));
      } else if (r.siwc_error) {
        addInfo('SIWC 绑定失败: ' + r.siwc_error);
      }
      if (r.vault_saved === true) {
        addInfo('保险库: 已加密记录账号密码/MFA（后续重登无需再次输入）');
      } else if (r.vault_error) {
        addInfo('保险库保存失败: ' + r.vault_error);
      }
      stack.appendChild(okBox);
    } else if (state.singleStatusText && state.singleStatusErr) {
      var errBox = document.createElement('div');
      errBox.className = 'cpa-cas-banner err';
      errBox.textContent = state.singleStatusText;
      stack.appendChild(errBox);
    }

    var actions = document.createElement('div');
    actions.className = 'cpa-cas-actions';
    if (state.singleBusy) {
      var cancelBtn = document.createElement('button');
      cancelBtn.type = 'button';
      cancelBtn.className = 'cpa-cas-btn danger';
      cancelBtn.textContent = '取消认证任务';
      cancelBtn.addEventListener('click', cancelSingleLogin);
      actions.appendChild(cancelBtn);
    } else {
      var startBtn = document.createElement('button');
      startBtn.type = 'button';
      startBtn.className = 'cpa-cas-btn primary';
      startBtn.disabled = !state.configured;
      startBtn.textContent = '开始自动登录';
      startBtn.addEventListener('click', startSingleLogin);
      actions.appendChild(startBtn);
      if (state.singleResult) {
        var viewBtn = document.createElement('button');
        viewBtn.type = 'button';
        viewBtn.className = 'cpa-cas-btn';
        viewBtn.textContent = '查看凭证';
        viewBtn.addEventListener('click', function () { navigateTo('/auth-files'); });
        actions.appendChild(viewBtn);
      }
    }
    stack.appendChild(actions);
  }

  function renderBatchPane(stack) {
    var parsed = parseBatchText(state.batchText);

    var textWrap = document.createElement('div');
    textWrap.className = 'cpa-cas-field';
    var lbl = document.createElement('label');
    lbl.className = 'cpa-cas-label';
    lbl.textContent = '账号列表（每行一个，支持 ---- / | / Tab / , 分隔）';
    var ta = document.createElement('textarea');
    ta.className = 'cpa-cas-textarea';
    ta.autocomplete = 'off';
    ta.spellcheck = false;
    ta.disabled = state.batchRunning;
    ta.placeholder = 'email----password\nemail----password----BASE32TOTPSECRET\nemail----password----BASE32TOTPSECRET----expected_account_id';
    ta.value = state.batchText;
    ta.addEventListener('input', function (e) {
      state.batchText = e.target.value;
      var infoEl = stack.querySelector('[data-cpa-cas-batch-parse-info="1"]');
      if (infoEl) {
        var p = parseBatchText(state.batchText);
        var mfaCount = p.valid.filter(function (x) { return Boolean(x.mfa_secret); }).length;
        infoEl.textContent = '已解析 ' + p.valid.length + ' 个有效账号（含 ' + mfaCount + ' 个 TOTP）' + (p.errors.length ? ' · ' + p.errors.length + ' 行格式错误：' + p.errors[0] : '');
      }
    });
    var parseInfo = document.createElement('div');
    parseInfo.className = 'cpa-cas-hint';
    parseInfo.setAttribute('data-cpa-cas-batch-parse-info', '1');
    var mfaCnt = parsed.valid.filter(function (x) { return Boolean(x.mfa_secret); }).length;
    parseInfo.textContent = '已解析 ' + parsed.valid.length + ' 个有效账号（含 ' + mfaCnt + ' 个 TOTP）' + (parsed.errors.length ? ' · ' + parsed.errors.length + ' 行格式错误：' + parsed.errors[0] : '');
    textWrap.appendChild(lbl);
    textWrap.appendChild(ta);
    textWrap.appendChild(parseInfo);
    stack.appendChild(textWrap);

    var gridOpts = document.createElement('div');
    gridOpts.className = 'cpa-cas-grid2';

    var concWrap = document.createElement('div');
    concWrap.className = 'cpa-cas-field';
    var concLbl = document.createElement('label');
    concLbl.className = 'cpa-cas-label';
    concLbl.textContent = '最大并发数（1–16）';
    var concIn = document.createElement('input');
    concIn.type = 'number';
    concIn.min = '1';
    concIn.max = '16';
    concIn.className = 'cpa-cas-input';
    concIn.value = String(state.batchConcurrency);
    concIn.disabled = state.batchRunning;
    concIn.addEventListener('change', function (e) {
      var v = parseInt(e.target.value, 10);
      state.batchConcurrency = isNaN(v) ? 3 : Math.max(1, Math.min(16, v));
      e.target.value = String(state.batchConcurrency);
    });
    concWrap.appendChild(concLbl);
    concWrap.appendChild(concIn);

    var polWrap = document.createElement('div');
    polWrap.className = 'cpa-cas-field';
    var polLbl = document.createElement('label');
    polLbl.className = 'cpa-cas-label';
    polLbl.textContent = '工作区策略';
    var polSel = document.createElement('select');
    polSel.className = 'cpa-cas-select';
    polSel.disabled = state.batchRunning;
    [
      { v: 'auto', t: 'auto（默认）' },
      { v: 'prefer_organization', t: 'prefer_organization' },
      { v: 'prefer_personal', t: 'prefer_personal' }
    ].forEach(function (opt) {
      var o = document.createElement('option');
      o.value = opt.v;
      o.textContent = opt.t;
      if ((state.batchWorkspacePolicy || 'auto') === opt.v) o.selected = true;
      polSel.appendChild(o);
    });
    polSel.addEventListener('change', function (e) { state.batchWorkspacePolicy = e.target.value; });
    polWrap.appendChild(polLbl);
    polWrap.appendChild(polSel);

    gridOpts.appendChild(concWrap);
    gridOpts.appendChild(polWrap);
    stack.appendChild(gridOpts);

    var batchModeRow = document.createElement('div');
    batchModeRow.className = 'cpa-cas-maint-toggles';

    var batchCodexLbl = document.createElement('label');
    batchCodexLbl.className = 'cpa-cas-check';
    var batchCodexCb = document.createElement('input');
    batchCodexCb.type = 'checkbox';
    batchCodexCb.checked = Boolean(state.batchLoginCodex);
    batchCodexCb.disabled = state.batchRunning;
    batchCodexCb.setAttribute('data-cpa-cas-batch-login-codex', '1');
    batchCodexCb.addEventListener('change', function (e) {
      state.batchLoginCodex = Boolean(e.target.checked);
      renderModalPanel();
    });
    batchCodexLbl.appendChild(batchCodexCb);
    batchCodexLbl.appendChild(document.createTextNode('登录 Codex OAuth'));
    batchModeRow.appendChild(batchCodexLbl);

    var batchSIWCLbl = document.createElement('label');
    batchSIWCLbl.className = 'cpa-cas-check';
    var batchSIWCCb = document.createElement('input');
    batchSIWCCb.type = 'checkbox';
    batchSIWCCb.checked = Boolean(state.batchBindSIWC);
    batchSIWCCb.disabled = state.batchRunning;
    batchSIWCCb.setAttribute('data-cpa-cas-batch-bind-siwc', '1');
    batchSIWCCb.addEventListener('change', function (e) {
      state.batchBindSIWC = Boolean(e.target.checked);
      renderModalPanel();
    });
    batchSIWCLbl.appendChild(batchSIWCCb);
    batchSIWCLbl.appendChild(document.createTextNode('登录 / 绑定 SIWC'));
    batchModeRow.appendChild(batchSIWCLbl);
    stack.appendChild(batchModeRow);

    if (!state.batchLoginCodex && !state.batchBindSIWC) {
      var batchModeWarn = document.createElement('div');
      batchModeWarn.className = 'cpa-cas-banner warn';
      batchModeWarn.textContent = '请至少勾选一项批量登录目标（可只登 Codex、只登 SIWC，或同时登录）。';
      stack.appendChild(batchModeWarn);
    }

    var batchAutoLbl = document.createElement('label');
    batchAutoLbl.className = 'cpa-cas-check';
    var batchAutoCb = document.createElement('input');
    batchAutoCb.type = 'checkbox';
    batchAutoCb.checked = Boolean(state.batchSaveForAutoRelogin);
    batchAutoCb.disabled = state.batchRunning;
    batchAutoCb.setAttribute('data-cpa-cas-batch-save-auto-relogin', '1');
    batchAutoCb.addEventListener('change', function (e) { state.batchSaveForAutoRelogin = Boolean(e.target.checked); });
    batchAutoLbl.appendChild(batchAutoCb);
    batchAutoLbl.appendChild(document.createTextNode('批量导入时加密记录账号/密码/MFA（重登免再输入，支持掉线自动重登）'));
    stack.appendChild(batchAutoLbl);

    if (state.batchItems.length > 0) {
      var okN = 0, runN = 0, waitN = 0, errN = 0;
      state.batchItems.forEach(function (it) {
        if (it.status === 'ok') okN++;
        else if (it.status === 'running') runN++;
        else if (it.status === 'queued') waitN++;
        else errN++;
      });
      var summary = document.createElement('div');
      summary.className = 'cpa-cas-batch-summary';
      summary.textContent = '总计 ' + state.batchItems.length + ' · 成功 ' + okN + ' · 进行中 ' + runN + ' · 排队 ' + waitN + ' · 失败/取消 ' + errN;
      stack.appendChild(summary);

      var list = document.createElement('div');
      list.className = 'cpa-cas-batch-list';
      state.batchItems.forEach(function (it) {
        var row = document.createElement('div');
        row.className = 'cpa-cas-batch-item';
        var em = document.createElement('span');
        em.className = 'cpa-cas-batch-email';
        em.title = it.email;
        em.textContent = it.email;

        var st = document.createElement('span');
        var cls = 'cpa-cas-batch-status';
        var txt = '';
        var tip = '';
        if (it.status === 'ok') {
          cls += it.siwcError ? ' err' : ' ok';
          var suffix = [];
          if (it.planType) suffix.push(it.planType);
          if (it.siwcBound) suffix.push('SIWC');
          else if (it.siwcError) suffix.push('SIWC失败: ' + it.siwcError);
          if (it.vaultSaved) suffix.push('已记录账密');
          else if (it.vaultError) suffix.push('入库失败');
          txt = '已导入' + (suffix.length ? ' (' + suffix.join(' · ') + ')' : '');
          tip = it.siwcError ? ('Codex 已导入，SIWC 绑定失败: ' + it.siwcError) : (it.vaultError ? ('凭据已导入，保险库记录失败: ' + it.vaultError) : txt);
        } else if (it.status === 'running') {
          cls += ' run';
          txt = STAGE_LABELS[it.stage] || it.stage || '进行中';
        } else if (it.status === 'queued') {
          txt = '排队中';
        } else if (it.status === 'canceled') {
          cls += ' err';
          txt = '已取消';
        } else {
          cls += ' err';
          txt = it.error || '失败';
        }
        st.className = cls;
        st.title = tip || txt;
        st.textContent = txt;

        row.appendChild(em);
        row.appendChild(st);
        list.appendChild(row);
      });
      stack.appendChild(list);
    }

    var actions = document.createElement('div');
    actions.className = 'cpa-cas-actions';
    if (state.batchRunning) {
      var stopBtn = document.createElement('button');
      stopBtn.type = 'button';
      stopBtn.className = 'cpa-cas-btn danger';
      stopBtn.textContent = '停止全部任务';
      stopBtn.addEventListener('click', stopBatchLogin);
      actions.appendChild(stopBtn);
    } else {
      var startBatchBtn = document.createElement('button');
      startBatchBtn.type = 'button';
      startBatchBtn.className = 'cpa-cas-btn primary';
      startBatchBtn.disabled = !state.configured || (!state.batchLoginCodex && !state.batchBindSIWC);
      startBatchBtn.textContent = '开始批量登录';
      startBatchBtn.addEventListener('click', function () { startBatchLogin(); });
      actions.appendChild(startBatchBtn);

      var hasRetryable = state.batchItems.some(function (it) {
        return (it.status === 'error' || it.status === 'canceled') && Boolean(it.password);
      });
      if (hasRetryable) {
        var retryBtn = document.createElement('button');
        retryBtn.type = 'button';
        retryBtn.className = 'cpa-cas-btn';
        retryBtn.textContent = '重试失败项';
        retryBtn.addEventListener('click', retryFailedBatchItems);
        actions.appendChild(retryBtn);
      }
      var hasSucceeded = state.batchItems.some(function (it) { return it.status === 'ok'; });
      if (hasSucceeded) {
        var viewBtn = document.createElement('button');
        viewBtn.type = 'button';
        viewBtn.className = 'cpa-cas-btn';
        viewBtn.textContent = '查看凭证';
        viewBtn.addEventListener('click', function () { navigateTo('/auth-files'); });
        actions.appendChild(viewBtn);
      }
    }
    stack.appendChild(actions);
  }

  // ---- Mount 3: /oauth native SIWC Bind modal unification ----
  function findOpenSIWCBindDialog() {
    var dialogs = document.querySelectorAll('[class*="OAuthFlowDialog-module__dialog___"]');
    for (var i = 0; i < dialogs.length; i++) {
      var titleEl = dialogs[i].querySelector('[class*="OAuthFlowDialog-module__headingTitle___"]');
      var captionEl = dialogs[i].querySelector('[class*="OAuthFlowDialog-module__headingCaption___"]');
      var title = titleEl && titleEl.textContent ? titleEl.textContent.trim() : '';
      var caption = captionEl && captionEl.textContent ? captionEl.textContent.trim() : '';
      if (title && title !== 'Codex OAuth' && title.indexOf('SIWC') !== -1 && caption.indexOf('Codex') !== -1) {
        return dialogs[i];
      }
    }
    return null;
  }

  function loadSIWCTargets() {
    if (!state.authHeader || !state.authValue || !prevFetch || state.siwcTargetsLoading) return;
    state.siwcTargetsLoading = true;
    renderSIWCModalPanel();
    prevFetch(apiURL('/v8/management/credentials'), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      state.siwcTargetsLoading = false;
      state.siwcTargetsLoaded = true;
      var files = (data && Array.isArray(data.files)) ? data.files : [];
      state.siwcTargets = files.filter(function (f) {
        if (!f) return false;
        if (f.siwc_bind_supported === true) return true;
        var p = String(f.provider || f.type || '').toLowerCase();
        return p === 'codex' && f.runtime_only !== true;
      });
      if (!state.siwcSingleForm.name) {
        if (state.siwcTargets.length > 0) {
          var first = state.siwcTargets[0];
          state.siwcSingleForm.name = first.name || first.id || '';
          if (!state.siwcSingleForm.email && first.email) {
            state.siwcSingleForm.email = first.email;
          }
        } else {
          state.siwcSingleForm.name = '__standalone__';
        }
      }
      renderSIWCModalPanel();
    }).catch(function () {
      state.siwcTargetsLoading = false;
      renderSIWCModalPanel();
    });
  }

  function stopSIWCSinglePoll() {
    if (siwcSinglePollTimer) {
      clearTimeout(siwcSinglePollTimer);
      siwcSinglePollTimer = null;
    }
  }

  function startSIWCSingleBind() {
    if (!prevFetch || state.siwcSingleBusy) return;
    var isStandalone = state.siwcSingleForm.name === '__standalone__';
    if (!isStandalone && !state.siwcSingleForm.name.trim()) {
      state.siwcSingleStatusText = '请选择目标 Codex 凭证或选择新建独立 SIWC 凭据';
      state.siwcSingleStatusErr = true;
      renderSIWCModalPanel();
      return;
    }
    if (isStandalone && !state.siwcSingleForm.email.trim()) {
      state.siwcSingleStatusText = '独立登录 SIWC 时请填写账号邮箱';
      state.siwcSingleStatusErr = true;
      renderSIWCModalPanel();
      return;
    }
    var vaultAcc = findVaultAccountForTarget(isStandalone ? '' : state.siwcSingleForm.name, state.siwcSingleForm.email);
    if (!state.siwcSingleForm.password && !(vaultAcc && vaultAcc.has_password)) {
      state.siwcSingleStatusText = '请填写账号密码';
      state.siwcSingleStatusErr = true;
      renderSIWCModalPanel();
      return;
    }
    var loginProxy = getOAuthPageLoginProxy();
    state.siwcSingleBusy = true;
    state.siwcSingleResult = null;
    state.siwcSingleState = '';
    state.siwcSingleTaskId = '';
    state.siwcSingleStage = 'submitting';
    state.siwcSingleProxyMode = '';
    state.siwcSingleStatusText = isStandalone ? '正在提交独立 SIWC 登录任务...' : '正在提交 SIWC 自动绑定任务...';
    state.siwcSingleStatusErr = false;
    renderSIWCModalPanel();

    var payload = {
      email: state.siwcSingleForm.email.trim(),
      password: state.siwcSingleForm.password,
      mfa_secret: state.siwcSingleForm.mfa_secret.trim(),
      agent_name: state.siwcSingleForm.agent_name.trim(),
      save_for_auto_relogin: Boolean(state.siwcSingleForm.save_for_auto_relogin)
    };
    if (isStandalone) {
      payload.standalone = true;
      payload.workspace_policy = state.siwcSingleForm.workspace_policy || state.configForm.workspace_policy || 'auto';
    } else {
      payload.name = state.siwcSingleForm.name.trim();
    }
    if (loginProxy) {
      payload.proxy_url = loginProxy;
    }

    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/siwc-bind'), {
      method: 'POST',
      headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function (data) {
      state.siwcSingleState = data.state || '';
      state.siwcSingleTaskId = data.task_id || '';
      state.siwcSingleStage = data.stage || 'authorizing';
      state.siwcSingleProxyMode = data.proxy_mode || '';
      state.siwcSingleStatusText = 'SIWC 绑定进行中...';
      state.siwcSingleStatusErr = false;
      renderSIWCModalPanel();
      scheduleSIWCSinglePoll();
    }).catch(function (err) {
      state.siwcSingleBusy = false;
      state.siwcSingleStage = '';
      state.siwcSingleStatusText = '启动失败: ' + (err && err.message ? err.message : err);
      state.siwcSingleStatusErr = true;
      renderSIWCModalPanel();
    });
  }

  function scheduleSIWCSinglePoll() {
    if (!state.siwcSingleBusy || !state.siwcSingleState) return;
    siwcSinglePollTimer = setTimeout(pollSIWCSingleStatus, 1000);
  }

  function pollSIWCSingleStatus() {
    if (!state.siwcSingleBusy || !state.siwcSingleState || !prevFetch) return;
    var activeState = state.siwcSingleState;
    prevFetch(apiURL('/v8/management/oauth/status?state=' + encodeURIComponent(activeState)), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      if (state.siwcSingleState !== activeState) return;
      if (data.stage) state.siwcSingleStage = data.stage;
      if (data.proxy_mode) state.siwcSingleProxyMode = data.proxy_mode;
      if (data.status === 'wait') {
        renderSIWCModalPanel();
        scheduleSIWCSinglePoll();
        return;
      }
      stopSIWCSinglePoll();
      state.siwcSingleBusy = false;
      if (data.status === 'ok') {
        state.siwcSingleResult = data;
        state.siwcSingleForm.password = '';
        state.siwcSingleForm.mfa_secret = '';
        state.siwcSingleStatusText = 'SIWC 绑定成功';
        state.siwcSingleStatusErr = false;
        loadSIWCTargets();
        if (state.siwcSingleForm.save_for_auto_relogin) {
          loadAccounts();
        }
      } else {
        state.siwcSingleStatusText = 'SIWC 绑定失败: ' + (data.error || 'unknown error');
        state.siwcSingleStatusErr = true;
      }
      renderSIWCModalPanel();
    }).catch(function (err) {
      if (state.siwcSingleState !== activeState) return;
      stopSIWCSinglePoll();
      state.siwcSingleBusy = false;
      state.siwcSingleStatusText = '状态轮询失败: ' + (err && err.message ? err.message : err);
      state.siwcSingleStatusErr = true;
      renderSIWCModalPanel();
    });
  }

  function cancelSIWCSingleBind() {
    if (!state.siwcSingleState || !prevFetch) return;
    var targetState = state.siwcSingleState;
    stopSIWCSinglePoll();
    state.siwcSingleBusy = false;
    state.siwcSingleState = '';
    state.siwcSingleStage = '';
    state.siwcSingleStatusText = '已取消 SIWC 绑定任务';
    state.siwcSingleStatusErr = false;
    renderSIWCModalPanel();
    prevFetch(apiURL('/v8/management/oauth/session?state=' + encodeURIComponent(targetState)), {
      method: 'DELETE',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).catch(function () {});
  }

  function resolveSIWCBatchTarget(identifier) {
    var needle = String(identifier || '').trim().toLowerCase();
    if (!needle) return null;
    for (var i = 0; i < state.siwcTargets.length; i++) {
      var t = state.siwcTargets[i];
      var name = String(t.name || t.id || '').trim().toLowerCase();
      if (name && name === needle) return t;
    }
    var emailMatches = state.siwcTargets.filter(function (t) {
      return String(t.email || '').trim().toLowerCase() === needle;
    });
    if (emailMatches.length === 1) return emailMatches[0];
    if (emailMatches.length > 1) return { ambiguous: true, count: emailMatches.length };
    return null;
  }

  function parseSIWCBatchText(raw) {
    var lines = String(raw || '').split(/\r?\n/);
    var valid = [];
    var errors = [];
    for (var i = 0; i < lines.length; i++) {
      var line = lines[i];
      var trimmed = line.trim();
      if (!trimmed || trimmed.charAt(0) === '#') continue;
      var parts;
      if (line.indexOf('----') !== -1) parts = line.split('----');
      else if (line.indexOf('\t') !== -1) parts = line.split('\t');
      else if (line.indexOf('|') !== -1) parts = line.split('|');
      else if (line.indexOf(',') !== -1) parts = line.split(',');
      else parts = [trimmed];
      var ident = (parts[0] || '').trim();
      var password = parts[1] !== undefined ? parts[1] : '';
      var mfa = parts[2] !== undefined ? parts[2].trim() : '';
      if (!ident) {
        errors.push('第 ' + (i + 1) + ' 行缺少凭证标识/邮箱');
        continue;
      }
      var matched = resolveSIWCBatchTarget(ident);
      if (!matched) {
        errors.push('第 ' + (i + 1) + ' 行未匹配到现有 Codex 凭证：' + ident);
        continue;
      }
      if (matched.ambiguous) {
        errors.push('第 ' + (i + 1) + ' 行邮箱匹配到 ' + matched.count + ' 个凭证，请改用凭证文件名：' + ident);
        continue;
      }
      var matchedName = matched.name || matched.id;
      var matchedEmail = matched.email || (ident.indexOf('@') !== -1 ? ident : '');
      var vaultAcc = findVaultAccountForTarget(matchedName, matchedEmail);
      if (!password && !(vaultAcc && vaultAcc.has_password)) {
        errors.push('第 ' + (i + 1) + ' 行缺少密码（且未在保险库中找到记录）：' + ident);
        continue;
      }
      valid.push({
        id: ++siwcBatchSeq,
        name: matchedName,
        email: matchedEmail,
        password: password,
        mfa_secret: mfa,
        useVault: !password && Boolean(vaultAcc && vaultAcc.has_password),
        status: 'queued',
        stage: 'queued',
        state: '',
        taskId: '',
        clientId: '',
        error: ''
      });
    }
    return { valid: valid, errors: errors };
  }

  function startSIWCBatchBind() {
    if (!prevFetch || state.siwcBatchRunning) return;
    var parsed = parseSIWCBatchText(state.siwcBatchText);
    if (parsed.valid.length === 0) {
      state.siwcBatchItems = [];
      renderSIWCModalPanel();
      return;
    }
    state.siwcBatchItems = parsed.valid;
    state.siwcBatchRunning = true;
    state.siwcBatchStopped = false;
    renderSIWCModalPanel();
    pumpSIWCBatchQueue();
  }

  function retryFailedSIWCBatchItems() {
    if (state.siwcBatchRunning) return;
    var failed = state.siwcBatchItems.filter(function (it) {
      return (it.status === 'error' || it.status === 'canceled') && (it.password || it.useVault);
    });
    if (failed.length === 0) return;
    failed.forEach(function (it) {
      it.status = 'queued';
      it.stage = 'queued';
      it.state = '';
      it.taskId = '';
      it.error = '';
    });
    state.siwcBatchRunning = true;
    state.siwcBatchStopped = false;
    renderSIWCModalPanel();
    pumpSIWCBatchQueue();
  }

  function pumpSIWCBatchQueue() {
    if (!state.siwcBatchRunning || state.siwcBatchStopped) {
      checkSIWCBatchDone();
      return;
    }
    var limit = Math.max(1, Math.min(16, Number(state.siwcBatchConcurrency) || 3));
    var runningCount = 0;
    for (var i = 0; i < state.siwcBatchItems.length; i++) {
      if (state.siwcBatchItems[i].status === 'running') runningCount++;
    }
    for (var j = 0; j < state.siwcBatchItems.length && runningCount < limit; j++) {
      var item = state.siwcBatchItems[j];
      if (item.status === 'queued') {
        runningCount++;
        runSIWCBatchItem(item);
      }
    }
    checkSIWCBatchDone();
  }

  function checkSIWCBatchDone() {
    var hasActive = state.siwcBatchItems.some(function (it) {
      return it.status === 'running' || (!state.siwcBatchStopped && it.status === 'queued');
    });
    if (!hasActive && state.siwcBatchRunning) {
      state.siwcBatchRunning = false;
      loadSIWCTargets();
      if (state.siwcBatchSaveForAutoRelogin) {
        loadAccounts();
      }
      renderSIWCModalPanel();
    }
  }

  function runSIWCBatchItem(item) {
    item.status = 'running';
    item.stage = 'submitting';
    item.error = '';
    renderSIWCModalPanel();

    var loginProxy = getOAuthPageLoginProxy();
    var payload = {
      name: item.name,
      email: item.email || '',
      password: item.password,
      mfa_secret: item.mfa_secret || '',
      agent_name: state.siwcBatchAgentName.trim(),
      save_for_auto_relogin: Boolean(state.siwcBatchSaveForAutoRelogin)
    };
    if (loginProxy) {
      payload.proxy_url = loginProxy;
    }

    prevFetch(apiURL('/v8/management/oauth/codex-auth-service/siwc-bind'), {
      method: 'POST',
      headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function (data) {
      if (state.siwcBatchStopped) {
        item.status = 'canceled';
        item.stage = '';
        if (data && data.state) {
          prevFetch(apiURL('/v8/management/oauth/session?state=' + encodeURIComponent(data.state)), {
            method: 'DELETE',
            headers: authHeaders({ 'Accept': 'application/json' })
          }).catch(function () {});
        }
        renderSIWCModalPanel();
        pumpSIWCBatchQueue();
        return;
      }
      item.state = data.state || '';
      item.taskId = data.task_id || '';
      item.stage = data.stage || 'authorizing';
      renderSIWCModalPanel();
      siwcBatchPollTimers[item.id] = setTimeout(function () { pollSIWCBatchItem(item); }, 1000);
    }).catch(function (err) {
      item.status = 'error';
      item.stage = '';
      item.error = err && err.message ? err.message : String(err);
      renderSIWCModalPanel();
      pumpSIWCBatchQueue();
    });
  }

  function pollSIWCBatchItem(item) {
    delete siwcBatchPollTimers[item.id];
    if (state.siwcBatchStopped || item.status !== 'running' || !item.state || !prevFetch) return;
    var activeState = item.state;
    prevFetch(apiURL('/v8/management/oauth/status?state=' + encodeURIComponent(activeState)), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      if (item.state !== activeState || item.status !== 'running') return;
      if (data.stage) item.stage = data.stage;
      if (data.status === 'wait') {
        renderSIWCModalPanel();
        siwcBatchPollTimers[item.id] = setTimeout(function () { pollSIWCBatchItem(item); }, 1000);
        return;
      }
      if (data.status === 'ok') {
        item.status = 'ok';
        item.stage = '';
        item.clientId = data.siwc_client_id || '';
        item.password = '';
        item.mfa_secret = '';
      } else {
        item.status = 'error';
        item.stage = '';
        item.error = data.error || 'unknown error';
      }
      renderSIWCModalPanel();
      pumpSIWCBatchQueue();
    }).catch(function (err) {
      if (item.state !== activeState || item.status !== 'running') return;
      item.status = 'error';
      item.stage = '';
      item.error = '轮询失败: ' + (err && err.message ? err.message : err);
      renderSIWCModalPanel();
      pumpSIWCBatchQueue();
    });
  }

  function stopSIWCBatchBind() {
    state.siwcBatchStopped = true;
    Object.keys(siwcBatchPollTimers).forEach(function (k) {
      clearTimeout(siwcBatchPollTimers[k]);
      delete siwcBatchPollTimers[k];
    });
    state.siwcBatchItems.forEach(function (item) {
      if (item.status === 'queued') {
        item.status = 'canceled';
        item.stage = '';
      } else if (item.status === 'running') {
        var st = item.state;
        item.status = 'canceled';
        item.stage = '';
        if (st && prevFetch) {
          prevFetch(apiURL('/v8/management/oauth/session?state=' + encodeURIComponent(st)), {
            method: 'DELETE',
            headers: authHeaders({ 'Accept': 'application/json' })
          }).catch(function () {});
        }
      }
    });
    state.siwcBatchRunning = false;
    renderSIWCModalPanel();
  }

  function ensureSIWCModalMounted() {
    var dialog = findOpenSIWCBindDialog();
    if (!dialog) return;
    ensureStyles();

    var nativeView = dialog.querySelector('[class*="OAuthFlowDialog-module__view___"]');
    if (!nativeView || !nativeView.parentElement) return;
    var modalBody = nativeView.parentElement;

    var needsRender = false;
    var switcher = modalBody.querySelector('[data-cpa-cas-siwc-switcher="1"]');
    if (!switcher) {
      switcher = document.createElement('div');
      switcher.className = 'cpa-cas-seg';
      switcher.setAttribute('data-cpa-cas-siwc-switcher', '1');
      modalBody.insertBefore(switcher, nativeView);
      needsRender = true;
    }

    var autoHost = modalBody.querySelector('[data-cpa-cas-siwc-panel="1"]');
    if (!autoHost) {
      autoHost = document.createElement('div');
      autoHost.setAttribute('data-cpa-cas-siwc-panel', '1');
      modalBody.appendChild(autoHost);
      needsRender = true;
      if (state.authValue && !state.configLoaded && !state.loadingConfig) loadConfig();
      if (state.authValue && !state.siwcTargetsLoaded && !state.siwcTargetsLoading) loadSIWCTargets();
      if (state.authValue && !state.accountsLoaded && !state.accountsLoading) loadAccounts();
    }

    applySIWCModalVisibility(dialog, nativeView, autoHost);
    if (needsRender) {
      renderSIWCModalSwitcher(switcher, dialog, nativeView, autoHost);
      if (state.siwcModalMode === 'auto') {
        renderSIWCModalPanelInto(autoHost);
      } else if (state.siwcModalMode === 'browser_standalone') {
        renderSIWCStandaloneBrowserInto(autoHost);
      }
    }
  }

  function stopSIWCStandaloneBrowserPoll() {
    if (siwcStandaloneBrowserPollTimer) {
      clearTimeout(siwcStandaloneBrowserPollTimer);
      siwcStandaloneBrowserPollTimer = null;
    }
  }

  function startSIWCStandaloneBrowserLogin() {
    var b = state.siwcBrowserStandalone;
    if (!prevFetch || b.loading) return;
    stopSIWCStandaloneBrowserPoll();
    b.loading = true;
    b.url = '';
    b.state = '';
    b.result = null;
    b.statusText = '正在生成独立 SIWC 授权链接...';
    b.statusErr = false;
    renderSIWCModalPanel();

    var payload = { standalone: true };
    var loginProxy = getOAuthPageLoginProxy();
    if (loginProxy) payload.proxy_url = loginProxy;

    prevFetch(apiURL('/v8/management/oauth/siwc/bind'), {
      method: 'POST',
      headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
      body: JSON.stringify(payload)
    }).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function (data) {
      b.loading = false;
      b.url = data.url || '';
      b.state = data.state || '';
      b.statusText = '请打开下方链接完成登录，并将回调 URL 粘贴到下方提交';
      b.statusErr = false;
      renderSIWCModalPanel();
      if (b.state) scheduleSIWCStandaloneBrowserPoll();
    }).catch(function (err) {
      b.loading = false;
      b.statusText = '生成链接失败: ' + (err && err.message ? err.message : err);
      b.statusErr = true;
      renderSIWCModalPanel();
    });
  }

  function submitSIWCStandaloneBrowserCallback() {
    var b = state.siwcBrowserStandalone;
    if (!prevFetch || b.submitting) return;
    var raw = String(b.callbackUrl || '').trim();
    if (!raw) {
      b.statusText = '请先粘贴浏览器回调 URL';
      b.statusErr = true;
      renderSIWCModalPanel();
      return;
    }
    b.submitting = true;
    b.statusText = '正在提交回调并换取 SIWC 凭据...';
    b.statusErr = false;
    renderSIWCModalPanel();

    prevFetch(apiURL('/v8/management/oauth/callback'), {
      method: 'POST',
      headers: authHeaders({ 'Content-Type': 'application/json', 'Accept': 'application/json' }),
      body: JSON.stringify({ provider: 'codex', state: b.state || '', redirect_url: raw })
    }).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (body) {
        if (!resp.ok) throw new Error((body && body.error) || ('HTTP ' + resp.status));
        return body;
      });
    }).then(function () {
      b.submitting = false;
      b.callbackUrl = '';
      b.statusText = '回调已提交，正在保存独立 SIWC 凭据...';
      b.statusErr = false;
      renderSIWCModalPanel();
      if (b.state) scheduleSIWCStandaloneBrowserPoll();
    }).catch(function (err) {
      b.submitting = false;
      b.statusText = '提交回调失败: ' + (err && err.message ? err.message : err);
      b.statusErr = true;
      renderSIWCModalPanel();
    });
  }

  function scheduleSIWCStandaloneBrowserPoll() {
    stopSIWCStandaloneBrowserPoll();
    if (!state.siwcBrowserStandalone.state) return;
    siwcStandaloneBrowserPollTimer = setTimeout(pollSIWCStandaloneBrowserStatus, 1200);
  }

  function pollSIWCStandaloneBrowserStatus() {
    var b = state.siwcBrowserStandalone;
    if (!b.state || !prevFetch) return;
    var activeState = b.state;
    prevFetch(apiURL('/v8/management/oauth/status?state=' + encodeURIComponent(activeState)), {
      method: 'GET',
      headers: authHeaders({ 'Accept': 'application/json' })
    }).then(function (resp) {
      if (!resp.ok) throw new Error('HTTP ' + resp.status);
      return resp.json();
    }).then(function (data) {
      if (b.state !== activeState) return;
      if (data.status === 'wait') {
        scheduleSIWCStandaloneBrowserPoll();
        return;
      }
      stopSIWCStandaloneBrowserPoll();
      if (data.status === 'ok') {
        b.result = data;
        b.statusText = '独立 SIWC 登录成功，凭据已保存';
        b.statusErr = false;
        loadSIWCTargets();
      } else {
        b.statusText = '独立 SIWC 登录失败: ' + (data.error || 'unknown error');
        b.statusErr = true;
      }
      renderSIWCModalPanel();
    }).catch(function () {
      stopSIWCStandaloneBrowserPoll();
    });
  }

  function renderSIWCStandaloneBrowserInto(host) {
    host.innerHTML = '';
    var b = state.siwcBrowserStandalone;
    var stack = document.createElement('div');
    stack.className = 'cpa-cas-stack';
    stack.appendChild(buildSIWCProxyNote());

    var hint = document.createElement('div');
    hint.className = 'cpa-cas-hint';
    hint.textContent = '无需先登录 Codex OAuth，直接通过浏览器授权创建仅包含 SIWC 的独立 Codex 凭据（自动开启 use_siwc）。';
    stack.appendChild(hint);

    if (b.url) {
      var urlBox = document.createElement('div');
      urlBox.className = 'cpa-cas-banner';
      var code = document.createElement('div');
      code.className = 'cpa-cas-code';
      code.textContent = b.url;
      urlBox.appendChild(code);
      stack.appendChild(urlBox);

      var cbWrap = document.createElement('div');
      cbWrap.className = 'cpa-cas-field';
      var cbLbl = document.createElement('label');
      cbLbl.className = 'cpa-cas-label';
      cbLbl.textContent = '粘贴授权完成后的回调 URL';
      var cbIn = document.createElement('input');
      cbIn.type = 'text';
      cbIn.className = 'cpa-cas-input';
      cbIn.placeholder = 'http://localhost:1455/auth/callback?code=...&state=...&client_id=...';
      cbIn.value = b.callbackUrl;
      cbIn.disabled = b.submitting;
      cbIn.addEventListener('input', function (e) { b.callbackUrl = e.target.value; });
      cbWrap.appendChild(cbLbl);
      cbWrap.appendChild(cbIn);
      stack.appendChild(cbWrap);
    }

    if (b.result) {
      var okBox = document.createElement('div');
      okBox.className = 'cpa-cas-banner ok';
      var okT = document.createElement('strong');
      okT.textContent = '独立 SIWC 凭据已创建';
      okBox.appendChild(okT);
      if (b.result.auth_id) {
        var d1 = document.createElement('div');
        d1.className = 'cpa-cas-code';
        d1.textContent = '文件: ' + b.result.auth_id;
        okBox.appendChild(d1);
      }
      if (b.result.email) {
        var d2 = document.createElement('div');
        d2.className = 'cpa-cas-code';
        d2.textContent = '邮箱: ' + b.result.email;
        okBox.appendChild(d2);
      }
      stack.appendChild(okBox);
    } else if (b.statusText) {
      var stBox = document.createElement('div');
      stBox.className = 'cpa-cas-banner ' + (b.statusErr ? 'err' : '');
      stBox.textContent = b.statusText;
      stack.appendChild(stBox);
    }

    var acts = document.createElement('div');
    acts.className = 'cpa-cas-actions';
    var genBtn = document.createElement('button');
    genBtn.type = 'button';
    genBtn.className = 'cpa-cas-btn ' + (b.url ? '' : 'primary');
    genBtn.disabled = b.loading;
    genBtn.textContent = b.loading ? '生成中...' : (b.url ? '重新生成链接' : '生成独立 SIWC 登录链接');
    genBtn.addEventListener('click', startSIWCStandaloneBrowserLogin);
    acts.appendChild(genBtn);

    if (b.url) {
      var openLink = document.createElement('a');
      openLink.className = 'cpa-cas-btn';
      openLink.href = b.url;
      openLink.target = '_blank';
      openLink.rel = 'noopener';
      openLink.textContent = '打开登录页';
      acts.appendChild(openLink);

      var subBtn = document.createElement('button');
      subBtn.type = 'button';
      subBtn.className = 'cpa-cas-btn primary';
      subBtn.disabled = b.submitting;
      subBtn.textContent = b.submitting ? '提交中...' : '提交回调';
      subBtn.addEventListener('click', submitSIWCStandaloneBrowserCallback);
      acts.appendChild(subBtn);
    }
    if (b.result) {
      var viewBtn = document.createElement('button');
      viewBtn.type = 'button';
      viewBtn.className = 'cpa-cas-btn';
      viewBtn.textContent = '查看凭证';
      viewBtn.addEventListener('click', function () { navigateTo('/auth-files'); });
      acts.appendChild(viewBtn);
    }
    stack.appendChild(acts);
    host.appendChild(stack);
  }

  function applySIWCModalVisibility(dialog, nativeView, autoHost) {
    var footer = dialog.querySelector('.modal-footer');
    var isCustom = state.siwcModalMode === 'auto' || state.siwcModalMode === 'browser_standalone';
    if (nativeView) nativeView.style.display = isCustom ? 'none' : '';
    if (footer) footer.style.display = isCustom ? 'none' : '';
    if (autoHost) autoHost.style.display = isCustom ? '' : 'none';
  }

  function renderSIWCModalSwitcher(switcher, dialog, nativeView, autoHost) {
    switcher.innerHTML = '';
    [
      { id: 'browser', label: '浏览器绑定' },
      { id: 'browser_standalone', label: '浏览器独立登录 SIWC' },
      { id: 'auto', label: '自动绑定 (Auth Service)' }
    ].forEach(function (tab) {
      var btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'cpa-cas-seg-btn' + (state.siwcModalMode === tab.id ? ' active' : '');
      btn.setAttribute('data-cpa-cas-siwc-mode', tab.id);
      btn.textContent = tab.label;
      btn.addEventListener('click', function () {
        state.siwcModalMode = tab.id;
        applySIWCModalVisibility(dialog, nativeView, autoHost);
        renderSIWCModalSwitcher(switcher, dialog, nativeView, autoHost);
        if (state.siwcModalMode === 'auto') {
          if (state.authValue && !state.configLoaded && !state.loadingConfig) loadConfig();
          if (state.authValue && !state.siwcTargetsLoading) loadSIWCTargets();
          if (state.authValue && !state.accountsLoading) loadAccounts();
          renderSIWCModalPanelInto(autoHost);
        } else if (state.siwcModalMode === 'browser_standalone') {
          renderSIWCStandaloneBrowserInto(autoHost);
        }
      });
      switcher.appendChild(btn);
    });
  }

  function renderSIWCModalPanel() {
    var dialog = findOpenSIWCBindDialog();
    if (!dialog) return;
    var autoHost = dialog.querySelector('[data-cpa-cas-siwc-panel="1"]');
    if (!autoHost) return;
    if (state.siwcModalMode === 'auto') {
      renderSIWCModalPanelInto(autoHost);
    } else if (state.siwcModalMode === 'browser_standalone') {
      renderSIWCStandaloneBrowserInto(autoHost);
    }
  }

  function buildSIWCProxyNote() {
    var loginProxy = getOAuthPageLoginProxy();
    var note = document.createElement('div');
    note.className = 'cpa-cas-proxy-note';
    if (loginProxy) {
      var lbl = document.createElement('span');
      lbl.textContent = '使用 OAuth 登录代理：';
      var code = document.createElement('code');
      code.className = 'cpa-cas-code';
      code.textContent = loginProxy;
      note.appendChild(lbl);
      note.appendChild(code);
    } else {
      note.textContent = '未填写登录代理：按 凭证绑定代理 → 全局 proxy-url → 直连 (proxy: null) 顺序回退。';
    }
    return note;
  }

  function renderSIWCModalPanelInto(host) {
    host.innerHTML = '';
    var stack = document.createElement('div');
    stack.className = 'cpa-cas-stack';

    var topbar = document.createElement('div');
    topbar.className = 'cpa-cas-topbar';
    var subtabs = document.createElement('div');
    subtabs.className = 'cpa-cas-subtabs';
    [
      { id: 'single', label: '单个凭证' },
      { id: 'batch', label: '批量绑定' }
    ].forEach(function (t) {
      var b = document.createElement('button');
      b.type = 'button';
      b.className = 'cpa-cas-subtab' + (!state.siwcShowInlineConfig && state.siwcSubTab === t.id ? ' active' : '');
      b.textContent = t.label;
      b.addEventListener('click', function () {
        state.siwcSubTab = t.id;
        state.siwcShowInlineConfig = false;
        renderSIWCModalPanelInto(host);
        if (host.parentNode && typeof host.parentNode.scrollTop === 'number') {
          host.parentNode.scrollTop = 0;
        }
      });
      subtabs.appendChild(b);
    });
    topbar.appendChild(subtabs);

    var cfgToggle = document.createElement('button');
    cfgToggle.type = 'button';
    cfgToggle.className = 'cpa-cas-link-btn';
    cfgToggle.textContent = state.siwcShowInlineConfig ? '收起服务配置' : (state.configured ? '服务配置' : '配置服务');
    cfgToggle.addEventListener('click', function () {
      state.siwcShowInlineConfig = !state.siwcShowInlineConfig;
      renderSIWCModalPanelInto(host);
    });
    topbar.appendChild(cfgToggle);
    stack.appendChild(topbar);

    if (state.configLoaded && !state.configured) {
      var warn = document.createElement('div');
      warn.className = 'cpa-cas-banner warn';
      warn.appendChild(document.createTextNode('尚未完成 codex-auth-service 配置。'));
      if (!state.siwcShowInlineConfig) {
        var openCfgBtn = document.createElement('button');
        openCfgBtn.type = 'button';
        openCfgBtn.className = 'cpa-cas-link-btn';
        openCfgBtn.style.marginLeft = '6px';
        openCfgBtn.textContent = '立即展开配置';
        openCfgBtn.addEventListener('click', function () {
          state.siwcShowInlineConfig = true;
          renderSIWCModalPanelInto(host);
        });
        warn.appendChild(openCfgBtn);
      }
      stack.appendChild(warn);
    }

    if (state.siwcShowInlineConfig) {
      var inlineCfg = document.createElement('div');
      inlineCfg.className = 'cpa-cas-cfg-inline';
      inlineCfg.appendChild(buildConfigFormContent());
      stack.appendChild(inlineCfg);
      host.appendChild(stack);
      return;
    }

    if (state.configStatusText && !state.configStatusErr && state.configured) {
      var savedHint = document.createElement('div');
      savedHint.className = 'cpa-cas-banner ok';
      savedHint.textContent = state.configStatusText;
      stack.appendChild(savedHint);
    }

    stack.appendChild(buildSIWCProxyNote());

    if (state.siwcSubTab === 'batch') {
      renderSIWCBatchPane(stack);
    } else {
      renderSIWCSinglePane(stack);
    }

    host.appendChild(stack);
  }

  function renderSIWCSinglePane(stack) {
    var targetWrap = document.createElement('div');
    targetWrap.className = 'cpa-cas-field';
    var targetLbl = document.createElement('label');
    targetLbl.className = 'cpa-cas-label';
    targetLbl.textContent = '目标 Codex 凭证 / 独立登录';
    var sel = document.createElement('select');
    sel.className = 'cpa-cas-select';
    sel.disabled = state.siwcSingleBusy || state.siwcTargetsLoading;
    var standaloneOpt = document.createElement('option');
    standaloneOpt.value = '__standalone__';
    standaloneOpt.textContent = '＋ 新建独立 SIWC 凭据（无需现有 Codex）';
    if (state.siwcSingleForm.name === '__standalone__') standaloneOpt.selected = true;
    sel.appendChild(standaloneOpt);
    state.siwcTargets.forEach(function (t) {
      var name = t.name || t.id || '';
      var o = document.createElement('option');
      o.value = name;
      var stLabel = t.siwc_only ? '仅 SIWC' : (t.siwc_bound ? (t.use_siwc ? '已启用' : '已绑定') : '未绑定');
      o.textContent = (t.email ? t.email + ' · ' : '') + name + ' [' + stLabel + ']';
      if (state.siwcSingleForm.name === name) o.selected = true;
      sel.appendChild(o);
    });
    sel.addEventListener('change', function (e) {
      state.siwcSingleForm.name = e.target.value;
      if (e.target.value !== '__standalone__') {
        var found = state.siwcTargets.find(function (x) { return (x.name || x.id) === e.target.value; });
        if (found && found.email) {
          state.siwcSingleForm.email = found.email;
        }
      }
      renderSIWCModalPanel();
    });
    targetWrap.appendChild(targetLbl);
    targetWrap.appendChild(sel);
    stack.appendChild(targetWrap);

    var isStandaloneSIWC = state.siwcSingleForm.name === '__standalone__';
    var matchedVaultAcc = findVaultAccountForTarget(isStandaloneSIWC ? '' : state.siwcSingleForm.name, state.siwcSingleForm.email);
    var hasVaultPwd = Boolean(matchedVaultAcc && matchedVaultAcc.has_password);
    var hasVaultMFA = Boolean(matchedVaultAcc && matchedVaultAcc.has_mfa_secret);
    if (hasVaultPwd) {
      var vHint = document.createElement('div');
      vHint.className = 'cpa-cas-banner ok';
      vHint.textContent = '已从保险库找到该账号记录的密码' + (hasVaultMFA ? '与 TOTP 密钥' : '') + '，留空即可直接绑定 SIWC。';
      stack.appendChild(vHint);
    }

    var gridCred = document.createElement('div');
    gridCred.className = 'cpa-cas-grid2';

    var emailWrap = document.createElement('div');
    emailWrap.className = 'cpa-cas-field';
    var emailLbl = document.createElement('label');
    emailLbl.className = 'cpa-cas-label';
    emailLbl.textContent = isStandaloneSIWC ? '账号邮箱（必填）' : '账号邮箱（默认取自凭证）';
    var emailIn = document.createElement('input');
    emailIn.type = 'email';
    emailIn.className = 'cpa-cas-input';
    emailIn.placeholder = isStandaloneSIWC ? 'account@example.com' : '留空自动使用凭证邮箱';
    emailIn.value = state.siwcSingleForm.email;
    emailIn.disabled = state.siwcSingleBusy;
    emailIn.addEventListener('input', function (e) { state.siwcSingleForm.email = e.target.value; });
    emailWrap.appendChild(emailLbl);
    emailWrap.appendChild(emailIn);

    var pwdWrap = document.createElement('div');
    pwdWrap.className = 'cpa-cas-field';
    var pwdLbl = document.createElement('label');
    pwdLbl.className = 'cpa-cas-label';
    pwdLbl.textContent = hasVaultPwd ? '账号密码（已记录，可留空）' : '账号密码';
    var pwdIn = document.createElement('input');
    pwdIn.type = 'password';
    pwdIn.autocomplete = 'off';
    pwdIn.className = 'cpa-cas-input';
    pwdIn.placeholder = hasVaultPwd ? '留空使用已保存密码' : '登录密码（勾选托管时本地加密保存）';
    pwdIn.value = state.siwcSingleForm.password;
    pwdIn.disabled = state.siwcSingleBusy;
    pwdIn.addEventListener('input', function (e) { state.siwcSingleForm.password = e.target.value; });
    pwdWrap.appendChild(pwdLbl);
    pwdWrap.appendChild(pwdIn);

    gridCred.appendChild(emailWrap);
    gridCred.appendChild(pwdWrap);
    stack.appendChild(gridCred);

    var gridOpt = document.createElement('div');
    gridOpt.className = 'cpa-cas-grid2';

    var mfaWrap = document.createElement('div');
    mfaWrap.className = 'cpa-cas-field';
    var mfaLbl = document.createElement('label');
    mfaLbl.className = 'cpa-cas-label';
    mfaLbl.textContent = hasVaultMFA ? 'TOTP 密钥（已记录，可留空）' : 'TOTP 密钥（可选）';
    var mfaIn = document.createElement('input');
    mfaIn.type = 'password';
    mfaIn.autocomplete = 'off';
    mfaIn.className = 'cpa-cas-input';
    mfaIn.placeholder = hasVaultMFA ? '留空使用已保存 MFA 密钥' : 'Base32 2FA 密钥';
    mfaIn.value = state.siwcSingleForm.mfa_secret;
    mfaIn.disabled = state.siwcSingleBusy;
    mfaIn.addEventListener('input', function (e) { state.siwcSingleForm.mfa_secret = e.target.value; });
    mfaWrap.appendChild(mfaLbl);
    mfaWrap.appendChild(mfaIn);

    var agentWrap = document.createElement('div');
    agentWrap.className = 'cpa-cas-field';
    var agentLbl = document.createElement('label');
    agentLbl.className = 'cpa-cas-label';
    agentLbl.textContent = 'Agent 名称（可选）';
    var agentIn = document.createElement('input');
    agentIn.type = 'text';
    agentIn.className = 'cpa-cas-input';
    agentIn.placeholder = '留空默认 CLIProxyAPI';
    agentIn.value = state.siwcSingleForm.agent_name;
    agentIn.disabled = state.siwcSingleBusy;
    agentIn.addEventListener('input', function (e) { state.siwcSingleForm.agent_name = e.target.value; });
    agentWrap.appendChild(agentLbl);
    agentWrap.appendChild(agentIn);

    gridOpt.appendChild(mfaWrap);
    gridOpt.appendChild(agentWrap);
    stack.appendChild(gridOpt);

    var siwcAutoLbl = document.createElement('label');
    siwcAutoLbl.className = 'cpa-cas-check';
    var siwcAutoCb = document.createElement('input');
    siwcAutoCb.type = 'checkbox';
    siwcAutoCb.checked = Boolean(state.siwcSingleForm.save_for_auto_relogin);
    siwcAutoCb.disabled = state.siwcSingleBusy;
    siwcAutoCb.setAttribute('data-cpa-cas-siwc-single-save-auto-relogin', '1');
    siwcAutoCb.addEventListener('change', function (e) { state.siwcSingleForm.save_for_auto_relogin = Boolean(e.target.checked); });
    siwcAutoLbl.appendChild(siwcAutoCb);
    siwcAutoLbl.appendChild(document.createTextNode('托管账号以便 SIWC 掉线后自动重登（本地 AES-256-GCM 加密保存）'));
    stack.appendChild(siwcAutoLbl);

    if (state.siwcSingleBusy) {
      var prog = document.createElement('div');
      prog.className = 'cpa-cas-banner';
      var stTitle = document.createElement('strong');
      stTitle.textContent = '当前阶段：';
      prog.appendChild(stTitle);
      prog.appendChild(document.createTextNode(STAGE_LABELS[state.siwcSingleStage] || state.siwcSingleStage || '处理中'));
      if (state.siwcSingleProxyMode) {
        var pm = document.createElement('div');
        pm.className = 'cpa-cas-code';
        pm.textContent = '出口模式: ' + (PROXY_MODE_LABELS[state.siwcSingleProxyMode] || state.siwcSingleProxyMode);
        prog.appendChild(pm);
      }
      stack.appendChild(prog);
    }

    if (state.siwcSingleResult) {
      var r = state.siwcSingleResult;
      var okBox = document.createElement('div');
      okBox.className = 'cpa-cas-banner ok';
      var okTitle = document.createElement('strong');
      okTitle.textContent = 'SIWC 绑定成功并已启用';
      okBox.appendChild(okTitle);
      if (r.auth_id) {
        var fDiv = document.createElement('div');
        fDiv.className = 'cpa-cas-code';
        fDiv.textContent = '凭证: ' + r.auth_id;
        okBox.appendChild(fDiv);
      }
      if (r.siwc_client_id) {
        var cDiv = document.createElement('div');
        cDiv.className = 'cpa-cas-code';
        cDiv.textContent = 'client_id: ' + r.siwc_client_id;
        okBox.appendChild(cDiv);
      }
      stack.appendChild(okBox);
    } else if (state.siwcSingleStatusText && state.siwcSingleStatusErr) {
      var errBox = document.createElement('div');
      errBox.className = 'cpa-cas-banner err';
      errBox.textContent = state.siwcSingleStatusText;
      stack.appendChild(errBox);
    }

    var actions = document.createElement('div');
    actions.className = 'cpa-cas-actions';
    if (state.siwcSingleBusy) {
      var cancelBtn = document.createElement('button');
      cancelBtn.type = 'button';
      cancelBtn.className = 'cpa-cas-btn danger';
      cancelBtn.textContent = '取消绑定任务';
      cancelBtn.addEventListener('click', cancelSIWCSingleBind);
      actions.appendChild(cancelBtn);
    } else {
      var startBtn = document.createElement('button');
      startBtn.type = 'button';
      startBtn.className = 'cpa-cas-btn primary';
      startBtn.disabled = !state.configured || !state.siwcSingleForm.name;
      startBtn.textContent = isStandaloneSIWC ? '开始独立登录 SIWC' : '开始自动绑定 SIWC';
      startBtn.addEventListener('click', startSIWCSingleBind);
      actions.appendChild(startBtn);
      if (state.siwcSingleResult) {
        var viewBtn = document.createElement('button');
        viewBtn.type = 'button';
        viewBtn.className = 'cpa-cas-btn';
        viewBtn.textContent = '查看凭证';
        viewBtn.addEventListener('click', function () { navigateTo('/auth-files'); });
        actions.appendChild(viewBtn);
      }
    }
    stack.appendChild(actions);
  }

  function renderSIWCBatchPane(stack) {
    var parsed = parseSIWCBatchText(state.siwcBatchText);

    var textWrap = document.createElement('div');
    textWrap.className = 'cpa-cas-field';
    var lbl = document.createElement('label');
    lbl.className = 'cpa-cas-label';
    lbl.textContent = '批量绑定列表（已入库账号可只填邮箱/文件名，否则填：邮箱或文件名----密码----TOTP密钥(可选)）';
    var ta = document.createElement('textarea');
    ta.className = 'cpa-cas-textarea';
    ta.autocomplete = 'off';
    ta.spellcheck = false;
    ta.disabled = state.siwcBatchRunning;
    ta.placeholder = 'alice@example.com----password\ncodex-xxxx-bob@example.com-team.json----password----BASE32TOTPSECRET';
    ta.value = state.siwcBatchText;
    ta.addEventListener('input', function (e) {
      state.siwcBatchText = e.target.value;
      var infoEl = stack.querySelector('[data-cpa-cas-siwc-batch-info="1"]');
      if (infoEl) {
        var p = parseSIWCBatchText(state.siwcBatchText);
        infoEl.textContent = '已匹配 ' + p.valid.length + ' 个现有 Codex 凭证' + (p.errors.length ? ' · ' + p.errors.length + ' 行错误：' + p.errors[0] : '');
      }
    });
    var parseInfo = document.createElement('div');
    parseInfo.className = 'cpa-cas-hint';
    parseInfo.setAttribute('data-cpa-cas-siwc-batch-info', '1');
    parseInfo.textContent = '已匹配 ' + parsed.valid.length + ' 个现有 Codex 凭证' + (parsed.errors.length ? ' · ' + parsed.errors.length + ' 行错误：' + parsed.errors[0] : '');
    textWrap.appendChild(lbl);
    textWrap.appendChild(ta);
    textWrap.appendChild(parseInfo);
    stack.appendChild(textWrap);

    var gridOpts = document.createElement('div');
    gridOpts.className = 'cpa-cas-grid2';

    var concWrap = document.createElement('div');
    concWrap.className = 'cpa-cas-field';
    var concLbl = document.createElement('label');
    concLbl.className = 'cpa-cas-label';
    concLbl.textContent = '最大并发数（1–16）';
    var concIn = document.createElement('input');
    concIn.type = 'number';
    concIn.min = '1';
    concIn.max = '16';
    concIn.className = 'cpa-cas-input';
    concIn.value = String(state.siwcBatchConcurrency);
    concIn.disabled = state.siwcBatchRunning;
    concIn.addEventListener('change', function (e) {
      var v = parseInt(e.target.value, 10);
      state.siwcBatchConcurrency = isNaN(v) ? 3 : Math.max(1, Math.min(16, v));
      e.target.value = String(state.siwcBatchConcurrency);
    });
    concWrap.appendChild(concLbl);
    concWrap.appendChild(concIn);

    var agentWrap = document.createElement('div');
    agentWrap.className = 'cpa-cas-field';
    var agentLbl = document.createElement('label');
    agentLbl.className = 'cpa-cas-label';
    agentLbl.textContent = 'Agent 名称（可选）';
    var agentIn = document.createElement('input');
    agentIn.type = 'text';
    agentIn.className = 'cpa-cas-input';
    agentIn.placeholder = '留空默认 CLIProxyAPI';
    agentIn.value = state.siwcBatchAgentName;
    agentIn.disabled = state.siwcBatchRunning;
    agentIn.addEventListener('input', function (e) { state.siwcBatchAgentName = e.target.value; });
    agentWrap.appendChild(agentLbl);
    agentWrap.appendChild(agentIn);

    gridOpts.appendChild(concWrap);
    gridOpts.appendChild(agentWrap);
    stack.appendChild(gridOpts);

    var siwcBatchAutoLbl = document.createElement('label');
    siwcBatchAutoLbl.className = 'cpa-cas-check';
    var siwcBatchAutoCb = document.createElement('input');
    siwcBatchAutoCb.type = 'checkbox';
    siwcBatchAutoCb.checked = Boolean(state.siwcBatchSaveForAutoRelogin);
    siwcBatchAutoCb.disabled = state.siwcBatchRunning;
    siwcBatchAutoCb.setAttribute('data-cpa-cas-siwc-batch-save-auto-relogin', '1');
    siwcBatchAutoCb.addEventListener('change', function (e) { state.siwcBatchSaveForAutoRelogin = Boolean(e.target.checked); });
    siwcBatchAutoLbl.appendChild(siwcBatchAutoCb);
    siwcBatchAutoLbl.appendChild(document.createTextNode('批量托管账号以便 SIWC 掉线后自动重登（本地 AES-256-GCM 加密保存）'));
    stack.appendChild(siwcBatchAutoLbl);

    if (state.siwcBatchItems.length > 0) {
      var okN = 0, runN = 0, waitN = 0, errN = 0;
      state.siwcBatchItems.forEach(function (it) {
        if (it.status === 'ok') okN++;
        else if (it.status === 'running') runN++;
        else if (it.status === 'queued') waitN++;
        else errN++;
      });
      var summary = document.createElement('div');
      summary.className = 'cpa-cas-batch-summary';
      summary.textContent = '总计 ' + state.siwcBatchItems.length + ' · 成功 ' + okN + ' · 进行中 ' + runN + ' · 排队 ' + waitN + ' · 失败/取消 ' + errN;
      stack.appendChild(summary);

      var list = document.createElement('div');
      list.className = 'cpa-cas-batch-list';
      state.siwcBatchItems.forEach(function (it) {
        var row = document.createElement('div');
        row.className = 'cpa-cas-batch-item';
        var em = document.createElement('span');
        em.className = 'cpa-cas-batch-email';
        em.title = it.name;
        em.textContent = it.email || it.name;

        var st = document.createElement('span');
        var cls = 'cpa-cas-batch-status';
        var txt = '';
        if (it.status === 'ok') {
          cls += ' ok';
          txt = 'SIWC 已绑定';
        } else if (it.status === 'running') {
          cls += ' run';
          txt = STAGE_LABELS[it.stage] || it.stage || '进行中';
        } else if (it.status === 'queued') {
          txt = '排队中';
        } else if (it.status === 'canceled') {
          cls += ' err';
          txt = '已取消';
        } else {
          cls += ' err';
          txt = it.error || '失败';
        }
        st.className = cls;
        st.title = txt;
        st.textContent = txt;

        row.appendChild(em);
        row.appendChild(st);
        list.appendChild(row);
      });
      stack.appendChild(list);
    }

    var actions = document.createElement('div');
    actions.className = 'cpa-cas-actions';
    if (state.siwcBatchRunning) {
      var stopBtn = document.createElement('button');
      stopBtn.type = 'button';
      stopBtn.className = 'cpa-cas-btn danger';
      stopBtn.textContent = '停止全部任务';
      stopBtn.addEventListener('click', stopSIWCBatchBind);
      actions.appendChild(stopBtn);
    } else {
      var startBtn = document.createElement('button');
      startBtn.type = 'button';
      startBtn.className = 'cpa-cas-btn primary';
      startBtn.disabled = !state.configured;
      startBtn.textContent = '开始批量绑定 SIWC';
      startBtn.addEventListener('click', startSIWCBatchBind);
      actions.appendChild(startBtn);

      var hasRetryable = state.siwcBatchItems.some(function (it) {
        return (it.status === 'error' || it.status === 'canceled') && (Boolean(it.password) || Boolean(it.useVault));
      });
      if (hasRetryable) {
        var retryBtn = document.createElement('button');
        retryBtn.type = 'button';
        retryBtn.className = 'cpa-cas-btn';
        retryBtn.textContent = '重试失败项';
        retryBtn.addEventListener('click', retryFailedSIWCBatchItems);
        actions.appendChild(retryBtn);
      }
      var hasSucceeded = state.siwcBatchItems.some(function (it) { return it.status === 'ok'; });
      if (hasSucceeded) {
        var viewBtn = document.createElement('button');
        viewBtn.type = 'button';
        viewBtn.className = 'cpa-cas-btn';
        viewBtn.textContent = '查看凭证';
        viewBtn.addEventListener('click', function () { navigateTo('/auth-files'); });
        actions.appendChild(viewBtn);
      }
    }
    stack.appendChild(actions);
  }

  function renderAll() {
    renderConfigSection();
    renderModalPanel();
    renderSIWCModalPanel();
  }

  function syncDOM() {
    if (!document.body) return;
    ensureConfigSectionMounted();
    ensureCodexModalMounted();
    ensureSIWCModalMounted();
  }

  var rafScheduled = false;
  function scheduleSync() {
    if (rafScheduled) return;
    rafScheduled = true;
    var run = function () {
      rafScheduled = false;
      syncDOM();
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
    syncDOM();
    if (typeof MutationObserver === 'function') {
      new MutationObserver(scheduleSync).observe(document.body, { childList: true, subtree: true });
    }
  }

  startObserver();
})();
</script>`

// injectManagementCodexAuthServiceControls injects the Codex Auth Service controls
// into /config (Codex visual settings section) and /oauth (unified inside the native Codex OAuth modal)
// right after <head> so XHR/fetch auth hooks install before app scripts run.
func injectManagementCodexAuthServiceControls(html []byte) []byte {
	if len(html) == 0 || bytes.Contains(html, []byte(managementCodexAuthServiceUIScriptMarker)) {
		return html
	}
	lower := strings.ToLower(string(html))
	if headIdx := strings.Index(lower, "<head>"); headIdx >= 0 {
		insertAt := headIdx + len("<head>")
		out := make([]byte, 0, len(html)+len(managementCodexAuthServiceUIScript)+2)
		out = append(out, html[:insertAt]...)
		out = append(out, '\n')
		out = append(out, managementCodexAuthServiceUIScript...)
		out = append(out, '\n')
		out = append(out, html[insertAt:]...)
		return out
	}
	if bodyIdx := strings.LastIndex(lower, "</body>"); bodyIdx >= 0 {
		out := make([]byte, 0, len(html)+len(managementCodexAuthServiceUIScript)+1)
		out = append(out, html[:bodyIdx]...)
		out = append(out, managementCodexAuthServiceUIScript...)
		out = append(out, '\n')
		out = append(out, html[bodyIdx:]...)
		return out
	}
	out := make([]byte, 0, len(html)+len(managementCodexAuthServiceUIScript)+1)
	out = append(out, html...)
	out = append(out, '\n')
	out = append(out, managementCodexAuthServiceUIScript...)
	return out
}
