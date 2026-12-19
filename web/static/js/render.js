(function () {
  'use strict';

  const SGCC = (window.SGCC = window.SGCC || {});
  const store = SGCC.store;
  const u = SGCC.util;

  function typeIcon(t) {
    if (t === 'heat') {
      return '<svg class="ico" viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">' +
        '<path class="ico-heat" d="M6 1.1c1.9 2 2.7 3.5 2.7 5.2A2.7 2.7 0 0 1 6 9 2.7 2.7 0 0 1 3.3 6.3C3.3 4.6 4.1 3.1 6 1.1z" stroke-width="1.2" stroke-linejoin="round"/>' +
        '<path class="ico-heat" d="M6 9v1.7" stroke-width="1.2" stroke-linecap="round"/></svg>';
    }
    return '<svg class="ico" viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">' +
      '<rect class="ico-v" x="0.4" y="6.4" width="2" height="5.2" rx="0.6"/>' +
      '<rect class="ico-f" x="3.5" y="4.6" width="2" height="7" rx="0.6"/>' +
      '<rect class="ico-p" x="6.6" y="2.9" width="2" height="8.7" rx="0.6"/>' +
      '<rect class="ico-t" x="9.7" y="1.2" width="2" height="10.4" rx="0.6"/></svg>';
  }

  function dayList(h) {
    const raw = h && Array.isArray(h.days) ? h.days : [];
    const out = [];
    for (let i = 0; i < raw.length; i++) {
      const d = raw[i];
      if (d && d.date) out.push(d);
    }
    return out;
  }

  function daysModel(h, today, range) {
    let list;
    if (range === 7) {
      list = dayList(h);
    } else {
      const cached = h.id ? SGCC.history.seriesFor(h.id, range) : null;
      list = cached && Array.isArray(cached.days) ? cached.days : [];
    }
    const map = {};
    for (let i = 0; i < list.length; i++) {
      if (!map[list[i].date]) map[list[i].date] = list[i];
    }
    const dates = Object.keys(map).sort();
    const valid = u.DATE_RE.test(today);
    const past = valid ? dates.filter(function (x) { return x < today; }) : dates;
    const picked = past.slice(-range);
    const rows = [];
    for (let j = 0; j < picked.length; j++) {
      const dd = map[picked[j]];
      rows.push({ date: picked[j], d: dd, total: u.num(dd.total), real: u.num(dd.total) > 0, today: false });
    }
    const trow = valid ? (map[today] || null) : null;
    const ttotal = trow ? u.num(trow.total) : 0;
    const tou = { valley: 0, flat: 0, peak: 0, tip: 0 };
    for (let k = 0; k < rows.length; k++) {
      tou.valley += u.num(rows[k].d.valley);
      tou.flat += u.num(rows[k].d.flat);
      tou.peak += u.num(rows[k].d.peak);
      tou.tip += u.num(rows[k].d.tip);
    }
    return {
      rows: rows, valid: valid, todayStr: today, todayRow: trow, todayTotal: ttotal,
      tou: tou, hasDays: list.length > 0, range: range
    };
  }

  function rangeOf(h) {
    const id = h && h.id ? String(h.id) : '';
    const r = id && store.dayRange[id];
    return (r === 30 || r === 90) ? r : 7;
  }

  function rangeTabs(h, range) {
    if (!h.id) return '';
    const ranges = [7, 30, 90];
    let out = '<span class="rtabs" role="tablist" aria-label="日用电周期">';
    for (let i = 0; i < ranges.length; i++) {
      const on = ranges[i] === range;
      out += `<button type="button" role="tab" class="rtab${on ? ' on' : ''}" aria-selected="${on}" data-act="day-range" data-hh="${u.esc(h.id)}" data-days="${ranges[i]}" data-fk="range-${u.esc(h.id)}-${ranges[i]}">${ranges[i]} 天</button>`;
    }
    return out + '</span>';
  }

  function chartHead(title, sub, tabs) {
    return `<div class="shead"><span class="st">${u.esc(title)}${sub ? `<span class="sv">${u.esc(sub)}</span>` : ''}</span>${tabs}</div>`;
  }

  function pctsOf(vals) {
    let tot = 0;
    for (let i = 0; i < vals.length; i++) tot += vals[i];
    if (tot <= 0) return vals.map(function () { return 0; });
    const raw = vals.map(function (v) { return v / tot * 100; });
    const out = raw.map(function (x) { return Math.round(x); });
    let sum = 0;
    for (let i = 0; i < out.length; i++) sum += out[i];
    const diff = 100 - sum;
    if (diff !== 0) {
      let idx = 0;
      for (let i = 1; i < raw.length; i++) if (raw[i] > raw[idx]) idx = i;
      out[idx] += diff;
    }
    return out;
  }

  function secHTML(title, right, body) {
    return `<div class="sec"><div class="shead"><span class="st">${u.esc(title)}</span><span class="sv">${u.esc(right)}</span></div>${body}</div>`;
  }

  function alertHTML(err, idx) {
    return `<div class="alert alert--danger" role="alert">` +
      `<span class="amsg"><span class="blead">该户号数据获取失败</span><span class="bbody">${u.esc(err)}</span></span>` +
      `<button type="button" class="btn-ghost" data-act="retry" data-fk="retry-${idx}">重试</button></div>`;
  }

  function powerCutDetail(cut) {
    const parts = [];
    if (cut.start_time || cut.stop_time) {
      parts.push((cut.start_time || '?') + ' ~ ' + (cut.stop_time || '?'));
    }
    if (cut.range) parts.push(cut.range);
    if (cut.cause) parts.push(cut.cause);
    return parts.join(' · ');
  }

  function powerCutAlertHTML(h) {
    const cuts = Array.isArray(h.power_cuts) ? h.power_cuts : [];
    if (!cuts.length) return '';
    let out = '';
    for (let i = 0; i < cuts.length; i++) {
      const cut = cuts[i] || {};
      const type = cut.type ? String(cut.type) : '计划停电';
      const cls = type.indexOf('故障') !== -1 ? 'alert alert--danger' : 'alert alert--warn';
      const body = powerCutDetail(cut);
      out += `<div class="${cls}" role="status"><span class="amsg">` +
        `<span class="blead">停电通知（${u.esc(type)}）</span>` +
        (body ? `<span class="bbody">${u.esc(body)}</span>` : '') +
        `</span></div>`;
    }
    return out;
  }

  function heroHTML(h) {
    const mode = h.balance_mode || 'balance';
    const sum = u.num(h.sum_money);
    const pre = u.num(h.prepay_bal);
    const settled = u.num(h.settled_amt);
    const payable = u.num(h.payable);
    const penalty = u.num(h.penalty);
    let label = '可用余额';
    let amt = u.num(h.balance);
    let badge = '';

    if (mode === 'arrears') {
      label = '本期欠费';
      amt = payable > 0 ? payable : sum;
      badge = h.is_overdue
        ? '<span class="badge danger">逾期欠费</span>'
        : '<span class="badge danger">欠费</span>';
    } else if (mode === 'settled') {
      label = '当期电费';
      amt = settled > 0 ? settled : sum;
      badge = '<span class="badge ok">已结清</span>';
    } else {
      if (amt <= 0) badge = '<span class="badge danger">欠费</span>';
      else if (amt < u.LOW_BALANCE) badge = '<span class="badge warn">余额偏低</span>';
    }

    let subs = [];
    if (penalty > 0) subs.push({ k: '违约金', v: u.money(penalty), danger: true });
    if (payable > 0 && mode !== 'arrears') subs.push({ k: '待缴', v: u.money(payable), danger: true });
    if (h.day_num) subs.push({ k: '预计可用', v: String(h.day_num) + ' 天', danger: false });
    if (mode === 'balance' && settled > 0) subs.push({ k: '当期已结清', v: u.money(settled), danger: false });
    if (pre > 0 && Math.abs(pre - amt) > 0.005) subs.push({ k: '预存', v: u.money(pre), danger: false });
    const lm = h.last_month;
    const dupLast = !!(lm && u.hasNum(lm.fee) && Math.abs(sum - u.num(lm.fee)) < 0.005);
    if (mode === 'balance' && settled <= 0 && sum > 0 && Math.abs(sum - amt) > 0.005 && !dupLast) {
      subs.push({ k: '本期电费', v: u.money(sum), danger: false });
    }
    subs = subs.slice(0, 2);

    let subHTML = '';
    if (subs.length) {
      subHTML = '<div class="hsubs">' + subs.map(function (item) {
        return `<span class="hsub"><span class="k">${item.k}</span><span class="v${item.danger ? ' danger' : ''}">${u.esc(item.v)}</span></span>`;
      }).join('') + '</div>';
    }

    const titleAttr = h.amt_time ? ` title="${u.esc('截至 ' + h.amt_time)}"` : '';
    return `<div class="hero"><div class="hmain">` +
      `<div class="hlabel"${titleAttr}><span>${label}</span>${badge}</div>` +
      `<div class="ruler" aria-hidden="true"></div>` +
      `<div class="hnum"><span class="cur">${amt < 0 ? '-¥' : '¥'}</span><span class="val">${Math.abs(amt).toFixed(2)}</span></div>` +
      `</div>${subHTML}</div>`;
  }

  function metricHTML(labelHtml, val, unit, subHtml, titleAttr) {
    const hasUnit = unit && val !== '—';
    const sub = subHtml ? `<div class="msub">${subHtml}</div>` : '';
    const title = titleAttr ? ` title="${u.esc(titleAttr)}"` : '';
    return `<div class="metric"${title}><div class="mlabel">${labelHtml}</div>` +
      `<div class="mval">${u.esc(val)}${hasUnit ? `<span class="u">${unit}</span>` : ''}</div>${sub}</div>`;
  }

  function metricsHTML(h) {
    const mPq = u.hasNum(h.month_pq) ? u.pqText(h.month_pq) : '—';
    const esti = u.num(h.esti_amt);
    let mSub = '';
    let mTitle = '';
    if (esti > 0) {
      mSub = `<span class="msub-k">已产生 </span>${u.esc(u.money(esti))}`;
      const curAvg = u.calcUnitPrice(esti, h.month_pq);
      if (curAvg > 0) mTitle = '本月实时均价 ' + u.unitPrice(curAvg);
    }

    const ld = h.latest_day;
    let ldLabel = '最新一日';
    if (ld && ld.date) {
      ldLabel += `<span class="msep" aria-hidden="true"> · </span><span class="mdate">${u.esc(u.mdOf(ld.date))}</span>`;
    }
    const ldVal = ld && u.hasNum(ld.total) ? u.num(ld.total).toFixed(2) : '—';

    const lm = h.last_month;
    let lmLabel = '上月电费';
    if (lm && lm.ym) {
      lmLabel += `<span class="msep" aria-hidden="true"> · </span><span class="mdate">${u.esc(u.ymLabel(lm.ym))}</span>`;
    }
    const lmVal = lm && u.hasNum(lm.fee) ? u.money(lm.fee) : '—';
    const lmAvg = (u.hasNum(h.avg_price) && u.num(h.avg_price) > 0)
      ? u.num(h.avg_price)
      : (lm ? u.calcUnitPrice(lm.fee, lm.pq) : 0);
    const lmSub = lmAvg > 0 ? `<span class="msub-k">均价 </span>${u.esc(u.unitPrice(lmAvg))}` : '';

    return '<div class="metrics">' +
      metricHTML('本月用电', mPq, 'kWh', mSub, mTitle) +
      metricHTML(ldLabel, ldVal, 'kWh', '', '') +
      metricHTML(lmLabel, lmVal, '', lmSub, '') +
      '</div>';
  }

  function touSection(m) {
    const order = [
      { key: 'valley', name: '谷', cls: 'tc-v' },
      { key: 'flat', name: '平', cls: 'tc-f' },
      { key: 'peak', name: '峰', cls: 'tc-p' },
      { key: 'tip', name: '尖', cls: 'tc-t' }
    ];
    const segs = [];
    let total = 0;
    for (let i = 0; i < order.length; i++) {
      const v = u.num(m.tou[order[i].key]);
      if (v > 0) {
        segs.push({ name: order[i].name, cls: order[i].cls, v: v });
        total += v;
      }
    }
    if (!segs.length || total <= 0) {
      return secHTML('峰谷分时', '', '<div class="nodata">暂无分时数据</div>');
    }
    const vals = segs.map(function (s) { return s.v; });
    const pc = pctsOf(vals);
    let html = '<div class="toubar">';
    for (let j = 0; j < segs.length; j++) {
      html += `<i class="ts ${segs[j].cls}" style="flex:0 0 ${(segs[j].v / total * 100).toFixed(2)}%"></i>`;
    }
    html += '</div><div class="tlegend">';
    for (let k = 0; k < segs.length; k++) {
      html += `<div class="tl"><div class="k"><i class="sw ${segs[k].cls}"></i>${segs[k].name}</div>` +
        `<div class="n">${u.one(segs[k].v)}<span class="pct">${pc[k]}%</span></div></div>`;
    }
    html += '</div>';
    return secHTML('峰谷分时', '近 ' + m.range + ' 日合计 ' + u.one(total) + ' kWh', html);
  }

  function barInner(d, total) {
    const parts = [
      { cls: 'tc-v', key: 'valley' },
      { cls: 'tc-f', key: 'flat' },
      { cls: 'tc-p', key: 'peak' },
      { cls: 'tc-t', key: 'tip' }
    ];
    let sum4 = 0;
    for (let i = 0; i < parts.length; i++) sum4 += u.num(d[parts[i].key]);
    let inner = '';
    if (sum4 > 0) {
      for (let i = parts.length - 1; i >= 0; i--) {
        const v = u.num(d[parts[i].key]);
        if (v > 0) {
          inner += `<i class="s ${parts[i].cls}" style="height:${(v / sum4 * 100).toFixed(2)}%"></i>`;
        }
      }
    } else if (total > 0) {
      inner = '<i class="s flat-soft"></i>';
    }
    return inner;
  }

  function chartSection(m, h) {
    const cols = m.rows.slice();
    if (m.valid) {
      cols.push({
        date: m.todayStr, d: m.todayRow, total: m.todayTotal,
        real: m.todayTotal > 0, today: true
      });
    }
    let maxV = 0;
    let totalShown = 0;
    let maxDate = '';
    for (let i = 0; i < cols.length; i++) {
      if (cols[i].total > maxV) { maxV = cols[i].total; maxDate = cols[i].date; }
      if (cols[i].real) totalShown += cols[i].total;
    }

    let plot = '';
    let axis = '';
    const range = m.range;
    const long = range > 7;
    const labelEvery = long ? Math.max(1, Math.ceil(cols.length / 8)) : 1;
    for (let i = 0; i < cols.length; i++) {
      const c = cols[i];
      const tot = u.num(c.total);
      const ghost = !!c.today && tot <= 0;
      let title;
      if (ghost) {
        title = '今日数据未出';
      } else {
        title = c.date + ' 用电 ' + tot.toFixed(2) + ' kWh';
        if (c.d) {
          title += '（谷 ' + u.one(c.d.valley) + ' 平 ' + u.one(c.d.flat) + ' 峰 ' + u.one(c.d.peak) + ' 尖 ' + u.one(c.d.tip) + '）';
        }
      }
      plot += `<div class="pcol" title="${u.esc(title)}">`;
      if (ghost) {
        plot += '<div class="pghost" aria-hidden="true"></div>';
      } else if (tot > 0) {
        const hp = Math.max(tot / maxV * 78, 3);
        if (!long) plot += `<div class="pval">${tot.toFixed(1)}</div>`;
        plot += `<div class="pbar" style="height:${hp.toFixed(1)}%">${barInner(c.d, tot)}</div>`;
      }
      plot += '</div>';
      const isLast = i === cols.length - 1;
      const showLabel = !long || (i % labelEvery === 0 && i < cols.length - 2) || isLast;
      axis += `<span${c.today ? ' class="today"' : ''}>${c.today ? '<i class="tdot"></i>' : ''}${showLabel ? u.esc(u.mdOf(c.date)) : ''}</span>`;
    }

    const aria = '近 ' + range + ' 日用电柱图：最高 ' + maxV.toFixed(2) + ' kWh' +
      (maxDate ? '（' + u.mdOf(maxDate) + '）' : '') +
      '，合计 ' + totalShown.toFixed(1) + ' kWh' +
      (m.valid && m.todayTotal <= 0 ? '，今日数据未出' : '');

    const colW = range >= 90 ? 14 : 22;
    const scrollLabel = '近 ' + range + ' 日用电，可横向滚动';
    const html = long
      ? `<div class="chart chart--long"><div class="chscroll" tabindex="0" role="region" aria-label="${u.esc(scrollLabel)}" data-key="ch-${u.esc(h.id)}"><div class="chin" role="img" aria-label="${u.esc(aria)}" style="--col:${colW}px"><div class="plot">${plot}</div><div class="px">${axis}</div></div></div></div>`
      : `<div class="chart" role="img" aria-label="${u.esc(aria)}"><div class="plot">${plot}</div><div class="px">${axis}</div></div>`;
    return `<div class="sec">${chartHead('近 ' + range + ' 日用电', '合计 ' + totalShown.toFixed(1) + ' kWh', rangeTabs(h, range))}${html}</div>`;
  }

  function monthsSection(h, idx) {
    const raw = Array.isArray(h.months) ? h.months.slice() : [];
    const arr = [];
    for (let i = 0; i < raw.length; i++) {
      if (raw[i] && raw[i].ym !== undefined && raw[i].ym !== null && raw[i].ym !== '') arr.push(raw[i]);
    }
    if (!arr.length) {
      return secHTML('月度电费', '', '<div class="nodata">暂无月度账单</div>');
    }
    arr.sort(function (x, y) { return u.ymKey(y.ym) - u.ymKey(x.ym); });
    let maxFee = 0;
    for (let i = 0; i < arr.length; i++) if (u.num(arr[i].fee) > maxFee) maxFee = u.num(arr[i].fee);
    const year = u.ymYear(arr[0].ym);
    let yearAvg = (u.hasNum(h.year_avg_price) && u.num(h.year_avg_price) > 0) ? u.num(h.year_avg_price) : 0;
    if (yearAvg <= 0 && year) {
      let yFee = 0;
      let yPq = 0;
      for (let i = 0; i < arr.length; i++) {
        if (u.ymYear(arr[i].ym) === year && u.num(arr[i].fee) > 0 && u.num(arr[i].pq) > 0) {
          yFee += u.num(arr[i].fee);
          yPq += u.num(arr[i].pq);
        }
      }
      yearAvg = u.calcUnitPrice(yFee, yPq);
    }
    let head = (year ? year + ' 年 · ' : '') + arr.length + ' 个月';
    if (yearAvg > 0) head += ' · 均价 ' + u.unitPrice(yearAvg);
    let rows = '';
    let prevYear = null;
    for (let i = 0; i < arr.length; i++) {
      const mm = arr[i];
      const y = u.ymYear(mm.ym);
      if (prevYear !== null && y !== prevYear) rows += `<div class="myear">${u.esc(y)}</div>`;
      prevYear = y;
      const w = maxFee > 0 ? u.num(mm.fee) / maxFee * 100 : 0;
      const mp = u.calcUnitPrice(mm.fee, mm.pq);
      rows += `<div class="mrow"><div class="mfill" style="width:${w.toFixed(1)}%"></div>` +
        `<span class="mym">${u.esc(u.ymLabel(mm.ym))}</span>` +
        `<span class="mpq">${u.hasNum(mm.pq) ? u.pqText(mm.pq) + ' kWh' : '—'}</span>` +
        `<span class="mprice">${mp > 0 ? u.esc(u.unitPrice(mp)) : '—'}</span>` +
        `<span class="mfee">${u.hasNum(mm.fee) ? u.money(mm.fee) : '—'}</span></div>`;
    }
    const tail = String(h.cons_no_tail === null || h.cons_no_tail === undefined ? '' : h.cons_no_tail);
    const label = (tail ? tail + ' ' : '') + '月度电费（' + arr.length + ' 条，可滚动）';
    return `<div class="sec"><div class="shead"><span class="st">月度电费</span><span class="sv">${u.esc(head)}</span></div>` +
      `<div class="monscroll" tabindex="0" role="region" data-key="mon-${idx}" data-fk="mon-${idx}" aria-label="${u.esc(label)}">${rows}</div></div>`;
  }

  function paymentsSection(h, idx) {
    const raw = Array.isArray(h.payments) ? h.payments : [];
    if (!raw.length) return '';
    let sumAmt = 0;
    let rows = '';
    for (let i = 0; i < raw.length; i++) {
      const p = raw[i] || {};
      const amt = u.num(p.amount);
      sumAmt += amt;
      const pDate = String(p.pay_date || '').slice(0, 10) || '—';
      const pMode = p.mode || p.type_name || '交费';
      const subParts = [];
      if (u.num(p.meter_amt) > 0 && (u.num(p.ded_amt) > 0 || u.num(p.rep_amt) > 0)) {
        subParts.push('入表 ' + u.money(p.meter_amt));
        if (u.num(p.ded_amt) > 0) subParts.push('扣减 ' + u.money(p.ded_amt));
        if (u.num(p.rep_amt) > 0) subParts.push('补加 ' + u.money(p.rep_amt));
      }
      if (u.num(p.penalty) > 0) {
        subParts.push('含违约金 ' + u.money(p.penalty));
      }
      const subHtml = subParts.length ? `<div class="psub">${u.esc(subParts.join(' · '))}</div>` : '';
      rows += `<div class="prow"><div class="prow-main">` +
        `<span class="pdate">${u.esc(pDate)}</span>` +
        `<span class="pmode" title="${u.esc(pMode)}">${u.esc(pMode)}</span>` +
        `<span class="pamt">+${u.esc(u.money(amt))}</span>` +
        `</div>${subHtml}</div>`;
    }
    const tail = String(h.cons_no_tail === null || h.cons_no_tail === undefined ? '' : h.cons_no_tail);
    const label = (tail ? tail + ' ' : '') + '交费记录（' + raw.length + ' 笔，可滚动）';
    const head = raw.length + ' 笔 · 合计 ' + u.money(sumAmt);
    return `<div class="sec"><div class="shead"><span class="st">交费记录</span><span class="sv">${u.esc(head)}</span></div>` +
      `<div class="payscroll" tabindex="0" role="region" data-key="pay-${idx}" data-fk="pay-${idx}" aria-label="${u.esc(label)}">${rows}</div></div>`;
  }

  function chartSections(h, m) {
    if (m.range !== 7) {
      const st = SGCC.history.status(h.id, m.range);
      if (st.kind !== 'ok') {
        const msg = st.kind === 'error'
          ? ('历史数据暂不可用' + (st.msg ? '：' + st.msg : ''))
          : '正在加载近 ' + m.range + ' 日数据…';
        const loadingAttr = st.kind === 'loading'
          ? ` data-hist-loading="${u.esc(h.id)}:${m.range}" aria-busy="true"`
          : '';
        return `<div class="sec">${chartHead('日用电', '', rangeTabs(h, m.range))}` +
          `<div class="nodata"${loadingAttr}>${u.esc(msg)}</div></div>`;
      }
    }
    if (!m.hasDays) {
      return `<div class="sec">${chartHead('分时与日用电', '', rangeTabs(h, m.range))}<div class="nodata">分时/日用电暂不可用</div></div>`;
    }
    return touSection(m) + chartSection(m, h);
  }

  function cardHTML(a, h, ctx) {
    const id = 'hh-' + ctx.idx;
    let chips = '';
    if (ctx.multi && a && a.name) {
      chips += `<span class="chip" title="${u.esc(a.name)}">${u.esc(a.name)}</span>`;
    }
    const prov = u.provOf(h.pro_no);
    if (prov) chips += `<span class="chip">${u.esc(prov)}</span>`;
    const typ = u.typeOf(h);
    chips += `<span class="chip">${typeIcon(typ)}${typ === 'heat' ? '采暖用电' : '峰谷用电'}</span>`;

    const name = h.name ? String(h.name) : '未命名户号';
    const histBtn = h.id
      ? `<button type="button" class="btn-ghost btn-hist" data-act="open-history" data-hh="${u.esc(h.id)}" data-fk="hist-${u.esc(h.id)}" aria-haspopup="dialog" aria-controls="historyDlg" title="历史趋势与导出">历史</button>`
      : '';
    const head = `<div class="chead"><div class="hleft"><h3 class="cname" id="${id}" title="${u.esc(name)}">${u.esc(name)}</h3>` +
      `<div class="chips">${chips}</div></div>` +
      `<div class="ctail"><span>户号 · ${u.esc(h.cons_no_tail || '—')}</span>${histBtn}</div></div>`;

    const range = rangeOf(h);
    const m = daysModel(h, ctx.today, range);
    let body = head + heroHTML(h) + powerCutAlertHTML(h);
    if (h.error) body += alertHTML(h.error, ctx.idx);
    body += metricsHTML(h);
    body += chartSections(h, m);
    body += monthsSection(h, ctx.idx);
    body += paymentsSection(h, ctx.idx);
    return `<article class="card hcard" aria-labelledby="${id}">${body}</article>`;
  }

  function emptyCardHTML(opts) {
    const ico = '<svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M13 2 4.5 13.5h6.5L10 22l9.5-11.5h-6.5L13 2z"/></svg>';
    let acts = '';
    if (opts.primary) {
      acts += `<button type="button" class="btn-primary" data-act="${opts.primary.act}" data-fk="empty-primary">${u.esc(opts.primary.label)}</button>`;
    }
    if (opts.secondary) {
      acts += `<button type="button" class="btn-ghost" data-act="${opts.secondary.act}" data-fk="empty-secondary">${u.esc(opts.secondary.label)}</button>`;
    }
    return `<div class="full emptycard">` +
      `<div class="empty-ico${opts.warn ? ' warn' : ''}">${ico}</div>` +
      `<div class="et">${u.esc(opts.title)}</div>` +
      `<div class="es">${u.esc(opts.sub)}</div>` +
      (acts ? `<div class="empty-acts">${acts}</div>` : '') +
      `</div>`;
  }

  function skeletonHTML() {
    const sk = '<div class="skcard"><div class="sk s1"></div><div class="sk s2"></div><div class="sk s3"></div><div class="sk s4"></div><div class="sk s5"></div></div>';
    return sk + sk;
  }

  function snap() {
    const o = { y: window.scrollY || window.pageYOffset || 0, mons: {}, ch: {}, fk: null };
    const mons = document.querySelectorAll('.monscroll, .payscroll');
    for (let i = 0; i < mons.length; i++) {
      const k = mons[i].getAttribute('data-key');
      if (k) o.mons[k] = mons[i].scrollTop;
    }
    const chs = document.querySelectorAll('.chscroll');
    for (let i = 0; i < chs.length; i++) {
      const k = chs[i].getAttribute('data-key');
      if (k) o.ch[k] = chs[i].scrollLeft;
    }
    const dlg = document.getElementById('acctDlg');
    const histDlg = document.getElementById('historyDlg');
    const ae = document.activeElement;
    if (!(dlg && dlg.open) && !(histDlg && histDlg.open) && ae && ae.getAttribute) {
      o.fk = ae.getAttribute('data-fk');
    }
    return o;
  }

  function resnap(o) {
    if (!o) return;
    const mons = document.querySelectorAll('.monscroll, .payscroll');
    for (let i = 0; i < mons.length; i++) {
      const k = mons[i].getAttribute('data-key');
      if (k && typeof o.mons[k] === 'number') mons[i].scrollTop = o.mons[k];
    }
    const chs = document.querySelectorAll('.chscroll');
    for (let i = 0; i < chs.length; i++) {
      const k = chs[i].getAttribute('data-key');
      if (k && typeof o.ch[k] === 'number') chs[i].scrollLeft = o.ch[k];
    }
    const dlg = document.getElementById('acctDlg');
    const histDlg = document.getElementById('historyDlg');
    if (!(dlg && dlg.open) && !(histDlg && histDlg.open) && o.fk) {
      const els = document.querySelectorAll('[data-fk]');
      for (let i = 0; i < els.length; i++) {
        if (els[i].getAttribute('data-fk') === o.fk) {
          try { els[i].focus({ preventScroll: true }); } catch (e) { }
          break;
        }
      }
    }
    window.scrollTo(0, o.y);
  }

  // Long-range charts open scrolled to the newest (right-most) day; resnap
  // afterwards restores any position the user had scrolled to before re-render.
  function scrollChartsToEnd() {
    const chs = document.querySelectorAll('.chscroll');
    for (let i = 0; i < chs.length; i++) chs[i].scrollLeft = chs[i].scrollWidth;
  }

  function triggerHistoryLoads() {
    const els = document.querySelectorAll('[data-hist-loading]');
    for (let i = 0; i < els.length; i++) {
      const parts = String(els[i].getAttribute('data-hist-loading') || '').split(':');
      if (parts.length === 2 && SGCC.history) SGCC.history.ensure(parts[0], parseInt(parts[1], 10));
    }
  }

  function focusByKey(root, fk) {
    if (!root || !fk) return false;
    const els = root.querySelectorAll('[data-fk]');
    for (let i = 0; i < els.length; i++) {
      if (els[i].getAttribute('data-fk') === fk) {
        try { els[i].focus({ preventScroll: true }); } catch (e) { els[i].focus(); }
        return true;
      }
    }
    return false;
  }

  function bannerHTML(lead, body, label, act, tone) {
    const cls = tone === 'danger' ? 'banner banner--danger' : 'banner banner--warn';
    const btn = label ? `<button type="button" class="btn-ghost" data-act="${act}">${u.esc(label)}</button>` : '';
    return `<div class="${cls}">` +
      `<span class="bmsg"><i class="bdot"></i><span class="btext">` +
      `<span class="blead">${lead}</span>` +
      (body ? `<span class="bbody">${body}</span>` : '') +
      `</span></span>${btn}</div>`;
  }

  function renderBanners(s) {
    const wrap = document.getElementById('banners');
    if (!wrap) return;
    let out = '';
    if (store.netFail) out += bannerHTML(u.esc('无法连接服务，正在重试…'), '', '重试', 'retry', 'warn');
    const accts = s && Array.isArray(s.accounts) ? s.accounts : [];
    const expired = [];
    const failed = [];
    for (let i = 0; i < accts.length; i++) {
      const a = accts[i];
      if (!a) continue;
      const st = u.acctStatus(a);
      if (st.kind === 'expired') expired.push(a.name);
      else if (st.kind === 'error') failed.push(a);
    }
    if (expired.length) {
      out += bannerHTML('账号「' + u.esc(expired.join('、')) + '」登录已过期', '重新登录后自动恢复', '重新登录', 'relogin', 'warn');
    }
    for (let j = 0; j < failed.length; j++) {
      out += bannerHTML('账号「' + u.esc(failed[j].name) + '」数据获取失败', u.esc(failed[j].error || ''), '重试', 'retry', 'danger');
    }
    for (let i = 0; i < accts.length; i++) {
      const a = accts[i];
      const hhs = a && Array.isArray(a.households) ? a.households : [];
      for (let j = 0; j < hhs.length; j++) {
        const h = hhs[j];
        const cuts = h && Array.isArray(h.power_cuts) ? h.power_cuts : [];
        for (let k = 0; k < cuts.length; k++) {
          const cut = cuts[k] || {};
          const type = cut.type ? String(cut.type) : '计划停电';
          const tone = type.indexOf('故障') !== -1 ? 'danger' : 'warn';
          const hName = h.name || ('户号 ' + (h.cons_no_tail || ''));
          const lead = '停电通知 · ' + hName + '（' + type + '）';
          const body = powerCutDetail(cut);
          out += bannerHTML(u.esc(lead), u.esc(body), '', '', tone);
        }
      }
    }
    wrap.innerHTML = out;
  }

  function ensureOkFallback(s) {
    const wrap = document.getElementById('banners');
    if (!wrap || !s || s.ok !== false) return;
    const summary = u.summarizeAccounts(s);
    if (!summary.hasActive) return;
    if (document.querySelectorAll('#banners .banner, #households .alert').length > 0) return;
    wrap.innerHTML += '<details class="notedet"><summary>部分数据未更新</summary>' +
      '<div class="notebody">本次没有取到部分账号或户号的数据，可稍后点击刷新重试。</div></details>';
  }

  function updateMeta(s) {
    const metaEl = document.getElementById('meta');
    const txtEl = document.getElementById('metaTxt');
    if (!metaEl || !txtEl) return;
    const ts = s && s.updated_at ? String(s.updated_at).slice(0, 16) : '—';
    const summary = u.summarizeAccounts(s);
    const hasIssue = summary.expired > 0 || summary.error > 0 || !!(s && s.error);
    const stale = !!(s && summary.ok > 0 && u.isStale(s));
    let txt = '更新于 ' + ts;
    if (s && s.ok === false && hasIssue) txt += ' · 部分数据获取失败';
    if (stale) txt += ' · 数据可能已过期';
    if (store.metaHint) txt += ' · ' + store.metaHint;
    txtEl.textContent = txt;
    const isOk = !store.netFail && !hasIssue && !stale && !store.metaHint;
    metaEl.setAttribute('data-ok', isOk ? 'true' : 'false');
  }

  function updateAcctBtn(s) {
    const btn = document.getElementById('acctBtn');
    const txt = document.getElementById('acctBtnTxt');
    if (!btn || !txt) return;
    const summary = u.summarizeAccounts(s);
    btn.setAttribute('data-tone', summary.tone);
    txt.textContent = summary.text;
    btn.setAttribute('aria-label', '账号状态：' + summary.text + '，点击管理账号');
  }

  function renderHouseholds(s) {
    const hEl = document.getElementById('households');
    if (!hEl) return;
    const accts = s && Array.isArray(s.accounts) ? s.accounts : [];
    const pairs = [];
    for (let i = 0; i < accts.length; i++) {
      const a = accts[i] || {};
      const hhs = Array.isArray(a.households) ? a.households : [];
      for (let j = 0; j < hhs.length; j++) {
        if (hhs[j]) pairs.push({ a: a, h: hhs[j] });
      }
    }
    const today = u.ymdOf(s && s.updated_at);
    const multi = accts.length > 1;
    hEl.hidden = false;
    hEl.removeAttribute('aria-busy');

    if (pairs.length > 0) {
      hEl.setAttribute('data-count', String(pairs.length));
      let html = '';
      for (let i = 0; i < pairs.length; i++) {
        html += cardHTML(pairs[i].a, pairs[i].h, { today: today, multi: multi, idx: i });
      }
      hEl.innerHTML = html;
      scrollChartsToEnd();
      triggerHistoryLoads();
      return;
    }

    hEl.setAttribute('data-count', '1');
    if (accts.length === 0) {
      hEl.innerHTML = emptyCardHTML({
        title: '还没有接入户号',
        sub: '用手机号登录网上国网，自动同步余额、分时用电与月度账单',
        primary: { label: '去登录', act: 'open-login' }
      });
      return;
    }

    const summary = u.summarizeAccounts(s);
    if (summary.ok === 0) {
      if (summary.expired > 0) {
        hEl.innerHTML = emptyCardHTML({
          warn: true,
          title: '登录状态已失效',
          sub: '重新登录后自动恢复户号与账单数据',
          primary: { label: '重新登录', act: 'open-login' },
          secondary: { label: '管理账号', act: 'open-manage' }
        });
      } else if (summary.error > 0) {
        hEl.innerHTML = emptyCardHTML({
          warn: true,
          title: '户号数据获取失败',
          sub: '当前账号拉取数据时出错，可稍后重试或管理账号',
          primary: { label: '刷新重试', act: 'retry' },
          secondary: { label: '管理账号', act: 'open-manage' }
        });
      } else {
        hEl.innerHTML = emptyCardHTML({
          title: '账号尚未登录',
          sub: '登录后自动读取户号余额、分时用电与月度账单',
          primary: { label: '去登录', act: 'open-login' },
          secondary: { label: '管理账号', act: 'open-manage' }
        });
      }
      return;
    }

    hEl.innerHTML = emptyCardHTML({
      title: '暂未获取到户号',
      sub: '当前账号下暂无可用户号，可稍后刷新重试',
      primary: { label: '刷新重试', act: 'retry' },
      secondary: { label: '管理账号', act: 'open-manage' }
    });
  }

  function pruneAcctUI(s) {
    const accts = s && Array.isArray(s.accounts) ? s.accounts : [];
    for (const nm in store.acctUi) {
      if (!Object.prototype.hasOwnProperty.call(store.acctUi, nm)) continue;
      let found = false;
      for (let i = 0; i < accts.length; i++) {
        if (accts[i] && accts[i].name === nm) { found = true; break; }
      }
      if (!found) delete store.acctUi[nm];
    }
  }

  function renderAll(s) {
    pruneAcctUI(s);
    renderHouseholds(s);
    renderBanners(s);
    ensureOkFallback(s);
    updateMeta(s);
    updateAcctBtn(s);
  }

  SGCC.render = {
    skeletonHTML: skeletonHTML,
    snap: snap,
    resnap: resnap,
    focusByKey: focusByKey,
    renderBanners: renderBanners,
    updateMeta: updateMeta,
    updateAcctBtn: updateAcctBtn,
    renderAll: renderAll
  };
})();
