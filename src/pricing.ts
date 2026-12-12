import {
  Service,
  type AgentModelUsage,
  type AgentSession,
  type CatalogModelEntry,
  type HeatAgent,
  type ModelPriceOverride,
  type PricingConfig,
  type PricingState,
  type ResolvedModelPrice,
} from "./mygo";

const numFmt = new Intl.NumberFormat("zh-CN");

export interface SessionCostSummary {
  costUsd: number;
  priced: boolean;
  unpriced: number;
  hasTokens: boolean;
  input: number;
  output: number;
  cacheRead: number;
  cacheWrite: number;
  totalTokens: number;
  cacheHitRate: number;
  models: Array<AgentModelUsage & { resolved: ResolvedModelPrice }>;
}

export interface ModelAggregateUsage {
  model: string;
  input: number;
  output: number;
  cacheRead: number;
  cacheWrite: number;
  cacheWrite1h: number;
  sessions: number;
  costUsd: number;
  priced: boolean;
}

const defaultState: PricingState = {
  config: {
    currency: "CNY",
    customFxRate: 0,
    globalMultiplier: 1,
    overrides: {},
  },
  cnyPerUsd: 7.2,
  fxStale: true,
  catalogCount: 0,
  models: {},
};

let state: PricingState = structuredClone(defaultState);
let initialized = false;
let syncing = false;
let lastSessions: AgentSession[] = [];
const listeners = new Set<() => void>();

function notify() {
  for (const fn of listeners) {
    try {
      fn();
    } catch {
      /* ignore subscriber errors */
    }
  }
}

export function onPricingChanged(fn: () => void) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function setPricingSessions(rows: AgentSession[]) {
  lastSessions = rows;
}

export function getPricingState(): PricingState {
  return state;
}

export function getCurrency(): "CNY" | "USD" {
  return state.config?.currency === "USD" ? "USD" : "CNY";
}

export function getFxRate(): number {
  const custom = state.config?.customFxRate ?? 0;
  if (custom > 0) return custom;
  return state.cnyPerUsd > 0 ? state.cnyPerUsd : 7.2;
}

export function getGlobalMultiplier(): number {
  const m = state.config?.globalMultiplier ?? 1;
  return m > 0 ? m : 1;
}

export function resolveModelClient(model: string): ResolvedModelPrice {
  const key = model.trim();
  const bare = key.toLowerCase().slice(key.lastIndexOf("/") + 1);
  const overrides = state.config?.overrides ?? {};
  const ov = overrides[key] ?? overrides[bare];
  const base = state.models?.[key] ?? state.models?.[bare];
  if (ov) {
    const mult = ov.multiplier && ov.multiplier > 0 ? ov.multiplier : 1;
    const cw1h = ov.cacheWrite1h && ov.cacheWrite1h > 0
      ? ov.cacheWrite1h
      : (ov.cacheWrite > 0 && bare.includes("claude") ? ov.input * 2 : 0);
    return {
      model: key,
      displayName: base?.displayName || key,
      source: "custom",
      input: ov.input,
      output: ov.output,
      cacheRead: ov.cacheRead,
      cacheWrite: ov.cacheWrite,
      cacheWrite1h: cw1h,
      multiplier: mult,
      priced: true,
    };
  }
  if (base) return base;
  return {
    model: key,
    displayName: key,
    source: "unpriced",
    input: 0,
    output: 0,
    cacheRead: 0,
    cacheWrite: 0,
    multiplier: 1,
    priced: false,
  };
}

export function computeUsageCostUSD(usage: AgentModelUsage): { costUsd: number; priced: boolean; resolved: ResolvedModelPrice } {
  const resolved = resolveModelClient(usage.model);
  if (!resolved.priced) {
    return { costUsd: 0, priced: false, resolved };
  }
  const cw1h = Math.min(usage.cacheWrite1h ?? 0, usage.cacheWrite ?? 0);
  const cw5m = Math.max(0, (usage.cacheWrite ?? 0) - cw1h);
  const cw1hPrice = (resolved.cacheWrite1h ?? 0) > 0 ? resolved.cacheWrite1h! : resolved.cacheWrite;
  const base = (
    (usage.input ?? 0) * resolved.input +
    (usage.output ?? 0) * resolved.output +
    (usage.cacheRead ?? 0) * resolved.cacheRead +
    cw5m * resolved.cacheWrite +
    cw1h * cw1hPrice
  ) / 1_000_000;
  const mult = getGlobalMultiplier() * (resolved.multiplier > 0 ? resolved.multiplier : 1);
  return { costUsd: base * mult, priced: true, resolved };
}

export function computeSessionCost(row: AgentSession): SessionCostSummary {
  const input = row.input ?? 0;
  const output = row.output ?? 0;
  const cacheRead = row.cacheRead ?? 0;
  const cacheWrite = row.cacheWrite ?? 0;
  const totalCache = cacheRead + cacheWrite || (row.cache ?? 0);
  const totalTokens = input + output + totalCache;
  const hasTokens = totalTokens > 0;
  const promptTotal = input + cacheRead + cacheWrite;
  const cacheHitRate = promptTotal > 0 ? cacheRead / promptTotal : 0;

  if (row.modelUsage?.length) {
    let costUsd = 0;
    let unpriced = 0;
    const models: SessionCostSummary["models"] = [];
    for (const u of row.modelUsage) {
      const { costUsd: c, priced, resolved } = computeUsageCostUSD(u);
      if (priced) costUsd += c;
      else unpriced++;
      models.push({ ...u, costUsd: c, priced, resolved });
    }
    return {
      costUsd,
      priced: hasTokens && unpriced === 0,
      unpriced,
      hasTokens,
      input,
      output,
      cacheRead,
      cacheWrite,
      totalTokens,
      cacheHitRate,
      models,
    };
  }

  // Fallback for cached v1 sessions without modelUsage yet
  const costUsd = (row.costUsd ?? 0) * getGlobalMultiplier();
  return {
    costUsd,
    priced: !!row.priced,
    unpriced: row.unpriced ?? 0,
    hasTokens,
    input,
    output,
    cacheRead,
    cacheWrite,
    totalTokens,
    cacheHitRate,
    models: [],
  };
}

export function computeHeatAgentCost(agent: HeatAgent) {
  if (agent.models?.length) {
    let costUsd = 0;
    let unpriced = 0;
    let input = 0;
    let output = 0;
    let cacheRead = 0;
    let cacheWrite = 0;
    const models: Array<AgentModelUsage & { resolved: ResolvedModelPrice }> = [];
    for (const u of agent.models) {
      const { costUsd: c, priced, resolved } = computeUsageCostUSD(u);
      input += u.input ?? 0;
      output += u.output ?? 0;
      cacheRead += u.cacheRead ?? 0;
      cacheWrite += u.cacheWrite ?? 0;
      if (priced) costUsd += c;
      else unpriced++;
      models.push({ ...u, costUsd: c, priced, resolved });
    }
    return { costUsd, unpriced, input, output, cacheRead, cacheWrite, models };
  }
  return {
    costUsd: agent.costUsd ?? 0,
    unpriced: agent.unpriced ?? 0,
    input: agent.input ?? 0,
    output: agent.output ?? 0,
    cacheRead: agent.cacheRead ?? 0,
    cacheWrite: agent.cacheWrite ?? 0,
    models: [] as Array<AgentModelUsage & { resolved: ResolvedModelPrice }>,
  };
}

export function formatCost(usd: number, opts?: { compact?: boolean; currency?: "CNY" | "USD" }): string {
  const cur = opts?.currency ?? getCurrency();
  const value = cur === "CNY" ? usd * getFxRate() : usd;
  const symbol = cur === "CNY" ? "¥" : "$";
  if (!Number.isFinite(value) || value <= 0) return `${symbol}0.00`;
  if (value < 0.005) return `<${symbol}0.01`;
  if (opts?.compact && value >= 10000) return `${symbol}${(value / 10000).toFixed(2)}万`;
  if (opts?.compact && value >= 1000) return `${symbol}${numFmt.format(Math.round(value))}`;
  if (value >= 100) return `${symbol}${value.toFixed(1)}`;
  return `${symbol}${value.toFixed(2)}`;
}

export function formatDualCost(usd: number): string {
  const cny = formatCost(usd, { currency: "CNY" });
  const usdStr = formatCost(usd, { currency: "USD" });
  return getCurrency() === "CNY" ? `${cny} (${usdStr})` : `${usdStr} (${cny})`;
}

export function formatTokens(n: number): string {
  if (!n || n <= 0) return "0";
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(2)}B`;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(n >= 100_000_000 ? 1 : 2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(n >= 100_000 ? 0 : 1)}K`;
  return numFmt.format(n);
}

export function formatCharsCompact(n: number): string {
  if (!n || n <= 0) return "0 字";
  if (n >= 100_000_000) return `${(n / 100_000_000).toFixed(2)}亿字`;
  if (n >= 10_000) return `${(n / 10_000).toFixed(n >= 1_000_000 ? 1 : 1)}万字`;
  return `${numFmt.format(n)} 字`;
}

export function formatUnitPrice(n: number): string {
  if (!n || n <= 0) return "0";
  if (n >= 10) return Number(n.toFixed(2)).toString();
  if (n >= 0.1) return Number(n.toFixed(3)).toString();
  return Number(n.toFixed(4)).toString();
}

export async function initPricing() {
  if (initialized) return;
  initialized = true;
  try {
    const cached = await Service.cachedPricingState();
    if (cached?.config?.currency) {
      state = {
        ...defaultState,
        ...cached,
        config: { ...defaultState.config, ...cached.config, overrides: cached.config.overrides ?? {} },
        models: cached.models ?? {},
      };
      notify();
    }
  } catch { /* ignore cache miss */ }
  void refreshPricingState();
}

export async function refreshPricingState() {
  try {
    const fresh = await Service.pricingState();
    if (fresh?.config) {
      state = {
        ...defaultState,
        ...fresh,
        config: { ...defaultState.config, ...fresh.config, overrides: fresh.config.overrides ?? {} },
        models: fresh.models ?? {},
      };
      notify();
    }
  } catch { /* ignore transient error */ }
}

export async function toggleCurrency() {
  const next = getCurrency() === "CNY" ? "USD" : "CNY";
  await updatePricingConfig({ ...state.config, currency: next });
}

export async function updatePricingConfig(nextCfg: PricingConfig) {
  const clean: PricingConfig = {
    currency: nextCfg.currency === "USD" ? "USD" : "CNY",
    customFxRate: Math.max(0, Number(nextCfg.customFxRate) || 0),
    globalMultiplier: Math.max(0.001, Number(nextCfg.globalMultiplier) || 1),
    overrides: nextCfg.overrides ?? {},
  };
  // Optimistic update so UI responds in 0ms
  state = { ...state, config: clean };
  notify();
  try {
    const saved = await Service.savePricingConfig(clean);
    if (saved?.config) {
      state = {
        ...defaultState,
        ...saved,
        config: { ...defaultState.config, ...saved.config, overrides: saved.config.overrides ?? {} },
        models: saved.models ?? {},
      };
      notify();
    }
  } catch {
    /* keep optimistic state */
  }
}

export async function syncPricingCatalog(): Promise<{ ok: boolean; error?: string }> {
  if (syncing) return { ok: false, error: "正在同步中…" };
  syncing = true;
  try {
    const fresh = await Service.syncModelCatalog();
    if (fresh?.config) {
      state = {
        ...defaultState,
        ...fresh,
        config: { ...defaultState.config, ...fresh.config, overrides: fresh.config.overrides ?? {} },
        models: fresh.models ?? {},
      };
      notify();
    }
    return { ok: true };
  } catch (err) {
    return { ok: false, error: err instanceof Error ? err.message : String(err) };
  } finally {
    syncing = false;
  }
}

// ------------------------------------------------------------------ 计费与模型价格弹窗

const byId = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;

function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text = "") {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text) n.textContent = text;
  return n;
}

let modalBound = false;
let modalTab: "used" | "unpriced" | "custom" | "catalog" = "used";
let editingModel = "";
let catalogResults: CatalogModelEntry[] = [];
let catalogSearchSeq = 0;

function aggregateUsedModels(): Map<string, ModelAggregateUsage> {
  const map = new Map<string, ModelAggregateUsage>();
  for (const row of lastSessions) {
    const summary = computeSessionCost(row);
    for (const m of summary.models) {
      const prev = map.get(m.model) ?? {
        model: m.model,
        input: 0,
        output: 0,
        cacheRead: 0,
        cacheWrite: 0,
        cacheWrite1h: 0,
        sessions: 0,
        costUsd: 0,
        priced: m.priced,
      };
      prev.input += m.input;
      prev.output += m.output;
      prev.cacheRead += m.cacheRead;
      prev.cacheWrite += m.cacheWrite;
      prev.cacheWrite1h += m.cacheWrite1h ?? 0;
      prev.sessions += 1;
      prev.costUsd += m.costUsd;
      prev.priced = m.priced;
      map.set(m.model, prev);
    }
  }
  return map;
}

function bindPricingModal() {
  if (modalBound) return;
  modalBound = true;
  const dialog = byId<HTMLDialogElement>("pricingDialog");
  const search = byId<HTMLInputElement>("pricingSearch");
  const multInput = byId<HTMLInputElement>("pricingMultiplier");
  const fxInput = byId<HTMLInputElement>("pricingFxCustom");
  const syncBtn = byId<HTMLButtonElement>("pricingSyncBtn");
  const tabs = byId("pricingTabs");
  const curSeg = byId("pricingCurrencySeg");
  const feedback = byId("pricingFeedback");

  curSeg.onclick = (e) => {
    const btn = (e.target as HTMLElement).closest<HTMLButtonElement>("[data-currency]");
    if (!btn?.dataset.currency) return;
    void updatePricingConfig({ ...state.config, currency: btn.dataset.currency });
  };

  const applyGlobalNumbers = () => {
    const mult = parseFloat(multInput.value);
    const fx = parseFloat(fxInput.value);
    void updatePricingConfig({
      ...state.config,
      globalMultiplier: Number.isFinite(mult) && mult > 0 ? mult : 1,
      customFxRate: Number.isFinite(fx) && fx > 0 ? fx : 0,
    });
  };
  multInput.onchange = applyGlobalNumbers;
  fxInput.onchange = applyGlobalNumbers;

  for (const chip of dialog.querySelectorAll<HTMLButtonElement>("[data-mult]")) {
    chip.onclick = () => {
      const m = Number(chip.dataset.mult);
      if (m > 0) {
        multInput.value = String(m);
        applyGlobalNumbers();
      }
    };
  }

  syncBtn.onclick = async () => {
    syncBtn.disabled = true;
    syncBtn.textContent = "同步中…";
    feedback.textContent = "正在从 models.dev 拉取最新模型定价并更新汇率…";
    const res = await syncPricingCatalog();
    syncBtn.disabled = false;
    syncBtn.textContent = "同步最新价格";
    feedback.textContent = res.ok
      ? `同步成功：已载入 ${numFmt.format(state.catalogCount)} 个官方模型价格，当前汇率 1 USD = ${getFxRate().toFixed(2)} CNY。`
      : `同步失败：${res.error ?? "网络错误"}（继续使用本地离线价格目录）`;
    renderPricingModal();
  };

  tabs.onclick = (e) => {
    const btn = (e.target as HTMLElement).closest<HTMLButtonElement>("[data-tab]");
    if (!btn?.dataset.tab) return;
    modalTab = btn.dataset.tab as typeof modalTab;
    editingModel = "";
    renderPricingModal();
    if (modalTab === "catalog") void runCatalogSearch();
  };

  let searchTimer = 0;
  search.oninput = () => {
    if (modalTab === "catalog") {
      window.clearTimeout(searchTimer);
      searchTimer = window.setTimeout(() => void runCatalogSearch(), 150);
    } else {
      renderPricingModal();
    }
  };

  onPricingChanged(() => {
    if (dialog.open) renderPricingModal();
  });
}

async function runCatalogSearch() {
  const seq = ++catalogSearchSeq;
  const query = byId<HTMLInputElement>("pricingSearch").value.trim();
  try {
    const rows = await Service.searchCatalogModels(query);
    if (seq !== catalogSearchSeq) return;
    catalogResults = rows ?? [];
    renderPricingTable();
  } catch {
    if (seq !== catalogSearchSeq) return;
    catalogResults = [];
    renderPricingTable();
  }
}

function renderPricingModal() {
  const cur = getCurrency();
  for (const btn of byId("pricingCurrencySeg").querySelectorAll<HTMLButtonElement>("[data-currency]")) {
    const active = btn.dataset.currency === cur;
    btn.classList.toggle("on", active);
    btn.setAttribute("aria-pressed", String(active));
  }
  const multInput = byId<HTMLInputElement>("pricingMultiplier");
  if (document.activeElement !== multInput) multInput.value = String(getGlobalMultiplier());
  const fxInput = byId<HTMLInputElement>("pricingFxCustom");
  if (document.activeElement !== fxInput) {
    fxInput.value = state.config.customFxRate > 0 ? String(state.config.customFxRate) : "";
    fxInput.placeholder = `自动 (${(state.cnyPerUsd || 7.2).toFixed(2)})`;
  }
  for (const chip of byId("pricingDialog").querySelectorAll<HTMLButtonElement>("[data-mult]")) {
    chip.setAttribute("aria-pressed", String(Math.abs(Number(chip.dataset.mult) - getGlobalMultiplier()) < 0.0001));
  }

  const catTime = state.catalogUpdatedAt
    ? new Date(state.catalogUpdatedAt).toLocaleString("zh-CN", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" })
    : "内置离线版";
  byId("pricingMeta").textContent = `价格目录：models.dev（${numFmt.format(state.catalogCount)} 个模型 · ${catTime}）· 汇率：1 USD = ${getFxRate().toFixed(2)} CNY`;

  const allKeys = new Set<string>([
    ...Object.keys(state.models ?? {}),
    ...Object.keys(state.config.overrides ?? {}),
  ]);
  for (const row of lastSessions) {
    for (const m of row.models ?? []) if (m) allKeys.add(m);
  }
  let unpricedCount = 0;
  let customCount = 0;
  for (const key of allKeys) {
    const r = resolveModelClient(key);
    if (!r.priced) unpricedCount++;
    if (r.source === "custom") customCount++;
  }
  const counts: Record<typeof modalTab, string> = {
    used: `本地模型 (${allKeys.size})`,
    unpriced: `未定价 (${unpricedCount})`,
    custom: `自定义 (${customCount})`,
    catalog: "models.dev 目录",
  };
  for (const btn of byId("pricingTabs").querySelectorAll<HTMLButtonElement>("[data-tab]")) {
    const t = btn.dataset.tab as typeof modalTab;
    btn.textContent = counts[t];
    btn.classList.toggle("on", t === modalTab);
    btn.setAttribute("aria-pressed", String(t === modalTab));
  }
  renderPricingTable();
}

function renderPricingTable() {
  const container = byId("pricingList");
  container.replaceChildren();
  const q = byId<HTMLInputElement>("pricingSearch").value.trim().toLowerCase();

  if (modalTab === "catalog") {
    if (!catalogResults.length) {
      container.append(el("p", "muted small pricing-empty", q ? "未找到匹配的官方模型。" : "输入模型名（如 claude、gpt、deepseek、gemini）搜索 models.dev 官方价格。"));
      return;
    }
    const table = el("table", "pricing-table");
    const thead = el("thead");
    thead.innerHTML = `<tr><th>模型 ID</th><th>供应商</th><th class="num">输入 $/M</th><th class="num">输出 $/M</th><th class="num">缓存读 $/M</th><th class="num">缓存写 $/M</th><th>操作</th></tr>`;
    const tbody = el("tbody");
    for (const entry of catalogResults) {
      const tr = el("tr");
      const nameTd = el("td");
      nameTd.append(el("strong", "pricing-model-id", entry.id));
      if (entry.name && entry.name !== entry.id) nameTd.append(el("span", "muted small pricing-model-sub", entry.name));
      tr.append(
        nameTd,
        el("td", "small muted", entry.provider),
        el("td", "num", formatUnitPrice(entry.input)),
        el("td", "num", formatUnitPrice(entry.output)),
        el("td", "num", formatUnitPrice(entry.cacheRead)),
        el("td", "num", formatUnitPrice(entry.cacheWrite)),
      );
      const actTd = el("td");
      const useBtn = el("button", "btn tiny ghost", "自定义");
      useBtn.type = "button";
      useBtn.onclick = () => {
        const overrides = { ...state.config.overrides };
        overrides[entry.id] = {
          input: entry.input,
          output: entry.output,
          cacheRead: entry.cacheRead,
          cacheWrite: entry.cacheWrite,
          cacheWrite1h: entry.cacheWrite1h,
          multiplier: 1,
        };
        editingModel = entry.id;
        modalTab = "custom";
        void updatePricingConfig({ ...state.config, overrides });
      };
      actTd.append(useBtn);
      tr.append(actTd);
      tbody.append(tr);
    }
    table.append(thead, tbody);
    container.append(table);
    return;
  }

  const agg = aggregateUsedModels();
  const keys = new Set<string>([
    ...Object.keys(state.models ?? {}),
    ...Object.keys(state.config.overrides ?? {}),
    ...agg.keys(),
  ]);
  const items = [...keys]
    .map((model) => ({ model, resolved: resolveModelClient(model), usage: agg.get(model) }))
    .filter(({ model, resolved }) => {
      if (modalTab === "unpriced" && resolved.priced) return false;
      if (modalTab === "custom" && resolved.source !== "custom") return false;
      if (q && !model.toLowerCase().includes(q) && !(resolved.displayName ?? "").toLowerCase().includes(q)) return false;
      return true;
    })
    .sort((a, b) => {
      const ca = a.usage?.costUsd ?? 0;
      const cb = b.usage?.costUsd ?? 0;
      if (ca !== cb) return cb - ca;
      const ta = (a.usage?.input ?? 0) + (a.usage?.output ?? 0) + (a.usage?.cacheRead ?? 0);
      const tb = (b.usage?.input ?? 0) + (b.usage?.output ?? 0) + (b.usage?.cacheRead ?? 0);
      if (ta !== tb) return tb - ta;
      return a.model.localeCompare(b.model);
    });

  if (!items.length) {
    container.append(el("p", "muted small pricing-empty", modalTab === "unpriced" ? "太棒了！当前所有使用过的模型均已有定价。" : "没有匹配的模型。"));
    return;
  }

  const table = el("table", "pricing-table");
  const thead = el("thead");
  thead.innerHTML = `<tr><th>模型</th><th>来源</th><th class="num">输入 $/M</th><th class="num">输出 $/M</th><th class="num">缓存读</th><th class="num">缓存写</th><th class="num">本地费用</th><th>操作</th></tr>`;
  const tbody = el("tbody");

  for (const { model, resolved, usage } of items) {
    const tr = el("tr");
    if (model === editingModel) tr.classList.add("is-editing");
    const nameTd = el("td");
    nameTd.append(el("strong", "pricing-model-id", model));
    if (usage) {
      const totalTok = usage.input + usage.output + usage.cacheRead + usage.cacheWrite;
      nameTd.append(el("span", "muted small pricing-model-sub", `${numFmt.format(usage.sessions)} 个会话 · ${formatTokens(totalTok)} tok`));
    }
    const badgeCls = resolved.source === "custom" ? "src-custom" : resolved.source === "catalog" ? "src-catalog" : "src-unpriced";
    const badgeTxt = resolved.source === "custom"
      ? (resolved.multiplier !== 1 ? `自定义 ${resolved.multiplier}×` : "自定义")
      : resolved.source === "catalog" ? "models.dev" : "未定价";
    const srcTd = el("td");
    srcTd.append(el("span", `pricing-badge ${badgeCls}`, badgeTxt));

    const costTd = el("td", "num");
    if (usage && resolved.priced) {
      costTd.textContent = formatCost(usage.costUsd);
      costTd.title = formatDualCost(usage.costUsd);
    } else if (usage) {
      costTd.textContent = "—";
    } else {
      costTd.textContent = "—";
    }

    tr.append(
      nameTd,
      srcTd,
      el("td", "num", resolved.priced ? formatUnitPrice(resolved.input) : "—"),
      el("td", "num", resolved.priced ? formatUnitPrice(resolved.output) : "—"),
      el("td", "num", resolved.priced ? formatUnitPrice(resolved.cacheRead) : "—"),
      el("td", "num", resolved.priced ? formatUnitPrice(resolved.cacheWrite) : "—"),
      costTd,
    );

    const actTd = el("td", "pricing-acts");
    const editBtn = el("button", "btn tiny ghost", model === editingModel ? "收起" : "编辑");
    editBtn.type = "button";
    editBtn.onclick = () => {
      editingModel = editingModel === model ? "" : model;
      renderPricingTable();
    };
    actTd.append(editBtn);
    if (resolved.source === "custom") {
      const resetBtn = el("button", "btn tiny ghost", "重置");
      resetBtn.type = "button";
      resetBtn.onclick = () => {
        const overrides = { ...state.config.overrides };
        delete overrides[model];
        delete overrides[model.toLowerCase().slice(model.lastIndexOf("/") + 1)];
        if (editingModel === model) editingModel = "";
        void updatePricingConfig({ ...state.config, overrides });
      };
      actTd.append(resetBtn);
    }
    tr.append(actTd);
    tbody.append(tr);

    if (model === editingModel) {
      const editTr = el("tr", "pricing-edit-row");
      const td = el("td");
      td.colSpan = 8;
      const form = el("form", "pricing-edit-form");
      const mkField = (label: string, val: number) => {
        const wrap = el("label", "pricing-edit-field");
        wrap.append(el("span", "", label));
        const input = el("input", "input") as HTMLInputElement;
        input.type = "number";
        input.step = "any";
        input.min = "0";
        input.value = String(val);
        wrap.append(input);
        return { wrap, input };
      };
      const fIn = mkField("输入 $/M", resolved.input);
      const fOut = mkField("输出 $/M", resolved.output);
      const fCr = mkField("缓存读 $/M", resolved.cacheRead);
      const fCw = mkField("缓存写 $/M", resolved.cacheWrite);
      const fMult = mkField("模型倍率", resolved.multiplier || 1);
      const saveBtn = el("button", "btn tiny primary", "保存单价");
      saveBtn.type = "submit";
      const cancelBtn = el("button", "btn tiny ghost", "取消");
      cancelBtn.type = "button";
      cancelBtn.onclick = () => {
        editingModel = "";
        renderPricingTable();
      };
      form.append(fIn.wrap, fOut.wrap, fCr.wrap, fCw.wrap, fMult.wrap, saveBtn, cancelBtn);
      form.onsubmit = (ev) => {
        ev.preventDefault();
        const override: ModelPriceOverride = {
          input: Math.max(0, Number(fIn.input.value) || 0),
          output: Math.max(0, Number(fOut.input.value) || 0),
          cacheRead: Math.max(0, Number(fCr.input.value) || 0),
          cacheWrite: Math.max(0, Number(fCw.input.value) || 0),
          multiplier: Math.max(0.001, Number(fMult.input.value) || 1),
        };
        const overrides = { ...state.config.overrides, [model]: override };
        editingModel = "";
        void updatePricingConfig({ ...state.config, overrides });
      };
      td.append(form);
      editTr.append(td);
      tbody.append(editTr);
    }
  }

  table.append(thead, tbody);
  container.append(table);
}

export function openPricingModal(focusModel?: string) {
  bindPricingModal();
  const dialog = byId<HTMLDialogElement>("pricingDialog");
  byId("pricingFeedback").textContent = "";
  if (focusModel) {
    editingModel = focusModel;
    modalTab = "used";
    byId<HTMLInputElement>("pricingSearch").value = focusModel;
  } else {
    editingModel = "";
    byId<HTMLInputElement>("pricingSearch").value = "";
  }
  renderPricingModal();
  if (!dialog.open) dialog.showModal();
  void refreshPricingState();
}
