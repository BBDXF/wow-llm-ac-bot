/* ============================================================
   wow-llm-ac-bot · 控制台
   Vanilla JS，无依赖。所有用户/bot 文本一律 textContent 插入，
   绝不 innerHTML（玩家可以输入任何东西）。

   数据流：
     /api/status  ─ 每 2s 轮询 → 顶栏 chips + 告警横幅
     /api/events  ─ since 游标增量轮询 → 事件缓冲(≤2000) → 对话/决策视图
     /api/logs    ─ since 游标增量轮询 → 日志缓冲(≤3000) → 日志视图
     /api/bots    ─ 每 10s（或切到该页时过期）轮询
   标签页隐藏时暂停轮询，恢复可见立即补一轮。
   ============================================================ */

(() => {
  'use strict';

  // ---------- 常量 ----------

  const MAX_EVENTS = 2000;
  const MAX_LOGS = 3000;
  const POLL_MS = 2000;
  const BOTS_TTL_MS = 10000;

  const KIND_GROUP = {
    chat_in: 'human', party_in: 'human', ambient_in: 'human',
    bot_say: 'reply',
    no_action: 'silent',
    error: 'error',
    session_reset: 'system', trade_decision: 'system',
    cooldown_skip: 'system', filtered: 'system',
    delivery: 'reply',
  };

  const CHANNEL_LABEL = { whisper: '悄悄话', party: '队伍', say: '普通说话', ambient: '环境' };

  const CLASS_NAMES = {
    1: '战士', 2: '圣骑士', 3: '猎人', 4: '潜行者', 5: '牧师',
    6: '死亡骑士', 7: '萨满祭司', 8: '法师', 9: '术士', 11: '德鲁伊',
  };
  const RACE_NAMES = {
    1: '人类', 2: '兽人', 3: '矮人', 4: '暗夜精灵', 5: '亡灵',
    6: '牛头人', 7: '侏儒', 8: '兽人/巨魔', 9: '地精', 10: '血精灵',
    22: '狼人',
  };

  // ---------- 小工具 ----------

  const $ = (sel, root = document) => root.querySelector(sel);

  function el(tag, cls, text) {
    const n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }

  function fmtTime(iso) {
    const d = new Date(iso);
    if (isNaN(d.getTime())) return '';
    return d.toLocaleTimeString('zh-CN', { hour12: false });
  }

  function fmtUptime(sec) {
    sec = Math.max(0, Math.floor(sec || 0));
    const d = Math.floor(sec / 86400);
    const h = String(Math.floor((sec % 86400) / 3600)).padStart(2, '0');
    const m = String(Math.floor((sec % 3600) / 60)).padStart(2, '0');
    const s = String(sec % 60).padStart(2, '0');
    return (d > 0 ? d + ' 天 ' : '') + h + ':' + m + ':' + s;
  }

  function fmtTokens(n) {
    n = Number(n) || 0;
    if (!n) return '未设置';
    return n >= 1000 ? Math.round(n / 1000) + 'k' : String(n);
  }

  function fmtLatency(ms) {
    ms = Number(ms) || 0;
    if (!ms) return '';
    return ms < 1000 ? ms + ' ms' : (ms / 1000).toFixed(1) + ' s';
  }

  function debounce(fn, ms) {
    let t = 0;
    return (...args) => {
      clearTimeout(t);
      t = setTimeout(() => fn(...args), ms);
    };
  }

  function atBottom(node) {
    return node.scrollHeight - node.scrollTop - node.clientHeight < 48;
  }

  // 复制到剪贴板：clipboard API 需要 secure context，LAN 上多半是 http，
  // 所以带 execCommand 兜底。
  async function copyText(text) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch (_) { /* fall through */ }
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.cssText = 'position:fixed;top:0;left:0;opacity:0';
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try { ok = document.execCommand('copy'); } catch (_) { /* ignore */ }
    ta.remove();
    return ok;
  }

  function copyButton(getText) {
    const b = el('button', 'btn btn-copy', '复制');
    b.type = 'button';
    b.addEventListener('click', async () => {
      const ok = await copyText(getText());
      b.textContent = ok ? '已复制 ✓' : '复制失败';
      setTimeout(() => { b.textContent = '复制'; }, 1500);
    });
    return b;
  }

  // ---------- 全局状态 ----------

  const state = {
    view: 'conversations',
    pollError: false,
    lastStatus: null,
    // 对话过滤
    conv: { q: '', bot: '', channel: '', groups: { human: true, reply: true, silent: true, error: true, system: true } },
    decQ: '',
    logFilter: '',
    logPaused: false,
  };

  const events = [];            // 事件缓冲（含 _decision 关联）
  let lastEventId = 0;
  const pendingDecision = new Map(); // botGuid -> 最近一条 decision
  const seenBots = new Map();   // guid -> botName
  let convFilterSig = '';       // bot 下拉刷新用的签名

  const logs = [];              // 日志缓冲
  let lastLogId = 0;

  let botState = { list: null, error: null, at: 0 };

  // ---------- 顶栏状态 ----------

  function chip(cls) {
    const c = el('span', 'chip' + (cls ? ' ' + cls : ''));
    return c;
  }

  function renderStatusBar() {
    const bar = $('#statusbar');
    bar.textContent = '';
    const st = state.lastStatus;

    if (state.pollError) {
      const c = chip('chip-bad');
      c.append(el('span', 'dot'), el('span', null, '数据拉取失败'));
      bar.append(c);
    }
    if (!st) {
      const loading = chip();
      loading.textContent = '加载中…';
      bar.append(loading);
      return;
    }

    const llm = st.llm || {};
    const feats = st.features || {};

    // AC 连接
    const ac = st.acConnected === true;
    const acChip = chip(ac ? 'chip-ok' : 'chip-bad');
    acChip.append(el('span', 'dot'), el('span', null, ac ? 'AC 已连接' : 'AC 未连接'));
    bar.append(acChip);

    // API key
    if (llm.hasApiKey === false) {
      const k = chip('chip-bad');
      k.append(el('span', 'dot'), el('span', null, 'API key 未设置'));
      bar.append(k);
    } else if (llm.hasApiKey === true) {
      const k = chip('chip-ok');
      k.append(el('span', 'dot'), el('span', null, 'API key'));
      bar.append(k);
    }

    // 模型
    if (llm.model || llm.baseUrl) {
      const m = chip(' chip-mono');
      m.append(el('b', null, llm.model || '?'));
      m.title = llm.baseUrl || '';
      bar.append(m);
    }

    // 队列
    const q = chip();
    q.append(el('span', null, 'in-flight '), el('b', null, String(llm.inFlight ?? 0)),
      el('span', null, ' · 排队 '), el('b', null, String(llm.queued ?? 0)));
    bar.append(q);

    // 上下文窗口
    if (llm.contextTokens) {
      const ctx = chip();
      ctx.append(el('span', null, '上下文 '), el('b', null, fmtTokens(llm.contextTokens)));
      bar.append(ctx);
    }

    // 运行时间
    if (st.uptimeSeconds !== undefined) {
      const up = chip();
      up.append(el('span', null, '运行 '), el('b', null, fmtUptime(st.uptimeSeconds)));
      bar.append(up);
    }

    // 可选功能
    const featDefs = [
      ['soap', 'SOAP'],
      ['webSearch', 'Web 搜索'],
      ['database', '数据库'],
    ];
    for (const [key, label] of featDefs) {
      const on = feats[key] === true;
      const f = chip('chip-feat' + (on ? ' is-on' : ''));
      f.append(el('span', 'dot'), el('span', null, label));
      f.title = on ? label + '：已开启' : label + '：未配置';
      bar.append(f);
    }
  }

  function renderAlerts() {
    const box = $('#alerts');
    box.textContent = '';
    const st = state.lastStatus;
    const list = [];

    if (st && st.acConnected === false) {
      list.push({
        cls: 'alert-red', icon: '⚠', title: 'AC 未连接',
        body: 'bridge 上没有活跃连接：bot 收不到游戏事件，也不会回复。检查 gateway 是否在运行、bridge 端口是否可达、mod-llm-bridge 是否连上（见 Gateway 日志页）。',
      });
    }
    if (st && st.llm && st.llm.hasApiKey === false) {
      list.push({
        cls: 'alert-red', icon: '⚠', title: '未配置 LLM API key',
        body: '这是「bot 不回话」最常见的原因：所有模型调用都会失败。在 config.yaml 里设置 llm.api_key（或对应环境变量）后重启 gateway。',
      });
    }
    if (st && st.llm && !st.llm.contextTokens) {
      list.push({
        cls: 'alert-amber', icon: '◈', title: '未检测到上下文窗口',
        body: '上下文守卫处于关闭状态，长对话可能被上游截断。可在 llm.context_tokens 手动设置。',
      });
    }

    box.hidden = list.length === 0;
    for (const a of list) {
      const node = el('div', 'alert ' + a.cls);
      node.append(el('span', 'alert-icon', a.icon));
      const body = el('div');
      body.append(el('div', 'alert-title', a.title), el('div', 'alert-body', a.body));
      node.append(body);
      box.append(node);
    }
  }

  async function pollStatus() {
    const res = await fetch('/api/status');
    if (!res.ok) throw new Error('status: HTTP ' + res.status);
    state.lastStatus = await res.json();
    renderStatusBar();
    renderAlerts();
  }

  // ---------- 事件：缓冲 + 关联 ----------

  function ingestEvents(list) {
    for (const e of list) {
      if (!e || typeof e.id !== 'number') continue;
      // 决策关联：同一 botGuid 上，紧随其后的 bot_say / no_action / error
      // 挂上最近一条 decision。
      if (e.kind === 'decision') {
        pendingDecision.set(String(e.botGuid), e);
      } else if (e.kind === 'bot_say' || e.kind === 'no_action' || e.kind === 'error') {
        const d = pendingDecision.get(String(e.botGuid));
        if (d) e._decision = d;
      }
      if (e.botGuid) {
        seenBots.set(String(e.botGuid), e.botName || seenBots.get(String(e.botGuid)) || '');
      }
      events.push(e);
    }
    if (list.length) lastEventId = list[list.length - 1].id;

    // 缓冲封顶：丢最旧的；DOM 里对应行也尽量摘掉（仅在无过滤时行数可信）。
    if (events.length > MAX_EVENTS) {
      const dropped = events.splice(0, events.length - MAX_EVENTS);
      const minId = events.length ? events[0].id : 0;
      const convList = $('#convList');
      for (const row of Array.from(convList.children)) {
        const id = Number(row.dataset.id);
        if (id && id < minId) row.remove();
      }
    }
  }

  async function pollEvents() {
    const res = await fetch('/api/events?since=' + lastEventId + '&limit=500');
    if (!res.ok) throw new Error('events: HTTP ' + res.status);
    const list = await res.json();
    if (!Array.isArray(list) || list.length === 0) {
      updateConvEmpty();
      return;
    }
    ingestEvents(list);
    renderNewEvents(list);
    refreshBotFilter();
    updateConvEmpty();
  }

  // ---------- 对话视图 ----------

  function convFiltersActive() {
    const c = state.conv;
    return c.q !== '' || c.bot !== '' || c.channel !== '' ||
      Object.values(c.groups).some((v) => !v);
  }

  function kindVisible(e) {
    const g = KIND_GROUP[e.kind];
    if (g === undefined) return true;
    return state.conv.groups[g] === true;
  }

  function convMatches(e) {
    const c = state.conv;
    if (c.bot && String(e.botGuid) !== c.bot) return false;
    if (c.channel && (e.channel || '') !== c.channel) return false;
    if (c.q) {
      const d = e._decision;
      const hay = [
        e.text, e.error, e.from, e.botName, e.tool,
        d && d.systemPrompt, d && d.userMessage,
      ].join('\n').toLowerCase();
      if (!hay.includes(c.q)) return false;
    }
    return true;
  }

  function buildRow(e) {
    const row = el('div', 'ev');
    row.dataset.id = e.id;

    if (e.kind === 'session_reset') {
      row.classList.add('ev-divider');
      row.append(el('span', 'divider-pill', '⟲ 会话已重置' + (e.botName ? ' · ' + e.botName : '')));
      return row;
    }

    const meta = el('div', 'ev-meta');
    meta.append(el('span', 'ev-time', fmtTime(e.time)));
    const isBotSide = e.kind === 'bot_say' || e.kind === 'no_action' ||
      e.kind === 'error' || e.kind === 'trade_decision';
    const name = isBotSide
      ? (e.botName || 'bot ' + e.botGuid)
      : (e.from || '未知');
    meta.append(el('span', 'ev-name', name));
    if (e.channel && CHANNEL_LABEL[e.channel]) {
      meta.append(el('span', 'badge badge-' + e.channel, CHANNEL_LABEL[e.channel]));
    }
    if (e.kind === 'trade_decision') {
      meta.append(el('span', 'badge badge-trade', '交易'));
    }
    meta.append(el('span', 'ev-kind', e.kind));

    if (e.kind === 'chat_in' || e.kind === 'party_in' || e.kind === 'ambient_in') {
      // 玩家消息：左对齐，头像 + 气泡
      row.classList.add('ev-human');
      const side = el('div', 'ev-side');
      const col = el('div', 'ev-col');
      side.append(avatar(name));
      col.append(meta, bubble(e.text || '(空消息)'));
      side.append(col);
      row.append(side);
      return row;
    }

    if (e.kind === 'bot_say') {
      row.classList.add('ev-reply');
      const col = el('div', 'ev-col');
      col.append(meta, bubble(e.text || '(空回复)'));
      row.append(col);
      addTrace(row, e);
      return row;
    }

    if (e.kind === 'no_action') {
      row.classList.add('ev-silent');
      const s = el('div', 'silence');
      s.append(el('span', 'silence-dot'),
        el('span', null, '沉默'),
        el('span', 'ev-time', fmtTime(e.time)),
        el('span', 'ev-name', e.botName || 'bot ' + e.botGuid));
      row.append(s);
      addTrace(row, e);
      return row;
    }

    if (e.kind === 'error') {
      row.classList.add('ev-error');
      row.append(meta);
      const box = el('div', 'errbox');
      box.append(el('div', 'errbox-label', '错误'), el('div', null, e.error || e.text || '未知错误'));
      row.append(box);
      addTrace(row, e);
      return row;
    }

    if (e.kind === 'delivery') {
      // AC 对 bot.say 的投递回执：失败时红色，便于定位"gateway 说了但游戏里没看到"
      const ok = !e.error;
      row.classList.add(ok ? 'ev-silent' : 'ev-error');
      if (ok) {
        const s = el('div', 'silence');
        s.append(el('span', 'silence-dot'), el('span', null, '已投递到游戏'),
          el('span', 'ev-time', fmtTime(e.time)), el('span', 'ev-name', e.text || ''));
        row.append(s);
      } else {
        row.append(meta);
        const box = el('div', 'errbox');
        box.append(el('div', 'errbox-label', '游戏内投递失败'), el('div', null, e.error));
        row.append(box);
      }
      return row;
    }

    if (e.kind === 'cooldown_skip' || e.kind === 'filtered') {
      row.classList.add('ev-divider');
      const label = e.kind === 'filtered' ? '已过滤' : '冷却跳过';
      row.append(el('span', 'divider-pill', label + ' · ' + (e.botName || 'bot ' + e.botGuid) + (e.text ? ' · ' + e.text : '')));
      return row;
    }

    // trade_decision 及其它
    row.classList.add('ev-reply');
    const col = el('div', 'ev-col');
    col.append(meta, bubble(e.text || e.tool || '(无内容)'));
    row.append(col);
    return row;
  }

  function avatar(name) {
    const a = el('div', 'avatar');
    a.setAttribute('aria-hidden', 'true');
    a.textContent = (name || '?').trim().charAt(0).toUpperCase() || '?';
    return a;
  }

  function bubble(text) {
    return el('div', 'bubble', text);
  }

  // 给 bot_say / no_action / error 行挂「决策详情」展开区
  function addTrace(row, e) {
    const d = e._decision;
    if (!d) return;
    const trace = buildTrace(d);
    trace.hidden = true;
    const btn = el('button', 'trace-toggle', '决策详情');
    btn.type = 'button';
    btn.setAttribute('aria-expanded', 'false');
    btn.addEventListener('click', () => {
      trace.hidden = !trace.hidden;
      btn.setAttribute('aria-expanded', String(!trace.hidden));
      btn.textContent = trace.hidden ? '决策详情' : '收起决策详情';
    });
    row.append(btn, trace);
  }

  function buildTrace(d) {
    const t = el('div', 'trace');
    const meta = el('div', 'trace-meta');
    meta.append(el('span', 'trace-tool', d.tool || 'reply'));
    const lat = fmtLatency(d.latencyMs);
    if (lat) meta.append(el('span', null, '耗时 ' + lat));
    meta.append(el('span', 'trace-id', '#' + d.id));
    t.append(meta);

    const sp = traceBlock('System Prompt', d.systemPrompt);
    if (sp) t.append(sp);
    const um = traceBlock('User Message', d.userMessage);
    if (um) t.append(um);
    return t;
  }

  function traceBlock(title, text) {
    if (!text) return null;
    const b = el('div', 'trace-block');
    const head = el('div', 'trace-block-head');
    head.append(el('span', null, title), copyButton(() => text));
    b.append(head, el('pre', null, text));
    return b;
  }

  function renderNewEvents(list) {
    if (state.view === 'conversations') {
      const scrollEl = $('#convScroll');
      const stick = atBottom(scrollEl);
      const frag = document.createDocumentFragment();
      let added = 0;
      for (const e of list) {
        if (e.kind === 'decision') continue; // decision 只作为 trace 出现
        if (!kindVisible(e) || !convMatches(e)) continue;
        frag.append(buildRow(e));
        added++;
      }
      if (added) {
        $('#convList').append(frag);
        if (stick) scrollEl.scrollTop = scrollEl.scrollHeight;
      }
    }
    if (state.view === 'decisions') {
      for (const e of list) {
        if (e.kind === 'decision' && decMatches(e)) {
          $('#decList').append(buildDecisionCard(e));
        }
      }
      updateDecCount();
      updateDecEmpty();
    }
  }

  function renderConversations() {
    const listEl = $('#convList');
    listEl.textContent = '';
    const frag = document.createDocumentFragment();
    for (const e of events) {
      if (e.kind === 'decision') continue;
      if (!kindVisible(e) || !convMatches(e)) continue;
      frag.append(buildRow(e));
    }
    listEl.append(frag);
    updateConvEmpty();
    const scrollEl = $('#convScroll');
    scrollEl.scrollTop = scrollEl.scrollHeight;
  }

  function updateConvEmpty() {
    const empty = $('#convEmpty');
    const listEl = $('#convList');
    if (events.length === 0) {
      empty.hidden = false;
      empty.querySelector('.empty-title').textContent = '还没有事件';
      empty.querySelectorAll('p')[1].textContent =
        '确认 AC 已连接，并在游戏里给 bot 发悄悄话，或在队伍里说话。';
    } else if (listEl.children.length === 0) {
      empty.hidden = false;
      empty.querySelector('.empty-title').textContent = '没有符合条件的事件';
      empty.querySelectorAll('p')[1].textContent =
        convFiltersActive() ? '试试放宽搜索词、bot 或类型过滤。' : '';
    } else {
      empty.hidden = true;
    }
  }

  function refreshBotFilter() {
    const sel = $('#convBot');
    const sig = Array.from(seenBots.keys()).sort().join(',') + '|' +
      Array.from(seenBots.entries()).map(([g, n]) => g + ':' + n).join(',');
    if (sig === convFilterSig) return;
    convFilterSig = sig;

    const current = sel.value;
    sel.textContent = '';
    sel.append(el('option', null, '全部 bot'));
    const guids = Array.from(seenBots.keys()).sort((a, b) => Number(a) - Number(b));
    for (const g of guids) {
      const name = seenBots.get(g);
      sel.append(el('option', null, name ? name + ' (' + g + ')' : 'bot ' + g));
      sel.lastChild.value = g;
    }
    if (current && guids.includes(current)) sel.value = current;
  }

  // 对话视图控件事件
  function bindConvControls() {
    $('#convSearch').addEventListener('input', debounce(() => {
      state.conv.q = $('#convSearch').value.trim().toLowerCase();
      renderConversations();
    }, 150));

    $('#convBot').addEventListener('change', () => {
      state.conv.bot = $('#convBot').value;
      renderConversations();
    });

    $('#convChannel').addEventListener('change', () => {
      state.conv.channel = $('#convChannel').value;
      renderConversations();
    });

    for (const btn of $('#kindToggles').querySelectorAll('.ktoggle')) {
      btn.addEventListener('click', () => {
        const g = btn.dataset.group;
        state.conv.groups[g] = !state.conv.groups[g];
        btn.classList.toggle('is-on', state.conv.groups[g]);
        renderConversations();
      });
    }
  }

  // ---------- 决策记录视图 ----------

  function decMatches(e) {
    if (!state.decQ) return true;
    const hay = [e.tool, e.botName, e.botGuid, e.error, e.systemPrompt, e.userMessage]
      .join('\n').toLowerCase();
    return hay.includes(state.decQ);
  }

  function buildDecisionCard(e) {
    const card = el('div', 'dec');
    card.dataset.id = e.id;

    const head = el('button', 'dec-head');
    head.type = 'button';
    head.append(
      el('span', 'dec-time', fmtTime(e.time)),
      el('span', 'dec-name', e.botName || 'bot ' + e.botGuid),
      el('span', 'trace-tool', e.tool || 'reply'),
    );
    if (e.latencyMs) head.append(el('span', null, fmtLatency(e.latencyMs)));
    if (e.error) head.append(el('span', 'badge', '失败'));
    const preview = e.userMessage || e.text || '';
    if (preview) head.append(el('span', 'dec-preview', preview.replace(/\s+/g, ' ').slice(0, 120)));
    head.append(el('span', 'dec-arrow', '▾'));

    const body = el('div', 'dec-body');
    body.hidden = true;
    if (e.error) body.append(el('div', 'dec-error', e.error));
    const sp = traceBlock('System Prompt', e.systemPrompt);
    if (sp) body.append(sp);
    const um = traceBlock('User Message', e.userMessage);
    if (um) body.append(um);
    if (!sp && !um && !e.error) {
      body.append(el('div', 'dec-error', '（这条 decision 没有携带 prompt 内容）'));
    }

    head.addEventListener('click', () => {
      body.hidden = !body.hidden;
      head.querySelector('.dec-arrow').textContent = body.hidden ? '▾' : '▴';
    });

    card.append(head, body);
    return card;
  }

  function renderDecisions() {
    const listEl = $('#decList');
    listEl.textContent = '';
    const frag = document.createDocumentFragment();
    for (const e of events) {
      if (e.kind === 'decision' && decMatches(e)) frag.append(buildDecisionCard(e));
    }
    listEl.append(frag);
    updateDecCount();
    updateDecEmpty();
  }

  function updateDecCount() {
    const n = events.filter((e) => e.kind === 'decision' && decMatches(e)).length;
    $('#decCount').textContent = n ? n + ' 条决策' : '';
  }

  function updateDecEmpty() {
    const n = events.filter((e) => e.kind === 'decision').length;
    $('#decEmpty').hidden = !(n === 0 || $('#decList').children.length === 0);
  }

  // ---------- Gateway 日志视图 ----------

  function logMatches(text) {
    return !state.logFilter || text.toLowerCase().includes(state.logFilter);
  }

  function buildLogLine(l) {
    const row = el('div', 'logline');
    const text = l.text || '';
    if (/error|failed/i.test(text)) row.classList.add('lvl-error');
    else if (/warn/i.test(text)) row.classList.add('lvl-warn');
    row.append(el('span', 'logtime', fmtTime(l.time)), el('span', 'logtext', text));
    return row;
  }

  async function pollLogs() {
    const res = await fetch('/api/logs?since=' + lastLogId + '&limit=500');
    if (!res.ok) throw new Error('logs: HTTP ' + res.status);
    const list = await res.json();
    if (!Array.isArray(list) || list.length === 0) {
      updateLogEmpty();
      return;
    }
    for (const l of list) {
      if (l && typeof l.id === 'number') {
        logs.push(l);
        if (l.id > lastLogId) lastLogId = l.id;
      }
    }
    if (logs.length > MAX_LOGS) logs.splice(0, logs.length - MAX_LOGS);

    if (state.view === 'logs') {
      const scrollEl = $('#logScroll');
      const stick = !state.logPaused && atBottom(scrollEl);
      const frag = document.createDocumentFragment();
      let added = 0;
      for (const l of list) {
        if (logMatches(l.text || '')) {
          frag.append(buildLogLine(l));
          added++;
        }
      }
      if (added) {
        $('#logList').append(frag);
        if (stick) scrollEl.scrollTop = scrollEl.scrollHeight;
      }
      updateLogCount();
      updateLogEmpty();
    }
  }

  function renderLogs() {
    const listEl = $('#logList');
    listEl.textContent = '';
    const frag = document.createDocumentFragment();
    for (const l of logs) {
      if (logMatches(l.text || '')) frag.append(buildLogLine(l));
    }
    listEl.append(frag);
    updateLogCount();
    updateLogEmpty();
    const scrollEl = $('#logScroll');
    scrollEl.scrollTop = scrollEl.scrollHeight;
  }

  function updateLogCount() {
    $('#logCount').textContent = logs.length
      ? logs.length + ' 行' + (state.logPaused ? ' · 已暂停' : '')
      : '';
  }

  function updateLogEmpty() {
    $('#logEmpty').hidden = $('#logList').children.length > 0;
  }

  function bindLogControls() {
    $('#logSearch').addEventListener('input', debounce(() => {
      state.logFilter = $('#logSearch').value.trim().toLowerCase();
      renderLogs();
    }, 150));

    $('#logPause').addEventListener('click', () => {
      state.logPaused = !state.logPaused;
      $('#logPause').textContent = state.logPaused ? '继续滚动' : '暂停滚动';
      const scrollEl = $('#logScroll');
      if (!state.logPaused) scrollEl.scrollTop = scrollEl.scrollHeight;
      updateLogCount();
    });

    $('#logClear').addEventListener('click', () => {
      $('#logList').textContent = '';
      logs.length = 0; // 只清客户端视图；lastLogId 保留，新日志照常进来
      updateLogCount();
      updateLogEmpty();
    });

    // 用户手动往上滚 → 自动暂停
    $('#logScroll').addEventListener('scroll', () => {
      if (!state.logPaused && !atBottom($('#logScroll'))) {
        state.logPaused = true;
        $('#logPause').textContent = '继续滚动';
        updateLogCount();
      }
    });
  }

  // ---------- 在线 Bot ----------

  async function pollBots() {
    try {
      const res = await fetch('/api/bots');
      if (!res.ok) {
        let msg = 'HTTP ' + res.status;
        try {
          const t = (await res.text()).trim();
          if (t) msg = t;
        } catch (_) { /* ignore */ }
        throw new Error(msg);
      }
      const list = await res.json();
      botState = { list: Array.isArray(list) ? list : [], error: null, at: Date.now() };
    } catch (err) {
      botState = { list: botState.list, error: err.message || String(err), at: Date.now() };
    }
    renderBots();
  }

  function renderBots() {
    const grid = $('#botsGrid');
    const empty = $('#botsEmpty');
    const badge = $('#botsBadge');
    grid.textContent = '';

    const list = botState.list;
    if (botState.error) {
      empty.hidden = false;
      empty.textContent = '';
      empty.append(
        el('p', 'empty-title', '拿不到 Bot 列表'),
        el('p', null, botState.error),
        el('p', 'hint', 'AC 未连接（或 bridge 无响应）时接口会返回 502。确认顶栏「AC 已连接」为绿色后点「刷新」重试。'),
      );
      $('#botsCount').textContent = '';
      badge.hidden = true;
      return;
    }

    if (list === null) {
      // 还没加载过
      empty.hidden = false;
      empty.textContent = '';
      empty.append(el('p', 'empty-title', '加载中…'), el('p', null, '正在向 bridge 查询在线 bot…'));
      $('#botsCount').textContent = '';
      badge.hidden = true;
      return;
    }

    if (list.length === 0) {
      empty.hidden = false;
      empty.textContent = '';
      empty.append(
        el('p', 'empty-title', '没有在线的 bot'),
        el('p', null, '确认 AC 已连接、mod-llm-bridge 已上线，并且 bot 角色已经登录。'),
      );
      $('#botsCount').textContent = '';
      badge.hidden = true;
      return;
    }

    empty.hidden = true;
    $('#botsCount').textContent = '共 ' + list.length + ' 个';
    badge.hidden = false;
    badge.textContent = String(list.length);

    for (const b of list) {
      const card = el('div', 'botcard');
      const top = el('div', 'botcard-top');
      top.append(el('span', 'botcard-name', b.name || 'bot ' + (b.botGuid ?? '?')));
      if (b.level) top.append(el('span', 'botcard-level', 'Lv.' + b.level));
      card.append(top);

      const sub = el('div', 'botcard-sub');
      const bits = [];
      if (b.race !== undefined) bits.push(RACE_NAMES[b.race] || '种族 ' + b.race);
      if (b.class !== undefined) bits.push(CLASS_NAMES[b.class] || '职业 ' + b.class);
      if (b.gender !== undefined) bits.push(Number(b.gender) === 0 ? '男' : '女');
      sub.textContent = bits.join(' · ') || '—';
      card.append(sub);

      card.append(el('div', 'botcard-guid', 'guid ' + (b.botGuid ?? '?')));

      const roles = el('div', 'botcard-roles');
      if (b.isTank) roles.append(el('span', 'role role-tank', '坦克'));
      if (b.isHealer) roles.append(el('span', 'role role-healer', '治疗'));
      if (b.isDps) roles.append(el('span', 'role role-dps', '输出'));
      if (roles.children.length) card.append(roles);

      grid.append(card);
    }
  }

  // ---------- 设置 ----------

  function showCfgAlert(cls, title, body) {
    const box = $('#cfgAlert');
    box.textContent = '';
    box.className = 'alert ' + cls;
    box.append(el('span', 'alert-icon', cls === 'alert-green' ? '✓' : '⚠'));
    const wrap = el('div');
    wrap.append(el('div', 'alert-title', title), el('div', 'alert-body', body));
    box.append(wrap);
    box.hidden = false;
  }

  async function loadConfig() {
    try {
      const res = await fetch('/api/config');
      if (!res.ok) throw new Error('HTTP ' + res.status);
      fillConfigForm(await res.json());
    } catch (_) { /* 顶栏/日志页能看出问题，这里不重复报错 */ }
  }

  function fillConfigForm(cfg) {
    $('#cfgCooldown').value = cfg.replyMinCooldownSeconds ?? 0;
    $('#cfgAmbient').value = cfg.ambientReplyProbability ?? 0;
    $('#cfgModel').value = cfg.llmModel || '';
    $('#cfgPrompt').value = cfg.promptExtra || '';
  }

  function bindConfigForm() {
    $('#cfgForm').addEventListener('submit', async (ev) => {
      ev.preventDefault();
      const btn = $('#cfgSave');
      btn.disabled = true;
      btn.textContent = '保存中…';
      const body = {
        replyMinCooldownSeconds: Number($('#cfgCooldown').value),
        ambientReplyProbability: Number($('#cfgAmbient').value),
        llmModel: $('#cfgModel').value,
        promptExtra: $('#cfgPrompt').value,
      };
      try {
        const res = await fetch('/api/config', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        });
        if (res.ok) {
          fillConfigForm(await res.json());
          showCfgAlert('alert-green', '已保存',
            '已写入 config.yaml，需要重启 gateway 才会生效（docker compose restart / systemctl restart wow-llm-gateway）。');
        } else {
          const msg = (await res.text()).trim() || 'HTTP ' + res.status;
          showCfgAlert('alert-red', '保存失败', msg);
        }
      } catch (err) {
        showCfgAlert('alert-red', '保存失败', err.message || String(err));
      } finally {
        btn.disabled = false;
        btn.textContent = '保存';
      }
    });
  }

  // ---------- 视图切换 ----------

  function showView(name) {
    state.view = name;
    for (const tab of $('#tabs').querySelectorAll('.tab')) {
      tab.classList.toggle('is-active', tab.dataset.view === name);
    }
    for (const sec of document.querySelectorAll('.view')) {
      sec.classList.toggle('is-active', sec.id === 'view-' + name);
    }
    if (name === 'conversations') renderConversations();
    if (name === 'decisions') renderDecisions();
    if (name === 'logs') renderLogs();
    if (name === 'bots' && (!botState.list || Date.now() - botState.at > BOTS_TTL_MS)) {
      pollBots();
    }
  }

  // ---------- 轮询 ----------

  let ticking = false;

  async function tick() {
    if (ticking || document.hidden) return; // 标签页不可见时暂停轮询
    ticking = true;
    const results = await Promise.allSettled([
      pollEvents(),
      pollLogs(),
      pollStatus(),
    ]);
    state.pollError = results.some((r) => r.status === 'rejected');
    renderStatusBar();
    ticking = false;
  }

  // ---------- 启动 ----------

  function init() {
    for (const tab of $('#tabs').querySelectorAll('.tab')) {
      tab.addEventListener('click', () => showView(tab.dataset.view));
    }
    bindConvControls();
    bindLogControls();
    bindConfigForm();

    $('#botsRefresh').addEventListener('click', () => pollBots());

    $('#decSearch').addEventListener('input', debounce(() => {
      state.decQ = $('#decSearch').value.trim().toLowerCase();
      renderDecisions();
    }, 150));

    // 标签页隐藏时暂停轮询，回来立即补一轮
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden) tick();
    });

    showView('conversations');
    loadConfig();
    pollBots();
    tick();
    setInterval(tick, POLL_MS);
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
})();