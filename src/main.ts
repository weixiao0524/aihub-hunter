import {
  HunterService,
  events,
  type DashboardStatus,
  type KeyInfo,
  type KeySetup,
  type ProbeResult,
  type ProviderItem,
} from "./mygo";

const $ = <T extends HTMLElement>(sel: string) => document.querySelector<T>(sel)!;

type Mode = "bargain" | "stable" | "clean";
let currentMode: Mode = "bargain";
let currentStatus: DashboardStatus | null = null;
let currentResults: ProbeResult[] = [];
let currentHall: ProviderItem[] = [];
let currentWinner: ProbeResult | null = null;
function newView() {
  return { query: "", order: "default", expanded: new Set<number>() };
}
const views = { hall: newView(), results: newView() };
let isRunning = false;

function esc(s: string | undefined | null): string {
  return String(s ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

/** The message of whatever a bound call rejected with. */
const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));

const icon = (name: string) => `<svg class="icon" aria-hidden="true"><use href="#i-${name}"/></svg>`;

function toast(msg: string, type: "ok" | "err" | "info" = "info") {
  const box = $("#toast-container");
  while (box.children.length >= 3) box.firstElementChild!.remove();
  const el = document.createElement("div");
  el.className = `toast ${type}`;
  el.innerHTML = icon(type === "ok" ? "check-circle" : type === "err" ? "x-circle" : "info");
  const text = document.createElement("span");
  text.textContent = msg;
  el.append(text);
  const dismiss = () => {
    el.classList.add("out");
    setTimeout(() => el.remove(), 200);
  };
  el.onclick = dismiss;
  box.append(el);
  setTimeout(dismiss, type === "err" ? 6500 : 4200);
}

const button = (id: string) => $<HTMLButtonElement>(id);
const input = (id: string) => $<HTMLInputElement>(id);
const settings = $<HTMLDialogElement>("#modal-settings");
const search = input("#search");
const sort = $<HTMLSelectElement>("#sort");
const rate = input("#input-max-rate");
const limit = input("#select-topn");
const historyCheck = input("#chk-include-bad");
const modes = { bargain: "成本优先", stable: "稳定优先", clean: "零注入优先" };
const HALL_LOADING = "正在加载候选渠道";
let tab: "hall" | "results" = "results";
let hallRequest = 0;
let hallState = "";
let hallTime = "";
let resultMode: Mode = currentMode;
let outcome = "";
let stopping = false;
let batch = false;
let switching = false;
let refreshing = false;
let booting = true;
let loggingIn = false;
let keysPrompted = false;
let connectionError = "";
let progressTotal = 0;
let lastAdded = 0;

type NoticeKind = "warn" | "info" | "err";
function notice(message = "", kind: NoticeKind = "warn") {
  $("#notice-text").textContent = message;
  $("#notice").className = `notice ${kind}${message ? "" : " hidden"}`;
  $("#notice-icon").setAttribute("href", kind === "info" ? "#i-info" : kind === "err" ? "#i-x-circle" : "#i-alert");
}
$("#notice-close").onclick = () => notice();

function setConn(state: "ok" | "err" | "") {
  for (const id of ["#conn-dot", "#side-dot", "#settings-dot"]) $(id).className = `dot ${state}`;
}

function updateControls() {
  const busy = isRunning || switching || loggingIn;
  const offline = !currentStatus?.connected;
  // Signed in but no keys chosen yet: browsing works, scanning and switching do not.
  const notReady = offline || !!currentStatus?.needKeys;
  document.body.classList.toggle("booting", booting);
  $("#sidebar").classList.toggle("is-locked", busy || refreshing);
  document.querySelectorAll<HTMLInputElement | HTMLButtonElement | HTMLSelectElement>(
    ".sidebar input, .sidebar select, .sidebar button, #btn-refresh-status"
  ).forEach(el => el.disabled = busy || refreshing);
  for (const id of ["#btn-auto-hunt", "#btn-scan-only"]) {
    button(id).disabled ||= notReady;
  }
  const main = currentStatus?.mainKey?.groupId;
  button("#probe-main").disabled = !main || busy || notReady || refreshing;
  button("#compare-open").disabled = busy || refreshing;
  $("#compare-open").classList.toggle("hidden", tab !== "results" || comparisonIds().length < 2);
  button("#btn-preview-hall").disabled = offline || refreshing || hallState === HALL_LOADING;
  // While a batch scan runs, "stop" takes the place of the start buttons.
  $("#btn-scan-only").classList.toggle("hidden", batch);
  $("#btn-auto-hunt").classList.toggle("hidden", batch);
  $("#btn-cancel").classList.toggle("hidden", !batch);
  button("#btn-cancel").disabled = stopping;
  $("#btn-cancel span").textContent = stopping ? "正在停止…" : "停止扫描";
  $("#progress-wrap").classList.toggle("hidden", !isRunning);
  const bound = !!currentWinner && currentWinner.gid === currentStatus?.mainKey?.groupId;
  $("#hero-switched").classList.toggle("hidden", !bound);
  button("#btn-switch-winner").disabled = busy || refreshing || notReady || bound;
  $("#btn-switch-winner").textContent = bound ? "已绑定" : "切换到此分组";
  $("#btn-refresh-status").classList.toggle("loading", refreshing);
}

function renderStatus(st: DashboardStatus) {
  currentStatus = st;
  booting = false;
  connectionError = st.connected ? "" : st.error || "请检查网络和连接设置";
  setConn(st.connected ? "ok" : "err");
  $("#connection").textContent = st.connected ? "已连接" : st.needLogin ? "未登录" : "未连接";
  $("#connection").title = connectionError;
  const key = st.mainKey;
  $("#main-binding").textContent = key ? key.groupCode : st.connected ? (st.needKeys ? "未选择 Key" : `Key #${st.mainKeyId}`) : "—";
  $("#main-binding").title = key ? `${key.name} · GID ${key.groupId} · ${key.rateMultiplier}×` : "";
  $("#main-meta").textContent = key ? `GID ${key.groupId} · 倍率 ${key.rateMultiplier}×` : "";
  $("#balance-val").textContent = st.connected ? "$" + st.balanceUsd.toFixed(2) : "—";
  const usage = st.connected && st.usage?.requestCount ? st.usage : null;
  $("#cache-val").textContent = usage ? usage.cacheHitPct.toFixed(1) + "%" : "—";
  $("#cache-meter").style.width = usage ? Math.min(100, Math.max(0, usage.cacheHitPct)) + "%" : "0";
  $("#ttft-val").textContent = usage ? (usage.ttftP50Ms / 1000).toFixed(2) + " s" : "—";
  $("#ttft-sub").textContent = usage ? `P90 ${(usage.ttftP90Ms / 1000).toFixed(2)} s · ${usage.requestCount} 次请求` : "";
  $("#settings-jwt-info").textContent = st.connected ? `登录有效至 ${st.expiresAt} · 自动续期` : connectionError;
  renderSettingsKeys();
  render();
  maybePromptKeys();
}

const scoreLevel = (s: number) => (s >= 85 ? "high" : s >= 65 ? "mid" : "low");

function renderHero(w: ProbeResult | null) {
  currentWinner = w;
  if (!w) return;
  const position = $("#hero-position");
  position.textContent = w.positionTag;
  position.dataset.tier = w.positionTier;
  $("#hero-name").textContent = w.code;
  $("#hero-rate").textContent = `${w.rate}×`;
  $("#hero-reason").textContent = `${modes[resultMode]} · 适合${w.bestFor}`;
  const chips: [string, string][] = [
    ["GID", String(w.gid)],
    ["音频", `${w.audioOk}/${w.audioTotal}`],
    ["disabled", `${w.disabledOk}/${w.disabledTotal}`],
    ["平均耗时", seconds(w.avgMs)],
    ["缓存", w.cacheStr || "—"],
    ["类型", w.zeroInjection ? "零注入" : "OAuth"],
  ];
  $("#hero-metrics").innerHTML = chips.map(([k, v]) => `<span class="chip">${k}<b>${esc(v)}</b></span>`).join("");
  const ring = $("#score-ring");
  ring.dataset.level = scoreLevel(w.score);
  ring.style.setProperty("--pct", String(Math.min(100, Math.max(0, w.score))));
  ring.setAttribute("aria-label", `综合分 ${w.score.toFixed(1)}`);
  $("#hero-score").textContent = w.score.toFixed(1);
}

function seconds(ms: number) {
  return ms > 0 ? (ms / 1000).toFixed(2) + " s" : "—";
}

function details(r: ProbeResult) {
  const calls = (r.calls || []).map(c => {
    // The bogus-effort control is expected to be rejected.
    const ok = c.tag === "CTRL-bogus" ? c.status !== "200" || !!c.err : c.ok;
    const body = c.err || `eff=${c.effort || "-"} in=${c.inTok ?? "—"} ${c.text || ""}`.trim();
    return `<div class="call ${ok ? "ok" : "bad"}">${icon(ok ? "check-circle" : "x-circle")}<b>${esc(c.tag)}</b><span>HTTP ${esc(c.status)}</span><span>${c.ms} ms</span><span class="msg" title="${esc(body)}">${esc(body)}</span></div>`;
  }).join("");
  const tile = (label: string, value: string, tone = "") => `<div${tone === "wide" ? ' class="wide"' : ""}><dt>${label}</dt><dd class="${tone}">${esc(value)}</dd></div>`;
  const audioOk = r.audioOk === r.audioTotal && r.audioTotal > 0;
  const disabledOk = r.disabledOk === r.disabledTotal && r.disabledTotal > 0;
  return `<div class="detail selectable">
    <p class="detail-lead"><strong>${r.passed ? "适合" : ""}${esc(r.bestFor)}</strong><span>${esc(r.positionReason)}</span><time class="detail-time">${esc(r.probedAt || "")}</time></p>
    <dl class="kv">
      ${tile("判定", r.verdict)}
      ${tile("音频通过", `${r.audioOk} / ${r.audioTotal}`, audioOk ? "ok" : "bad")}
      ${tile("disabled 通过", `${r.disabledOk} / ${r.disabledTotal}`, disabledOk ? "ok" : "bad")}
      ${tile("输入 tokens", `${r.inTokText} / ${r.inTokAudio}`)}
      ${tile("缓存", r.cacheStr || "—")}
      ${tile("近 1 小时成功率", `${Math.round(r.sr1h * 100)}%`)}
    </dl>
    ${calls ? `<div class="calls">${calls}</div>` : ""}
  </div>`;
}

function hallDetails(item: ProviderItem) {
  const tile = (label: string, value: string) => `<div><dt>${label}</dt><dd>${esc(value)}</dd></div>`;
  return `<div class="detail selectable">
    <dl class="kv">
      ${tile("口碑", `★ ${item.stars.toFixed(1)}`)}
      ${tile("评价数", `${item.votes} 票`)}
      ${tile("热度占比", `${item.popPct.toFixed(1)}%`)}
    </dl>
    <p class="detail-note">${esc(item.detail || "暂无简介")}</p>
  </div>`;
}

const hallTags: Record<string, [string, string]> = {
  GOOD: ["已知可用", "main"],
  BAD: ["历史异常", "bad"],
  NEW: ["新渠道", "muted"],
};

function row(item: ProbeResult | ProviderItem) {
  const { gid, code, rate } = item;
  const main = gid === currentStatus?.mainKey?.groupId;
  const tested = "passed" in item;
  const pick = tested && currentWinner?.gid === gid;
  const expanded = views[tab].expanded.has(gid);
  const disabled = isRunning || switching || refreshing || loggingIn || !currentStatus?.connected || !!currentStatus.needKeys;
  const failed = tested && !item.passed;

  const marks = (main ? `<span class="mini mini-main">当前</span>` : "") + (pick ? `<span class="mini mini-pick">推荐</span>` : "");
  let sub = `GID ${gid}`;
  if (!tested) {
    const [label, tone] = hallTags[item.tag] ?? [item.tag, "muted"];
    sub += ` <span class="mini mini-${tone}">${esc(label)}</span>`;
  }

  const cells = tested
    ? `<td><div class="tag-line"><span class="badge" data-tier="${esc(item.positionTier)}">${esc(item.positionTag)}</span>${item.passed ? `<small>${item.zeroInjection ? "零注入" : "OAuth"}</small>` : ""}</div></td>
       <td class="num">${rate}×</td>
       <td class="num c-time">${seconds(item.avgMs)}</td>
       <td>${item.passed
         ? `<div class="score"><span class="score-bar"><i data-level="${scoreLevel(item.score)}" style="width:${Math.min(100, Math.max(0, item.score))}%"></i></span><b>${item.score.toFixed(1)}</b></div>`
         : `<span class="dim">—</span>`}</td>`
    : `<td class="num">${rate}×</td>
       <td class="num">${Math.round(item.sr1h * 100)}% <span class="dim">/</span> ${item.hasPsr6 ? Math.round(item.psr6 * 100) + "%" : "—"}</td>
       <td class="num c-time">${seconds(item.ttftMs)} <span class="dim">/</span> ${Math.round(item.tps) || "—"}</td>
       <td class="num c-cache">${esc(item.cacheStr) || "—"}</td>`;

  const switchClass = pick && !main ? "btn-primary" : "btn-outline";
  const detail = expanded ? (tested ? details(item) : hallDetails(item)) : "";
  return `<tr class="result-row${main ? " is-main" : ""}${failed ? " is-failed" : ""}${gid === lastAdded ? " is-new" : ""}" data-gid="${gid}">
    <td><div class="name-cell">
      <button class="expand" aria-expanded="${expanded}" aria-label="${expanded ? "收起" : "展开"} ${esc(code)} 的详情" title="${expanded ? "收起详情" : "查看详情"}">${icon("chevron")}</button>
      <div class="name-text"><div class="name"><span title="${esc(code)}">${esc(code)}</span>${marks}</div><div class="sub mono">${sub}</div></div>
    </div></td>
    ${cells}
    <td><div class="row-actions">
      <button class="btn btn-ghost btn-sm probe" ${disabled ? "disabled" : ""}>${tested ? "重测" : "检测"}</button>
      <button class="btn ${switchClass} btn-sm switch" ${disabled || main ? "disabled" : ""}>${main ? "当前" : "切换"}</button>
    </div></td></tr>${detail ? `<tr class="detail-expand"><td colspan="6">${detail}</td></tr>` : ""}`;
}

const SKELETON = {
  results: `<tr class="skeleton-row" aria-hidden="true"><td><span class="bar w-lg"></span></td><td><span class="bar"></span></td><td><span class="bar w-sm"></span></td><td class="c-time"><span class="bar w-sm"></span></td><td><span class="bar"></span></td><td><span class="bar"></span></td></tr>`,
  hall: `<tr class="skeleton-row" aria-hidden="true"><td><span class="bar w-lg"></span></td><td><span class="bar w-sm"></span></td><td><span class="bar"></span></td><td class="c-time"><span class="bar"></span></td><td class="c-cache"><span class="bar w-sm"></span></td><td><span class="bar"></span></td></tr>`,
};

function empty(title: string, description: string, action = "", run?: () => void,
    opts: { step?: 1 | 2 | 3; secondary?: [string, () => void] } = {}) {
  $("#empty-title").textContent = title;
  $("#empty-description").textContent = description;
  const btn = button("#empty-action");
  btn.textContent = action;
  btn.classList.toggle("hidden", !run);
  btn.onclick = run ?? null;
  const secondary = button("#empty-secondary");
  secondary.classList.toggle("hidden", !opts.secondary);
  secondary.textContent = opts.secondary?.[0] ?? "";
  secondary.onclick = opts.secondary?.[1] ?? null;
  $("#empty-steps").classList.toggle("hidden", !opts.step);
  document.querySelectorAll<HTMLElement>("#empty-steps li").forEach(li => {
    const n = Number(li.dataset.step);
    li.className = n < (opts.step ?? 0) ? "done" : n === opts.step ? "current" : "todo";
    if (n === opts.step) li.setAttribute("aria-current", "step");
    else li.removeAttribute("aria-current");
  });
}

function render() {
  updateControls();
  const results = tab === "results";
  button("#empty-action").disabled = switching || refreshing;
  const source = results ? currentResults : currentHall;
  const query = search.value.trim().toLowerCase();
  const items = source.filter(r => !query || r.code.toLowerCase().includes(query) || String(r.gid).includes(query));
  const time = (r: ProbeResult | ProviderItem) => ("avgMs" in r ? r.avgMs : r.ttftMs) || Infinity;
  const score = (r: ProbeResult | ProviderItem) => "score" in r ? r.score : r.stars;
  if (sort.value === "rate") items.sort((a,b) => a.rate - b.rate);
  if (sort.value === "time") items.sort((a,b) => time(a) - time(b));
  if (sort.value === "score") items.sort((a,b) => score(b) - score(a));

  // Placeholders for channels that are still being checked, so the list fills in place.
  const pending = results && isRunning && batch && !query
    ? Math.max(0, (progressTotal || Number(limit.value)) - currentResults.length) : 0;
  const loadingHall = !results && hallState === HALL_LOADING && !!currentStatus?.connected && !source.length;
  const showResults = results && (items.length > 0 || pending > 0);
  const showHall = !results && (items.length > 0 || loadingHall);

  $("#count-results").textContent = String(currentResults.length);
  $("#count-hall").textContent = String(currentHall.length);
  $("#hero-card").classList.toggle("hidden", !results || !currentWinner || !!query);
  $("#btn-preview-hall").classList.toggle("hidden", results);
  $("#view-results").classList.toggle("hidden", !showResults);
  $("#view-hall").classList.toggle("hidden", !showHall);
  $("#empty").classList.toggle("hidden", showResults || showHall);
  $("#table-hint").classList.toggle("hidden", !items.length);
  search.disabled = sort.disabled = !source.length;
  $("#search-box").classList.toggle("has-value", !!search.value);
  $("#search-clear").classList.toggle("hidden", !search.value);

  if (items.length) {
    const summary = results ? `${modes[resultMode]} · ${currentResults.filter(r => r.passed).length} 个通过` : `${hallTime} · 候选数据未经本轮验证`;
    $("#summary").textContent = `${summary} · 显示 ${items.length} / ${source.length} · 点击行查看详情`;
  }
  if (showResults) $("#tbody-results").innerHTML = items.map(row).join("") + SKELETON.results.repeat(pending);
  else if (showHall) $("#tbody-hall").innerHTML = items.length ? items.map(row).join("") : SKELETON.hall.repeat(5);

  if (showResults || showHall) return;
  if (source.length) {
    empty("没有匹配的渠道", "请检查渠道名称。", "清除搜索", () => { search.value = ""; render(); });
  } else if (loggingIn) {
    empty("正在等待你登录", "请在弹出的 AIHub 窗口里完成登录，完成后这里会自动继续。没看到窗口？它可能在本窗口的后面。",
      "取消登录", () => void cancelLogin(), { step: 1 });
  } else if (refreshing || !currentStatus && !connectionError) {
    empty("正在连接 AIHub", "正在读取账户和分组信息。");
  } else if (currentStatus?.needLogin) {
    empty("登录你的 AIHub 账号", "点击下面的按钮，会弹出 AIHub 官网的登录窗口，像平时一样登录就行（账号密码、Linux.do 等都可以），不需要任何技术操作。",
      "登录 AIHub", () => void startLogin(), { step: 1, secondary: ["遇到问题？手动设置", openSettings] });
  } else if (!currentStatus?.connected) {
    empty("暂时连不上 AIHub", connectionError || "请检查网络后重试。", "重新连接", () => void loadStatus(),
      { secondary: ["连接设置", openSettings] });
  } else if (results && currentStatus.needKeys) {
    empty("选择要使用的 Key", "还差最后一步：告诉我哪个 Key 是你日常使用的、哪个专门用来测试。我会先帮你选好，你确认一下就行。",
      "选择 Key", () => void openKeys(), { step: 2 });
  } else if (!results) {
    empty(hallState || "暂无候选渠道", hallState ? "请检查扫描参数或连接设置，再点击刷新。" : "试试提高最高倍率，或调整推荐模式。");
  } else if (isRunning) {
    empty("正在检测渠道", "完成检测的渠道会显示在这里。");
  } else {
    empty(outcome || "开始第一次扫描", `${modes[currentMode]} · 最高 ${rate.value}× · 最多 ${limit.value} 个渠道。使用测试 Key，主 Key 分组保持不变。`,
      "开始扫描", () => void startHunt(false), { step: outcome ? undefined : 3 });
  }
}

function switchTab(next: typeof tab) {
  views[tab].query = search.value;
  views[tab].order = sort.value;
  tab = next;
  search.value = views[tab].query;
  sort.value = views[tab].order;
  sort.options[2]!.text = tab === "results" ? "耗时最短" : "首字最快";
  sort.options[3]!.text = tab === "results" ? "评分最高" : "口碑最高";
  document.querySelectorAll<HTMLButtonElement>(".tab-btn").forEach(b => {
    b.setAttribute("aria-selected", String(b.dataset.tab === tab));
  });
  render();
}

async function loadHallPreview() {
  const id = ++hallRequest;
  currentHall = [];
  hallState = HALL_LOADING;
  if (!rate.checkValidity()) hallState = "请填写 0.04 至 2 之间的倍率";
  render();
  if (!currentStatus?.connected || !rate.checkValidity()) return;
  try {
    const res = await HunterService.fetchHall(currentMode, rate.valueAsNumber, historyCheck.checked);
    if (id !== hallRequest) return;
    currentHall = res.items || [];
    hallTime = res.fetchedAt || "刚刚更新";
    hallState = "";
    if (res.hallProbeBlank) toast("暂无探针缓存，已按近一小时流量排序");
  } catch (e) {
    if (id !== hallRequest) return;
    hallState = "候选渠道加载失败";
    toast(String(e), "err");
  }
  render();
}

async function loadStatus() {
  if (refreshing) return;
  refreshing = true;
  render();
  try {
    renderStatus(await HunterService.getStatus());
  } catch (e) {
    currentStatus = null;
    booting = false;
    connectionError = String(e);
    $("#connection").textContent = "连接失败";
    setConn("err");
    for (const id of ["main-binding","balance-val","cache-val","ttft-val"]) $("#" + id).textContent = "—";
    for (const id of ["main-meta", "ttft-sub"]) $("#" + id).textContent = "";
    $("#cache-meter").style.width = "0";
    $("#settings-jwt-info").textContent = connectionError;
  } finally {
    refreshing = false;
    render();
  }
  void loadHallPreview();
}

const comparison = $<HTMLDialogElement>("#compare");
const baseline = $<HTMLSelectElement>("#baseline");
const target = $<HTMLSelectElement>("#target");

/** Clicking the dimmed area outside a dialog dismisses it. */
function closeOnBackdrop(dialog: HTMLDialogElement) {
  dialog.addEventListener("click", e => {
    if (e.target === dialog) dialog.close();
  });
}
closeOnBackdrop(comparison);

function comparisonIds() {
  const main = currentStatus?.mainKey?.groupId;
  const ids = new Set(currentResults.map(r => r.gid));
  if (main) ids.add(main);
  return [...ids];
}

function getMeasurement(gid: number) {
  return currentResults.find(r => r.gid === gid);
}

function showComparison(left?: number, right?: number) {
  const ids = comparisonIds();
  if (ids.length < 2) return;
  const main = currentStatus?.mainKey;
  const recommended = currentWinner?.gid;
  const first = left ?? (main?.groupId || ids[0]!);
  const second = right ?? (recommended && recommended !== first ? recommended : ids.find(id => id !== first)!);
  const options = ids.map(id => {
    const name = getMeasurement(id)?.code ?? main?.groupCode;
    const tag = id === main?.groupId ? "当前 · " : id === recommended ? "推荐 · " : "";
    return `<option value="${id}">${tag}${esc(name)} (#${id})</option>`;
  }).join("");
  baseline.innerHTML = target.innerHTML = options;
  baseline.value = String(first);
  target.value = String(second);
  renderComparison();
  comparison.showModal();
}

function renderComparison() {
  const left = Number(baseline.value);
  const right = Number(target.value);
  const a = getMeasurement(left);
  const b = getMeasurement(right);
  const main = currentStatus?.mainKey;
  const multiplier = (id: number, r?: ProbeResult) =>
    (id === main?.groupId ? main.rateMultiplier : 0) || r?.rate || 0;
  const lRate = multiplier(left, a);
  const rRate = multiplier(right, b);
  const line = (label: string, x: string, y: string, diff = 0) =>
    `<tr><th scope="row">${label}</th><td class="${diff > 0 ? "better" : ""}">${esc(x)}</td><td class="${diff < 0 ? "better" : ""}">${esc(y)}</td></tr>`;
  const metric = (label: string, format: (r: ProbeResult) => string, diff = 0) =>
    line(label, a ? format(a) : "—", b ? format(b) : "—", diff);
  const canCompare = a?.passed && b?.passed;
  $("#comparison").innerHTML = [
    line("检测结果", a?.positionTag ?? "未检测", b?.positionTag ?? "未检测"),
    line("倍率", lRate ? lRate + "×" : "—", rRate ? rRate + "×" : "—", lRate && rRate ? rRate - lRate : 0),
    metric("综合评分", r => r.passed ? r.score.toFixed(1) : "—", canCompare ? a.score - b.score : 0),
    metric("平均耗时", r => seconds(r.avgMs), canCompare && a.avgMs && b.avgMs ? b.avgMs - a.avgMs : 0),
    metric("缓存命中率", r => r.cacheStr || "—"),
    metric("近 1 小时成功率", r => r.sr1h > 0 ? (r.sr1h * 100).toFixed(1) + "%" : "—"),
    metric("音频通过", r => `${r.audioOk} / ${r.audioTotal}`),
    metric("disabled 通过", r => `${r.disabledOk} / ${r.disabledTotal}`),
    metric("注入类型", r => !r.passed ? "—" : r.zeroInjection ? "零注入" : "OAuth"),
    metric("检测时间", r => r.probedAt || "—"),
  ].join("");
  const notes = [modes[resultMode]];
  if (lRate && rRate) {
    const pct = Math.abs(rRate / lRate - 1) * 100;
    notes.push(!pct ? "两侧倍率相同" : `右侧倍率比左侧${rRate < lRate ? "低" : "高"} ${pct.toFixed(1)}%`);
  }
  if (canCompare && a.avgMs && b.avgMs && a.avgMs !== b.avgMs) {
    notes.push(`右侧平均耗时${b.avgMs < a.avgMs ? "少" : "多"} ${Math.abs(a.avgMs - b.avgMs)} ms`);
  }
  if (!a || !b) notes.push("当前分组尚未检测，手动检测会使用测试 Key");
  $("#comparison-note").textContent = notes.join(" · ");
  $("#compare-probe").classList.toggle("hidden", !!a && !!b);
  button("#compare-switch").disabled = !b || right === main?.groupId || !currentStatus?.connected;
  $("#compare-switch").textContent = right === main?.groupId ? "右侧已绑定" : "切换到右侧渠道";
  for (const option of baseline.options) option.disabled = option.value === target.value;
  for (const option of target.options) option.disabled = option.value === baseline.value;
}

$("#compare-open").onclick = () => showComparison();
$("#swap-pair").onclick = () => {
  const old = baseline.value;
  baseline.value = target.value;
  target.value = old;
  renderComparison();
};
$("#compare-close").onclick = () => comparison.close();
baseline.onchange = target.onchange = renderComparison;
$("#compare-switch").onclick = async () => {
  const selected = getMeasurement(Number(target.value));
  if (!selected) return;
  comparison.close();
  await doSwitchMain(selected);
};
$("#compare-probe").onclick = async () => {
  const gid = currentStatus?.mainKey?.groupId;
  if (!gid) return;
  const left = Number(baseline.value);
  const right = Number(target.value);
  comparison.close();
  await probeSingle(gid, resultMode);
  if (getMeasurement(gid) && !document.querySelector("dialog[open]")) showComparison(left, right);
};

function confirmSwitch(target?: ProbeResult | ProviderItem) {
  const dialog = $<HTMLDialogElement>("#confirm");
  const key = currentStatus?.mainKey;
  $("#confirm-from").textContent = key ? key.groupCode : "未知分组";
  $("#confirm-from-meta").textContent = key ? `GID ${key.groupId} · ${key.rateMultiplier}×` : "";
  if (target) {
    $("#confirm-to-label").textContent = "目标分组";
    $("#confirm-to").textContent = target.code;
    $("#confirm-to-meta").textContent = `GID ${target.gid} · ${target.rate || "未知"}×`;
  } else {
    $("#confirm-to-label").textContent = "扫描条件";
    $("#confirm-to").textContent = modes[currentMode];
    $("#confirm-to-meta").textContent = `最高 ${rate.value}× · 最多 ${limit.value} 个`;
  }
  const [tone, message] =
    !target ? ["info", "扫描结束后将自动绑定推荐渠道。没有推荐时保持原分组。"] :
    !("passed" in target) ? ["warn", "此操作将跳过检测，直接更改主 Key 分组。"] :
    !target.passed ? ["bad", "该渠道未通过检测，切换后可能影响正常请求。"] :
    ["info", "后续使用主 Key 的请求将由新分组处理。"];
  const callout = $("#confirm-warning");
  callout.className = `callout ${tone === "info" ? "" : tone}`;
  callout.querySelector("use")!.setAttribute("href", tone === "info" ? "#i-info" : "#i-alert");
  callout.querySelector("span")!.textContent = message;
  $("#confirm-title").textContent = target ? "切换主 Key 分组？" : "扫描并自动切换？";
  $("#confirm-ok").textContent = target ? "确认切换" : "确认并开始";
  return new Promise<boolean>(resolve => {
    const finish = (confirmed: boolean) => {
      dialog.onsubmit = dialog.oncancel = dialog.onclick = null;
      dialog.close();
      resolve(confirmed);
    };
    dialog.onsubmit = event => {
      event.preventDefault();
      finish(event.submitter === $("#confirm-ok"));
    };
    dialog.oncancel = event => {
      event.preventDefault();
      finish(false);
    };
    dialog.onclick = event => {
      if (event.target === dialog) finish(false);
    };
    dialog.showModal();
  });
}

async function doSwitchMain(target: ProbeResult | ProviderItem) {
  if (switching || isRunning || loggingIn || currentStatus?.needKeys || !await confirmSwitch(target)) return;
  switching = true;
  notice("正在切换主 Key 分组…", "info");
  render();
  try {
    const key = await HunterService.switchMainKey(target.gid);
    if (!key) throw new Error("未收到分组信息，请刷新确认");
    notice();
    toast(`已切换至 ${key.groupCode} · ${key.rateMultiplier}×`, "ok");
    await loadStatus();
  } catch (e) {
    notice("切换失败，请刷新确认当前分组。" + String(e), "err");
  } finally {
    switching = false;
    render();
  }
}

function beginScan(message: string, multiple: boolean, mode = currentMode) {
  isRunning = true;
  stopping = false;
  batch = multiple;
  outcome = "";
  progressTotal = multiple ? Number(limit.value) : 0;
  notice();
  if (multiple || resultMode !== mode) {
    currentResults = [];
    views.results = newView();
    if (tab === "results") {
      search.value = "";
      sort.value = "default";
    }
  }
  resultMode = mode;
  if (multiple || !currentResults.length) renderHero(null);
  $("#progress-text").textContent = message;
  $("#progress-count").textContent = multiple ? "0/" + limit.value : "单渠道";
  $("#progress-fill").style.width = multiple ? "0%" : "100%";
  $("#progress-fill").classList.toggle("single", !multiple);
  switchTab("results");
  if (multiple) $("#main").scrollTo({ top: 0, behavior: "smooth" });
}

function endScan() {
  isRunning = batch = stopping = false;
  render();
}

const byRank = (a: ProbeResult, b: ProbeResult) => Number(b.passed) - Number(a.passed) || b.score - a.score;

async function startHunt(autoSwitch: boolean) {
  if (isRunning || switching || refreshing || loggingIn || !currentStatus?.connected || currentStatus.needKeys || !rate.reportValidity()) return;
  if (autoSwitch && !await confirmSwitch()) return;
  beginScan("正在获取最新候选渠道…", true);
  try {
    const summary = await HunterService.runHunt({
      mode: currentMode, maxRate: rate.valueAsNumber, topN: Number(limit.value),
      includeBad: historyCheck.checked, autoSwitch, timeoutSec: 18,
    });
    currentResults = summary.results || [];
    if (summary.autoSwitched && summary.switchedKey) {
      renderHero(summary.recommended ?? null);
      toast("主 Key 已切换至 " + summary.switchedKey.groupCode, "ok");
      await loadStatus();
    } else if (stopping) {
      outcome = "扫描已停止";
      notice("扫描已停止，已保留返回的检测结果。", "info");
    } else {
      renderHero(summary.recommended ?? null);
      if (!summary.recommended) {
        outcome = "本轮没有匹配的推荐";
        notice(summary.recommendReason || "没有通过检测的渠道，请调整扫描条件。");
      } else if (autoSwitch) {
        notice("扫描完成，自动切换未确认。请刷新查看当前分组。");
      } else {
        toast(`扫描完成 · ${summary.passedCount} / ${summary.totalProbed} 个通过`, "ok");
      }
    }
  } catch (e) {
    currentResults.sort(byRank);
    outcome = stopping ? "扫描已停止" : "扫描未完成";
    if (stopping) notice(outcome, "info");
    else notice(`扫描失败，请检查连接后重试。${e}`, "err");
  } finally {
    endScan();
  }
}

async function probeSingle(gid: number, mode = currentMode) {
  if (isRunning || switching || refreshing || loggingIn || !currentStatus?.connected || currentStatus.needKeys) return;
  beginScan(`正在检测 GID ${gid}…`, false, mode);
  try {
    const res = await HunterService.probeOne(gid, mode);
    currentResults = [res, ...currentResults.filter(x => x.gid !== gid)];
    if (currentWinner?.gid === gid) renderHero(null);
    const query = search.value.trim().toLowerCase();
    if (query && !res.code.toLowerCase().includes(query) && !String(gid).includes(query)) search.value = "";
    toast(`${res.code} · ${res.positionTag}`, res.passed ? "ok" : "err");
  } catch (e) {
    outcome = "检测未完成";
    notice(`GID ${gid} 检测失败。${e}`, "err");
  } finally {
    endScan();
  }
}

events.huntProgress.on(ev => {
  if (!batch || stopping) return;
  $("#progress-text").textContent = ev.latest ? `${ev.latest.code} · ${ev.latest.positionTag}` : ev.message;
  if (ev.phase === "switching" || ev.phase === "done") {
    batch = false;
    updateControls();
  }
  if (ev.total > 0) {
    progressTotal = ev.total;
    const done = ev.phase === "probing" ? ev.current - 1 : ev.current;
    $("#progress-count").textContent = `${done}/${ev.total}`;
    $("#progress-fill").style.width = Math.min(100, Math.max(0, 100 * done / ev.total)) + "%";
  }
  if (ev.phase === "result" && ev.latest) {
    // Keep arrival order while scanning so rows do not jump; the final ranking arrives with the summary.
    currentResults = [...currentResults.filter(x => x.gid !== ev.latest!.gid), ev.latest];
    lastAdded = ev.latest.gid;
    render();
    lastAdded = 0;
  }
});

const defaultRates = { bargain: 0.145, stable: 0.25, clean: 0.22 };
const preferenceKey = "hunter.scan.v1";
const preferences = new Map<Mode, { rate: number; limit: string; history: boolean }>();
const topnGroup = $("#topn-group");

function syncTopN() {
  topnGroup.querySelectorAll<HTMLButtonElement>("button").forEach(b => {
    b.setAttribute("aria-checked", String(b.dataset.n === limit.value));
  });
}

function restorePreferences() {
  try {
    const saved = JSON.parse(localStorage.getItem(preferenceKey) || "{}");
    for (const mode of Object.keys(modes) as Mode[]) {
      if (saved.mode === mode) currentMode = mode;
      const pref = saved.profiles?.[mode];
      if (!pref || typeof pref.rate !== "number" || pref.rate < 0.04 || pref.rate > 2 ||
          !["4", "6", "8", "10"].includes(pref.limit) || typeof pref.history !== "boolean") continue;
      preferences.set(mode, { rate: pref.rate, limit: pref.limit, history: pref.history });
    }
  } catch {
    // Keep the defaults when the web view has no persistent storage.
  }
}

function savePreferences() {
  if (!rate.checkValidity()) return;
  preferences.set(currentMode, { rate: rate.valueAsNumber, limit: limit.value, history: historyCheck.checked });
  try {
    localStorage.setItem(preferenceKey, JSON.stringify({ mode: currentMode, profiles: Object.fromEntries(preferences) }));
  } catch {
    toast("本次参数仅在当前窗口生效");
  }
}

function applyMode(mode: Mode) {
  currentMode = mode;
  const pref = preferences.get(mode);
  rate.value = String(pref?.rate ?? defaultRates[mode]);
  limit.value = pref?.limit ?? "6";
  historyCheck.checked = pref?.history ?? false;
  syncTopN();
  document.querySelectorAll<HTMLButtonElement>(".mode").forEach(btn => {
    btn.setAttribute("aria-checked", String(btn.dataset.mode === mode));
  });
}

restorePreferences();
applyMode(currentMode);
document.querySelectorAll<HTMLButtonElement>(".mode").forEach(btn => {
  btn.onclick = () => {
    if (btn.dataset.mode === currentMode) return;
    applyMode(btn.dataset.mode as Mode);
    savePreferences();
    void loadHallPreview();
  };
});
topnGroup.querySelectorAll<HTMLButtonElement>("button").forEach(btn => {
  btn.onclick = () => {
    if (btn.dataset.n === limit.value) return;
    limit.value = btn.dataset.n!;
    syncTopN();
    savePreferences();
    render();
  };
});
$("#reset-mode").onclick = () => {
  preferences.delete(currentMode);
  applyMode(currentMode);
  savePreferences();
  toast(modes[currentMode] + "已恢复默认参数");
  void loadHallPreview();
};
$("#probe-main").onclick = () => {
  const gid = currentStatus?.mainKey?.groupId;
  if (gid) void probeSingle(gid);
};
document.querySelectorAll<HTMLButtonElement>(".tab-btn").forEach(btn => {
  btn.onclick = () => switchTab(btn.dataset.tab as typeof tab);
});
rate.onchange = historyCheck.onchange = () => { savePreferences(); void loadHallPreview(); };
search.oninput = sort.onchange = render;
$("#search-clear").onclick = () => {
  search.value = "";
  render();
  search.focus();
};
document.addEventListener("keydown", event => {
  if (event.isComposing || document.querySelector("dialog[open]")) return;
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "f" && !search.disabled) {
    event.preventDefault();
    search.focus();
    search.select();
  } else if ((event.metaKey || event.ctrlKey) && event.key === "Enter") {
    event.preventDefault();
    void startHunt(false);
  } else if (event.key === "Escape" && event.target === search) {
    event.preventDefault();
    search.value = "";
    render();
    search.blur();
  }
});
$("#btn-auto-hunt").onclick = () => void startHunt(true);
$("#btn-scan-only").onclick = () => void startHunt(false);
$("#btn-preview-hall").onclick = () => void loadHallPreview();
$("#btn-refresh-status").onclick = () => void loadStatus();
$("#btn-switch-winner").onclick = () => currentWinner && void doSwitchMain(currentWinner);
$("#btn-cancel").onclick = async () => {
  stopping = true;
  updateControls();
  try {
    if (!await HunterService.cancelHunt()) stopping = false;
  } catch (e) {
    stopping = false;
    toast("停止失败。" + String(e), "err");
  }
  updateControls();
};
$(".table-card").addEventListener("click", e => {
  const el = e.target as HTMLElement;
  const tr = el.closest<HTMLTableRowElement>("tr[data-gid]");
  if (!tr) return;
  const gid = Number(tr.dataset.gid);
  const item = (tab === "results" ? currentResults : currentHall).find(x => x.gid === gid);
  if (!item) return;
  if (el.closest(".switch")) return void doSwitchMain(item);
  if (el.closest(".probe")) return void probeSingle(gid);
  if (views[tab].expanded.has(gid)) views[tab].expanded.delete(gid);
  else views[tab].expanded.add(gid);
  render();
  if (el.closest(".expand")) $("#tbody-" + tab + " tr[data-gid='" + gid + "'] .expand").focus({ preventScroll: true });
});

/** Everything tied to the previous account (results, candidates, recommendation) is dropped. */
function resetForNewAccount() {
  currentResults = [];
  currentHall = [];
  renderHero(null);
  notice();
  outcome = "";
  views.results = newView();
  views.hall = newView();
  search.value = "";
  sort.value = "default";
  keysPrompted = false;
  ++hallRequest;
}

// ── Sign in: the website's own login page in a window, no tokens to find by hand ──────────
async function startLogin() {
  if (loggingIn || isRunning || switching) return;
  loggingIn = true;
  // Signed out, the empty state already explains the waiting; only a re-login from Settings needs this.
  if (currentStatus?.connected) notice("请在弹出的 AIHub 登录窗口里完成登录…", "info");
  render();
  try {
    const res = await HunterService.loginWithBrowser();
    if (res.signedIn) {
      resetForNewAccount();
      notice();
      toast("登录成功", "ok");
      renderStatus(res.status);
      void loadHallPreview();
    } else {
      notice("没有完成登录。需要时可以再点一次「登录 AIHub」。", "info");
    }
  } catch (e) {
    notice(`登录没有完成：${errText(e)}`, "err");
  } finally {
    loggingIn = false;
    render();
  }
}

async function cancelLogin() {
  try {
    await HunterService.cancelLogin();
  } catch (e) {
    toast("取消失败：" + errText(e), "err");
  }
}

// ── Keys: pick by name, never by ID ───────────────────────────────────────────────────────────────
const keysDialog = $<HTMLDialogElement>("#keys");
const keyMain = $<HTMLSelectElement>("#key-main");
const keyTest = $<HTMLSelectElement>("#key-test");
let keySetup: KeySetup | null = null;
closeOnBackdrop(keysDialog);

function setKeysBusy(busy: boolean) {
  for (const el of keysDialog.querySelectorAll<HTMLButtonElement | HTMLSelectElement>("select, button")) el.disabled = busy;
  if (!busy) syncKeys();
}

async function openKeys() {
  if (keysDialog.open) return;
  $("#keys-error").textContent = "";
  keysDialog.showModal();
  await loadKeySetup();
}

async function loadKeySetup() {
  keyMain.innerHTML = keyTest.innerHTML = "";
  $("#keys-more").classList.add("hidden");
  $("#keys-test-warn").classList.add("hidden");
  showKeysHint("正在读取你的 Key…", "info");
  setKeysBusy(true);
  try {
    keySetup = await HunterService.detectKeys();
    renderKeys(keySetup);
  } catch (e) {
    keySetup = null;
    showKeysHint("没能读取你的 Key 列表。", "warn");
    $("#keys-error").textContent = errText(e);
  } finally {
    setKeysBusy(false);
    for (const id of ["#keys-reload", "#keys-cancel", "#keys-close"]) button(id).disabled = false;
  }
}

function showKeysHint(message: string, tone: "info" | "warn") {
  const hint = $("#keys-hint");
  hint.className = `callout ${tone === "warn" ? "warn" : ""}`;
  hint.querySelector("use")!.setAttribute("href", tone === "warn" ? "#i-alert" : "#i-info");
  hint.querySelector("span")!.textContent = message;
}

function renderKeys(setup: KeySetup) {
  const label = (k: { name: string; maskedKey: string; groupCode: string; usageCount: number }) =>
    [k.name || "未命名", k.maskedKey, k.groupCode || "未绑定分组", k.usageCount > 0 ? "有使用记录" : ""].filter(Boolean).join(" · ");
  const options = `<option value="">${setup.keys.length ? "请选择…" : "（没有可用的 Key）"}</option>` +
    setup.keys.map(k => `<option value="${k.id}">${esc(label(k))}</option>`).join("");
  keyMain.innerHTML = keyTest.innerHTML = options;
  keyMain.value = setup.mainKeyId ? String(setup.mainKeyId) : "";
  keyTest.value = setup.testKeyId ? String(setup.testKeyId) : "";
  showKeysHint(setup.message, setup.confident ? "info" : "warn");
  $("#keys-more").classList.toggle("hidden", !setup.needMoreKeys);
}

/** Keep the two pickers consistent and only allow saving a safe pair. */
function syncKeys() {
  const main = keyMain.value;
  const test = keyTest.value;
  for (const o of keyMain.options) o.disabled = !!o.value && o.value === test;
  for (const o of keyTest.options) o.disabled = !!o.value && o.value === main;
  const picked = keySetup?.keys.find(k => String(k.id) === test);
  $("#keys-test-warn").classList.toggle("hidden", !(picked && picked.usageCount > 0 && !picked.looksLikeTest));
  button("#keys-save").disabled = !(main && test && main !== test);
}
keyMain.onchange = keyTest.onchange = syncKeys;

$("#keys-reload").onclick = () => void loadKeySetup();
$("#keys-open-site").onclick = () => void HunterService.openSite().catch(e => toast("打开失败：" + errText(e), "err"));
$("#keys-close").onclick = $("#keys-cancel").onclick = () => keysDialog.close();
$("#keys-save").onclick = async () => {
  const main = Number(keyMain.value);
  const test = Number(keyTest.value);
  if (!main || !test || main === test) return;
  $("#keys-error").textContent = "";
  setKeysBusy(true);
  try {
    const st = await HunterService.selectKeys(main, test);
    keysDialog.close();
    renderStatus(st);
    toast("已保存 Key 的选择", "ok");
  } catch (e) {
    $("#keys-error").textContent = errText(e);
  } finally {
    setKeysBusy(false);
  }
};

/** Right after signing in, offer the key choice once instead of leaving an empty screen. */
function maybePromptKeys() {
  if (keysPrompted || !currentStatus?.connected || !currentStatus.needKeys || document.querySelector("dialog[open]")) return;
  keysPrompted = true;
  void openKeys();
}

// ── Connection settings ──────────────────────────────────────────────────────────────────────────────
function renderSettingsKeys() {
  const st = currentStatus;
  const line = (label: string, key?: KeyInfo) =>
    `<span>${label}：${key ? `${esc(key.name || "未命名")} · ${esc(key.groupCode || "未绑定分组")}` : "尚未选择"}</span>`;
  $("#settings-keys-info").innerHTML = st?.connected ? line("日常使用", st.mainKey) + line("专用测试", st.testKey) : "登录后可以选择";
  $("#settings-dot").className = "dot " + (st?.connected ? "ok" : st ? "err" : "");
  button("#btn-change-keys").disabled = !st?.connected;
}

function openSettings() {
  $("#settings-error").textContent = "";
  renderSettingsKeys();
  settings.showModal();
}
settings.onclose = () => {
  input("#set-refresh-token").value = "";
  $<HTMLDetailsElement>("#advanced").open = false;
};
$("#btn-settings").onclick = openSettings;
$("#btn-close-settings").onclick = $("#btn-cancel-settings").onclick = () => settings.close();
$("#btn-relogin").onclick = () => {
  settings.close();
  void startLogin();
};
$("#btn-change-keys").onclick = () => {
  settings.close();
  void openKeys();
};

/** Runs one of the advanced actions with the dialog locked, and reports failure in place. */
async function settingsAction(run: () => Promise<DashboardStatus>, done: (st: DashboardStatus) => void) {
  const controls = settings.querySelectorAll<HTMLInputElement | HTMLButtonElement>("input,button");
  controls.forEach(el => el.disabled = true);
  settings.oncancel = e => e.preventDefault();
  $("#settings-error").textContent = "";
  $("#settings-jwt-info").textContent = "正在验证…";
  $("#settings-dot").className = "dot";
  try {
    done(await run());
  } catch (e) {
    $("#settings-error").textContent = errText(e);
    $("#settings-jwt-info").textContent = currentStatus?.connected ? `登录有效至 ${currentStatus.expiresAt} · 自动续期` : connectionError || "未登录";
    renderSettingsKeys();
  } finally {
    controls.forEach(el => el.disabled = false);
    settings.oncancel = null;
    renderSettingsKeys();
  }
}
$("#btn-save-settings").onclick = () => {
  const token = input("#set-refresh-token").value.trim();
  if (!token) {
    $("#settings-error").textContent = "请先粘贴 refresh_token。";
    return;
  }
  void settingsAction(() => HunterService.saveSettings({ refreshToken: token, mainKeyId: 0, testKeyId: 0 }), st => {
    resetForNewAccount();
    if (st.connected) {
      settings.close();
      toast("已验证并保存", "ok");
      void loadHallPreview();
    }
    renderStatus(st);
  });
};
$("#btn-force-refresh").onclick = () => void settingsAction(() => HunterService.refreshAuth(), st => {
  renderStatus(st);
  if (st.connected) void loadHallPreview();
});
void loadStatus();
