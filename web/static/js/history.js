(function () {
  'use strict';

  const SGCC = (window.SGCC = window.SGCC || {});
  const store = SGCC.store;
  const u = SGCC.util;

  const BAL_RANGES = [30, 90, 0];
  const histUI = { id: '', days: 30, invoker: null, monthly: null, balance: {}, activeIdx: -1, chartCoords: [] };

  function cacheKey(id, days) {
    return id + ':' + days;
  }

  /* ---------------- card day-range (7 / 30 / 90) ---------------- */

  function seriesFor(id, days) {
    const c = store.historyCache[cacheKey(id, days)];
    return c && c.kind === 'ok' ? c.data : null;
  }

  // status reports whether the long-range series for a card is ready.
  function status(id, days) {
    if (!id) return { kind: 'error', msg: '缺少户号标识' };
    const c = store.historyCache[cacheKey(id, days)];
    if (c && c.kind === 'error') return { kind: 'error', msg: c.msg };
    if (c && c.kind === 'ok') return { kind: 'ok' };
    return { kind: 'loading' };
  }

  function errMessage(err, fallback) {
    if (err && err.payload && err.payload.error) return String(err.payload.error);
    if (err && err.status === 503) return '历史存储未启用';
    return fallback;
  }

  // ensure fetches /api/history/daily for a card unless a request is in flight.
  function ensure(id, days) {
    if (!id) return Promise.resolve();
    const k = cacheKey(id, days);
    if (store.historyCache[k] || store.historyPending[k]) return Promise.resolve();
    store.historyPending[k] = true;
    return u.req('/api/history/daily?id=' + encodeURIComponent(id) + '&days=' + days, { cache: 'no-store' }, 10000)
      .then(function (res) {
        store.historyCache[k] = { kind: 'ok', data: res };
      })
      .catch(function (err) {
        store.historyCache[k] = { kind: 'error', msg: errMessage(err, '读取历史数据失败') };
      })
      .then(function () {
        delete store.historyPending[k];
        SGCC.api.applyState(store.state);
      });
  }

  function setRange(id, days) {
    store.dayRange[id] = days;
    const k = cacheKey(id, days);
    if (store.historyCache[k] && store.historyCache[k].kind === 'error') {
      delete store.historyCache[k];
    }
    if (days === 7 || store.historyCache[k] || store.historyPending[k]) {
      SGCC.api.applyState(store.state);
      return;
    }
    // Render the loading placeholder first, then fetch.
    SGCC.api.applyState(store.state);
    ensure(id, days);
  }

  // onStateChange drops cached long-range series when a fresh refresh arrived.
  function onStateChange(prevAt, nextAt) {
    if (!prevAt || prevAt === nextAt) return;
    let any = false;
    for (const k in store.historyCache) {
      if (Object.prototype.hasOwnProperty.call(store.historyCache, k)) { any = true; break; }
    }
    if (any) store.historyCache = {};
  }

  /* ---------------- history dialog ---------------- */

  function dlgEl() {
    return document.getElementById('historyDlg');
  }

  function findHousehold(id) {
    const accts = store.state && Array.isArray(store.state.accounts) ? store.state.accounts : [];
    for (let i = 0; i < accts.length; i++) {
      const hhs = accts[i] && Array.isArray(accts[i].households) ? accts[i].households : [];
      for (let j = 0; j < hhs.length; j++) {
        if (hhs[j] && String(hhs[j].id) === id) return hhs[j];
      }
    }
    return null;
  }

  function open(id, invoker) {
    const dlg = dlgEl();
    if (!dlg) return;
    histUI.id = id;
    histUI.invoker = invoker || document.activeElement;
    histUI.monthly = null;
    histUI.balance = {};
    histUI.days = 30;
    histUI.activeIdx = -1;
    histUI.chartCoords = [];
    const h = findHousehold(id);
    const titleEl = document.getElementById('histTitle');
    if (titleEl) titleEl.textContent = (h && h.name ? h.name : '户号') + ' · 历史';
    if (!dlg.open) dlg.showModal();
    renderDialog();
    loadMonthly();
    loadBalance(histUI.days);
  }

  function close() {
    const dlg = dlgEl();
    if (dlg && dlg.open) dlg.close();
  }

  function restoreFocus() {
    const inv = histUI.invoker;
    if (inv && document.body.contains(inv)) {
      try { inv.focus({ preventScroll: true }); } catch (e) { inv.focus(); }
      return;
    }
    const fk = histUI.id ? 'hist-' + histUI.id : '';
    if (fk) SGCC.render.focusByKey(document, fk);
  }

  function loadMonthly() {
    const id = histUI.id;
    u.req('/api/history/monthly?id=' + encodeURIComponent(id), { cache: 'no-store' }, 10000)
      .then(function (res) {
        if (histUI.id !== id) return;
        histUI.monthly = { kind: 'ok', data: res };
        renderDialog();
      })
      .catch(function (err) {
        if (histUI.id !== id) return;
        histUI.monthly = { kind: 'error', msg: errMessage(err, '读取月度账单失败') };
        renderDialog();
      });
  }

  function loadBalance(days) {
    const id = histUI.id;
    histUI.balance[days] = { kind: 'loading' };
    renderDialog();
    u.req('/api/history/balance?id=' + encodeURIComponent(id) + '&days=' + days, { cache: 'no-store' }, 10000)
      .then(function (res) {
        if (histUI.id !== id) return;
        histUI.balance[days] = { kind: 'ok', data: res };
        renderDialog();
      })
      .catch(function (err) {
        if (histUI.id !== id) return;
        histUI.balance[days] = { kind: 'error', msg: errMessage(err, '读取余额轨迹失败') };
        renderDialog();
      });
  }

  function tabsHTML() {
    let out = '<span class="rtabs" role="tablist" aria-label="余额走势周期">';
    for (let i = 0; i < BAL_RANGES.length; i++) {
      const d = BAL_RANGES[i];
      const on = d === histUI.days;
      out += `<button type="button" role="tab" class="rtab${on ? ' on' : ''}" aria-selected="${on}" data-hact="bal-range" data-days="${d}">${d === 0 ? '全部' : d + ' 天'}</button>`;
    }
    return out + '</span>';
  }

  function stateBlock(st, loadingText) {
    if (!st || st.kind === 'loading') {
      return `<div class="nodata" aria-busy="true">${u.esc(loadingText)}</div>`;
    }
    if (st.kind === 'error') {
      return `<div class="nodata hnodata">${u.esc(st.msg || '历史数据暂不可用')}</div>`;
    }
    return '';
  }

  function parseAt(v) {
    return u.parseTs(v);
  }

  // lineChart renders an SVG line + area chart of balance (and payable) over time.
  function lineChart(points) {
    const W = 640;
    const H = 220;
    const P = { l: 48, r: 14, t: 14, b: 26 };
    const iw = W - P.l - P.r;
    const ih = H - P.t - P.b;
    const n = points.length;
    histUI.chartCoords = [];
    if (!n) return '';

    let t0 = Infinity;
    let t1 = -Infinity;
    let yMin = Infinity;
    let yMax = -Infinity;
    let anyPayable = false;
    const ts = new Array(n);
    for (let i = 0; i < n; i++) {
      const t = parseAt(points[i].recorded_at);
      ts[i] = t ? t.getTime() : NaN;
      if (isFinite(ts[i])) {
        if (ts[i] < t0) t0 = ts[i];
        if (ts[i] > t1) t1 = ts[i];
      }
      const bal = u.num(points[i].balance);
      const pay = u.num(points[i].payable);
      if (bal < yMin) yMin = bal;
      if (bal > yMax) yMax = bal;
      if (pay > 0) {
        anyPayable = true;
        if (pay > yMax) yMax = pay;
      }
    }
    if (!isFinite(t0) || t1 <= t0) { t0 = 0; t1 = Math.max(1, n - 1); }
    if (yMax <= yMin) { yMax = yMin + 1; }
    // Leave a little head-room, but never show negative amounts when the data
    // itself is non-negative.
    const rawMin = yMin;
    const pad = (yMax - yMin) * 0.12;
    yMax += pad;
    yMin -= pad;
    if (rawMin >= 0 && yMin < 0) yMin = 0;

    function X(i) {
      const v = isFinite(ts[i]) ? ts[i] : (t0 + (t1 - t0) * (n > 1 ? i / (n - 1) : 0));
      return P.l + (v - t0) / (t1 - t0) * iw;
    }
    function Y(v) {
      return P.t + (1 - (v - yMin) / (yMax - yMin)) * ih;
    }
    function pathOf(key) {
      let d = '';
      for (let i = 0; i < n; i++) {
        d += (i ? 'L' : 'M') + X(i).toFixed(1) + ' ' + Y(u.num(points[i][key])).toFixed(1);
      }
      return d;
    }

    histUI.chartCoords = new Array(n);
    for (let i = 0; i < n; i++) {
      histUI.chartCoords[i] = { x: X(i), y: Y(u.num(points[i].balance)) };
    }

    const balPath = pathOf('balance');
    const area = balPath + 'L' + X(n - 1).toFixed(1) + ' ' + (P.t + ih) + 'L' + X(0).toFixed(1) + ' ' + (P.t + ih) + 'Z';

    let grid = '';
    let labels = '';
    const ticks = 4;
    for (let k = 0; k <= ticks; k++) {
      const v = yMin + (yMax - yMin) * k / ticks;
      const y = Y(v).toFixed(1);
      grid += `<line class="hgrid" x1="${P.l}" x2="${W - P.r}" y1="${y}" y2="${y}"/>`;
      labels += `<text class="hlab" x="${P.l - 6}" y="${y}" text-anchor="end" dominant-baseline="middle">${u.esc(fmtTick(v))}</text>`;
    }
    const xIdx = n > 1 ? [0, Math.floor((n - 1) / 2), n - 1] : [0];
    let seen = {};
    for (let k = 0; k < xIdx.length; k++) {
      const i = xIdx[k];
      const d = u.mdOf(points[i].recorded_at);
      if (seen[d]) continue;
      seen[d] = true;
      labels += `<text class="hlab" x="${X(i).toFixed(1)}" y="${H - 8}" text-anchor="${k === 0 ? 'start' : (k === xIdx.length - 1 ? 'end' : 'middle')}">${u.esc(d)}</text>`;
    }

    let dots = '';
    if (n <= 400) {
      for (let i = 0; i < n; i++) {
        dots += `<circle class="hdot" cx="${X(i).toFixed(1)}" cy="${Y(u.num(points[i].balance)).toFixed(1)}" r="2.2"><title>${u.esc(tipText(points[i]))}</title></circle>`;
      }
    }
    const payLine = anyPayable ? `<path class="hline hline--pay" d="${pathOf('payable')}"/>` : '';
    const last = points[n - 1];
    const aria = '余额走势折线图，共 ' + n + ' 个数据点，从 ' + points[0].recorded_at + ' 到 ' + last.recorded_at +
      '，最新余额 ' + u.money(last.balance) + (anyPayable ? '，最新待缴 ' + u.money(last.payable) : '');
    return `<svg class="hsvg" viewBox="0 0 ${W} ${H}" width="100%" height="${H}" role="img" tabindex="0" aria-label="${u.esc(aria)}" data-hact="chart">` +
      `<g class="hgrids">${grid}</g>` +
      `<path class="harea" d="${area}"/>` +
      `<path class="hline" d="${balPath}"/>${payLine}` +
      `<g class="hdots">${dots}</g>` +
      `<circle class="hcur" id="hcur" r="4" cx="-10" cy="-10" style="visibility:hidden"/>` +
      `<g class="hlabs">${labels}</g>` +
      `</svg>`;
  }

  function fmtTick(v) {
    const a = Math.abs(v);
    if (a >= 10000) return (v / 1000).toFixed(0) + 'k';
    if (a >= 100) return v.toFixed(0);
    return v.toFixed(1);
  }

  function tipText(p) {
    const parts = [p.recorded_at, '余额 ' + u.money(p.balance)];
    if (u.num(p.payable) > 0) parts.push('待缴 ' + u.money(p.payable));
    if (u.num(p.month_pq) > 0) parts.push('本月已用 ' + u.one(p.month_pq) + ' kWh');
    if (u.num(p.esti_amt) > 0) parts.push('预估电费 ' + u.money(p.esti_amt));
    if (p.day_num) parts.push('预计可用 ' + p.day_num + ' 天');
    if (p.balance_mode && p.balance_mode !== 'balance') parts.push(p.balance_mode === 'arrears' ? '欠费' : '已结清');
    return parts.join(' · ');
  }

  function balanceSection() {
    const st = histUI.balance[histUI.days];
    const head = `<div class="shead"><span class="st">余额走势${st && st.kind === 'ok' ? `<span class="sv">${st.data.points.length} 个数据点</span>` : ''}</span>${tabsHTML()}</div>`;
    const block = stateBlock(st, '正在加载余额轨迹…');
    if (block) return `<section class="hsec">${head}${block}</section>`;
    const pts = st.data.points;
    if (!pts.length) {
      return `<section class="hsec">${head}<div class="nodata">该周期内没有余额快照，刷新数据后会逐步积累</div></section>`;
    }
    return `<section class="hsec">${head}<div class="hchart" id="hchart">${lineChart(pts)}<div class="htip" id="htip" role="status" aria-live="polite" hidden></div></div>` +
      `<p class="hhint">悬停或用 ← → 键查看每个时间点的余额与待缴金额</p></section>`;
  }

  function yoyText(v) {
    if (v === null || v === undefined) return '<span class="yoy na">—</span>';
    const n = u.num(v);
    const cls = n > 0 ? 'up' : (n < 0 ? 'down' : 'flat');
    const sign = n > 0 ? '+' : '';
    return `<span class="yoy ${cls}">${sign}${n.toFixed(1)}%</span>`;
  }

  function yearsSection() {
    const st = histUI.monthly;
    const head = '<div class="shead"><span class="st">年度用电与电费</span></div>';
    const block = stateBlock(st, '正在加载年度汇总…');
    if (block) return `<section class="hsec">${head}${block}</section>`;
    const years = Array.isArray(st.data.years) ? st.data.years : [];
    if (!years.length) {
      return `<section class="hsec">${head}<div class="nodata">暂无已结算的月度账单</div></section>`;
    }
    let rows = '';
    for (let i = 0; i < years.length; i++) {
      const y = years[i];
      rows += `<tr><th scope="row">${u.esc(y.year)}</th><td>${u.esc(y.months)}</td>` +
        `<td class="num">${u.esc(u.pqText(y.total_pq))}</td><td class="num">${u.esc(u.money(y.total_fee))}</td>` +
        `<td class="num">${y.avg_price > 0 ? u.esc(u.unitPrice(y.avg_price)) : '—'}</td>` +
        `<td class="num">${yoyText(y.yoy_pq_pct)}</td><td class="num">${yoyText(y.yoy_fee_pct)}</td></tr>`;
    }
    return `<section class="hsec">${head}<div class="ywrap" tabindex="0" role="region" aria-label="年度用电与电费对比表"><table class="ytable"><thead><tr>` +
      '<th scope="col">年份</th><th scope="col">月数</th><th scope="col">用电(kWh)</th><th scope="col">电费</th><th scope="col">均价</th><th scope="col">用电同比</th><th scope="col">电费同比</th>' +
      `</tr></thead><tbody>${rows}</tbody></table></div></section>`;
  }

  function exportSection() {
    const id = encodeURIComponent(histUI.id);
    const items = [
      { t: 'daily', n: '日用电' },
      { t: 'monthly', n: '月度账单' },
      { t: 'payments', n: '交费记录' },
      { t: 'balance', n: '余额快照' }
    ];
    let out = '';
    for (let i = 0; i < items.length; i++) {
      const it = items[i];
      out += `<div class="exrow"><span class="exname">${u.esc(it.n)}</span><span class="exlinks">` +
        `<a class="exlink" href="/api/history/export?id=${id}&type=${it.t}&format=csv" download>CSV</a>` +
        `<a class="exlink" href="/api/history/export?id=${id}&type=${it.t}&format=json" download>JSON</a></span></div>`;
    }
    return `<section class="hsec"><div class="shead"><span class="st">数据导出</span><span class="sv">CSV 含 UTF-8 BOM，可直接用 Excel 打开</span></div><div class="exgrid">${out}</div></section>`;
  }

  function renderDialog() {
    const body = document.getElementById('histBody');
    if (!body) return;
    body.innerHTML = balanceSection() + yearsSection() + exportSection();
    bindChart();
  }

  /* ---------------- chart interaction ---------------- */

  function bindChart() {
    const wrap = document.getElementById('hchart');
    if (!wrap) return;
    const svg = wrap.querySelector('svg');
    if (!svg) return;
    const st = histUI.balance[histUI.days];
    const pts = st && st.kind === 'ok' ? st.data.points : [];
    const coords = histUI.chartCoords;
    const cur = wrap.querySelector('.hcur');
    const tip = wrap.querySelector('.htip');
    if (!pts.length || coords.length !== pts.length || !cur || !tip) return;

    function show(i) {
      if (i < 0 || i >= pts.length) return;
      histUI.activeIdx = i;
      const pt = coords[i];
      cur.setAttribute('cx', pt.x.toFixed(1));
      cur.setAttribute('cy', pt.y.toFixed(1));
      cur.style.visibility = 'visible';
      tip.hidden = false;
      tip.textContent = tipText(pts[i]);
      const wr = wrap.getBoundingClientRect();
      const sr = svg.getBoundingClientRect();
      const rawX = sr.width > 0 ? (sr.left - wr.left + (pt.x / 640) * sr.width) : 0;
      const halfW = Math.min(tip.offsetWidth / 2, wr.width / 2);
      const clampedX = Math.max(halfW, Math.min(rawX, Math.max(halfW, wr.width - halfW)));
      tip.style.left = clampedX + 'px';
    }
    function hide() {
      histUI.activeIdx = -1;
      tip.hidden = true;
      cur.setAttribute('cx', '-10');
      cur.setAttribute('cy', '-10');
      cur.style.visibility = 'hidden';
    }
    function idxFromEvent(ev) {
      const r = svg.getBoundingClientRect();
      if (r.width <= 0) return 0;
      const svgX = ((ev.clientX - r.left) / r.width) * 640;
      let best = 0;
      let bestDist = Math.abs(coords[0].x - svgX);
      for (let i = 1; i < coords.length; i++) {
        const d = Math.abs(coords[i].x - svgX);
        if (d < bestDist) {
          bestDist = d;
          best = i;
        }
      }
      return best;
    }
    svg.addEventListener('pointermove', function (ev) { show(idxFromEvent(ev)); });
    svg.addEventListener('pointerdown', function (ev) { show(idxFromEvent(ev)); });
    svg.addEventListener('pointerleave', hide);
    svg.addEventListener('focus', function () { show(pts.length - 1); });
    svg.addEventListener('blur', hide);
    svg.addEventListener('keydown', function (ev) {
      if (ev.key === 'ArrowLeft' || ev.key === 'ArrowRight') {
        ev.preventDefault();
        const start = histUI.activeIdx >= 0 ? histUI.activeIdx : (ev.key === 'ArrowLeft' ? pts.length : pts.length - 1);
        show(start + (ev.key === 'ArrowLeft' ? -1 : 1));
      }
    });
  }

  function onClick(ev) {
    const t = ev.target;
    if (!t || !t.closest) return;
    const b = t.closest('[data-hact]');
    if (!b) return;
    const act = b.getAttribute('data-hact');
    if (act === 'bal-range') {
      const d = parseInt(b.getAttribute('data-days'), 10);
      histUI.days = isNaN(d) ? 30 : d;
      renderDialog();
      if (!histUI.balance[histUI.days]) loadBalance(histUI.days);
    }
  }

  function bindDialog() {
    const dlg = dlgEl();
    if (!dlg) return;
    if (!('closedBy' in HTMLDialogElement.prototype)) {
      let pressedOutside = false;
      const outside = function (e) {
        const r = dlg.getBoundingClientRect();
        return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
      };
      dlg.addEventListener('pointerdown', function (e) { pressedOutside = outside(e); });
      dlg.addEventListener('pointerup', function (e) {
        if (pressedOutside && outside(e)) dlg.close();
        pressedOutside = false;
      });
    }
    dlg.addEventListener('click', onClick);
    dlg.addEventListener('close', function () {
      histUI.activeIdx = -1;
      setTimeout(restoreFocus, 0);
      SGCC.api.maybeDeferred();
    });
    const closeBtn = document.getElementById('histClose');
    if (closeBtn) closeBtn.addEventListener('click', close);
  }

  SGCC.history = {
    seriesFor: seriesFor,
    status: status,
    ensure: ensure,
    setRange: setRange,
    onStateChange: onStateChange,
    open: open,
    close: close,
    bindDialog: bindDialog
  };
})();
