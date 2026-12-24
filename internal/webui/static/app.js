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
    bot_say: 'reply', bot_act: 'reply',
    no_action: 'silent',
    error: 'error',
    session_reset: 'system', trade_decision: 'system',
    cooldown_skip: 'system', filtered: 'system',
    delivery: 'reply',
    decision: 'process', web_fetch: 'process',
  };

  const CHANNEL_LABEL = { whisper: '悄悄话', party: '队伍', say: '普通说话', ambient: '环境' };

  // 真人说话 = 玩家悄悄话/队伍发言；ambient_in 是环境事件，视觉上更安静
  const HUMAN_KINDS = new Set(['chat_in', 'party_in']);
  // 「只看对话」开关的 localStorage 键（'1' = 开）
  const CONV_DIALOG_KEY = 'wow-llm-conv-dialogonly';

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
    // 先走 clipboard API；非 secure context(http LAN)直接跳到 execCommand。
    // 注意：await 之后浏览器会判定「不在用户手势里」导致 execCommand 失败,
    // 而且失败时还要多等一个 Promise 微任务,所以把兜底放在能同步执行的地方。
    if (navigator.clipboard && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(text);
        return true;
      } catch (_) { /* 被拒(权限/焦点)时往下兜底 */ }
    }
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    ta.setSelectionRange(0, ta.value.length);
    let ok = false;
    try { ok = document.execCommand('copy'); } catch (_) { /* ignore */ }
    ta.remove();
    // 兜底也失败就弹手动复制框,别让「点了没反应」
    if (!ok) prompt('浏览器不允许自动复制，请按 Ctrl+C 复制：', text);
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
    conv: {
      q: '', bot: '', channel: '',
      dialogOnly: convDialogPref(),   // 只看对话（玩家消息 + bot 回复）
      groups: { human: true, reply: true, process: true, silent: true, error: true, system: true },
    },
    logFilter: '',
    logPaused: false,
    settingsSec: 'basic',   // 设置页当前分组（可能是 'params:组名'，加载完成前允许指向还没出现的小节）
  };

  const events = [];            // 事件缓冲（含 _decision 关联）
  let lastEventId = 0;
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
      if (e.botGuid) {
        seenBots.set(String(e.botGuid), e.botName || seenBots.get(String(e.botGuid)) || '');
      }
      attachGroup(e);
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

  // 一次交互 = 同一个 bot 上：收到/事件 →（过滤/冷却）→ 模型 → 查询* → 回复/沉默/错误 → 投递。
  // 后端事件没有关联 id，按 bot + 时间顺序归组：入口事件开新组，其余挂到该 bot 最近一组；
  // 该组已出结果（回复/沉默/错误/过滤/冷却）后再来的非投递事件另起一组。
  const INCOMING = new Set(['chat_in', 'party_in', 'ambient_in', 'filtered']);
  const TERMINAL = new Set(['bot_say', 'no_action', 'error', 'filtered', 'cooldown_skip']);
  const lastGroup = new Map(); // botGuid -> group

  function attachGroup(e) {
    const key = String(e.botGuid || '');
    let g = key ? lastGroup.get(key) : null;
    const fresh = !g || INCOMING.has(e.kind) ||
      (e.kind !== 'delivery' && g.events.some((x) => TERMINAL.has(x.kind)));
    if (fresh) {
      g = { events: [], collapsed: true, node: null };
      if (key && e.kind !== 'session_reset') lastGroup.set(key, g);
    }
    g.events.push(e);
    e._g = g;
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

  // ---------- 交互记录视图 ----------
  // 一行一条，列固定：时间 | bot | 渠道 | 阶段 | 内容。
  // 一次交互的完整过程按时间顺序依次出现：
  //   收到 → (过滤/冷却) → 模型 → 查询* → 回复/沉默/错误 → 投递
  // 「模型」行可点开，看 system prompt / user message / 模型的选择。

  const STAGE = {
    chat_in: ['收到', 'in'], party_in: ['收到', 'in'], ambient_in: ['事件', 'in'],
    filtered: ['过滤', 'skip'], cooldown_skip: ['冷却', 'skip'],
    decision: ['模型', 'proc'], web_fetch: ['查询', 'proc'],
    bot_say: ['回复', 'say'], bot_act: ['行为', 'ok'], no_action: ['沉默', 'skip'],
    delivery: ['投递', 'ok'], error: ['错误', 'err'],
    session_reset: ['重置', 'sys'], trade_decision: ['交易', 'sys'],
  };

  function convDialogPref() {
    try { return localStorage.getItem(CONV_DIALOG_KEY) === '1'; } catch (_) { return false; }
  }

  function convFiltersActive() {
    const c = state.conv;
    return c.q !== '' || c.bot !== '' || c.channel !== '' || c.dialogOnly ||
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
      const hay = [e.text, e.error, e.from, e.botName, e.tool, e.userMessage]
        .join('\n').toLowerCase();
      if (!hay.includes(c.q)) return false;
    }
    return true;
  }

  // 内容列的文字。
  function rowText(e) {
    const bot = e.botName || 'bot ' + e.botGuid;
    switch (e.kind) {
      case 'chat_in': case 'party_in':
        return (e.from || '?') + ' ▸ ' + bot + '：' + (e.text || '');
      case 'ambient_in': return '环境事件 ▸ ' + bot + '：' + (e.text || '');
      case 'filtered': return (e.from || '?') + ' ▸ ' + bot + '（未交给模型）：' + (e.text || '');
      case 'cooldown_skip': return '该 bot 的环境评论冷却中，未调用模型';
      case 'decision': {
        const parts = ['调用模型 → ' + (e.tool || (e.error ? '失败' : 'reply'))];
        const lat = fmtLatency(e.latencyMs);
        if (lat) parts.push(lat);
        const m = (e.userMessage || '').replace(/\s+/g, ' ').trim();
        if (m) parts.push('「' + (m.length > 80 ? m.slice(0, 80) + '…' : m) + '」');
        return parts.join(' · ');
      }
      case 'web_fetch': return (e.error ? '失败：' : '') + (e.text || '') + (e.error ? ' · ' + e.error : '');
      case 'bot_say': return bot + ' ▸ ' + (e.to || '?') + '：' + (e.text || '');
      case 'bot_act': return bot + ' 切换行为：' + ({ follow: '跟随', stay: '原地待命', roam: '自己去做任务/练级' }[e.text] || e.text);
      case 'no_action': return bot + ' 选择不回复';
      case 'delivery': return e.error ? '游戏内投递失败：' + e.error : '已投递到游戏' + (e.text ? ' · ' + e.text : '');
      case 'error': return e.error || e.text || '未知错误';
      case 'session_reset': return (e.botName ? e.botName + '：' : '') + (e.text || '会话已重置');
      default: return e.text || e.tool || '';
    }
  }

  function buildRow(e) {
    const st = STAGE[e.kind] || [e.kind, 'sys'];
    const row = el('div', 'ln ln-' + st[1] + (e.error && e.kind !== 'error' ? ' ln-fail' : ''));
    row.dataset.id = e.id;
    const main = el('div', 'ln-main');
    main.append(
      el('span', 'ln-time', fmtTime(e.time)),
      el('span', 'ln-bot', e.botGuid ? (e.botName || 'bot ' + e.botGuid) : ''),
      el('span', 'ln-ch', CHANNEL_LABEL[e.channel] || ''),
      el('span', 'ln-stage', st[0]),
      el('span', 'ln-text', rowText(e)),
    );
    row.append(main);
    if (e.kind === 'decision' && e.userMessage) {
      const body = el('div', 'ln-detail');
      body.hidden = true;
      let filled = false;
      const fill = () => {
        if (filled) return;
        filled = true;
        const um = traceBlock('发给模型的消息（触发内容 + 队伍历史）', e.userMessage);
        if (um) body.append(um);
        if (e.error) body.append(el('div', 'dec-error', e.error));
      };
      main.classList.add('ln-click');
      if (e._open) { fill(); body.hidden = false; row.classList.add('is-open'); }
      main.addEventListener('click', () => { if (body.hidden) fill(); body.hidden = !body.hidden; e._open = !body.hidden; row.classList.toggle('is-open', !body.hidden); });
      row.append(body);
    }
    return row;
  }

  function traceBlock(title, text) {
    if (!text) return null;
    const b = el('div', 'trace-block');
    const head = el('div', 'trace-block-head');
    head.append(el('span', null, title), copyButton(() => text));
    b.append(head, el('pre', null, text));
    return b;
  }

  const GROUP_STATUS = {
    error: ['错误', 'err'], bot_say: ['回复', 'say'], bot_act: ['行为', 'ok'], no_action: ['沉默', 'skip'],
    filtered: ['过滤', 'skip'], cooldown_skip: ['冷却', 'skip'],
  };

  // 展开后正文里的聊天气泡（玩家 / bot 各一种）
  function convBubble(e, cls) {
    const wrap = el('div', 'cb ' + cls);
    const name = cls === 'cb-human' ? (e.from || '?') : (e.botName || 'bot ' + e.botGuid);
    wrap.append(el('div', 'cb-name', name));
    wrap.append(el('div', 'cb-text', e.text || ''));
    return wrap;
  }

  // 摘要行：真人开场时拼成小对话转录「玩家名: 内容  ⇒  bot名: 回复」，
  // 否则退回原来的单行文案（过滤/环境/错误等）。
  function transcriptSpans(human, say) {
    const text = el('span', 'ln-text');
    const botName = say ? (say.botName || 'bot ' + say.botGuid) : '';
    if (human) {
      text.append(el('span', 'tr-who', (human.from || '?') + '：'));
      text.append(el('span', 'tr-txt', human.text || ''));
    }
    if (say) {
      if (human) text.append(el('span', 'tr-arrow', '  ⇒  '));
      text.append(el('span', 'tr-who tr-who-bot', botName + '：'));
      text.append(el('span', 'tr-txt tr-reply', say.text || ''));
    }
    return text;
  }

  function buildGroup(g) {
    const evs = g.events.filter((e) => kindVisible(e) && convMatches(e));
    if (evs.length === 0) return null;
    // 只看对话：没有玩家发言也没有 bot 回复的组（纯过程/系统）整组隐藏
    const hasChat = evs.some((e) => HUMAN_KINDS.has(e.kind) || e.kind === 'bot_say');
    if (state.conv.dialogOnly && !hasChat) return null;
    if (g.events.length === 1) {
      const row = buildRow(evs[0]);
      if (HUMAN_KINDS.has(evs[0].kind)) row.classList.add('ln-hum'); // 单条真人消息也带强调条
      return row;
    }

    const first = g.events[0];
    let status = ['处理中', 'proc'];
    for (const e of g.events) {
      if (GROUP_STATUS[e.kind]) status = GROUP_STATUS[e.kind];
      if (e.kind === 'delivery' && e.error) status = ['投递失败', 'err'];
    }
    const humanEv = evs.find((e) => HUMAN_KINDS.has(e.kind));
    const sayEv = evs.find((e) => e.kind === 'bot_say');
    const node = el('div', 'grp' +
      (g.collapsed ? ' is-collapsed' : '') +
      (humanEv ? ' grp-hum' : '') +
      (!humanEv && first.kind === 'ambient_in' ? ' grp-amb' : '') +
      (state.conv.dialogOnly ? ' grp-dialog' : ''));
    node.dataset.id = first.id;
    const head = el('div', 'ln-main grp-head ln-click ln-' + status[1]);
    head.append(
      el('span', 'ln-time', fmtTime(first.time)),
      el('span', 'ln-bot', first.botName || 'bot ' + first.botGuid),
      el('span', 'ln-ch', CHANNEL_LABEL[first.channel] || ''),
      el('span', 'ln-stage', status[0]),
      humanEv || sayEv ? transcriptSpans(humanEv, sayEv) : el('span', 'ln-text', rowText(first)),
    );
    head.addEventListener('click', () => { g.collapsed = !g.collapsed; node.classList.toggle('is-collapsed', g.collapsed); });
    // 默认收缩;展开时才渲染气泡和过程行(记录多了页面才不卡)
    const body = el('div', 'grp-body');
    let filled = false;
    const fill = () => {
      if (filled) return;
      filled = true;
      if (humanEv) body.append(convBubble(humanEv, 'cb-human'));
      if (sayEv) body.append(convBubble(sayEv, 'cb-bot'));
      const proc = evs.filter((e) => e !== humanEv && e !== sayEv);
      if (proc.length) {
        const sub = el('div', 'grp-proc');
        sub.append(el('div', 'grp-proc-title', '过程'));
        for (const e of proc) sub.append(buildRow(e));
        body.append(sub);
      }
    };
    if (!g.collapsed) fill();
    head.addEventListener('click', () => { if (!g.collapsed) fill(); });
    node.append(head, body);
    return node;
  }

  function placeGroup(g, listEl) {
    const n = buildGroup(g);
    if (g.node && g.node.isConnected) {
      if (n) g.node.replaceWith(n); else g.node.remove();
    } else if (n) {
      listEl.append(n);
    }
    g.node = n;
  }

  function renderNewEvents(list) {
    if (state.view !== 'conversations') return;
    const scrollEl = $('#convScroll');
    const stick = atBottom(scrollEl);
    const listEl = $('#convList');
    const touched = new Set();
    for (const e of list) if (e._g) touched.add(e._g);
    for (const g of touched) placeGroup(g, listEl);
    if (stick) scrollEl.scrollTop = scrollEl.scrollHeight;
  }

  function renderConversations() {
    const listEl = $('#convList');
    listEl.textContent = '';
    const seen = new Set();
    for (const e of events) {
      const g = e._g;
      if (!g || seen.has(g)) continue;
      seen.add(g);
      g.node = null;
      placeGroup(g, listEl);
    }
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

    // 「只看对话」：开 = 只看玩家消息 + bot 回复，过程行/纯过程组隐藏
    const dlg = $('#convDialogOnly');
    const syncDlg = () => {
      dlg.classList.toggle('is-on', state.conv.dialogOnly);
      dlg.setAttribute('aria-pressed', String(state.conv.dialogOnly));
    };
    syncDlg();
    dlg.addEventListener('click', () => {
      state.conv.dialogOnly = !state.conv.dialogOnly;
      syncDlg();
      try { localStorage.setItem(CONV_DIALOG_KEY, state.conv.dialogOnly ? '1' : '0'); } catch (_) { /* 记不住就算了 */ }
      renderConversations();
    });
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

  // 在线角色：玩家（需要 database.dsn）+ LLM Bot（来自 bridge）
  const MAP_NAMES = { 0: '东部王国', 1: '卡利姆多', 530: '外域', 571: '诺森德' };
  let playerState = { list: null, error: null };

  async function pollPlayers() {
    try {
      const res = await fetch('/api/players');
      if (!res.ok) throw new Error('HTTP ' + res.status);
      const list = await res.json();
      playerState = { list: Array.isArray(list) ? list : [], error: null };
    } catch (err) {
      playerState = { list: playerState.list, error: err.message || String(err) };
    }
    renderOnline();
  }

  async function pollBots() {
    pollPlayers();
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
    renderOnline();
  }

  // 一行 = 若干列，列固定：名字 | 等级 | 种族职业 | 其他信息
  function orow(cols) {
    const r = el('div', 'orow');
    cols.forEach((c, i) => r.append(el('span', 'oc oc-' + i, c)));
    return r;
  }

  function renderOnline() {
    const players = playerState.list || [];
    const bots = botState.list || [];

    // 汇总
    let tank = 0, heal = 0, dps = 0;
    for (const b of bots) { if (b.isTank) tank++; if (b.isHealer) heal++; if (b.isDps) dps++; }
    const sum = ['在线玩家 ' + players.length, 'LLM Bot ' + bots.length];
    if (bots.length) sum.push('坦克 ' + tank + ' · 治疗 ' + heal + ' · 输出 ' + dps);
    $('#botsCount').textContent = sum.join('  |  ');
    $('#playersN').textContent = players.length ? '(' + players.length + ')' : '';
    $('#botsN').textContent = bots.length ? '(' + bots.length + ')' : '';

    // 玩家列表
    const pl = $('#playersList');
    pl.textContent = '';
    if (playerState.error) {
      pl.append(el('p', 'hint', '读取失败：' + playerState.error));
    } else if (players.length === 0) {
      pl.append(el('p', 'hint', playerState.list === null ? '加载中…' : '暂无在线玩家（需要配置 database.dsn）。'));
    }
    for (const p of players) {
      pl.append(orow([
        p.name, 'Lv.' + p.level,
        (RACE_NAMES[p.race] || '') + ' ' + (CLASS_NAMES[p.class] || ''),
        MAP_NAMES[p.map] || '地图 ' + p.map,
        '账号 ' + p.account,
      ]));
    }

    // Bot 列表
    const grid = $('#botsGrid');
    const empty = $('#botsEmpty');
    grid.textContent = '';
    empty.hidden = true;
    if (botState.error) {
      grid.append(el('p', 'hint', '拿不到 Bot 列表：' + botState.error + '（AC 未连接时会返回 502，确认顶栏「AC 已连接」后点刷新）'));
    } else if (botState.list === null) {
      grid.append(el('p', 'hint', '加载中…'));
    } else if (bots.length === 0) {
      grid.append(el('p', 'hint', '没有启用 LLM 的在线 bot：确认 AC 已连接、bot 已登录并已入队。'));
    }
    for (const b of bots) {
      const roles = [];
      if (b.isTank) roles.push('坦克');
      if (b.isHealer) roles.push('治疗');
      if (b.isDps) roles.push('输出');
      grid.append(orow([
        b.name || 'bot ' + (b.botGuid ?? '?'),
        b.level ? 'Lv.' + b.level : '',
        (RACE_NAMES[b.race] || '') + ' ' + (CLASS_NAMES[b.class] || '') + (b.gender !== undefined ? ' · ' + (Number(b.gender) === 0 ? '男' : '女') : ''),
        roles.join('/'),
        'guid ' + (b.botGuid ?? '?'),
      ]));
    }
  }

  // ---------- 随机 bot 命名 ----------
  const CLASS_SHORT = { 1: '战士', 2: '圣骑', 3: '猎人', 4: '盗贼', 5: '牧师', 6: '死骑', 7: '萨满', 8: '法师', 9: '术士', 11: '德鲁' };
  let nameBots = [];      // 服务端当前的名字
  let namePool = null;    // 中文名字池(按需加载)
  let canApplyNames = false;

  function nameInputs() { return Array.from($('#namesList').querySelectorAll('input.nameIn')); }

  async function loadNames() {
    const msg = $('#namesMsg');
    try {
      const res = await fetch('/api/botnames');
      if (!res.ok) throw new Error((await res.text()).trim() || 'HTTP ' + res.status);
      const d = await res.json();
      nameBots = d.bots || [];
      canApplyNames = !!d.canApply;
      $('#namesApply').hidden = !canApplyNames;
      $('#namesN').textContent = nameBots.length ? '(' + nameBots.length + ')' : '';
      renderNames();
      msg.textContent = '';
    } catch (err) {
      $('#namesList').textContent = '';
      msg.textContent = '读取失败:' + (err.message || err) + '(需要配置 database.dsn)';
    }
  }

  function renderNames() {
    const box = $('#namesList');
    box.textContent = '';
    for (const b of nameBots) {
      const row = el('div', 'orow');
      const inp = el('input', 'input nameIn');
      inp.value = b.name;
      inp.dataset.guid = b.guid;
      inp.dataset.orig = b.name;
      inp.maxLength = 12;
      inp.addEventListener('input', () => inp.classList.toggle('changed', inp.value !== inp.dataset.orig));
      row.append(el('span', 'oc oc-0', 'Lv.' + b.level + ' ' + (CLASS_SHORT[b.class] || CLASS_NAMES[b.class] || '')), inp);
      box.append(row);
    }
  }

  function setName(inp, v) {
    inp.value = v;
    inp.classList.toggle('changed', inp.value !== inp.dataset.orig);
  }

  function bindNames() {
    $('#namesPrefix').addEventListener('click', () => {
      const sep = $('#namesSep').value;
      nameBots.forEach((b, i) => {
        const p = CLASS_SHORT[b.class];
        const inp = nameInputs()[i];
        if (!p || !inp || inp.value.startsWith(p)) return;
        setName(inp, (p + sep + inp.value).slice(0, 12));
      });
    });
    $('#namesRandom').addEventListener('click', async () => {
      if (!namePool) {
        const res = await fetch('/api/botnames?pool=1');
        if (!res.ok) { $('#namesMsg').textContent = '名字池加载失败'; return; }
        namePool = (await res.json()).pool || [];
      }
      const sep = $('#namesSep').value;
      const pool = namePool.slice();
      for (let i = pool.length - 1; i > 0; i--) { const k = Math.floor(Math.random() * (i + 1)); [pool[i], pool[k]] = [pool[k], pool[i]]; }
      const inputs = nameInputs();
      nameBots.forEach((b, i) => {
        const base = pool[i % pool.length];
        if (inputs[i]) setName(inputs[i], ((CLASS_SHORT[b.class] || '') + sep + base).slice(0, 12));
      });
    });
    $('#namesReset').addEventListener('click', () => nameInputs().forEach((i) => setName(i, i.dataset.orig)));
    $('#namesApply').addEventListener('click', async () => {
      const renames = nameInputs().filter((i) => i.value !== i.dataset.orig)
        .map((i) => ({ guid: Number(i.dataset.guid), name: i.value.trim() }));
      const msg = $('#namesMsg');
      if (renames.length === 0) { msg.textContent = '没有改动'; return; }
      if (!confirm('将修改 ' + renames.length + ' 个 bot 的名字,并重启服务器(约几分钟,玩家会掉线)。确定吗?')) return;
      msg.textContent = '提交中…';
      try {
        const res = await fetch('/api/botnames/apply', { method: 'POST', body: JSON.stringify({ renames, delaySeconds: Number($('#namesDelay').value) }) });
        if (!res.ok) throw new Error((await res.text()).trim() || 'HTTP ' + res.status);
        msg.textContent = '已提交:到点后服务器关闭,改名后自动重启,稍后刷新本页。可在「设置」页的「延后重启」里取消。';
      } catch (err) {
        msg.textContent = '失败:' + (err.message || err);
      }
    });
  }

  // ---------- GM 工具 + 命令参考 ----------

  const gmState = {
    target: null,         // 选中的角色对象 {guid,name,account,level,money,online,...}
    chars: [],
    charsLoaded: false,
    charTimer: 0,
    charSeq: 0,
    suggestIndex: -1,
    item: null,
    itemSeq: 0,
    shown: false,         // 是否已经加载过初始列表
  };

  function fmtMoney(copper) {
    copper = Math.max(0, Math.floor(Number(copper) || 0));
    const gold = Math.floor(copper / 10000);
    const silver = Math.floor((copper % 10000) / 100);
    const cop = copper % 100;
    return gold + '金' + silver + '银' + cop + '铜';
  }

  function gmMsg(id, text, cls) {
    const n = $(id);
    if (!n) return;
    n.textContent = text || '';
    n.className = 'gm-msg' + (cls ? ' ' + cls : '');
  }

  // 统一错误文本：优先用后端返回的纯文本，否则给 HTTP 状态
  async function gmError(res) {
    const t = (await res.text()).trim();
    return t || ('HTTP ' + res.status);
  }

  async function gmPost(url, body) {
    const res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body || {}),
    });
    let data = null;
    const text = await res.text();
    try { data = JSON.parse(text); } catch (_) { /* 非 JSON 错误 */ }
    if (!res.ok) throw new Error((text || '').trim() || ('HTTP ' + res.status));
    return data || { ok: true, message: '已完成' };
  }

  function gmTargetReady() {
    return Boolean(gmState.target && gmState.target.name);
  }

  function gmRequireTarget(msgId) {
    if (gmTargetReady()) return true;
    gmMsg(msgId, '请先在上方选择目标角色', 'is-err');
    return false;
  }

  function gmSyncButtons() {
    const ok = gmTargetReady();
    for (const id of ['#gmMoneyBtn', '#gmItemBtn', '#gmLevelBtn', '#gmResetTalentsBtn']) {
      const b = $(id);
      if (!b) continue;
      let enabled = ok;
      if (id === '#gmItemBtn') enabled = ok && Boolean(gmState.item) && Number($('#gmItemCount').value) > 0;
      if (id === '#gmLevelBtn') {
        const lv = Number($('#gmLevel').value);
        enabled = ok && lv >= 1 && lv <= 80;
      }
      b.disabled = !enabled;
    }
  }

  function renderGMTarget() {
    const box = $('#gmTargetSelected');
    const hint = $('#gmTargetHint');
    const clear = $('#gmTargetClear');
    box.textContent = '';
    const t = gmState.target;
    if (!t) {
      box.hidden = true;
      hint.hidden = false;
      hint.textContent = '还没有选择目标角色。搜索并点选一个玩家角色后再执行操作。';
      clear.hidden = true;
      gmSyncButtons();
      return;
    }
    box.hidden = false;
    hint.hidden = true;
    clear.hidden = false;
    const name = el('span', 'gm-target-name', t.name);
    const tag = el('span', 'gm-target-tag' + (t.online ? ' is-online' : ''), t.online ? '在线' : '离线');
    const lv = el('span', 'gm-target-meta', '等级 ' + t.level);
    const money = el('span', 'gm-target-meta', '金币 ' + fmtMoney(t.money));
    const acc = el('span', 'gm-target-meta', '账号 ' + t.account);
    box.append(name, tag, lv, money, acc);
    // 同步搜索框显示，但不覆盖正在输入的搜索词（仅在输入框为空时填充）
    const input = $('#gmTargetSearch');
    if (input && !input.value.trim()) input.value = t.name;
    gmSyncButtons();
  }

  function gmSelectTarget(ch) {
    if (!ch || !ch.name) return;
    gmState.target = ch;
    gmState.suggestIndex = -1;
    $('#gmSuggest').hidden = true;
    const input = $('#gmTargetSearch');
    if (input) input.value = '';
    renderGMTarget();
    gmMsg('#gmMoneyMsg', '', '');
    gmMsg('#gmItemMsg', '', '');
    gmMsg('#gmCharMsg', '', '');
  }

  function renderGMSuggest() {
    const box = $('#gmSuggest');
    box.textContent = '';
    const list = gmState.chars || [];
    if (!list.length) {
      box.append(el('div', 'gm-suggest-empty', '没有找到玩家角色（不含 bot）'));
      box.hidden = false;
      gmState.suggestIndex = -1;
      return;
    }
    list.forEach((ch, i) => {
      const b = el('button', 'gm-suggest-item' + (i === gmState.suggestIndex ? ' is-active' : ''));
      b.type = 'button';
      b.dataset.gmIndex = String(i);
      const tag = el('span', 'gm-suggest-tag' + (ch.online ? ' is-online' : ''), ch.online ? '在线' : '离线');
      b.append(
        el('span', 'gm-suggest-name', ch.name),
        tag,
        el('span', 'gm-suggest-meta', 'Lv.' + ch.level + ' · ' + ch.account + ' · ' + fmtMoney(ch.money)),
      );
      box.append(b);
    });
    box.hidden = false;
  }

  async function gmSearchChars(q) {
    const box = $('#gmSuggest');
    const seq = ++gmState.charSeq;
    try {
      const res = await fetch('/api/gm/characters?q=' + encodeURIComponent(q || ''));
      if (!res.ok) throw new Error(await gmError(res));
      const list = await res.json();
      if (seq !== gmState.charSeq) return; // 过期响应
      gmState.chars = Array.isArray(list) ? list : [];
      gmState.charsLoaded = true;
      gmState.suggestIndex = -1;
      renderGMSuggest();
    } catch (err) {
      if (seq !== gmState.charSeq) return;
      box.textContent = '';
      box.append(el('div', 'gm-suggest-empty', '读取角色失败：' + (err.message || err)));
      box.hidden = false;
    }
  }

  function gmHideSuggest() {
    const box = $('#gmSuggest');
    if (box) box.hidden = true;
    gmState.suggestIndex = -1;
  }

  function bindGMTarget() {
    const input = $('#gmTargetSearch');
    const box = $('#gmSuggest');
    input.addEventListener('input', () => {
      clearTimeout(gmState.charTimer);
      const q = input.value.trim();
      gmState.charTimer = setTimeout(() => gmSearchChars(q), 250);
    });
    input.addEventListener('focus', () => {
      if (!input.value.trim() && gmState.charsLoaded) renderGMSuggest();
    });
    input.addEventListener('keydown', (ev) => {
      const list = gmState.chars || [];
      if (!box || box.hidden) {
        if (ev.key === 'ArrowDown' && gmState.charsLoaded) { renderGMSuggest(); ev.preventDefault(); }
        return;
      }
      if (ev.key === 'ArrowDown') {
        gmState.suggestIndex = Math.min(list.length - 1, gmState.suggestIndex + 1);
        renderGMSuggest(); ev.preventDefault();
      } else if (ev.key === 'ArrowUp') {
        gmState.suggestIndex = Math.max(0, gmState.suggestIndex - 1);
        renderGMSuggest(); ev.preventDefault();
      } else if (ev.key === 'Enter') {
        const ch = list[gmState.suggestIndex >= 0 ? gmState.suggestIndex : 0];
        if (ch) { gmSelectTarget(ch); ev.preventDefault(); }
      } else if (ev.key === 'Escape') {
        gmHideSuggest();
      }
    });
    box.addEventListener('mousedown', (ev) => {
      const b = ev.target.closest('.gm-suggest-item');
      if (!b) return;
      ev.preventDefault();
      const i = Number(b.dataset.gmIndex);
      if (gmState.chars[i]) gmSelectTarget(gmState.chars[i]);
    });
    document.addEventListener('click', (ev) => {
      if (!ev.target.closest('.gm-search-wrap')) gmHideSuggest();
    });
    $('#gmTargetClear').addEventListener('click', () => {
      gmState.target = null;
      input.value = '';
      input.focus();
      renderGMTarget();
    });
  }

  async function gmSendMoney() {
    if (!gmRequireTarget('#gmMoneyMsg')) return;
    const gold = Number($('#gmGold').value || 0);
    const silver = Number($('#gmSilver').value || 0);
    const copper = Number($('#gmCopper').value || 0);
    if (![gold, silver, copper].every((v) => Number.isInteger(v) && v >= 0) || silver > 99 || copper > 99 || gold > 200000) {
      gmMsg('#gmMoneyMsg', '金额无效：金 0-200000，银/铜 0-99', 'is-err');
      return;
    }
    if (gold + silver + copper === 0) {
      gmMsg('#gmMoneyMsg', '金额必须大于 0', 'is-err');
      return;
    }
    const btn = $('#gmMoneyBtn');
    btn.disabled = true;
    gmMsg('#gmMoneyMsg', '提交中…', 'is-busy');
    try {
      const d = await gmPost('/api/gm/mail/money', { name: gmState.target.name, gold, silver, copper });
      gmMsg('#gmMoneyMsg', d.message || '已发送', 'is-ok');
    } catch (err) {
      gmMsg('#gmMoneyMsg', '失败：' + (err.message || err), 'is-err');
    } finally {
      gmSyncButtons();
    }
  }

  function gmRenderItem() {
    const box = $('#gmItemInfo');
    const item = gmState.item;
    box.textContent = '';
    if (!item) { box.hidden = true; gmSyncButtons(); return; }
    const stack = Math.max(1, Number(item.stackable) || 1);
    let limit = stack * 12;
    if (Number(item.maxcount) > 0 && Number(item.maxcount) < limit) limit = Number(item.maxcount);
    const title = el('b', null, item.name);
    box.append(title, el('span', null, '（ID ' + item.entry + '，' + (stack > 1 ? '可堆叠 ' + stack : '不可堆叠') + '，单封邮件最多 ' + limit + ' 个）'));
    if (item.description) {
      const desc = el('div', null, String(item.description).replace(/<[^>]*>/g, ''));
      box.append(desc);
    }
    box.hidden = false;
    const cnt = $('#gmItemCount');
    cnt.max = String(limit);
    if (Number(cnt.value) > limit) cnt.value = String(limit);
    gmSyncButtons();
  }

  async function gmLookupItem() {
    const raw = $('#gmItemId').value.trim();
    if (!/^[0-9]+$/.test(raw) || Number(raw) < 1) {
      gmState.item = null;
      gmRenderItem();
      gmMsg('#gmItemMsg', '请输入物品 ID（正整数）', 'is-err');
      return;
    }
    const seq = ++gmState.itemSeq;
    const btn = $('#gmItemLookup');
    btn.disabled = true;
    gmMsg('#gmItemMsg', '查询中…', 'is-busy');
    try {
      const res = await fetch('/api/gm/item?id=' + encodeURIComponent(raw));
      if (seq !== gmState.itemSeq) return;
      if (!res.ok) throw new Error(await gmError(res));
      const item = await res.json();
      gmState.item = item;
      gmMsg('#gmItemMsg', '', '');
      gmRenderItem();
    } catch (err) {
      if (seq !== gmState.itemSeq) return;
      gmState.item = null;
      gmRenderItem();
      gmMsg('#gmItemMsg', '查询失败：' + (err.message || err), 'is-err');
    } finally {
      btn.disabled = false;
    }
  }

  async function gmSendItem() {
    if (!gmRequireTarget('#gmItemMsg')) return;
    const idRaw = $('#gmItemId').value.trim();
    if (!gmState.item || String(gmState.item.entry) !== idRaw) {
      gmMsg('#gmItemMsg', '请先点「查询」确认物品', 'is-err');
      return;
    }
    const count = Number($('#gmItemCount').value);
    if (!Number.isInteger(count) || count < 1) {
      gmMsg('#gmItemMsg', '数量必须是正整数', 'is-err');
      return;
    }
    const btn = $('#gmItemBtn');
    btn.disabled = true;
    gmMsg('#gmItemMsg', '提交中…', 'is-busy');
    try {
      const d = await gmPost('/api/gm/mail/item', { name: gmState.target.name, itemId: Number(idRaw), count });
      gmMsg('#gmItemMsg', d.message || '已发送', 'is-ok');
    } catch (err) {
      gmMsg('#gmItemMsg', '失败：' + (err.message || err), 'is-err');
    } finally {
      gmSyncButtons();
    }
  }

  async function gmSetLevel() {
    if (!gmRequireTarget('#gmCharMsg')) return;
    const lv = Number($('#gmLevel').value);
    if (!Number.isInteger(lv) || lv < 1 || lv > 80) {
      gmMsg('#gmCharMsg', '等级必须在 1-80 之间', 'is-err');
      return;
    }
    const t = gmState.target;
    if (!confirm('把 ' + t.name + ' 的等级设为 ' + lv + '？（等级变化会重算属性；降低等级可能丢失高等级装备）')) return;
    const btn = $('#gmLevelBtn');
    btn.disabled = true;
    gmMsg('#gmCharMsg', '提交中…', 'is-busy');
    try {
      const d = await gmPost('/api/gm/character/level', { name: t.name, level: lv });
      gmMsg('#gmCharMsg', d.message || '已完成', 'is-ok');
    } catch (err) {
      gmMsg('#gmCharMsg', '失败：' + (err.message || err), 'is-err');
    } finally {
      gmSyncButtons();
    }
  }

  async function gmResetTalents() {
    if (!gmRequireTarget('#gmCharMsg')) return;
    const t = gmState.target;
    if (!confirm('重置 ' + t.name + ' 的天赋？' + (t.online ? '在线角色会立刻重置。' : '离线角色下次登录生效。'))) return;
    const btn = $('#gmResetTalentsBtn');
    btn.disabled = true;
    gmMsg('#gmCharMsg', '提交中…', 'is-busy');
    try {
      const d = await gmPost('/api/gm/character/reset', { name: t.name, kind: 'talents' });
      gmMsg('#gmCharMsg', d.message || '已完成', 'is-ok');
    } catch (err) {
      gmMsg('#gmCharMsg', '失败：' + (err.message || err), 'is-err');
    } finally {
      gmSyncButtons();
    }
  }

  async function gmAnnounce() {
    const text = $('#gmAnnounceText').value.trim();
    if (!text) { gmMsg('#gmServerMsg', '请输入公告内容', 'is-err'); return; }
    if (/[\r\n\t"\\]/.test(text)) { gmMsg('#gmServerMsg', '公告不能包含换行、制表符、引号或反斜杠', 'is-err'); return; }
    if ([...text].length > 300) { gmMsg('#gmServerMsg', '公告不超过 300 字', 'is-err'); return; }
    const btn = $('#gmAnnounceBtn');
    btn.disabled = true;
    gmMsg('#gmServerMsg', '提交中…', 'is-busy');
    try {
      const d = await gmPost('/api/gm/server/announce', { text });
      gmMsg('#gmServerMsg', d.message || '已发送', 'is-ok');
      $('#gmAnnounceText').value = '';
    } catch (err) {
      gmMsg('#gmServerMsg', '失败：' + (err.message || err), 'is-err');
    } finally {
      btn.disabled = false;
    }
  }

  async function gmSaveAll() {
    const btn = $('#gmSaveBtn');
    btn.disabled = true;
    gmMsg('#gmServerMsg', '提交中…', 'is-busy');
    try {
      const d = await gmPost('/api/gm/server/save', {});
      gmMsg('#gmServerMsg', d.message || '已请求保存', 'is-ok');
    } catch (err) {
      gmMsg('#gmServerMsg', '失败：' + (err.message || err), 'is-err');
    } finally {
      btn.disabled = false;
    }
  }

  // 命令参考筛选：按行文本过滤，隐藏空分组
  function filterGMRef() {
    const q = ($('#gmRefSearch').value || '').trim().toLowerCase();
    const root = $('#gmRef');
    if (!root) return;
    let shown = 0, total = 0;
    for (const group of root.querySelectorAll('.olist')) {
      let groupShown = 0;
      for (const row of group.querySelectorAll('.cmdrow')) {
        total++;
        const hit = !q || row.textContent.toLowerCase().includes(q);
        row.classList.toggle('is-hidden', !hit);
        if (hit) { groupShown++; shown++; }
      }
      group.hidden = q !== '' && groupShown === 0;
    }
    // 空分组对应的标题/说明隐藏（每个 h2.online-h 与紧随其后的节点一起处理）
    const kids = Array.from(root.children);
    let hideHead = false;
    for (let i = 0; i < kids.length; i++) {
      const n = kids[i];
      if (n.matches && n.matches('h2.online-h')) {
        // 找该标题到下一个标题之间的 .olist 是否有可见行
        let any = false;
        for (let j = i + 1; j < kids.length && !(kids[j].matches && kids[j].matches('h2.online-h')); j++) {
          if (kids[j].classList.contains('olist') && !kids[j].hidden) any = true;
        }
        hideHead = q !== '' && !any;
        n.hidden = hideHead;
      } else if (n.matches && n.matches('.cmdnote')) {
        // 只在这个标题被隐藏时隐藏说明
        n.hidden = hideHead;
      }
    }
    const cnt = $('#gmRefCount');
    if (cnt) cnt.textContent = q ? ('匹配 ' + shown + ' / ' + total + ' 条') : ('共 ' + total + ' 条');
    let empty = root.querySelector('.gm-ref-empty');
    if (shown === 0 && q) {
      if (!empty) {
        empty = el('div', 'gm-ref-empty', '没有匹配的命令');
        root.append(empty);
      }
      empty.hidden = false;
    } else if (empty) {
      empty.hidden = true;
    }
  }

  function bindGM() {
    bindGMTarget();
    for (const id of ['#gmGold', '#gmSilver', '#gmCopper']) {
      $(id).addEventListener('input', () => gmSyncButtons());
    }
    for (const id of ['#gmGold', '#gmSilver', '#gmCopper']) {
      $(id).addEventListener('keydown', (ev) => { if (ev.key === 'Enter') gmSendMoney(); });
    }
    $('#gmMoneyBtn').addEventListener('click', gmSendMoney);
    $('#gmItemLookup').addEventListener('click', gmLookupItem);
    $('#gmItemId').addEventListener('keydown', (ev) => { if (ev.key === 'Enter') gmLookupItem(); });
    $('#gmItemId').addEventListener('input', () => {
      const raw = $('#gmItemId').value.trim();
      if (!gmState.item || String(gmState.item.entry) !== raw) {
        gmState.item = null;
        gmRenderItem();
      }
    });
    $('#gmItemCount').addEventListener('input', () => gmSyncButtons());
    $('#gmItemCount').addEventListener('keydown', (ev) => { if (ev.key === 'Enter') gmSendItem(); });
    $('#gmItemBtn').addEventListener('click', gmSendItem);
    $('#gmLevel').addEventListener('input', () => gmSyncButtons());
    $('#gmLevel').addEventListener('keydown', (ev) => { if (ev.key === 'Enter') gmSetLevel(); });
    $('#gmLevelBtn').addEventListener('click', gmSetLevel);
    $('#gmResetTalentsBtn').addEventListener('click', gmResetTalents);
    $('#gmAnnounceBtn').addEventListener('click', gmAnnounce);
    $('#gmAnnounceText').addEventListener('keydown', (ev) => { if (ev.key === 'Enter') gmAnnounce(); });
    $('#gmSaveBtn').addEventListener('click', gmSaveAll);
    $('#gmRefSearch').addEventListener('input', debounce(filterGMRef, 80));
    filterGMRef();
    renderGMTarget();
  }

  function onShowGM() {
    if (!gmState.shown) {
      gmState.shown = true;
      gmSearchChars('');
    }
    filterGMRef();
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
          loadFullConfig();
          showCfgAlert('alert-green', '已保存',
            '已写入 config.yaml，需要重启 gateway 才会生效（一键镜像可用下方「延后重启」;否则 docker compose restart / systemctl restart wow-llm-gateway）。');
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

  // ---------- 完整配置（只读） ----------

  // GET /api/config/full 返回打码后的完整配置；这里按展示顺序分组渲染，
  // 每个键配一句中文提示（认得的键才有）。
  const CFG_SECTIONS = [
    ['llm', '模型接口'],
    ['bot', 'Bot 行为'],
    ['prompt', '提示词'],
    ['soap', 'SOAP 游戏内服务'],
    ['database', '游戏数据库'],
    ['webui', '本控制台'],
    ['bridge', 'Bridge（游戏连接）'],
    ['mcp', 'MCP 工具服务'],
  ];

  const CFG_HINTS = {
    'llm.base_url': 'OpenAI 兼容的 Chat Completions 接口地址',
    'llm.model': '模型名，需与 base_url 对应的服务商匹配（上方表单可改）',
    'llm.api_key_env': 'API key 所在的环境变量名',
    'llm.api_key': '是否已设置：key 从该环境变量读取，不回显内容',
    'llm.enable_thinking': "模型的思考/推理模式（关着更快更省）",
    'llm.insecure_skip_verify': '跳过 TLS 证书校验（自签名证书用）',
    'llm.max_concurrency': '同时进行的模型请求上限，超出的排队等待',
    'llm.queue_size': '等待队列的长度上限',
    'llm.max_retries': '429 / 5xx 时的重试次数',
    'llm.context_tokens': '模型上下文窗口大小，0 = 启动时自动检测',
    'llm.extra_body': '合并进每次模型请求的额外字段',
    'bot.reply_min_cooldown_seconds': '同一 bot 两次回复之间的最小冷却秒数（上方表单可改）',
    'bot.ambient_reply_probability': '环境事件（击杀/拾取等）触发 bot 插话的概率 0–1（上方表单可改）',
    'bot.party_history_lines': '随消息提供给模型的队伍聊天历史行数',
    'bot.require_cjk': '只响应中文开头的玩家悄悄话/小队发言',
    'bot.state_refresh_seconds': 'bot 自身状态（装备/背包等）的刷新间隔秒数，0 = 每会话一次',
    'bot.context_reset_ratio': 'prompt 估算超过上下文窗口的该比例时重置会话',
    'prompt.extra': '追加到每个 bot 的 system prompt 末尾（上方表单可改）',
    'prompt.extra_file': '追加内容的文本文件路径，启动时读一次',
    'prompt.bots': '单个角色的额外提示词（角色名 → 文本）',
    'soap.enabled': 'SOAP 功能开关（worldserver.conf 也需开启）',
    'soap.url': 'worldserver 的 SOAP 地址',
    'soap.username': 'SOAP 账号名',
    'soap.password_env': '密码所在的环境变量名',
    'soap.password': '是否已设置：密码从该环境变量读取',
    'database.dsn': '只读 MySQL 连接串（密码已打码为 ***）',
    'webui.enabled': '本控制台的开关',
    'webui.listen': '控制台监听地址',
    'webui.username': 'Basic Auth 用户名',
    'webui.password_env': '密码所在的环境变量名',
    'webui.password': '是否已设置：密码从该环境变量读取',
    'webui.event_log_capacity': '事件环形缓冲的条数上限（仅内存，不持久化）',
    'bridge.listen': 'bridge WebSocket 监听地址',
    'bridge.path': 'bridge 的连接路径',
    'mcp.listen': 'MCP 服务监听地址',
    'mcp.path': 'MCP 服务路径',
    'mcp.allow_soap': '是否注册 bot_exec_command / bot_inspect（默认关闭）',
  };

  function cfgValueNode(v) {
    if (v === null || v === undefined) return el('div', 'cfgrow-val', '—');
    if (typeof v === 'boolean') return el('div', 'cfgrow-val', v ? '是' : '否');
    if (typeof v === 'object') {
      if (Object.keys(v).length === 0) return el('div', 'cfgrow-val', '—');
      return el('pre', 'cfgrow-val cfgrow-json', JSON.stringify(v, null, 2));
    }
    const s = String(v);
    if (s === '') return el('div', 'cfgrow-val', '—');
    // 后端 fullconfig.go 对密钥只回这两个词。
    if (s === '已设置') return el('div', 'cfgrow-val val-set', s);
    if (s === '未设置') return el('div', 'cfgrow-val val-unset', s);
    return el('div', 'cfgrow-val', s);
  }

  function cfgRow(path, v) {
    const row = el('div', 'cfgrow');
    const keyCol = el('div', 'cfgrow-key');
    keyCol.append(el('code', null, path));
    const hint = CFG_HINTS[path];
    if (hint) keyCol.append(el('span', 'cfgrow-hint', hint));
    row.append(keyCol, cfgValueNode(v));
    return row;
  }

  function renderFullConfig(data) {
    const box = $('#fullCfgBody');
    box.textContent = '';
    if (!data || typeof data !== 'object' || Array.isArray(data)) {
      box.append(el('p', 'hint', '返回的数据格式不认识。'));
      return;
    }
    const known = CFG_SECTIONS.map((s) => s[0]).filter((k) => data[k] !== undefined);
    const rest = Object.keys(data).filter((k) => !known.includes(k)).sort();
    for (const key of known.concat(rest)) {
      const sec = el('div', 'cfgsec');
      const head = el('div', 'cfgsec-head');
      head.append(el('span', 'cfgsec-name', key));
      const label = (CFG_SECTIONS.find((s) => s[0] === key) || [])[1];
      if (label) head.append(el('span', 'cfgsec-label', label));
      sec.append(head);
      const fields = data[key];
      if (fields && typeof fields === 'object' && !Array.isArray(fields)) {
        for (const fk of Object.keys(fields)) sec.append(cfgRow(key + '.' + fk, fields[fk]));
      } else {
        sec.append(cfgRow(key, fields));
      }
      box.append(sec);
    }
  }

  async function loadFullConfig() {
    const box = $('#fullCfgBody');
    try {
      const res = await fetch('/api/config/full');
      if (!res.ok) throw new Error('HTTP ' + res.status);
      renderFullConfig(await res.json());
    } catch (err) {
      box.textContent = '';
      box.append(el('p', 'hint', '读取失败：' + (err.message || err)));
    }
  }

  // ---------- 延后重启(仅一键镜像) ----------
  function fmtLeft(at, now) {
    const s = Math.max(0, at - now);
    return s >= 60 ? '约 ' + Math.round(s / 60) + ' 分钟后' : s + ' 秒后';
  }

  function renderRestart(d) {
    const p = d.pending || {};
    for (const [t, id, label] of [['gateway', '#rstGwState', 'gateway'], ['server', '#rstSrvState', '游戏服务器']]) {
      const box = $(id);
      box.textContent = '';
      if (p[t]) {
        box.append(label + ' ' + fmtLeft(p[t], d.now) + ' 重启 ');
        const b = el('button', 'btn btn-ghost', '取消');
        b.addEventListener('click', () => restartCall('/api/restart/cancel', { target: t }));
        box.append(b);
      }
    }
  }

  async function restartCall(url, body) {
    try {
      const res = await fetch(url, { method: 'POST', body: JSON.stringify(body) });
      if (!res.ok) throw new Error((await res.text()).trim() || 'HTTP ' + res.status);
      renderRestart(await res.json());
    } catch (err) {
      alert('失败:' + (err.message || err));
    }
  }

  async function loadRestart() {
    try {
      const res = await fetch('/api/restart');
      const d = await res.json(); // 非一键镜像没有这个接口,返回的是页面,解析失败
      if (!res.ok || !d.pending) throw new Error('n/a');
      $('#restartPanel').hidden = false;
      renderRestart(d);
      syncSettingsNav();
    } catch (_) { /* 不支持:面板保持隐藏 */ }
  }

  function bindRestart() {
    $('#rstGw').addEventListener('click', () => {
      if (confirm('重启 gateway?期间 bot 暂时不回话。')) restartCall('/api/restart', { target: 'gateway', delaySeconds: Number($('#rstGwDelay').value) });
    });
    $('#rstSrv').addEventListener('click', () => {
      if (confirm('重启游戏服务器?约几分钟,玩家会掉线。')) restartCall('/api/restart', { target: 'server', delaySeconds: Number($('#rstSrvDelay').value) });
    });
  }

  // ---------- bot 等级分布 / 游戏参数(仅一键镜像) ----------
  function levelText(r) {
    return '真人平均 ' + r.avg + ' 级(' + r.players + ' 个角色)→ ' +
      r.plan.map((x) => 'Lv.' + x.lower + '-' + x.upper + ' ' + x.pct + '%').join(' / ');
  }

  async function loadLevels() {
    try {
      const res = await fetch('/api/levels');
      const d = await res.json(); // 非一键镜像没有这个接口,返回的是页面,解析失败
      $('#levelPanel').hidden = false;
      let t = d.error ? '读取真人等级失败:' + d.error : '现在会分配为:' + levelText(d.preview);
      if (d.last && d.last.applied) t += '\n本次运行里上一次应用:' + levelText(d.last) + ' · ' + new Date(d.last.at * 1000).toLocaleTimeString();
      $('#levelInfo').textContent = t;
      $('#levelInfo').style.whiteSpace = 'pre-line';
      syncSettingsNav();
    } catch (_) { /* 不支持:面板保持隐藏 */ }
  }

  // ---------- 拍卖行机器人(仅一键镜像) ----------
  async function loadAHBot() {
    try {
      const res = await fetch('/api/ahbot');
      const d = await res.json(); // 非一键镜像没有这个接口,返回的是页面,解析失败
      if (typeof d.ready !== 'boolean') throw new Error('n/a');
      $('#ahPanel').hidden = false;
      $('#ahInfo').textContent = d.ready
        ? '拍卖行角色已就绪(guid ' + d.guid + ')。'
        : '拍卖行角色还没创建:首次启动后几十秒内会自动创建;如果一直没有,看容器日志里 [init] 开头的行。';
      syncSettingsNav();
    } catch (_) { /* 不支持:面板保持隐藏 */ }
  }

  function bindAHBot() {
    const call = async (action, confirmText) => {
      if (confirmText && !confirm(confirmText)) return;
      const msg = $('#ahMsg');
      msg.textContent = '提交中…';
      try {
        const res = await fetch('/api/ahbot/' + action, { method: 'POST' });
        if (!res.ok) throw new Error((await res.text()).trim() || 'HTTP ' + res.status);
        msg.textContent = '已发送。';
      } catch (err) { msg.textContent = '失败:' + (err.message || err); }
    };
    $('#ahUpdate').addEventListener('click', () => call('update'));
    $('#ahReload').addEventListener('click', () => call('reload'));
    $('#ahEmpty').addEventListener('click', () => call('empty', '清空机器人挂的所有拍卖?(只清机器人的,玩家挂的不受影响;之后会按设置重新上架)'));
  }

  // ---------- 游戏参数(分组渲染 / 逐行改动跟踪 / 吸底保存条) ----------
  const PARAM_GROUP_ORDER = ['经验与成长', '掉落与金币', '怪物与刷新', '副本与死亡', 'bot', '服务器'];
  let paramsSaved = {};   // env -> 已保存的值('' = 默认)

  function paramInputs() { return Array.from(document.querySelectorAll('input.paramIn')); }

  function rowIsDirty(inp) {
    return inp.value.trim() !== (paramsSaved[inp.dataset.env] || '');
  }

  function hasParamEdits() {
    return paramInputs().some(rowIsDirty);
  }

  function refreshParamRow(inp) {
    const row = inp.closest('.prow');
    if (row) row.classList.toggle('is-dirty', rowIsDirty(inp));
    updateParamsBar();
  }

  function updateParamsBar() {
    const dirty = paramInputs().filter(rowIsDirty);
    $('#paramsDirty').textContent = dirty.length ? dirty.length + ' 项已修改未保存' : '';
    // 左侧导航的组按钮上标一个小红点
    const groupsWithEdits = new Set(dirty.map((i) => i.dataset.group));
    for (const b of $('#settingsNav').querySelectorAll('.snav-item[data-sec^="params:"]')) {
      b.classList.toggle('has-dirty', groupsWithEdits.has(b.dataset.sec.slice('params:'.length)));
    }
  }

  // 保存成功后刷新所有行的「已保存」标记和脏状态
  function refreshParamTags() {
    for (const row of document.querySelectorAll('#paramsPanel .prow')) {
      const inp = row.querySelector('input.paramIn');
      if (!inp) continue;
      const saved = paramsSaved[inp.dataset.env] || '';
      row.classList.toggle('is-dirty', inp.value.trim() !== saved);
      const tag = row.querySelector('.prow-tag');
      if (tag) tag.hidden = saved === '';
    }
    updateParamsBar();
  }

  function renderParams(params, values) {
    paramsSaved = {};
    for (const [k, v] of Object.entries(values || {})) paramsSaved[k] = String(v ?? '');

    const groups = new Map(); // 组名 -> [param](保持接口返回顺序)
    for (const p of params) {
      if (!groups.has(p.group)) groups.set(p.group, []);
      groups.get(p.group).push(p);
    }
    const order = PARAM_GROUP_ORDER.filter((g) => groups.has(g))
      .concat(Array.from(groups.keys()).filter((g) => !PARAM_GROUP_ORDER.includes(g)));

    const panel = $('#paramsPanel');
    panel.textContent = '';
    const navGroup = $('#settingsNav .snav-group');
    for (const b of navGroup.querySelectorAll('.snav-item')) b.remove();

    for (const g of order) {
      const secKey = 'params:' + g;

      const sec = el('section', 'setsec');
      sec.dataset.sec = secKey;
      const head = el('div', 'setsec-head');
      head.append(
        el('h2', null, g),
        el('p', 'note', groups.get(g).length + ' 项。留空 = 用默认值;有改动时行上会标出来,保存后重启游戏服务器生效。'),
      );
      sec.append(head);

      const card = el('div', 'pcard');
      for (const p of groups.get(g)) {
        const saved = paramsSaved[p.env] || '';
        const row = el('div', 'prow');

        const info = el('div', 'prow-info');
        const title = el('div', 'prow-title');
        title.append(el('span', 'prow-label', p.label), el('code', 'prow-env', p.env));
        title.append(el('span', 'prow-range', p.min + ' – ' + p.max));
        const tag = el('span', 'prow-tag', '已保存');
        tag.hidden = saved === '';
        title.append(tag);
        info.append(title, el('p', 'prow-hint', p.hint));

        const ctl = el('div', 'prow-ctl');
        const inp = el('input', 'input paramIn');
        inp.type = 'number';
        inp.step = p.int ? '1' : 'any';
        inp.min = String(p.min);
        inp.max = String(p.max);
        inp.placeholder = '默认';
        inp.dataset.env = p.env;
        inp.dataset.group = g;
        inp.value = saved;
        inp.setAttribute('aria-label', p.label + '(' + p.env + ')');
        inp.addEventListener('input', () => refreshParamRow(inp));

        const reset = el('button', 'btn btn-ghost prow-reset', '↺');
        reset.type = 'button';
        reset.title = '恢复为已保存的值';
        reset.setAttribute('aria-label', '恢复「' + p.label + '」为已保存的值');
        reset.addEventListener('click', () => {
          inp.value = paramsSaved[p.env] || '';
          refreshParamRow(inp);
          inp.focus();
        });

        ctl.append(inp, reset);
        row.append(info, ctl);
        card.append(row);
      }
      sec.append(card);
      panel.append(sec);

      const navBtn = el('button', 'snav-item', g);
      navBtn.type = 'button';
      navBtn.dataset.sec = secKey;
      navGroup.append(navBtn);
    }
    updateParamsBar();
  }

  async function loadParams() {
    try {
      const res = await fetch('/api/gameparams');
      const d = await res.json();
      if (!res.ok || !d.params) throw new Error('n/a');
      $('#paramsPanel').hidden = false;
      // 有未保存的改动时不重画,免得把用户输入冲掉
      if (!hasParamEdits()) renderParams(d.params, d.values);
      syncSettingsNav();
    } catch (_) { /* 不支持:面板保持隐藏 */ }
  }

  function bindLevelsParams() {
    $('#levelApply').addEventListener('click', async () => {
      if (!confirm('现在按真人平均等级重新分配 bot 等级?部分 bot 的等级会被重置。')) return;
      const msg = $('#levelMsg');
      msg.textContent = '提交中…';
      try {
        const res = await fetch('/api/levels/apply', { method: 'POST' });
        if (!res.ok) throw new Error((await res.text()).trim() || 'HTTP ' + res.status);
        msg.textContent = '已提交,bot 会在几分钟内陆续调整。';
        loadLevels();
      } catch (err) { msg.textContent = '失败:' + (err.message || err); }
    });
    $('#paramsSave').addEventListener('click', async () => {
      const values = {};
      for (const i of paramInputs()) values[i.dataset.env] = i.value.trim();
      const msg = $('#paramsMsg');
      const btn = $('#paramsSave');
      btn.disabled = true;
      try {
        const res = await fetch('/api/gameparams', { method: 'POST', body: JSON.stringify({ values }) });
        if (!res.ok) throw new Error((await res.text()).trim() || 'HTTP ' + res.status);
        paramsSaved = values;
        refreshParamTags();
        msg.textContent = '已保存，重启游戏服务器后生效。';
      } catch (err) {
        msg.textContent = '保存失败：' + (err.message || err);
      } finally {
        btn.disabled = false;
      }
    });
  }

  // ---------- 设置页：分组切换 / 子导航 / hash 深链 ----------

  const VIEWS = new Set(['conversations', 'logs', 'bots', 'gm', 'settings']);

  function settingsSections() {
    return Array.from(document.querySelectorAll('#view-settings .setsec'));
  }

  // 祖先里有没有还没加载出来的隐藏面板(如 #paramsPanel / #restartPanel)
  function inHiddenAncestor(node) {
    for (let n = node; n && n.id !== 'view-settings'; n = n.parentElement) {
      if (n.hidden) return true;
    }
    return false;
  }

  function visibleSections() {
    return settingsSections().filter((s) => !inHiddenAncestor(s));
  }

  // 切到某个分组小节。key 允许指向还没加载出来的小节(先记下,加载完再补切)。
  function showSettingsSection(key) {
    state.settingsSec = key || 'basic';
    let sec = settingsSections().find((s) => s.dataset.sec === state.settingsSec);
    if (!sec || inHiddenAncestor(sec)) {
      const vis = visibleSections();
      sec = vis[0] || null;
      if (!sec) return;
    }
    for (const s of settingsSections()) s.classList.toggle('is-active', s === sec);
    for (const b of $('#settingsNav').querySelectorAll('.snav-item')) {
      b.classList.toggle('is-active', b.dataset.sec === sec.dataset.sec);
    }
    $('#paramsBar').hidden = !sec.dataset.sec.startsWith('params:');
    $('#settingsContent').scrollTop = 0;
    setViewHash();
  }

  // 子导航里跟着面板显隐的条目 + 保存条上的「去延后重启」
  function syncSettingsNav() {
    for (const item of $('#settingsNav').querySelectorAll('[data-panel]')) {
      const panel = document.getElementById(item.dataset.panel);
      item.hidden = !panel || panel.hidden;
    }
    $('#paramsToRestart').hidden = $('#restartPanel').hidden;
    // 之前想要的小节现在加载出来了 → 补切过去
    const want = settingsSections().find((s) => s.dataset.sec === state.settingsSec);
    if (want && !inHiddenAncestor(want) && !want.classList.contains('is-active') && state.view === 'settings') {
      showSettingsSection(state.settingsSec);
    }
  }

  function bindSettingsNav() {
    $('#settingsNav').addEventListener('click', (ev) => {
      const b = ev.target.closest('.snav-item');
      if (b) showSettingsSection(b.dataset.sec);
    });
    $('#paramsToRestart').addEventListener('click', () => showSettingsSection('restart'));
  }

  // ---------- hash 深链(#settings/params:组名) ----------

  function setViewHash() {
    let h = state.view;
    if (state.view === 'settings' && state.settingsSec) {
      const i = state.settingsSec.indexOf(':');
      h += i > -1
        ? '/' + state.settingsSec.slice(0, i) + ':' + encodeURIComponent(state.settingsSec.slice(i + 1))
        : '/' + encodeURIComponent(state.settingsSec);
    }
    history.replaceState(null, '', '#' + h);
  }

  function applyHash() {
    let raw;
    try { raw = decodeURIComponent(location.hash.slice(1)); } catch (_) { return false; }
    if (!raw) return false;
    const slash = raw.indexOf('/');
    let view = slash > -1 ? raw.slice(0, slash) : raw;
    if (view === 'cmds') view = 'gm'; // 旧深链兼容
    if (!VIEWS.has(view)) return false;
    const sec = slash > -1 ? raw.slice(slash + 1) : '';
    showView(view, sec || undefined);
    return true;
  }

  // ---------- 主题(浅色 / 深色 / 跟随系统) ----------
  // 首屏主题由 <head> 内联脚本按 localStorage 写好 data-theme(避免闪烁),
  // 这里负责:顶栏三态开关的点击、按钮状态同步、auto 模式跟随系统变化。

  const THEME_KEY = 'wow-llm-theme';
  const THEME_PREFS = ['auto', 'light', 'dark'];

  function themePref() {
    const p = document.documentElement.dataset.themePref;
    return THEME_PREFS.includes(p) ? p : 'light';
  }

  function applyThemePref(pref) {
    const root = document.documentElement;
    const dark = pref === 'dark' ||
      (pref === 'auto' && window.matchMedia && matchMedia('(prefers-color-scheme: dark)').matches);
    root.dataset.theme = dark ? 'dark' : 'light';
    root.dataset.themePref = pref;
    for (const b of document.querySelectorAll('#themeSwitch button[data-theme-pref]')) {
      const on = b.dataset.themePref === pref;
      b.classList.toggle('is-on', on);
      b.setAttribute('aria-pressed', on ? 'true' : 'false');
    }
  }

  function bindTheme() {
    for (const b of document.querySelectorAll('#themeSwitch button[data-theme-pref]')) {
      b.addEventListener('click', () => {
        const pref = b.dataset.themePref;
        try { localStorage.setItem(THEME_KEY, pref); } catch (_) { /* 记不住就算了 */ }
        applyThemePref(pref);
      });
    }
    // auto 模式下系统主题变了要跟着变
    if (window.matchMedia) {
      matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
        if (themePref() === 'auto') applyThemePref('auto');
      });
    }
    applyThemePref(themePref()); // 只同步按钮状态;主题本身内联脚本已定
  }

  // ---------- 关于弹窗 ----------

  function bindAbout() {
    const dlg = $('#aboutDialog');
    const close = () => { if (dlg.close) dlg.close(); else dlg.removeAttribute('open'); };
    $('#aboutBtn').addEventListener('click', () => {
      if (typeof dlg.showModal === 'function') dlg.showModal();
      else dlg.setAttribute('open', '');
    });
    $('#aboutClose').addEventListener('click', close);
    // 点 backdrop 关闭(dialog 本体 padding 为 0,点到的就是 dialog 自己)
    dlg.addEventListener('click', (ev) => { if (ev.target === dlg) close(); });
  }

  // ---------- 视图切换 ----------

  function showView(name, sec) {
    state.view = name;
    for (const tab of $('#tabs').querySelectorAll('.tab')) {
      tab.classList.toggle('is-active', tab.dataset.view === name);
    }
    for (const s of document.querySelectorAll('.view')) {
      s.classList.toggle('is-active', s.id === 'view-' + name);
    }
    if (name === 'conversations') renderConversations();
    if (name === 'logs') renderLogs();
    if (name === 'bots' && (!botState.list || Date.now() - botState.at > BOTS_TTL_MS)) {
      pollBots();
    }
    if (name === 'bots') loadNames();
    if (name === 'gm') onShowGM();
    if (name === 'settings') {
      loadRestart();
      loadLevels();
      loadAHBot();
      loadParams();
      showSettingsSection(sec || state.settingsSec || 'basic');
    }
    setViewHash();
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
    bindSettingsNav();
    bindTheme();
    bindAbout();

    $('#botsRefresh').addEventListener('click', () => { pollBots(); loadNames(); });
    bindNames();
    bindRestart();
    bindLevelsParams();
    bindAHBot();
    loadRestart();
    loadLevels();
    loadAHBot();
    loadParams();
    bindGM();
    document.querySelector('#view-gm').addEventListener('click', async (ev) => {
      const c = ev.target.closest('code.cmd');
      if (!c) return;
      const text = c.textContent.split('  /  ')[0].trim();
      const ok = await copyText(text);
      if (!ok) return;
      c.classList.add('copied');
      // 给个可见反馈：原来的短暂变色太不明显,顺便显示「已复制」
      let tip = c.querySelector('.cmd-copied');
      if (!tip) { tip = el('span', 'cmd-copied', '已复制 ✓'); c.appendChild(tip); }
      tip.hidden = false;
      clearTimeout(c._copyTimer);
      c._copyTimer = setTimeout(() => {
        c.classList.remove('copied');
        if (tip) tip.hidden = true;
      }, 1200);
    });

    // 标签页隐藏时暂停轮询，回来立即补一轮
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden) tick();
    });

    // 手动改 hash 也认(深链);hash 无效就纠正回当前视图
    window.addEventListener('hashchange', () => { if (!applyHash()) setViewHash(); });

    if (!applyHash()) showView('conversations');
    loadConfig();
    loadFullConfig();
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