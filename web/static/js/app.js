(function () {
  'use strict';

  const SGCC = (window.SGCC = window.SGCC || {});
  const store = SGCC.store;
  const u = SGCC.util;

  function bind() {
    const refreshBtn = document.getElementById('refreshBtn');
    if (refreshBtn) refreshBtn.addEventListener('click', SGCC.api.manualRefresh);

    const acctBtn = document.getElementById('acctBtn');
    if (acctBtn) {
      acctBtn.addEventListener('click', function () {
        SGCC.modal.openModal('manage', 'topbar', acctBtn);
      });
    }

    const hEl = document.getElementById('households');
    if (hEl) {
      hEl.addEventListener('click', function (ev) {
        const b = ev.target && ev.target.closest ? ev.target.closest('[data-act]') : null;
        if (!b) return;
        const act = b.getAttribute('data-act');
        if (act === 'retry') SGCC.api.manualRefresh();
        else if (act === 'open-login') SGCC.modal.openModal('login', 'empty', b);
        else if (act === 'open-manage') SGCC.modal.openModal('manage', 'empty', b);
        else if (act === 'day-range') {
          const days = parseInt(b.getAttribute('data-days'), 10);
          SGCC.history.setRange(b.getAttribute('data-hh'), isNaN(days) ? 7 : days);
        } else if (act === 'open-history') {
          SGCC.history.open(b.getAttribute('data-hh'), b);
        }
      });
    }

    const banners = document.getElementById('banners');
    if (banners) {
      banners.addEventListener('click', function (ev) {
        const b = ev.target && ev.target.closest ? ev.target.closest('[data-act]') : null;
        if (!b) return;
        const act = b.getAttribute('data-act');
        if (act === 'relogin') SGCC.modal.openModal('login', 'banner', b);
        else if (act === 'retry') SGCC.api.manualRefresh();
      });
    }

    SGCC.modal.bindDialog();
    SGCC.history.bindDialog();

    const form = document.getElementById('loginForm');
    if (form) {
      form.addEventListener('submit', function (ev) {
        ev.preventDefault();
        SGCC.modal.doLogin();
      });
    }

    const sendBtn = document.getElementById('sendBtn');
    if (sendBtn) sendBtn.addEventListener('click', SGCC.modal.sendCode);

    const phoneEl = document.getElementById('phone');
    if (phoneEl) {
      phoneEl.addEventListener('input', function () {
        const v = phoneEl.value.replace(/\s+/g, '');
        if (u.PHONE_RE.test(v)) SGCC.modal.setFieldErr(phoneEl, 'phoneErr', '');
      });
      phoneEl.addEventListener('blur', function () {
        const v = phoneEl.value.replace(/\s+/g, '');
        if (v && !u.PHONE_RE.test(v)) {
          SGCC.modal.setFieldErr(phoneEl, 'phoneErr', '请输入 11 位手机号');
        }
      });
    }

    const codeEl = document.getElementById('code');
    if (codeEl) {
      codeEl.addEventListener('input', function () {
        if (codeEl.value.trim()) SGCC.modal.setFieldErr(codeEl, 'codeErr', '');
      });
    }

    document.addEventListener('compositionstart', function () { store.isComposing = true; });
    document.addEventListener('compositionend', function () {
      store.isComposing = false;
      setTimeout(SGCC.api.maybeDeferred, 0);
    });
    document.addEventListener('focusout', function () { setTimeout(SGCC.api.maybeDeferred, 0); });
    document.addEventListener('visibilitychange', function () {
      if (!document.hidden) SGCC.api.maybeDeferred();
    });
  }

  function boot() {
    bind();
    SGCC.api.firstLoad();
    setInterval(SGCC.api.autoPoll, 60000);
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', boot);
  } else {
    boot();
  }
})();
