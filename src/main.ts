import {
  HunterService,
  events,
  type DashboardStatus,
  type HuntSummary,
  type ProbeResult,
  type ProviderItem,
} from "./mygo";

const $ = <T extends HTMLElement>(sel: string) => document.querySelector<T>(sel)!;

let currentMode: "bargain" | "stable" | "clean" = "bargain";
let currentStatus: DashboardStatus | null = null;
let currentResults: ProbeResult[] = [];
let currentHall: ProviderItem[] = [];
let currentWinner: ProbeResult | null = null;
let expandedGids = new Set<number>();
let isRunning = false;

function esc(s: string | undefined | null): string {
  return String(s ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function toast(msg: string, type: "ok" | "err" | "info" = "info") {
  const el = document.createElement("div");
  el.className = `toast ${type}`;
  el.textContent = msg;
  $("#toast-container").appendChild(el);
  setTimeout(() => el.remove(), 4200);
}

function setRunning(running: boolean) {
  isRunning = running;
  ($<HTMLButtonElement>("#btn-auto-hunt")).disabled = running;
  ($<HTMLButtonElement>("#btn-scan-only")).disabled = running;
  ($<HTMLButtonElement>("#btn-probe-one")).disabled = running;
  $("#btn-cancel").classList.toggle("hidden", !running);
  $("#progress-wrap").classList.toggle("hidden", !running);
}

function switchTab(tab: "results" | "hall") {
  document.querySelectorAll<HTMLButtonElement>(".tab-btn").forEach((b) => {
    b.classList.toggle("active", b.dataset.tab === tab);
  });
  $("#view-results").classList.toggle("hidden", tab !== "results");
  $("#view-hall").classList.toggle("hidden", tab !== "hall");
  $("#table-hint").textContent =
    tab === "results" ? "点击任意行可展开底层音频 / disabled 探针明细" : "实时 AIHub 大厅筛选结果（未跑双探针前仅供参考）";
}

function renderStatus(st: DashboardStatus) {
  currentStatus = st;
  const dot = $("#conn-dot");
  dot.className = "dot " + (st.connected ? "ok" : "err");

  if (!st.connected) {
    $("#main-binding").textContent = st.error ? `未连接：${st.error.slice(0, 28)}` : "未连接";
    $("#balance-val").textContent = "--";
    $("#cache-val").textContent = "--";
    $("#ttft-val").textContent = "--";
    $("#settings-jwt-info").textContent = `状态异常：${st.error || "请在下方填写 refresh_token"}`;
    return;
  }

  if (st.mainKey) {
    $("#main-binding").innerHTML = `${esc(st.mainKey.name)} → <strong>${esc(st.mainKey.groupCode)}</strong> (${st.mainKey.groupId}) · ${st.mainKey.rateMultiplier}x`;
  } else {
    $("#main-binding").textContent = `Key #${st.mainKeyId} 已连接`;
  }
  $("#balance-val").textContent = `$${st.balanceUsd.toFixed(2)}`;
  if (st.usage && st.usage.requestCount > 0) {
    $("#cache-val").textContent = `${st.usage.cacheHitPct.toFixed(1)}%`;
    $("#ttft-val").textContent = `${(st.usage.ttftP50Ms / 1000).toFixed(1)}s`;
  } else {
    $("#cache-val").textContent = "--";
    $("#ttft-val").textContent = "--";
  }

  const hrs = Math.max(0, Math.floor(st.expiresInSec / 3600));
  const mins = Math.max(0, Math.floor((st.expiresInSec % 3600) / 60));
  $("#settings-jwt-info").textContent = `JWT 有效至 ${st.expiresAt}（剩余 ${hrs}h ${mins}m，自动续签）`;
  $<HTMLInputElement>("#set-main-key-id").value = String(st.mainKeyId);
  $<HTMLInputElement>("#set-test-key-id").value = String(st.testKeyId);
}

function renderHero(summary: HuntSummary) {
  const card = $("#hero-card");
  const w = summary.recommended;
  currentWinner = w ?? null;
  if (!w) {
    card.classList.add("hidden");
    return;
  }
  card.classList.remove("hidden");
  const tagEl = $("#hero-tag");
  tagEl.textContent = w.positionTag;
  tagEl.className = `badge tier-${w.positionTier}`;
  $("#hero-bestfor").textContent = `适用：${w.bestFor}`;
  $("#hero-switched").classList.toggle("hidden", !summary.autoSwitched);
  $("#hero-title").textContent = `${w.code} (GID ${w.gid}) · ${w.rate}x`;
  $("#hero-reason").textContent = w.positionReason;
  $("#hero-score").textContent = w.score.toFixed(1);

  const injLabel = w.zeroInjection
    ? `零注入 (${w.inTokText}/${w.inTokAudio} tok)`
    : `OAuth 提示词池 (${w.inTokText} tok)`;
  const avgStr = w.avgMs > 0 ? `${(w.avgMs / 1000).toFixed(2)}s` : "-";
  $("#hero-metrics").innerHTML = [
    `<span>音频 <strong>${w.audioOk}/${w.audioTotal}</strong></span>`,
    `<span>disabled <strong>${w.disabledOk}/${w.disabledTotal}</strong></span>`,
    `<span>均耗 <strong>${avgStr}</strong></span>`,
    `<span>缓存 <strong>${esc(w.cacheStr)}</strong></span>`,
    `<span>${esc(injLabel)}</span>`,
  ].join("");

  const swBtn = $<HTMLButtonElement>("#btn-switch-winner");
  const isCurrentMain = currentStatus?.mainKey?.groupId === w.gid;
  swBtn.textContent = summary.autoSwitched || isCurrentMain ? "✅ 当前主 Key 已在此分组" : "⚡ 切换主 Key 到此分组";
  swBtn.disabled = summary.autoSwitched || isCurrentMain;
}

function renderResults() {
  const tbody = $("#tbody-results");
  $("#count-results").textContent = String(currentResults.length);
  if (currentResults.length === 0) {
    tbody.innerHTML = `<tr class="empty-row"><td colspan="9">点击上方 <strong>⚡ 自动寻宝并切换最优</strong> 或 <strong>🔍 仅扫描分析定位</strong> 开始实时双探针分析</td></tr>`;
    return;
  }

  const mainGid = currentStatus?.mainKey?.groupId ?? -1;
  const html: string[] = [];

  for (const r of currentResults) {
    const isMain = r.gid === mainGid;
    const rowCls = ["result-row", !r.passed ? "row-fail" : "", isMain ? "row-active-main" : ""].filter(Boolean).join(" ");
    const injBadge = !r.passed
      ? `<span class="badge tier-fail">${esc(r.verdict)}</span>`
      : r.zeroInjection
        ? `<span class="badge badge-clean">零注入 ${r.inTokText}/${r.inTokAudio}</span>`
        : `<span class="badge badge-oauth">OAuth ${r.inTokText || r.inTokAudio}</span>`;
    const avgStr = r.avgMs > 0 ? `${(r.avgMs / 1000).toFixed(2)}s` : "-";
    const srStr = r.sr1h > 0 ? `${Math.round(r.sr1h * 100)}%` : "-";
    const scoreStr = r.passed ? r.score.toFixed(1) : "--";

    html.push(`
      <tr class="${rowCls}" data-gid="${r.gid}">
        <td class="pos-cell">
          <div><span class="badge tier-${esc(r.positionTier)}">${esc(r.positionTag)}</span></div>
          <div class="pos-reason">${esc(r.positionReason)}</div>
        </td>
        <td>
          <div><strong>${esc(r.code)}</strong> <span class="mono">(${r.gid})</span> ${isMain ? '<span class="badge badge-clean">当前主Key</span>' : ""}</div>
          <div class="detail-sub" title="${esc(r.bestFor)}">适用：${esc(r.bestFor)}</div>
        </td>
        <td class="mono"><strong>${r.rate}x</strong></td>
        <td class="mono">音频 ${r.audioOk}/${r.audioTotal}<br/>dis ${r.disabledOk}/${r.disabledTotal}</td>
        <td>${injBadge}</td>
        <td class="mono"><strong>${avgStr}</strong></td>
        <td class="mono">${esc(r.cacheStr)}<br/>SR ${srStr}</td>
        <td class="mono"><strong>${scoreStr}</strong></td>
        <td>
          <div class="row-actions">
            <button class="btn btn-xs ${r.passed ? "btn-primary" : "btn-ghost"} act-switch" data-gid="${r.gid}" ${isMain ? "disabled" : ""}>${isMain ? "已绑定" : "切换"}</button>
            <button class="btn btn-xs btn-ghost act-reprobe" data-gid="${r.gid}">重测</button>
          </div>
        </td>
      </tr>
    `);

    if (expandedGids.has(r.gid) && r.calls && r.calls.length > 0) {
      const chips = r.calls
        .map((c) => {
          const okCls = c.tag === "CTRL-bogus" ? (c.status !== "200" || !!c.err ? "ok" : "bad") : c.ok ? "ok" : "bad";
          const body = c.err
            ? `ERR: ${esc(c.err.slice(0, 75))}`
            : `eff=${esc(c.effort || "-")} in=${c.inTok || "-"} ${esc(c.text || "")}`;
          return `<div class="call-chip mono ${okCls}"><strong>${esc(c.tag)}</strong> HTTP=${esc(c.status)} ${c.ms}ms<br/>${body}</div>`;
        })
        .join("");
      html.push(`<tr class="detail-expand"><td colspan="9"><div class="call-grid">${chips}</div></td></tr>`);
    }
  }
  tbody.innerHTML = html.join("");
}

function renderHall() {
  const tbody = $("#tbody-hall");
  $("#count-hall").textContent = String(currentHall.length);
  if (currentHall.length === 0) {
    tbody.innerHTML = `<tr class="empty-row"><td colspan="9">当前筛选条件下暂无匹配分组，可调高最高倍率后刷新</td></tr>`;
    return;
  }
  const mainGid = currentStatus?.mainKey?.groupId ?? -1;
  tbody.innerHTML = currentHall
    .slice(0, 50)
    .map((it) => {
      const tagCls = it.tag === "GOOD" ? "badge-good" : it.tag === "BAD" ? "badge-bad" : "badge-new";
      const psrStr = it.hasPsr6 ? `${Math.round(it.psr6 * 100)}%` : "-";
      const ttftStr = it.ttftMs > 0 ? `${(it.ttftMs / 1000).toFixed(1)}s` : "-";
      const tpsStr = it.tps > 0 ? `${Math.round(it.tps)}` : "-";
      const isMain = it.gid === mainGid;
      return `
        <tr class="${isMain ? "row-active-main" : ""}">
          <td><span class="badge ${tagCls}">${esc(it.tag)}</span></td>
          <td><strong>${esc(it.code)}</strong> <span class="mono">(${it.gid})</span></td>
          <td class="mono"><strong>${it.rate}x</strong></td>
          <td class="mono">${Math.round(it.sr1h * 100)}% / ${psrStr}</td>
          <td class="mono">${ttftStr} / ${tpsStr}</td>
          <td class="mono">${esc(it.cacheStr)}</td>
          <td class="mono">★${it.stars.toFixed(1)} (${it.votes})</td>
          <td><div class="detail-sub" title="${esc(it.detail)}">${esc(it.detail || "-")}</div></td>
          <td>
            <div class="row-actions">
              <button class="btn btn-xs btn-secondary hall-probe" data-gid="${it.gid}">双探针测</button>
              <button class="btn btn-xs btn-ghost act-switch" data-gid="${it.gid}" ${isMain ? "disabled" : ""}>${isMain ? "当前" : "直切"}</button>
            </div>
          </td>
        </tr>
      `;
    })
    .join("");
}

async function loadStatus() {
  try {
    const st = await HunterService.getStatus();
    renderStatus(st);
  } catch (e: any) {
    toast(`刷新状态失败：${e?.message || e}`, "err");
  }
}

async function loadHallPreview() {
  const maxRate = Number($<HTMLInputElement>("#input-max-rate").value) || 0.145;
  const includeBad = $<HTMLInputElement>("#chk-include-bad").checked;
  try {
    const res = await HunterService.fetchHall(currentMode, maxRate, includeBad);
    currentHall = res.items || [];
    renderHall();
    if (res.hallProbeBlank) {
      toast(`大厅已刷新（${res.totalMatched} 个候选，探针缓存空窗期已自动切按 1h 流量排序）`, "info");
    }
  } catch (e: any) {
    toast(`拉取大厅失败：${e?.message || e}`, "err");
  }
}

async function startHunt(autoSwitch: boolean) {
  if (isRunning) return;
  const maxRate = Number($<HTMLInputElement>("#input-max-rate").value) || 0.145;
  const topN = Number($<HTMLSelectElement>("#select-topn").value) || 6;
  const includeBad = $<HTMLInputElement>("#chk-include-bad").checked;

  currentResults = [];
  expandedGids.clear();
  $("#hero-card").classList.add("hidden");
  switchTab("results");
  renderResults();
  setRunning(true);
  $("#progress-text").textContent = "正在拉取最新大厅候选...";
  $("#progress-count").textContent = `0/${topN}`;
  $("#progress-fill").style.width = "6%";

  try {
    const summary = await HunterService.runHunt({
      mode: currentMode,
      maxRate,
      topN,
      includeBad,
      autoSwitch,
      timeoutSec: 18,
    });
    currentResults = summary.results || [];
    renderResults();
    renderHero(summary);
    if (summary.autoSwitched && summary.switchedKey) {
      toast(`🎉 已自动切换到最优分组：${summary.switchedKey.groupCode} (${summary.switchedKey.groupId}, ${summary.switchedKey.rateMultiplier}x)`, "ok");
      await loadStatus();
      renderResults();
    } else if (summary.recommended) {
      toast(`分析完成！推荐【${summary.recommended.positionTag}】${summary.recommended.code} (${summary.recommended.rate}x)`, "ok");
    } else {
      toast(summary.recommendReason || "本轮暂无通过双探针的渠道", "err");
    }
  } catch (e: any) {
    toast(`寻宝执行失败：${e?.message || e}`, "err");
  } finally {
    setRunning(false);
  }
}

async function probeSingle(gid: number) {
  if (isRunning || !gid) return;
  switchTab("results");
  setRunning(true);
  $("#progress-text").textContent = `正在对 GID ${gid} 执行双探针实测...`;
  $("#progress-count").textContent = "1/1";
  $("#progress-fill").style.width = "45%";
  try {
    const res = await HunterService.probeOne(gid, currentMode);
    currentResults = [res, ...currentResults.filter((x) => x.gid !== gid)];
    renderResults();
    toast(`${res.code} (${res.gid}) => ${res.positionTag}`, res.passed ? "ok" : "err");
  } catch (e: any) {
    toast(`单测失败：${e?.message || e}`, "err");
  } finally {
    setRunning(false);
  }
}

async function doSwitchMain(gid: number) {
  try {
    const info = await HunterService.switchMainKey(gid);
    if (info) {
      toast(`✅ 主 Key ${info.name} 已切换到 ${info.groupCode} (${info.groupId}, ${info.rateMultiplier}x)`, "ok");
      await loadStatus();
      renderResults();
      renderHall();
      if (currentWinner && currentWinner.gid === gid) {
        const swBtn = $<HTMLButtonElement>("#btn-switch-winner");
        swBtn.textContent = "✅ 当前主 Key 已在此分组";
        swBtn.disabled = true;
      }
    }
  } catch (e: any) {
    toast(`切换失败：${e?.message || e}`, "err");
  }
}

// ---- Wire Events ----

events.huntProgress.on((ev) => {
  $("#progress-text").textContent = ev.message;
  if (ev.total > 0) {
    $("#progress-count").textContent = `${ev.current}/${ev.total}`;
    const pct = Math.min(100, Math.max(8, Math.round((ev.current / ev.total) * 100)));
    $("#progress-fill").style.width = `${pct}%`;
  }
  if (ev.phase === "result" && ev.latest) {
    currentResults = [...currentResults.filter((x) => x.gid !== ev.latest!.gid), ev.latest];
    currentResults.sort((a, b) => Number(b.passed) - Number(a.passed) || b.score - a.score);
    renderResults();
  }
});

// Mode switch
$("#mode-group").addEventListener("click", (e) => {
  const btn = (e.target as HTMLElement).closest<HTMLButtonElement>(".seg-btn");
  if (!btn || !btn.dataset.mode) return;
  currentMode = btn.dataset.mode as "bargain" | "stable" | "clean";
  document.querySelectorAll<HTMLButtonElement>(".seg-btn").forEach((b) => b.classList.toggle("active", b === btn));
  const rateInput = $<HTMLInputElement>("#input-max-rate");
  if (currentMode === "bargain") rateInput.value = "0.145";
  else if (currentMode === "stable") rateInput.value = "0.25";
  else rateInput.value = "0.22";
  void loadHallPreview();
});

// Tabs
document.querySelectorAll<HTMLButtonElement>(".tab-btn").forEach((b) => {
  b.addEventListener("click", () => switchTab((b.dataset.tab as "results" | "hall") || "results"));
});

// Action buttons
$("#btn-auto-hunt").addEventListener("click", () => void startHunt(true));
$("#btn-scan-only").addEventListener("click", () => void startHunt(false));
$("#btn-preview-hall").addEventListener("click", () => {
  switchTab("hall");
  void loadHallPreview();
});
$("#btn-cancel").addEventListener("click", async () => {
  await HunterService.cancelHunt();
  toast("已发送停止信号，等待当前探针结束", "info");
});
$("#btn-probe-one").addEventListener("click", () => {
  const gid = Number($<HTMLInputElement>("#input-single-gid").value);
  if (!gid) {
    toast("请输入有效的分组 GID 数字", "err");
    return;
  }
  void probeSingle(gid);
});
$("#btn-switch-winner").addEventListener("click", () => {
  if (currentWinner) void doSwitchMain(currentWinner.gid);
});
$("#btn-refresh-status").addEventListener("click", () => {
  void loadStatus();
  void loadHallPreview();
});

// Delegated table clicks
$("#tbody-results").addEventListener("click", (e) => {
  const target = e.target as HTMLElement;
  const sw = target.closest<HTMLButtonElement>(".act-switch");
  if (sw) {
    e.stopPropagation();
    void doSwitchMain(Number(sw.dataset.gid));
    return;
  }
  const rp = target.closest<HTMLButtonElement>(".act-reprobe");
  if (rp) {
    e.stopPropagation();
    void probeSingle(Number(rp.dataset.gid));
    return;
  }
  const row = target.closest<HTMLTableRowElement>("tr.result-row");
  if (row && row.dataset.gid) {
    const gid = Number(row.dataset.gid);
    if (expandedGids.has(gid)) expandedGids.delete(gid);
    else expandedGids.add(gid);
    renderResults();
  }
});

$("#tbody-hall").addEventListener("click", (e) => {
  const target = e.target as HTMLElement;
  const hp = target.closest<HTMLButtonElement>(".hall-probe");
  if (hp) {
    void probeSingle(Number(hp.dataset.gid));
    return;
  }
  const sw = target.closest<HTMLButtonElement>(".act-switch");
  if (sw) {
    void doSwitchMain(Number(sw.dataset.gid));
  }
});

// Settings modal
const openSettings = () => $("#modal-settings").classList.remove("hidden");
const closeSettings = () => {
  $("#modal-settings").classList.add("hidden");
  $<HTMLInputElement>("#set-refresh-token").value = "";
};
$("#btn-settings").addEventListener("click", openSettings);
$("#btn-close-settings").addEventListener("click", closeSettings);
$("#btn-cancel-settings").addEventListener("click", closeSettings);
$("#btn-force-refresh").addEventListener("click", async () => {
  try {
    const st = await HunterService.refreshAuth();
    renderStatus(st);
    toast("✅ JWT 已刷新成功", "ok");
  } catch (e: any) {
    toast(`刷新失败：${e?.message || e}`, "err");
  }
});
$("#btn-save-settings").addEventListener("click", async () => {
  try {
    const st = await HunterService.saveSettings({
      refreshToken: $<HTMLInputElement>("#set-refresh-token").value.trim(),
      mainKeyId: Number($<HTMLInputElement>("#set-main-key-id").value) || 97787,
      testKeyId: Number($<HTMLInputElement>("#set-test-key-id").value) || 261522,
    });
    renderStatus(st);
    closeSettings();
    toast("✅ 设置已保存到 ~/.config/aihub/auth.json", "ok");
  } catch (e: any) {
    toast(`保存失败：${e?.message || e}`, "err");
  }
});

// Boot
void loadStatus();
void loadHallPreview();
