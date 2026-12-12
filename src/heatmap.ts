import { Service, type AgentDateRange, type HeatAgent, type Heatmap } from "./mygo";
import { agentLogo, agentName, type ProjectMenuOptions } from "./agent-sessions";
import {
  computeHeatAgentCost,
  formatCharsCompact,
  formatCost,
  formatDualCost,
  formatTokens,
  getCurrency,
  onPricingChanged,
  openPricingModal,
  toggleCurrency,
} from "./pricing";

const number = new Intl.NumberFormat("zh-CN");
const clock = new Intl.DateTimeFormat("zh-CN", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" });
const agentPreference = "filefeed.heatmap.hiddenAgents";
const presets = {
  hours: { amount: 24, unit: "小时" },
  days: { amount: 3, unit: "天" },
  weeks: { amount: 1, unit: "周" },
  months: { amount: 1, unit: "月" },
};

const byId = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;

function node<K extends keyof HTMLElementTagNameMap>(tag: K, className = "", text = "") {
  const element = document.createElement(tag);
  if (className) element.className = className;
  if (text) element.textContent = text;
  return element;
}

function localDay(date: Date) {
  const year = String(date.getFullYear()).padStart(4, "0");
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

function parseDay(value: string) {
  return new Date(`${value}T00:00:00`);
}

function eachDay(from: string, to: string) {
  const days: string[] = [];
  for (const date = parseDay(from); localDay(date) <= to; date.setDate(date.getDate() + 1)) {
    days.push(localDay(date));
  }
  return days;
}

function dayLabel(day: string) {
  const date = parseDay(day);
  return `${date.getMonth() + 1} 月 ${date.getDate()} 日 星期${"日一二三四五六"[date.getDay()]}`;
}

function shortDay(day: string) {
  return day.slice(5).replace("-", "/");
}

function level(value: number, max: number) {
  if (!value || value <= 0 || !max || max <= 0) return 0;
  const ratio = value / max;
  if (ratio <= 0.2) return 1;
  if (ratio <= 0.48) return 2;
  if (ratio <= 0.78) return 3;
  return 4;
}

function niceCeiling(max: number): number {
  if (!max || max <= 0) return 1;
  const exp = Math.pow(10, Math.floor(Math.log10(max)));
  const frac = max / exp;
  const nice = frac <= 1 ? 1 : frac <= 1.5 ? 1.5 : frac <= 2 ? 2 : frac <= 3 ? 3 : frac <= 5 ? 5 : frac <= 7.5 ? 7.5 : 10;
  return nice * exp;
}

function longestStreak(list: string[], hasActivity: (day: string) => boolean): number {
  let best = 0;
  let cur = 0;
  for (const d of list) {
    if (hasActivity(d)) {
      cur++;
      if (cur > best) best = cur;
    } else {
      cur = 0;
    }
  }
  return best;
}

interface EnrichedAgent extends HeatAgent {
  effCostUsd: number;
  effUnpriced: number;
  effInput: number;
  effOutput: number;
  effCacheRead: number;
  effCacheWrite: number;
}

interface EnrichedProject {
  name: string;
  folder: string;
  chars: number;
  costUsd: number;
  unpriced: number;
  input: number;
  output: number;
  cacheRead: number;
  cacheWrite: number;
  agents: EnrichedAgent[];
}

interface EnrichedDay {
  chars: number;
  costUsd: number;
  unpriced: number;
  input: number;
  output: number;
  cacheRead: number;
  cacheWrite: number;
  projects: EnrichedProject[];
}

type OpenSessions = (agent: string, project: string, label: string, keys: string[]) => void;

export function bindHeatmap(openSessions: OpenSessions, openProjectMenu: (event: MouseEvent, opts: ProjectMenuOptions) => void) {
  const page = byId("heatPage");
  const form = byId<HTMLFormElement>("heatControls");
  const range = byId<HTMLSelectElement>("heatRange");
  const amount = byId<HTMLInputElement>("heatAmount");
  const from = byId<HTMLInputElement>("heatFrom");
  const to = byId<HTMLInputElement>("heatTo");
  const status = byId("heatStatus");
  const kpiBox = byId("heatKpi");
  const view = byId("heatView");
  const detail = byId("heatDetail");
  const tip = byId("heatTip");
  const picker = byId<HTMLDetailsElement>("heatAgents");
  const pickerList = byId("heatAgentList");
  const summary = byId("heatAgentSummary");
  const styles = byId("heatStyle");
  const metricSeg = byId("heatMetric");
  const currencyBtn = byId<HTMLButtonElement>("heatCurrencyBtn");
  const pricingBtn = byId<HTMLButtonElement>("heatPricingBtn");

  let mode: "grid" | "days" | "projects" = "grid";
  let metric: "chars" | "cost" = "chars";
  let result: Heatmap | undefined;
  let rangeLabel = "";
  let days = new Map<string, EnrichedDay>();
  let picked = "";
  let loading = false;
  let pending: ReturnType<typeof timeRange> | undefined;
  let agentIDs: string[] = [];
  const hidden = new Set<string>();

  const projectLayout = new ResizeObserver((entries) => {
    const rows = entries.map(({ target, borderBoxSize: [box] }) => {
      const card = target as HTMLElement;
      const grid = getComputedStyle(card.parentElement!);
      const span = Math.ceil((box!.blockSize + parseFloat(grid.columnGap)) / parseFloat(grid.gridAutoRows));
      return { card, span };
    });
    for (const { card, span } of rows) card.style.gridRowEnd = `span ${span}`;
  });

  try {
    const saved: unknown = JSON.parse(localStorage.getItem(agentPreference) ?? "[]");
    if (Array.isArray(saved)) {
      for (const id of saved) if (typeof id === "string") hidden.add(id);
    }
  } catch { /* Preferences are optional in a temporary WebView. */ }

  from.value = to.value = localDay(new Date());

  const syncCurrencyBtn = () => {
    const cur = getCurrency();
    currencyBtn.textContent = cur === "CNY" ? "¥ CNY" : "$ USD";
  };
  syncCurrencyBtn();
  currencyBtn.onclick = () => void toggleCurrency();
  pricingBtn.onclick = () => openPricingModal();
  onPricingChanged(() => {
    syncCurrencyBtn();
    if (result) applyAgents();
  });

  byId("showHeat").onclick = () => {
    byId("quickProjectMenu").hidePopover();
    document.body.classList.add("show-heat");
    document.body.classList.remove("show-sessions");
    byId("sessionPage").classList.add("hide");
    page.classList.remove("hide");
    for (const id of ["showFiles", "showSessions", "showHeat"]) {
      byId(id).classList.toggle("on", id === "showHeat");
      byId(id).setAttribute("aria-pressed", String(id === "showHeat"));
    }
    if (!result && !loading) void load();
  };

  function hideTip() {
    tip.classList.add("hide");
  }

  function positionTip(event: MouseEvent) {
    const pad = 14;
    const width = tip.offsetWidth;
    const height = tip.offsetHeight;
    const left = event.clientX + pad + width <= window.innerWidth
      ? event.clientX + pad : Math.max(6, event.clientX - pad - width);
    const top = event.clientY + pad + height <= window.innerHeight
      ? event.clientY + pad : Math.max(6, event.clientY - pad - height);
    tip.style.left = `${left}px`;
    tip.style.top = `${top}px`;
  }

  function dayMetricValue(entry?: EnrichedDay): number {
    if (!entry) return 0;
    return metric === "cost" ? entry.costUsd : entry.chars;
  }

  function formatMetricValue(val: number, compact = true): string {
    if (metric === "cost") return formatCost(val, { compact });
    return compact ? formatCharsCompact(Math.round(val)) : `${number.format(Math.round(val))} 字`;
  }

  function formatAxisTick(val: number): string {
    if (val <= 0) return metric === "cost" ? (getCurrency() === "CNY" ? "¥0" : "$0") : "0";
    if (metric === "cost") return formatCost(val, { compact: true });
    if (val >= 1_000_000) return `${(val / 1_000_000).toFixed(val >= 10_000_000 ? 0 : 1)}M`;
    if (val >= 10_000) return `${(val / 10_000).toFixed(val >= 100_000 ? 0 : 1)}万`;
    if (val >= 1_000) return `${(val / 1_000).toFixed(1)}k`;
    return String(Math.round(val));
  }

  function exportDatesFor(dayKey?: string): AgentDateRange | undefined {
    if (dayKey) return { from: dayKey, to: dayKey };
    if (result?.from && result?.to) return { from: result.from, to: result.to };
    return undefined;
  }

  function projectCard(project: EnrichedProject, label: string, dayKey?: string) {
    const card = node("article", "heat-project");
    const head = node("div", "heat-card-head");
    const name = node("strong", "", project.name);
    name.title = project.name;
    const headStats = node("span", "heat-card-stats");
    if (project.costUsd > 0) {
      const costPill = node("span", "heat-cost-badge", formatCost(project.costUsd));
      costPill.title = `项目预估费用 ${formatDualCost(project.costUsd)}`;
      headStats.append(costPill);
    }
    headStats.append(node("span", "muted", `${number.format(project.chars)} 字`));
    head.append(name, headStats);

    const folder = node("div", "muted small heat-folder", project.folder);
    folder.title = project.folder;
    card.append(head);
    const dates = exportDatesFor(dayKey);
    if (project.folder) {
      card.append(folder);
      card.tabIndex = -1;
      card.title = `右键导出「${project.name}」全部 Agent 对话`;
      card.oncontextmenu = (event) => openProjectMenu(event, {
        folder: project.folder,
        projectName: project.name,
        fromHeat: true,
        dates,
        highlightTarget: card,
      });
    }

    const totalMetric = metric === "cost" && project.costUsd > 0 ? project.costUsd : project.chars;
    for (const agent of project.agents) {
      const row = node("button", "heat-agent-row");
      row.type = "button";
      const val = metric === "cost" && project.costUsd > 0 ? agent.effCostUsd : agent.chars;
      const share = totalMetric > 0 ? (val / totalMetric) * 100 : 0;
      const percentage = share === 0 ? "0%" : share < 1 ? "<1%" : `${Math.round(share)}%`;
      const shareBar = node("span", "heat-agent-share");
      shareBar.style.setProperty("--share", `${Math.min(100, share)}%`);
      shareBar.title = metric === "cost" ? `占项目预估费用 ${percentage}` : `占项目对话字数 ${percentage}`;
      shareBar.setAttribute("aria-label", shareBar.title);
      row.title = project.folder
        ? `左键查看 ${project.name} · ${agentName(agent.agent)} 的会话；右键仅导出该 Agent 对话`
        : `查看 ${project.name} · ${agentName(agent.agent)} 的会话`;

      const statsWrap = node("span", "heat-agent-metrics");
      statsWrap.append(
        node("span", "heat-agent-stat muted", `${number.format(agent.sessions.length)} 个会话`),
        node("strong", "heat-agent-stat", `${number.format(agent.chars)} 字`),
      );
      if (agent.effCostUsd > 0) {
        const cTag = node("span", "heat-agent-cost", formatCost(agent.effCostUsd));
        cTag.title = formatDualCost(agent.effCostUsd);
        statsWrap.append(cTag);
      }
      statsWrap.append(node("span", "heat-agent-stat muted", percentage));

      row.append(agentLogo(agent.agent), node("span", "heat-agent-name", agentName(agent.agent)), statsWrap, shareBar);
      row.onclick = () => {
        picker.open = false;
        openSessions(agent.agent, project.name, label, agent.sessions);
      };
      if (project.folder) {
        row.oncontextmenu = (event) => {
          event.stopPropagation();
          openProjectMenu(event, {
            folder: project.folder,
            projectName: project.name,
            fromHeat: true,
            agent: agent.agent,
            dates,
            highlightTarget: row,
          });
        };
      }
      card.append(row);
    }
    projectLayout.observe(card, { box: "border-box" });
    return card;
  }

  function clearCards(container: HTMLElement) {
    for (const card of container.querySelectorAll(".heat-project")) projectLayout.unobserve(card);
    container.replaceChildren();
  }

  function renderDetail() {
    detail.classList.toggle("hide", !picked || mode === "projects");
    clearCards(detail);
    if (!picked || mode === "projects") return;
    const entry = days.get(picked);
    const head = node("div", "heat-detail-head");
    const title = node("h2", "", dayLabel(picked));
    head.append(title);
    if (entry) {
      const pills = node("div", "heat-detail-pills");
      pills.append(node("span", "heat-pill", `${number.format(entry.chars)} 字`));
      if (entry.costUsd > 0) {
        const costPill = node("span", "heat-pill cost", `预估 ${formatCost(entry.costUsd)}`);
        costPill.title = formatDualCost(entry.costUsd);
        pills.append(costPill);
      }
      const totalTok = entry.input + entry.output + entry.cacheRead + entry.cacheWrite;
      if (totalTok > 0) {
        pills.append(node("span", "heat-pill muted", `${formatTokens(totalTok)} tok`));
      }
      pills.append(node("span", "heat-pill muted", `${number.format(entry.projects.length)} 个项目`));
      head.append(pills);
    } else {
      head.append(node("span", "muted small", "当天没有对话记录"));
    }
    detail.append(head);
    if (entry) {
      const grid = node("div", "heat-projects");
      for (const project of entry.projects) grid.append(projectCard(project, dayLabel(picked), picked));
      detail.append(grid);
    }
  }

  function buildTipContent(day: string) {
    const entry = days.get(day);
    tip.replaceChildren();
    const head = node("div", "heat-tip-head");
    head.append(node("strong", "", dayLabel(day)));
    tip.append(head);

    if (!entry) {
      tip.append(node("span", "muted small", "暂无对话记录"));
      return;
    }

    const metrics = node("div", "heat-tip-metrics");
    metrics.append(node("span", "", `对话：${number.format(entry.chars)} 字`));
    if (entry.costUsd > 0) {
      metrics.append(node("span", "heat-tip-cost", `费用：${formatDualCost(entry.costUsd)}`));
    } else if (entry.unpriced > 0) {
      metrics.append(node("span", "muted", `含 ${entry.unpriced} 个未定价模型`));
    }
    const tok = entry.input + entry.output + entry.cacheRead + entry.cacheWrite;
    if (tok > 0) {
      metrics.append(node("span", "muted", `Token：${formatTokens(tok)}（入 ${formatTokens(entry.input)} / 出 ${formatTokens(entry.output)}）`));
    }
    tip.append(metrics);

    if (entry.projects.length) {
      const list = node("div", "heat-tip-projects");
      for (const proj of entry.projects.slice(0, 3)) {
        const row = node("div", "heat-tip-proj");
        const val = metric === "cost" && proj.costUsd > 0 ? formatCost(proj.costUsd) : formatCharsCompact(proj.chars);
        row.append(node("span", "heat-tip-proj-name", proj.name), node("strong", "", val));
        list.append(row);
      }
      if (entry.projects.length > 3) {
        list.append(node("span", "muted small", `另有 ${entry.projects.length - 3} 个项目…`));
      }
      tip.append(list);
    }
  }

  function dayButton(day: string, className: string) {
    const button = node("button", className);
    button.type = "button";
    const entry = days.get(day);
    const desc = `${dayLabel(day)} · ${number.format(entry?.chars ?? 0)} 字${entry?.costUsd ? ` · ${formatCost(entry.costUsd)}` : ""}`;
    button.setAttribute("aria-label", desc);
    button.setAttribute("aria-pressed", String(day === picked));
    button.onmouseenter = (event) => {
      buildTipContent(day);
      tip.classList.remove("hide");
      positionTip(event);
    };
    button.onmousemove = positionTip;
    button.onmouseleave = hideTip;
    button.onclick = () => {
      view.querySelector('[aria-pressed="true"]')?.setAttribute("aria-pressed", "false");
      button.setAttribute("aria-pressed", "true");
      picked = day;
      hideTip();
      renderDetail();
      if (mode === "days") render();
    };
    return button;
  }

  function makeLegend() {
    const scale = node("div", "heat-scale");
    scale.append(node("span", "heat-scale-txt", "少"));
    for (let i = 0; i <= 4; i++) scale.append(node("i", `heat-swatch lv${i}`));
    scale.append(node("span", "heat-scale-txt", "多"));
    return scale;
  }

  function renderGrid(list: string[], max: number) {
    const today = localDay(new Date());
    const card = node("section", `heat-card metric-${metric}`);
    const cardHead = node("div", "heat-section-head");
    const left = node("div", "heat-section-title");
    const streak = longestStreak(list, (d) => dayMetricValue(days.get(d)) > 0);
    left.append(
      node("h3", "", metric === "cost" ? "每日费用热力图" : "每日对话热力图"),
      node("span", "muted small", `共 ${list.length} 天 · ${days.size} 天活跃${streak > 1 ? ` · 最长连续 ${streak} 天` : ""}`),
    );
    cardHead.append(left, makeLegend());
    card.append(cardHead);

    // 1. Short range (<= 7 days): sleek horizontal cards with progress bars
    if (list.length <= 7) {
      const tiles = node("div", "heat-tiles-week");
      for (const day of list) {
        const entry = days.get(day);
        const val = dayMetricValue(entry);
        const lv = level(val, max);
        const tile = dayButton(day, `heat-week-card lv${lv}${day === today ? " is-today" : ""}`);
        const top = node("div", "heat-week-top");
        top.append(node("span", "heat-week-date", dayLabel(day).replace(" 星期", " · 周")));
        if (day === today) top.append(node("span", "heat-today-dot", "今天"));
        const mainText = val > 0 ? formatMetricValue(val, true) : "无记录";
        const subText = metric === "cost"
          ? (entry?.chars ? formatCharsCompact(entry.chars) : "—")
          : (entry?.costUsd ? formatCost(entry.costUsd) : (entry?.projects.length ? `${entry.projects.length} 个项目` : "—"));
        const bar = node("div", "heat-week-bar");
        const fill = node("span", "heat-week-bar-fill");
        fill.style.width = `${max > 0 && val > 0 ? Math.max(4, (val / max) * 100) : 0}%`;
        bar.append(fill);
        tile.append(
          top,
          node("strong", `heat-week-val${val === 0 ? " muted" : ""}`, mainText),
          node("span", "heat-week-sub muted small", subText),
          bar,
        );
        tiles.append(tile);
      }
      card.append(tiles);
      return card;
    }

    const lead = (parseDay(list[0]!).getDay() + 6) % 7;
    const weekdays = ["一", "二", "三", "四", "五", "六", "日"];

    // 2. Calendar range (8-42 days): modern rounded calendar cells
    if (list.length <= 42) {
      const calendar = node("div", "heat-calendar-v2");
      for (const [idx, name] of weekdays.entries()) {
        calendar.append(node("span", `heat-cal-weekday${idx >= 5 ? " weekend" : ""}`, `周${name}`));
      }
      for (const [index, day] of list.entries()) {
        const entry = days.get(day);
        const val = dayMetricValue(entry);
        const lv = level(val, max);
        const date = parseDay(day);
        const isWeekend = date.getDay() === 0 || date.getDay() === 6;
        const tile = dayButton(day, `heat-cal-cell lv${lv}${day === today ? " is-today" : ""}${isWeekend ? " weekend" : ""}`);
        if (index === 0) tile.style.gridColumnStart = String(lead + 1);

        const top = node("div", "heat-cal-top");
        const isMonthStart = index === 0 || date.getDate() === 1;
        const dateText = isMonthStart ? `${date.getMonth() + 1}/${date.getDate()}` : String(date.getDate());
        top.append(node("span", `heat-cal-num${isMonthStart ? " month-start" : ""}`, dateText));
        if (day === today) {
          top.append(node("span", "heat-cal-today", "今"));
        } else if (entry?.projects.length) {
          top.append(node("span", "heat-cal-proj", `${entry.projects.length}项`));
        }
        tile.append(top);

        if (val > 0) {
          tile.append(node("strong", "heat-cal-val", formatMetricValue(val, true)));
          const secondary = metric === "cost"
            ? (entry?.chars ? formatCharsCompact(entry.chars) : "")
            : (entry?.costUsd ? formatCost(entry.costUsd) : "");
          if (secondary) tile.append(node("span", "heat-cal-sub", secondary));
        } else {
          tile.append(node("span", "heat-cal-empty", "—"));
        }
        calendar.append(tile);
      }
      card.append(calendar);
      return card;
    }

    // 3. Multi-month contribution matrix (> 42 days)
    const weeks = Math.ceil((lead + list.length) / 7);
    const scroll = node("div", "heat-matrix-scroll");
    const board = node("div", "heat-grid");
    board.style.setProperty("--weeks", String(weeks));
    for (const [index, name] of weekdays.entries()) {
      const label = node("span", "heat-weekday", name);
      label.style.gridArea = `${index + 2} / 1`;
      board.append(label);
    }

    let lastMonth = "";
    for (const [index, day] of list.entries()) {
      const slot = index + lead;
      const column = Math.floor(slot / 7) + 2;
      const month = day.slice(0, 7);
      if (month !== lastMonth && (index === 0 || slot % 7 === 0)) {
        const label = node("span", "heat-month", `${Number(day.slice(5, 7))}月`);
        label.style.gridArea = `1 / ${column}`;
        board.append(label);
        lastMonth = month;
      }
      const cell = dayButton(day, `heat-cell lv${level(dayMetricValue(days.get(day)), max)}`);
      cell.style.gridArea = `${slot % 7 + 2} / ${column}`;
      board.append(cell);
    }
    scroll.append(board);
    card.append(scroll);
    return card;
  }

  function renderDays(list: string[], max: number) {
    const card = node("section", `heat-card metric-${metric}`);
    let sum = 0;
    let activeCount = 0;
    let peakDay = "";
    let peakVal = 0;
    for (const d of list) {
      const v = dayMetricValue(days.get(d));
      sum += v;
      if (v > 0) activeCount++;
      if (v > peakVal) {
        peakVal = v;
        peakDay = d;
      }
    }
    const avg = activeCount > 0 ? sum / activeCount : 0;
    const ceil = niceCeiling(max);

    const cardHead = node("div", "heat-section-head");
    const left = node("div", "heat-section-title");
    left.append(
      node("h3", "", metric === "cost" ? "每日费用趋势" : "每日对话趋势"),
      node("span", "muted small",
        peakVal > 0
          ? `日均 ${formatMetricValue(avg, true)} · 峰值 ${formatMetricValue(peakVal, true)} (${shortDay(peakDay)})`
          : "暂无数据"),
    );
    const rightLegend = node("div", "heat-chart-legend small muted");
    rightLegend.append(
      node("span", "heat-legend-bar-dot"),
      node("span", "", metric === "cost" ? "每日费用" : "每日字数"),
      node("span", "heat-legend-avg-line"),
      node("span", "", "日均线"),
    );
    cardHead.append(left, rightLegend);
    card.append(cardHead);

    const chart = node("div", "heat-chart");
    const yAxis = node("div", "heat-chart-yaxis");
    for (const ratio of [1, 2 / 3, 1 / 3, 0]) {
      yAxis.append(node("span", "heat-chart-ytick", formatAxisTick(ceil * ratio)));
    }

    const plotScroll = node("div", "heat-chart-scroll");
    const plotWrap = node("div", "heat-chart-plot-wrap");
    const minBarWidth = list.length > 60 ? 12 : list.length > 35 ? 18 : 26;
    plotWrap.style.minWidth = `${Math.max(400, list.length * minBarWidth)}px`;

    const canvas = node("div", "heat-chart-canvas");
    for (let i = 0; i < 4; i++) canvas.append(node("span", "heat-chart-hline"));
    if (avg > 0 && ceil > 0) {
      const avgPct = Math.min(98, Math.max(2, (avg / ceil) * 100));
      const avgLine = node("div", "heat-chart-avg");
      avgLine.style.bottom = `${avgPct}%`;
      avgLine.append(node("span", "heat-chart-avg-tag", `日均 ${formatMetricValue(avg, true)}`));
      canvas.append(avgLine);
    }

    const barsRow = node("div", "heat-bars-v2");
    const xAxis = node("div", "heat-chart-xaxis");
    const labelEvery = Math.max(1, Math.ceil(list.length / 10));
    const lastIdx = list.length - 1;

    for (const [index, day] of list.entries()) {
      const val = dayMetricValue(days.get(day));
      const pct = val > 0 && ceil > 0 ? Math.max(2.5, (val / ceil) * 100) : 0;
      const isPeak = day === peakDay && peakVal > 0;
      const isPicked = day === picked;

      const col = dayButton(day, `heat-col-v2${isPeak ? " is-peak" : ""}${val === 0 ? " is-zero" : ""}`);
      const track = node("span", "heat-col-track-v2");
      const fill = node("span", "heat-col-fill-v2");
      fill.style.height = `${pct}%`;
      if (isPicked || (isPeak && list.length <= 45)) {
        const tag = node("span", "heat-col-callout", formatAxisTick(val));
        fill.append(tag);
      }
      track.append(fill);
      col.append(track);
      barsRow.append(col);

      const showTick = index === 0 || index === lastIdx || (index % labelEvery === 0 && lastIdx - index >= Math.ceil(labelEvery * 0.6));
      const tick = node("span", `heat-col-xlabel${isPicked ? " on" : ""}`, showTick ? shortDay(day) : "");
      xAxis.append(tick);
    }

    canvas.append(barsRow);
    plotWrap.replaceChildren(canvas, xAxis);
    plotScroll.append(plotWrap);
    chart.append(yAxis, plotScroll);
    card.append(chart);
    return card;
  }

  function renderProjects() {
    const totals = new Map<string, EnrichedProject>();
    for (const day of days.values()) {
      for (const project of day.projects) {
        const kept = totals.get(project.folder) ?? {
          name: project.name,
          folder: project.folder,
          chars: 0,
          costUsd: 0,
          unpriced: 0,
          input: 0,
          output: 0,
          cacheRead: 0,
          cacheWrite: 0,
          agents: [],
        };
        kept.chars += project.chars;
        kept.costUsd += project.costUsd;
        kept.unpriced += project.unpriced;
        kept.input += project.input;
        kept.output += project.output;
        kept.cacheRead += project.cacheRead;
        kept.cacheWrite += project.cacheWrite;
        for (const agent of project.agents) {
          const found = kept.agents.find((item) => item.agent === agent.agent);
          if (found) {
            found.chars += agent.chars;
            found.effCostUsd += agent.effCostUsd;
            found.effUnpriced += agent.effUnpriced;
            found.effInput += agent.effInput;
            found.effOutput += agent.effOutput;
            found.effCacheRead += agent.effCacheRead;
            found.effCacheWrite += agent.effCacheWrite;
            found.sessions.push(...agent.sessions);
          } else {
            kept.agents.push({ ...agent, sessions: [...agent.sessions] });
          }
        }
        totals.set(project.folder, kept);
      }
    }
    const ranked = [...totals.values()].sort((a, b) => {
      if (metric === "cost" && b.costUsd !== a.costUsd) return b.costUsd - a.costUsd;
      return b.chars - a.chars || a.folder.localeCompare(b.folder, "zh");
    });
    const board = node("div", "heat-projects");
    for (const project of ranked) {
      project.agents.sort((a, b) => {
        if (metric === "cost" && b.effCostUsd !== a.effCostUsd) return b.effCostUsd - a.effCostUsd;
        return b.chars - a.chars || a.agent.localeCompare(b.agent);
      });
      for (const agent of project.agents) agent.sessions = [...new Set(agent.sessions)];
      board.append(projectCard(project, rangeLabel));
    }
    return board;
  }

  function renderKpi(list: string[]) {
    kpiBox.replaceChildren();
    if (!result || !days.size) {
      kpiBox.classList.add("hide");
      return;
    }
    kpiBox.classList.remove("hide");

    let totalChars = 0;
    let totalCostUsd = 0;
    let totalInput = 0;
    let totalOutput = 0;
    let totalCacheRead = 0;
    let totalCacheWrite = 0;
    const unpricedModels = new Set<string>();
    const modelCosts = new Map<string, { costUsd: number; tokens: number }>();
    const agentTotals = new Map<string, { chars: number; costUsd: number }>();
    let peakDay = "";
    let peakChars = 0;

    for (const [d, entry] of days.entries()) {
      totalChars += entry.chars;
      totalCostUsd += entry.costUsd;
      totalInput += entry.input;
      totalOutput += entry.output;
      totalCacheRead += entry.cacheRead;
      totalCacheWrite += entry.cacheWrite;
      if (entry.chars > peakChars) {
        peakChars = entry.chars;
        peakDay = d;
      }
      for (const proj of entry.projects) {
        for (const ag of proj.agents) {
          const prevAg = agentTotals.get(ag.agent) ?? { chars: 0, costUsd: 0 };
          prevAg.chars += ag.chars;
          prevAg.costUsd += ag.effCostUsd;
          agentTotals.set(ag.agent, prevAg);
          for (const m of ag.models ?? []) {
            const cur = computeHeatAgentCost({ ...ag, models: [m] });
            const prevM = modelCosts.get(m.model) ?? { costUsd: 0, tokens: 0 };
            prevM.costUsd += cur.costUsd;
            prevM.tokens += (m.input ?? 0) + (m.output ?? 0) + (m.cacheRead ?? 0) + (m.cacheWrite ?? 0);
            modelCosts.set(m.model, prevM);
            if (cur.unpriced > 0) unpricedModels.add(m.model);
          }
        }
      }
    }

    const totalTokens = totalInput + totalOutput + totalCacheRead + totalCacheWrite;
    const promptTokens = totalInput + totalCacheRead + totalCacheWrite;
    const cacheRate = promptTokens > 0 ? Math.round((totalCacheRead / promptTokens) * 100) : 0;

    const mkKpi = (label: string, value: string, sub: string, accent = "", onClick?: () => void) => {
      const card = node(onClick ? "button" : "div", `heat-kpi-card${accent ? ` ${accent}` : ""}${onClick ? " clickable" : ""}`);
      if (card instanceof HTMLButtonElement) card.type = "button";
      card.append(
        node("span", "heat-kpi-label", label),
        node("strong", "heat-kpi-val", value),
        node("span", "heat-kpi-sub muted small", sub),
      );
      if (onClick) card.onclick = onClick;
      return card;
    };

    const otherCurrency = getCurrency() === "CNY" ? "USD" : "CNY";
    const costSub = unpricedModels.size > 0
      ? `${formatCost(totalCostUsd, { currency: otherCurrency })} · ${unpricedModels.size} 个模型未定价（点击配置）`
      : `约 ${formatCost(totalCostUsd, { currency: otherCurrency })} · 点击管理单价`;
    kpiBox.append(mkKpi("预估总费用", formatCost(totalCostUsd), costSub, "kpi-cost", () => openPricingModal()));

    const tokSub = totalTokens > 0
      ? `${formatTokens(totalTokens)} tok${cacheRate > 0 ? ` · 缓存命中 ${cacheRate}%` : ""}`
      : `${number.format(totalChars)} 字`;
    kpiBox.append(mkKpi("总对话量", formatCharsCompact(totalChars), tokSub, "kpi-chars"));

    const avgChars = days.size > 0 ? totalChars / days.size : 0;
    const avgCost = days.size > 0 ? totalCostUsd / days.size : 0;
    const activeSub = `日均 ${formatCharsCompact(Math.round(avgChars))}${avgCost > 0 ? ` · ${formatCost(avgCost)}` : ""}${peakDay ? ` · 峰值 ${shortDay(peakDay)}` : ""}`;
    kpiBox.append(mkKpi("活跃天数", `${days.size} / ${list.length} 天`, activeSub));

    const topModel = [...modelCosts.entries()].sort((a, b) => (b[1].costUsd - a[1].costUsd) || (b[1].tokens - a[1].tokens))[0];
    const topAgent = [...agentTotals.entries()].sort((a, b) => (metric === "cost" ? b[1].costUsd - a[1].costUsd : b[1].chars - a[1].chars))[0];
    if (topModel) {
      const share = totalCostUsd > 0 && topModel[1].costUsd > 0
        ? `占费用 ${Math.round((topModel[1].costUsd / totalCostUsd) * 100)}%`
        : `${formatTokens(topModel[1].tokens)} tok`;
      const agNote = topAgent ? ` · 主力 Agent: ${agentName(topAgent[0])}` : "";
      kpiBox.append(mkKpi("主力模型", topModel[0].slice(topModel[0].lastIndexOf("/") + 1), `${share}${agNote}`));
    } else if (topAgent) {
      const share = totalChars > 0 ? Math.round((topAgent[1].chars / totalChars) * 100) : 0;
      kpiBox.append(mkKpi("主力 Agent", agentName(topAgent[0]), `占对话字数 ${share}%`));
    }
  }

  function render() {
    hideTip();
    clearCards(view);
    renderDetail();
    if (!result) {
      kpiBox.classList.add("hide");
      return;
    }
    if (!result.agents.some((id) => !hidden.has(id))) {
      kpiBox.classList.add("hide");
      view.append(node("p", "muted", result.agents.length ? "请选择要统计的 Agent。" : "尚未发现本地 Agent。"));
      return;
    }
    const list = eachDay(result.from, result.to);
    renderKpi(list);
    if (mode === "projects") {
      view.append(days.size ? renderProjects() : node("p", "muted", "这段时间没有对话。"));
      return;
    }
    let max = 0;
    for (const day of days.values()) max = Math.max(max, dayMetricValue(day));
    view.append(mode === "days" ? renderDays(list, max) : renderGrid(list, max));
  }

  function applyAgents() {
    const visible = agentIDs.filter((id) => !hidden.has(id));
    summary.textContent = `Agent ${visible.length}/${agentIDs.length}`;
    if (!result) return;
    days = new Map();
    let totalChars = 0;
    let totalCostUsd = 0;
    let skipped = 0;
    for (const id of visible) skipped += result.skipped?.[id] ?? 0;

    for (const [date, day] of Object.entries(result.days ?? {})) {
      const projects: EnrichedProject[] = [];
      for (const project of day.projects) {
        const agents: EnrichedAgent[] = [];
        for (const ag of project.agents) {
          if (hidden.has(ag.agent)) continue;
          const c = computeHeatAgentCost(ag);
          agents.push({
            ...ag,
            effCostUsd: c.costUsd,
            effUnpriced: c.unpriced,
            effInput: c.input,
            effOutput: c.output,
            effCacheRead: c.cacheRead,
            effCacheWrite: c.cacheWrite,
          });
        }
        const chars = agents.reduce((sum, a) => sum + a.chars, 0);
        const costUsd = agents.reduce((sum, a) => sum + a.effCostUsd, 0);
        const unpriced = agents.reduce((sum, a) => sum + a.effUnpriced, 0);
        const input = agents.reduce((sum, a) => sum + a.effInput, 0);
        const output = agents.reduce((sum, a) => sum + a.effOutput, 0);
        const cacheRead = agents.reduce((sum, a) => sum + a.effCacheRead, 0);
        const cacheWrite = agents.reduce((sum, a) => sum + a.effCacheWrite, 0);
        if (chars <= 0 && costUsd <= 0 && input + output + cacheRead + cacheWrite <= 0) continue;
        agents.sort((a, b) => (metric === "cost" && b.effCostUsd !== a.effCostUsd ? b.effCostUsd - a.effCostUsd : b.chars - a.chars) || a.agent.localeCompare(b.agent));
        projects.push({
          name: project.name,
          folder: project.folder,
          chars,
          costUsd,
          unpriced,
          input,
          output,
          cacheRead,
          cacheWrite,
          agents,
        });
      }
      if (!projects.length) continue;
      projects.sort((a, b) => (metric === "cost" && b.costUsd !== a.costUsd ? b.costUsd - a.costUsd : b.chars - a.chars) || a.folder.localeCompare(b.folder, "zh"));
      const entry: EnrichedDay = {
        chars: projects.reduce((s, p) => s + p.chars, 0),
        costUsd: projects.reduce((s, p) => s + p.costUsd, 0),
        unpriced: projects.reduce((s, p) => s + p.unpriced, 0),
        input: projects.reduce((s, p) => s + p.input, 0),
        output: projects.reduce((s, p) => s + p.output, 0),
        cacheRead: projects.reduce((s, p) => s + p.cacheRead, 0),
        cacheWrite: projects.reduce((s, p) => s + p.cacheWrite, 0),
        projects,
      };
      days.set(date, entry);
      totalChars += entry.chars;
      totalCostUsd += entry.costUsd;
    }

    const warnings = skipped ? ` · ${number.format(skipped)} 个会话正文不可读取` : "";
    const costPart = totalCostUsd > 0 ? ` · 预估 ${formatCost(totalCostUsd)}` : "";
    status.textContent = `${rangeLabel} · ${number.format(totalChars)} 字${costPart} · ${number.format(days.size)} 天有对话${warnings}`;
    render();
  }

  function updatePicker() {
    pickerList.replaceChildren();
    for (const id of [...agentIDs].sort((a, b) => agentName(a).localeCompare(agentName(b), "zh"))) {
      const label = node("label");
      const checkbox = node("input");
      checkbox.type = "checkbox";
      checkbox.checked = !hidden.has(id);
      checkbox.onchange = () => {
        if (checkbox.checked) hidden.delete(id);
        else hidden.add(id);
        saveAgents();
      };
      label.append(checkbox, agentLogo(id), node("span", "", agentName(id)));
      pickerList.append(label);
    }
  }

  function saveAgents() {
    try { localStorage.setItem(agentPreference, JSON.stringify([...hidden])); } catch { /* Keep the current selection. */ }
    applyAgents();
  }

  byId("heatAllAgents").onclick = () => {
    hidden.clear();
    updatePicker();
    saveAgents();
  };
  byId("heatNoAgents").onclick = () => {
    for (const id of agentIDs) hidden.add(id);
    updatePicker();
    saveAgents();
  };
  document.addEventListener("click", (event) => {
    if (!picker.contains(event.target as Node)) picker.open = false;
  });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && picker.open) {
      picker.open = false;
      summary.focus();
    }
  });
  window.addEventListener("resize", hideTip);
  page.addEventListener("scroll", hideTip, true);

  function timeRange() {
    const selected = range.value;
    if (selected === "custom") {
      return { start: from.value, end: to.value, label: from.value === to.value ? from.value : `${from.value} 至 ${to.value}` };
    }
    const now = new Date();
    const start = new Date(now);
    const value = amount.valueAsNumber;
    if (selected === "hours") {
      start.setTime(now.getTime() - value * 3_600_000);
    } else if (selected === "days" || selected === "weeks") {
      start.setDate(now.getDate() - value * (selected === "weeks" ? 7 : 1));
    } else if (selected === "months") {
      const day = now.getDate();
      start.setDate(1);
      start.setMonth(start.getMonth() - value);
      const last = new Date(start.getFullYear(), start.getMonth() + 1, 0).getDate();
      start.setDate(Math.min(day, last));
    } else {
      start.setHours(0, 0, 0, 0);
      if (selected === "week") start.setDate(start.getDate() - (start.getDay() + 6) % 7);
      if (selected === "month") start.setDate(1);
    }
    const preset = presets[selected as keyof typeof presets];
    const title = preset ? `近 ${value} ${preset.unit}` : range.selectedOptions[0]?.textContent;
    return { start: start.toISOString(), end: now.toISOString(), label: `${title} · ${clock.format(start)} 至 ${clock.format(now)}` };
  }

  async function load() {
    if (!form.reportValidity()) return;
    if (range.value === "custom" && (!from.value || !to.value || from.value > to.value)) {
      status.textContent = "请选择有效的开始和结束日期。";
      return;
    }
    pending = timeRange();
    result = undefined;
    days.clear();
    picked = "";
    status.textContent = `${pending.label} · 正在统计对话…`;
    render();
    if (loading) return;
    loading = true;
    while (pending) {
      const { start, end, label } = pending;
      pending = undefined;
      try {
        const data = await Service.agentHeatmap(start, end);
        if (pending) continue;
        result = data;
        agentIDs = data.agents;
        rangeLabel = label;
        updatePicker();
        applyAgents();
      } catch (error) {
        if (!pending) status.textContent = error instanceof Error ? error.message : String(error);
      }
    }
    loading = false;
  }

  form.onsubmit = (event) => {
    event.preventDefault();
    void load();
  };
  range.onchange = () => {
    const preset = presets[range.value as keyof typeof presets];
    byId("heatAmountField").classList.toggle("hide", !preset);
    byId("heatDates").classList.toggle("hide", range.value !== "custom");
    amount.disabled = !preset;
    if (preset) {
      amount.value = String(preset.amount);
      byId("heatUnit").textContent = preset.unit;
    }
    if (range.value !== "custom") void load();
  };
  styles.onclick = (event) => {
    const button = (event.target as HTMLElement).closest<HTMLButtonElement>("[data-style]");
    if (!button?.dataset.style) return;
    mode = button.dataset.style as typeof mode;
    for (const item of styles.querySelectorAll("button")) {
      item.classList.toggle("on", item === button);
      item.setAttribute("aria-pressed", String(item === button));
    }
    render();
  };
  metricSeg.onclick = (event) => {
    const button = (event.target as HTMLElement).closest<HTMLButtonElement>("[data-metric]");
    if (!button?.dataset.metric) return;
    metric = button.dataset.metric as typeof metric;
    for (const item of metricSeg.querySelectorAll("button")) {
      item.classList.toggle("on", item === button);
      item.setAttribute("aria-pressed", String(item === button));
    }
    applyAgents();
  };
}
