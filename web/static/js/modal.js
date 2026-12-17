(function () {
  'use strict';

  const SGCC = (window.SGCC = window.SGCC || {});
  const store = SGCC.store;
  const u = SGCC.util;

  function dlgEl() {
    return document.getElementById('acctDlg');
  }

  function isOpen() {
    const dlg = dlgEl();
    return !!(dlg && dlg.open);
  }

  function accountsList() {
    return store.state && Array.isArray(store.state.accounts) ? store.state.accounts : [];
  }

  function hasLoggedInAccounts() {
    const accts = accountsList();
    for (let i = 0; i < accts.length; i++) {
      if (u.acctStatus(accts[i]).kind !== 'logged_out') return true;
    }
    return false;
  }

  function clearTransientUI() {
    for (const nm in store.confirmTimers) {
      if (Object.prototype.hasOwnProperty.call(store.confirmTimers, nm)) {
        clearTimeout(store.confirmTimers[nm]);
        delete store.confirmTimers[nm];
      }
    }
    for (const nm in store.acctUi) {
      if (!Object.prototype.hasOwnProperty.call(store.acctUi, nm)) continue;
      const m = store.acctUi[nm] && store.acctUi[nm].mode;
      if (m === 'confirm') {
        delete store.acctUi[nm];
      }
    }
  }

  function acctRowHTML(a) {
    const name = a && a.name ? String(a.name) : '';
    const ui = store.acctUi[name] || { mode: 'idle' };
    const st = u.acctStatus(a || {});
    const busyAny = !!store.logoutBusyName;
    const disabled = busyAny ? ' disabled' : '';

    if (ui.mode === 'confirm') {
      return `<div class="arow" data-name="${u.esc(name)}"><div class="arow-main">` +
        `<span class="aconfirm">登出「${u.esc(name)}」？</span>` +
        `<span class="acts">` +
        `<button type="button" class="btn-ghost danger" data-act="confirm" data-fk="confirm:${u.esc(name)}"${disabled}>确认登出</button>` +
        `<button type="button" class="btn-ghost" data-act="cancel" data-fk="cancel:${u.esc(name)}">取消</button>` +
        `</span></div></div>`;
    }

    if (ui.mode === 'busy') {
      return `<div class="arow" data-name="${u.esc(name)}" aria-busy="true"><div class="arow-main">` +
        `<div class="ainfo"><div class="atop"><span class="aname" title="${u.esc(name)}">${u.esc(name)}</span>` +
        `<span class="astat"><i class="dot"></i>登出中…</span></div></div>` +
        `<span class="acts"></span></div></div>`;
    }

    const note = ui.mode === 'err'
      ? '<span class="astat danger"><i class="dot"></i><span class="sr">状态：</span>登出失败，请重试</span>'
      : `<span class="astat ${st.cls}"><i class="dot"></i><span class="sr">状态：</span>${u.esc(st.text)}</span>`;

    const subParts = [];
    const mask = a && a.phone_mask ? String(a.phone_mask) : '';
    if (mask && mask !== name) subParts.push(mask);
    const hhCount = a && Array.isArray(a.households) ? a.households.length : 0;
    if (st.kind === 'ok' && hhCount > 0) subParts.push(hhCount + ' 个户号');
    const subHTML = subParts.length ? `<div class="asub">${u.esc(subParts.join(' · '))}</div>` : '';

    const secondBtn = (st.kind === 'expired' || st.kind === 'logged_out')
      ? `<button type="button" class="btn-ghost" data-act="relogin-row" data-fk="relogin:${u.esc(name)}"${disabled}>重新登录</button>`
      : `<button type="button" class="btn-ghost danger" data-act="logout" data-fk="logout:${u.esc(name)}"${disabled}>登出</button>`;

    const isNew = store.highlightAccount && store.highlightAccount === name;
    return `<div class="arow${isNew ? ' is-new' : ''}" data-name="${u.esc(name)}"><div class="arow-main">` +
      `<div class="ainfo"><div class="atop"><span class="aname" title="${u.esc(name)}">${u.esc(name)}</span>${note}</div>${subHTML}</div>` +
      `<span class="acts">${secondBtn}</span></div></div>`;
  }

  function renderAcctRows(focusKey) {
    const el = document.getElementById('acctList');
    if (!el) return;
    const accts = accountsList();
    if (!accts.length) {
      el.innerHTML = '<div class="alist-empty">暂无已保存账号</div>';
    } else {
      let html = '';
      for (let i = 0; i < accts.length; i++) html += acctRowHTML(accts[i]);
      el.innerHTML = html;
    }
    el.setAttribute('aria-label', '账号列表（' + accts.length + ' 个）');
    const cnt = document.getElementById('dlgCount');
    if (cnt && store.modalMode === 'manage') {
      if (accts.length > 0) {
        cnt.textContent = String(accts.length);
        cnt.hidden = false;
      } else {
        cnt.hidden = true;
      }
    }
    if (focusKey) {
      SGCC.render.focusByKey(el, focusKey);
    }
  }

  function setMode(mode) {
    store.modalMode = mode;
    const accts = accountsList();
    const manageEl = document.getElementById('dlgManage');
    const loginEl = document.getElementById('dlgLogin');
    const footEl = document.getElementById('dlgFoot');
    const backEl = document.getElementById('dlgBack');
    const titleEl = document.getElementById('dlgTitle');
    const countEl = document.getElementById('dlgCount');

    if (mode === 'login') {
      clearTransientUI();
      if (manageEl) manageEl.hidden = true;
      if (loginEl) loginEl.hidden = false;
      if (footEl) footEl.hidden = true;
      if (backEl) backEl.hidden = accts.length === 0;
      if (countEl) countEl.hidden = true;
      if (titleEl) titleEl.textContent = accts.length > 0 ? '添加账号' : '短信登录';
      const pEl = document.getElementById('phone');
      if (pEl) {
        setTimeout(function () {
          try { pEl.focus({ preventScroll: true }); } catch (e) { pEl.focus(); }
        }, 0);
      }
    } else {
      if (manageEl) manageEl.hidden = false;
      if (loginEl) loginEl.hidden = true;
      if (footEl) footEl.hidden = false;
      if (backEl) backEl.hidden = true;
      if (titleEl) titleEl.textContent = '账号管理';
      renderAcctRows(null);
    }
  }

  function openModal(mode, source, invoker) {
    const dlg = dlgEl();
    if (!dlg) return;
    store.lastInvoker = invoker || document.activeElement;
    store.modalSource = source || 'topbar';
    store.highlightAccount = '';
    if (mode === 'login') {
      fmsg('', '');
    }
    if (!dlg.open) {
      dlg.showModal();
    }
    setMode(mode);
  }

  function closeModal() {
    const dlg = dlgEl();
    if (dlg && dlg.open) dlg.close();
  }

  /* ---------------- form helpers ---------------- */

  function fmsg(text, cls) {
    const el = document.getElementById('formMsg');
    if (!el) return;
    if (!text) {
      el.className = 'fmsg';
      el.innerHTML = '';
      return;
    }
    el.className = 'fmsg' + (cls ? ' ' + cls : '');
    el.innerHTML = `<i class="fdot"></i>${u.esc(text)}`;
  }

  function setFieldErr(input, errId, msg) {
    const e = document.getElementById(errId);
    if (!e) return;
    if (msg) {
      e.textContent = msg;
      e.hidden = false;
      if (input) input.setAttribute('aria-invalid', 'true');
    } else {
      e.hidden = true;
      if (input) input.removeAttribute('aria-invalid');
    }
  }

  function setSendOff(btn, off) {
    if (!btn) return;
    btn.disabled = false;
    if (off) {
      btn.classList.add('is-off');
      btn.setAttribute('aria-disabled', 'true');
    } else {
      btn.classList.remove('is-off');
      btn.setAttribute('aria-disabled', 'false');
    }
  }

  function tickCooldown() {
    const btn = document.getElementById('sendBtn');
    if (!btn) return;
    const left = Math.ceil((store.countdownDeadline - Date.now()) / 1000);
    if (left <= 0) {
      if (store.countdownTimer) { clearInterval(store.countdownTimer); store.countdownTimer = null; }
      store.countdownDeadline = 0;
      btn.textContent = '获取验证码';
      setSendOff(btn, false);
      SGCC.api.maybeDeferred();
      return;
    }
    setSendOff(btn, true);
    btn.textContent = '(' + left + 's)';
  }

  function startCooldown() {
    store.countdownDeadline = Date.now() + 60000;
    if (store.countdownTimer) clearInterval(store.countdownTimer);
    tickCooldown();
    store.countdownTimer = setInterval(tickCooldown, 250);
  }

  function clearFields() {
    const pEl = document.getElementById('phone');
    const cEl = document.getElementById('code');
    if (pEl) pEl.value = '';
    if (cEl) cEl.value = '';
    setFieldErr(pEl, 'phoneErr', '');
    setFieldErr(cEl, 'codeErr', '');
  }

  function sendCode() {
    const pEl = document.getElementById('phone');
    const btn = document.getElementById('sendBtn');
    if (!pEl || !btn) return;
    const phone = pEl.value.replace(/\s+/g, '');
    if (!u.PHONE_RE.test(phone)) {
      setFieldErr(pEl, 'phoneErr', '请输入 11 位手机号');
      try { pEl.focus(); } catch (e) { }
      return;
    }
    setFieldErr(pEl, 'phoneErr', '');
    if (store.smsBusy || store.countdownDeadline > Date.now()) return;
    store.smsBusy = true;
    setSendOff(btn, true);
    btn.setAttribute('aria-busy', 'true');
    btn.textContent = '发送中…';

    u.req('/api/login/sms', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ phone: phone })
    }, 8000).then(function (res) {
      store.smsBusy = false;
      btn.removeAttribute('aria-busy');
      if (res && (res.status || res.code_key)) {
        fmsg('验证码已发送', 'ok');
        u.announce('验证码已发送');
        startCooldown();
      } else {
        btn.textContent = '获取验证码';
        setSendOff(btn, false);
        fmsg('发送失败，请稍后重试', 'err');
        u.announce('验证码发送失败');
      }
    }).catch(function (err) {
      store.smsBusy = false;
      btn.removeAttribute('aria-busy');
      btn.textContent = '获取验证码';
      setSendOff(btn, false);
      const msg = (err && err.payload && err.payload.error) ? err.payload.error : '发送失败，请检查网络后重试';
      fmsg(msg, 'err');
      u.announce('验证码发送失败');
    });
  }

  function maskPhone(phone) {
    if (phone.length < 7) return phone;
    return phone.slice(0, 3) + '****' + phone.slice(-4);
  }

  function doLogin() {
    const pEl = document.getElementById('phone');
    const cEl = document.getElementById('code');
    const btn = document.getElementById('loginBtn');
    if (!pEl || !cEl || !btn) return;
    const phone = pEl.value.replace(/\s+/g, '');
    const code = cEl.value.replace(/\s+/g, '');
    if (!u.PHONE_RE.test(phone)) {
      setFieldErr(pEl, 'phoneErr', '请输入 11 位手机号');
      try { pEl.focus(); } catch (e) { }
      return;
    }
    setFieldErr(pEl, 'phoneErr', '');
    if (!code) {
      setFieldErr(cEl, 'codeErr', '请输入验证码');
      try { cEl.focus(); } catch (e2) { }
      return;
    }
    setFieldErr(cEl, 'codeErr', '');
    if (store.loginBusy) return;
    store.loginBusy = true;
    btn.disabled = true;
    btn.textContent = '登录中…';
    fmsg('正在登录…', '');

    const base = store.lastAt;
    const masked = maskPhone(phone);

    u.req('/api/login/verify', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ phone: phone, code: code })
    }, 8000).then(function () {
      fmsg('登录成功，正在同步户号…', 'ok');
      u.announce('登录成功，正在刷新数据');
      const t0 = Date.now();

      function finalize(ok) {
        store.loginBusy = false;
        btn.disabled = false;
        btn.textContent = '登录';
        clearFields();
        if (store.countdownTimer) {
          clearInterval(store.countdownTimer);
          store.countdownTimer = null;
        }
        store.countdownDeadline = 0;
        const sendBtn = document.getElementById('sendBtn');
        if (sendBtn) {
          sendBtn.textContent = '获取验证码';
          setSendOff(sendBtn, false);
        }
        store.pending = null;
        if (ok) {
          fmsg('登录成功', 'ok');
          u.announce('登录成功');
        } else {
          fmsg('登录成功，正在同步户号数据，请稍候查看', 'ok');
        }
        if (store.modalSource === 'empty' || store.modalSource === 'banner') {
          closeModal();
        } else {
          const accts = accountsList();
          for (let i = 0; i < accts.length; i++) {
            if (accts[i] && accts[i].phone_mask === masked) {
              store.highlightAccount = accts[i].name;
              break;
            }
          }
          setMode('manage');
        }
      }

      function step() {
        if (Date.now() - t0 >= 15000) {
          finalize(false);
          return;
        }
        u.sleep(1500).then(function () {
          return u.req('/api/state', { cache: 'no-store' }, 8000).then(function (s) {
            if (s && typeof s === 'object') {
              store.netFail = false;
              const at = String(s.updated_at === null || s.updated_at === undefined ? '' : s.updated_at);
              if (at && at !== base) {
                SGCC.api.applyState(s);
                finalize(true);
                return;
              }
              if (!store.state) SGCC.api.applyState(s);
            }
            step();
          });
        }).catch(function () { step(); });
      }

      step();
    }).catch(function (err) {
      store.loginBusy = false;
      btn.disabled = false;
      btn.textContent = '登录';
      const msg = (err && err.payload && err.payload.error) ? err.payload.error : '登录失败，请检查验证码后重试';
      fmsg(msg, 'err');
      u.announce('登录失败');
      if (cEl) {
        cEl.value = '';
        setFieldErr(cEl, 'codeErr', '');
        try { cEl.focus(); } catch (e) { }
      }
    });
  }

  /* ---------------- account actions ---------------- */

  function startConfirm(name) {
    if (store.logoutBusyName) return;
    clearTransientUI();
    store.acctUi[name] = { mode: 'confirm' };
    store.confirmTimers[name] = setTimeout(function () {
      if (store.acctUi[name] && store.acctUi[name].mode === 'confirm') {
        delete store.acctUi[name];
        renderAcctRows('logout:' + name);
        SGCC.api.maybeDeferred();
      }
    }, 12000);
    renderAcctRows('cancel:' + name);
    u.announce('确认登出「' + name + '」？');
  }

  function cancelConfirm(name) {
    if (store.confirmTimers[name]) {
      clearTimeout(store.confirmTimers[name]);
      delete store.confirmTimers[name];
    }
    if (!store.acctUi[name] || store.acctUi[name].mode !== 'confirm') return;
    delete store.acctUi[name];
    renderAcctRows('logout:' + name);
    SGCC.api.maybeDeferred();
  }

  function applyOptimisticLogout(name) {
    if (!store.state || !Array.isArray(store.state.accounts)) return;
    for (let i = 0; i < store.state.accounts.length; i++) {
      const a = store.state.accounts[i];
      if (!a || a.name !== name) continue;
      a.logged_in = false;
      a.login_expired = false;
      a.ok = false;
      a.error = '还没有登录国网账号';
      a.households = [];
      break;
    }
  }

  function doLogout(name) {
    if (store.logoutBusyName) return;
    if (store.confirmTimers[name]) {
      clearTimeout(store.confirmTimers[name]);
      delete store.confirmTimers[name];
    }
    store.logoutBusyName = name;
    store.acctUi[name] = { mode: 'busy' };
    renderAcctRows(null);
    u.announce('正在登出「' + name + '」');

    u.req('/api/logout?name=' + encodeURIComponent(name), { method: 'POST' }, 8000).then(function () {
      store.logoutBusyName = '';
      delete store.acctUi[name];
      applyOptimisticLogout(name);
      SGCC.render.renderAll(store.state);
      u.announce('已登出「' + name + '」');
      if (hasLoggedInAccounts()) {
        renderAcctRows('relogin:' + name);
      } else {
        setMode('login');
      }
      SGCC.api.maybeDeferred();
      SGCC.api.pollAfterChange();
    }).catch(function () {
      store.logoutBusyName = '';
      store.acctUi[name] = { mode: 'err' };
      renderAcctRows('logout:' + name);
      u.announce('登出失败，请重试');
      SGCC.api.maybeDeferred();
    });
  }

  function getActiveTransientRow() {
    for (const nm in store.acctUi) {
      if (!Object.prototype.hasOwnProperty.call(store.acctUi, nm)) continue;
      const m = store.acctUi[nm] && store.acctUi[nm].mode;
      if (m === 'confirm') return { name: nm, mode: m };
    }
    return null;
  }

  function onAcctClick(ev) {
    const target = ev.target;
    if (!target || !target.closest) return;
    const btn = target.closest('[data-act]');
    if (!btn) return;
    const row = btn.closest('.arow');
    const name = row ? row.getAttribute('data-name') : '';
    if (!name) return;
    const act = btn.getAttribute('data-act');
    if (act === 'logout') startConfirm(name);
    else if (act === 'cancel') cancelConfirm(name);
    else if (act === 'confirm') doLogout(name);
    else if (act === 'relogin-row') {
      store.modalSource = 'manage';
      setMode('login');
    }
  }

  function bindDialog() {
    const dlg = dlgEl();
    if (!dlg) return;

    // Fallback light-dismiss for browsers without native closedby support (e.g. Safari).
    if (!('closedBy' in HTMLDialogElement.prototype)) {
      let pressedOutside = false;
      const outside = function (e) {
        const r = dlg.getBoundingClientRect();
        return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
      };
      dlg.addEventListener('pointerdown', function (e) {
        pressedOutside = outside(e);
      });
      dlg.addEventListener('pointerup', function (e) {
        if (pressedOutside && outside(e)) dlg.close();
        pressedOutside = false;
      });
    }

    // Layered Esc: dismiss inline confirm first before closing the dialog.
    dlg.addEventListener('cancel', function (ev) {
      const tr = getActiveTransientRow();
      if (tr) {
        ev.preventDefault();
        if (tr.mode === 'confirm') cancelConfirm(tr.name);
      }
    });

    dlg.addEventListener('close', function () {
      dlg.returnValue = '';
      clearTransientUI();
      SGCC.api.maybeDeferred();
      setTimeout(function () {
        const ae = document.activeElement;
        if (!ae || ae === document.body || !document.body.contains(ae)) {
          const fallback = document.getElementById('acctBtn');
          if (fallback) {
            try { fallback.focus({ preventScroll: true }); } catch (e) { fallback.focus(); }
          }
        }
      }, 0);
    });

    const closeBtn = document.getElementById('dlgClose');
    if (closeBtn) closeBtn.addEventListener('click', closeModal);

    const backBtn = document.getElementById('dlgBack');
    if (backBtn) backBtn.addEventListener('click', function () { setMode('manage'); });

    const addBtn = document.getElementById('addAcctBtn');
    if (addBtn) {
      addBtn.addEventListener('click', function () {
        store.modalSource = 'manage';
        fmsg('', '');
        setMode('login');
      });
    }

    const list = document.getElementById('acctList');
    if (list) {
      list.addEventListener('click', onAcctClick);
      list.addEventListener('keydown', function (ev) {
        if (ev.key === 'Escape' || ev.key === 'Esc') {
          const row = ev.target && ev.target.closest ? ev.target.closest('.arow') : null;
          if (!row) return;
          const name = row.getAttribute('data-name');
          if (!name || !store.acctUi[name]) return;
          if (store.acctUi[name].mode === 'confirm') {
            ev.preventDefault();
            ev.stopPropagation();
            cancelConfirm(name);
          }
        }
      });
    }
  }

  SGCC.modal = {
    isOpen: isOpen,
    openModal: openModal,
    closeModal: closeModal,
    setMode: setMode,
    renderAcctRows: renderAcctRows,
    bindDialog: bindDialog,
    sendCode: sendCode,
    doLogin: doLogin,
    setFieldErr: setFieldErr
  };
})();
