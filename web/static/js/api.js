(function () {
  'use strict';

  const SGCC = (window.SGCC = window.SGCC || {});

  const PHONE_RE = /^1\d{10}$/;
  const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;
  const LOW_BALANCE = 50;

  let reducedMotion = false;
  try {
    reducedMotion = !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);
  } catch (e) {
    reducedMotion = false;
  }

  const store = {
    state: null,
    lastAt: '',
    pending: null,
    metaHint: '',
    netFail: false,
    refreshing: false,
    smsBusy: false,
    loginBusy: false,
    logoutBusyName: '',
    countdownDeadline: 0,
    countdownTimer: null,
    isComposing: false,
    acctUi: {},
    confirmTimers: {},
    modalMode: 'manage',
    modalSource: 'topbar',
    lastInvoker: null,
    highlightAccount: '',
    dayRange: {},
    historyCache: {},
    historyPending: {}
  };

  let announceTimer = null;
  let lastAnnounce = '';
  let lastAnnounceAt = 0;

  function esc(s) {
    return String(s === null || s === undefined ? '' : s).replace(/[&<>"']/g, function (c) {
      if (c === '&') return '&amp;';
      if (c === '<') return '&lt;';
      if (c === '>') return '&gt;';
      if (c === '"') return '&quot;';
      return '&#39;';
    });
  }

  function num(v) {
    const n = Number(v);
    return isFinite(n) ? n : 0;
  }

  function hasNum(v) {
    if (v === null || v === undefined || v === '') return false;
    return isFinite(Number(v));
  }

  function money(v) {
    return '¥' + num(v).toFixed(2);
  }

  function unitPrice(v) {
    const n = num(v);
    return n > 0 ? ('¥' + n.toFixed(3) + '/度') : '';
  }

  function calcUnitPrice(fee, pq) {
    const f = num(fee);
    const q = num(pq);
    return (f > 0 && q > 0) ? (f / q) : 0;
  }

  function one(v) {
    return num(v).toFixed(1);
  }

  function pqText(v) {
    if (!hasNum(v)) return '—';
    const n = num(v);
    if (Math.abs(n - Math.round(n)) < 0.05) return String(Math.round(n));
    return n.toFixed(1);
  }

  function ymdOf(v) {
    return String(v === null || v === undefined ? '' : v).slice(0, 10);
  }

  function mdOf(v) {
    const t = ymdOf(v);
    return t.length >= 10 ? t.slice(5) : t;
  }

  function ymLabel(ym) {
    const s = String(ym === null || ym === undefined ? '' : ym).replace(/[^0-9]/g, '');
    if (s.length >= 6) return s.slice(0, 4) + '-' + s.slice(4, 6);
    return String(ym === null || ym === undefined ? '' : ym);
  }

  function ymKey(ym) {
    const s = String(ym === null || ym === undefined ? '' : ym).replace(/[^0-9]/g, '');
    if (s.length >= 6) return parseInt(s.slice(0, 6), 10);
    return parseInt(s, 10) || 0;
  }

  function ymYear(ym) {
    const s = String(ym === null || ym === undefined ? '' : ym).replace(/[^0-9]/g, '');
    return s.length >= 4 ? s.slice(0, 4) : '';
  }

  const PROV_MAP = {
    '11': '北京', '12': '天津', '13': '河北', '14': '山西', '15': '内蒙古', '16': '冀北',
    '21': '辽宁', '22': '吉林', '23': '黑龙江',
    '31': '上海', '32': '江苏', '33': '浙江', '34': '安徽', '35': '福建', '36': '江西', '37': '山东',
    '41': '河南', '42': '湖北', '43': '湖南',
    '50': '重庆', '51': '四川', '54': '西藏',
    '61': '陕西', '62': '甘肃', '63': '青海', '64': '宁夏', '65': '新疆'
  };

  function provOf(pro) {
    const p = String(pro === null || pro === undefined ? '' : pro);
    if (p === '13103' || p === '16101') return '冀北';
    return PROV_MAP[p.slice(0, 2)] || '';
  }

  function typeOf(h) {
    const t = String(h.elec_type || '') + '|' + String(h.cons_type || '');
    if (/05|07|采暖|heat/i.test(t)) return 'heat';
    return 'tou';
  }

  function parseTs(v) {
    let str = String(v === null || v === undefined ? '' : v).trim().replace(' ', 'T');
    if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/.test(str)) return null;
    if (/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(str)) str = str + ':00';
    const d = new Date(str + '+08:00');
    if (isNaN(d.getTime())) return null;
    return d;
  }

  function isStale(s) {
    const t = parseTs(s && s.updated_at);
    if (!t) return false;
    return (Date.now() - t.getTime()) > 15 * 60 * 1000;
  }

  function sleep(ms) {
    return new Promise(function (res) { setTimeout(res, ms); });
  }

  function req(url, opt, timeout) {
    opt = opt || {};
    let ctl = null;
    let timer = null;
    if (typeof AbortController !== 'undefined') {
      ctl = new AbortController();
      opt.signal = ctl.signal;
      timer = setTimeout(function () { try { ctl.abort(); } catch (e) { } }, timeout || 8000);
    }
    return fetch(url, opt).then(function (r) {
      if (timer) clearTimeout(timer);
      return r.text().then(function (txt) {
        let parsed = null;
        try { parsed = txt ? JSON.parse(txt) : null; } catch (e) { parsed = null; }
        if (!r.ok) {
          const err = new Error('http ' + r.status);
          err.payload = parsed;
          err.status = r.status;
          throw err;
        }
        return parsed;
      });
    }, function (e) {
      if (timer) clearTimeout(timer);
      throw e;
    });
  }

  function announce(msg) {
    const el = document.getElementById('sr-status');
    if (!el) return;
    const now = Date.now();
    if (msg === lastAnnounce && now - lastAnnounceAt < 3000) return;
    lastAnnounce = msg;
    lastAnnounceAt = now;
    el.textContent = '';
    if (announceTimer) clearTimeout(announceTimer);
    announceTimer = setTimeout(function () { el.textContent = msg; }, 30);
  }

  function acctStatus(a) {
    a = a || {};
    if (a.logged_in === false || (a.error && String(a.error).indexOf('还没有登录') !== -1)) {
      return { kind: 'logged_out', cls: '', text: '未登录' };
    }
    if (a.login_expired) {
      return { kind: 'expired', cls: 'warn', text: '登录已过期' };
    }
    if (a.ok === false || a.error) {
      return { kind: 'error', cls: 'danger', text: '获取失败' };
    }
    if (a.logged_in === true || (Array.isArray(a.households) && a.households.length > 0)) {
      return { kind: 'ok', cls: 'ok', text: '已登录' };
    }
    return { kind: 'logged_out', cls: '', text: '未登录' };
  }

  function summarizeAccounts(s) {
    const accts = s && Array.isArray(s.accounts) ? s.accounts : [];
    const total = accts.length;
    let ok = 0;
    let expired = 0;
    let err = 0;
    let loggedOut = 0;
    for (let i = 0; i < accts.length; i++) {
      const k = acctStatus(accts[i]).kind;
      if (k === 'ok') ok++;
      else if (k === 'expired') expired++;
      else if (k === 'error') err++;
      else loggedOut++;
    }
    const active = total - loggedOut;
    if (total === 0 || loggedOut === total) {
      return { tone: 'idle', text: '未登录', total: total, ok: ok, expired: expired, error: err, loggedOut: loggedOut, hasActive: false };
    }
    if (expired > 0) {
      const txt = total === 1 ? ((accts[0].name || '账号') + ' · 登录已过期') : '登录已过期';
      return { tone: 'warn', text: txt, total: total, ok: ok, expired: expired, error: err, loggedOut: loggedOut, hasActive: active > 0 };
    }
    if (err > 0) {
      return { tone: 'danger', text: '获取失败', total: total, ok: ok, expired: expired, error: err, loggedOut: loggedOut, hasActive: active > 0 };
    }
    if (ok === total) {
      const txt = total === 1 ? ((accts[0].name || '账号') + ' · 已登录') : (total + ' 个账号 · 已登录');
      return { tone: 'ok', text: txt, total: total, ok: ok, expired: expired, error: err, loggedOut: loggedOut, hasActive: true };
    }
    return { tone: 'ok', text: ok + '/' + total + ' 已登录', total: total, ok: ok, expired: expired, error: err, loggedOut: loggedOut, hasActive: true };
  }

  function hasTransientRowUI() {
    for (const nm in store.acctUi) {
      if (!Object.prototype.hasOwnProperty.call(store.acctUi, nm)) continue;
      const m = store.acctUi[nm] && store.acctUi[nm].mode;
      if (m === 'confirm' || m === 'busy') return true;
    }
    return false;
  }

  function shouldDefer() {
    if (store.isComposing) return true;
    if (store.loginBusy || store.smsBusy || store.logoutBusyName) return true;
    if (store.countdownDeadline > Date.now()) return true;
    if (hasTransientRowUI()) return true;
    const ae = document.activeElement;
    if (ae) {
      const form = document.getElementById('loginForm');
      if (form && form.contains(ae)) return true;
      const dlg = document.getElementById('acctDlg');
      if (dlg && dlg.open && dlg.contains(ae) && (ae.tagName === 'INPUT' || ae.tagName === 'TEXTAREA')) {
        return true;
      }
    }
    return false;
  }

  function applyState(s) {
    if (!s || typeof s !== 'object') return;
    const o = SGCC.render.snap();
    const prevAt = store.lastAt;
    store.state = s;
    store.lastAt = String(s.updated_at === null || s.updated_at === undefined ? '' : s.updated_at);
    store.metaHint = '';
    if (SGCC.history) SGCC.history.onStateChange(prevAt, store.lastAt);
    SGCC.render.renderAll(s);
    if (SGCC.modal && SGCC.modal.isOpen() && store.modalMode === 'manage') {
      SGCC.modal.renderAcctRows(null);
    }
    SGCC.render.resnap(o);
  }

  function maybeDeferred() {
    if (!store.pending) return;
    if (shouldDefer()) return;
    const s = store.pending;
    store.pending = null;
    applyState(s);
  }

  function firstLoad() {
    const hEl = document.getElementById('households');
    if (hEl) {
      hEl.hidden = false;
      hEl.setAttribute('aria-busy', 'true');
      hEl.innerHTML = SGCC.render.skeletonHTML();
    }
    req('/api/state', { cache: 'no-store' }, 8000).then(function (s) {
      store.netFail = false;
      if (hEl) hEl.removeAttribute('aria-busy');
      applyState(s);
    }).catch(function () {
      store.netFail = true;
      if (hEl) {
        hEl.removeAttribute('aria-busy');
        hEl.innerHTML = '';
        hEl.hidden = true;
      }
      SGCC.render.renderBanners(store.state);
      SGCC.render.updateMeta(store.state);
      SGCC.render.updateAcctBtn(store.state);
      announce('无法连接服务，正在重试');
    });
  }

  function autoPoll() {
    if (document.hidden) return;
    req('/api/state', { cache: 'no-store' }, 8000).then(function (s) {
      if (!s || typeof s !== 'object') return;
      if (store.netFail) {
        store.netFail = false;
        SGCC.render.renderBanners(s);
      }
      if (!store.state) {
        applyState(s);
        return;
      }
      const nextAt = String(s.updated_at === null || s.updated_at === undefined ? '' : s.updated_at);
      if (nextAt === store.lastAt) {
        store.state = s;
        SGCC.render.updateMeta(store.state);
        SGCC.render.updateAcctBtn(store.state);
        return;
      }
      if (shouldDefer()) {
        store.pending = s;
        store.metaHint = '有新数据，完成后自动更新';
        SGCC.render.updateMeta(store.state);
        return;
      }
      applyState(s);
    }).catch(function () {
      if (!store.netFail) {
        store.netFail = true;
        SGCC.render.renderBanners(store.state || null);
        SGCC.render.updateMeta(store.state || null);
      }
    });
  }

  function manualRefresh() {
    if (store.refreshing) return;
    store.refreshing = true;
    const btn = document.getElementById('refreshBtn');
    if (btn) {
      btn.disabled = true;
      btn.classList.add('spinning');
      btn.setAttribute('aria-label', '刷新中');
      btn.setAttribute('aria-busy', 'true');
    }
    store.metaHint = '';
    if (store.state) SGCC.render.updateMeta(store.state);
    announce('正在刷新数据');
    const base = store.lastAt;
    let done = false;

    function finish() {
      store.refreshing = false;
      if (btn) {
        btn.disabled = false;
        btn.classList.remove('spinning');
        btn.setAttribute('aria-label', '刷新');
        btn.removeAttribute('aria-busy');
      }
      if (!done) {
        store.metaHint = '刷新超时，60 秒后自动重试';
        if (store.state) SGCC.render.updateMeta(store.state);
        announce('刷新超时，稍后会自动重试');
      } else {
        announce('刷新完成');
      }
    }

    req('/api/refresh', { method: 'POST' }, 8000).catch(function () { return null; }).then(function () {
      const t0 = Date.now();

      function step() {
        if (Date.now() - t0 >= 30000) { finish(); return; }
        sleep(1500).then(function () {
          return req('/api/state', { cache: 'no-store' }, 8000).then(function (s) {
            if (store.netFail) {
              store.netFail = false;
              SGCC.render.renderBanners(store.state || null);
            }
            if (s && typeof s === 'object') {
              const at = String(s.updated_at === null || s.updated_at === undefined ? '' : s.updated_at);
              if (store.state && at && at !== base) {
                store.netFail = false;
                if (shouldDefer()) {
                  store.pending = s;
                  store.metaHint = '有新数据，完成后自动更新';
                  SGCC.render.updateMeta(store.state);
                } else {
                  applyState(s);
                }
                done = true;
                finish();
                return;
              }
              if (!store.state) {
                store.netFail = false;
                applyState(s);
                done = true;
                finish();
                return;
              }
            }
            step();
          });
        }).catch(function () {
          if (!store.netFail) {
            store.netFail = true;
            SGCC.render.renderBanners(store.state || null);
            SGCC.render.updateMeta(store.state || null);
          }
          step();
        });
      }
      step();
    });
  }

  function pollAfterChange() {
    const base = store.lastAt;
    let tries = 8;

    function step() {
      if (tries <= 0) return;
      tries -= 1;
      sleep(1500).then(function () {
        return req('/api/state', { cache: 'no-store' }, 8000).then(function (s) {
          if (!s || typeof s !== 'object') { step(); return; }
          store.netFail = false;
          const at = String(s.updated_at === null || s.updated_at === undefined ? '' : s.updated_at);
          if (at && at !== base) {
            if (shouldDefer()) {
              store.pending = s;
              store.metaHint = '有新数据，完成后自动更新';
              SGCC.render.updateMeta(store.state);
            } else {
              applyState(s);
            }
            return;
          }
          step();
        });
      }).catch(function () { step(); });
    }
    step();
  }

  SGCC.store = store;
  SGCC.util = {
    PHONE_RE: PHONE_RE,
    DATE_RE: DATE_RE,
    LOW_BALANCE: LOW_BALANCE,
    REDUCED: reducedMotion,
    esc: esc,
    num: num,
    hasNum: hasNum,
    money: money,
    unitPrice: unitPrice,
    calcUnitPrice: calcUnitPrice,
    one: one,
    pqText: pqText,
    ymdOf: ymdOf,
    mdOf: mdOf,
    ymLabel: ymLabel,
    ymKey: ymKey,
    ymYear: ymYear,
    provOf: provOf,
    typeOf: typeOf,
    parseTs: parseTs,
    isStale: isStale,
    sleep: sleep,
    req: req,
    announce: announce,
    acctStatus: acctStatus,
    summarizeAccounts: summarizeAccounts
  };
  SGCC.api = {
    shouldDefer: shouldDefer,
    applyState: applyState,
    maybeDeferred: maybeDeferred,
    firstLoad: firstLoad,
    autoPoll: autoPoll,
    manualRefresh: manualRefresh,
    pollAfterChange: pollAfterChange
  };
})();
