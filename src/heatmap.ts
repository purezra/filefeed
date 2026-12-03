import { Service, type HeatDay, type HeatProject, type Heatmap } from "./mygo";
import { agentLogo, agentName } from "./agent-sessions";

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
  element.className = className;
  element.textContent = text;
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

function level(chars: number, max: number) {
  return chars ? Math.ceil(chars / max * 4) : 0;
}

type OpenSessions = (agent: string, project: string, label: string, keys: string[]) => void;

export function bindHeatmap(openSessions: OpenSessions, openProjectMenu: (event: MouseEvent, folder: string, fromHeat: boolean) => void) {
  const page = byId("heatPage");
  const form = byId<HTMLFormElement>("heatControls");
  const range = byId<HTMLSelectElement>("heatRange");
  const amount = byId<HTMLInputElement>("heatAmount");
  const from = byId<HTMLInputElement>("heatFrom");
  const to = byId<HTMLInputElement>("heatTo");
  const status = byId("heatStatus");
  const view = byId("heatView");
  const detail = byId("heatDetail");
  const tip = byId("heatTip");
  const picker = byId<HTMLDetailsElement>("heatAgents");
  const pickerList = byId("heatAgentList");
  const summary = byId("heatAgentSummary");
  const styles = byId("heatStyle");
  let mode = "grid";
  let result: Heatmap | undefined;
  let rangeLabel = "";
  let days = new Map<string, HeatDay>();
  let picked = "";
  let loading = false;
  let pending: ReturnType<typeof timeRange> | undefined;
  let agentIDs: string[] = [];
  const hidden = new Set<string>();
  const projectLayout = new ResizeObserver((entries) => {
    // Reserve only this card's height plus a gap, so the next free column can fill.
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
    const pad = 12;
    const width = tip.offsetWidth;
    const height = tip.offsetHeight;
    const left = event.clientX + pad + width <= window.innerWidth
      ? event.clientX + pad : Math.max(0, event.clientX - pad - width);
    const top = event.clientY + pad + height <= window.innerHeight
      ? event.clientY + pad : Math.max(0, event.clientY - pad - height);
    tip.style.left = `${left}px`;
    tip.style.top = `${top}px`;
  }

  function projectCard(project: HeatProject, label: string) {
    const card = node("article", "heat-project");
    const head = node("div", "heat-card-head");
    const name = node("strong", "", project.name);
    name.title = project.name;
    head.append(name, node("span", "", `${number.format(project.chars)} 字`));
    const folder = node("div", "muted small heat-folder", project.folder);
    folder.title = project.folder;
    card.append(head);
    if (project.folder) {
      card.append(folder);
      card.tabIndex = -1;
      card.oncontextmenu = (event) => openProjectMenu(event, project.folder, true);
    }
    for (const agent of project.agents) {
      const row = node("button", "heat-agent-row");
      row.type = "button";
      const share = agent.chars / project.chars * 100;
      const percentage = share < 1 ? "<1%" : `${Math.round(share)}%`;
      const shareBar = node("span", "heat-agent-share");
      shareBar.style.setProperty("--share", `${share}%`);
      shareBar.title = `占项目对话字数 ${percentage}`;
      shareBar.setAttribute("aria-label", shareBar.title);
      row.title = `查看 ${project.name} · ${agentName(agent.agent)} 的会话`;
      row.append(agentLogo(agent.agent), node("span", "heat-agent-name", agentName(agent.agent)),
        node("span", "heat-agent-stat muted", `${number.format(agent.sessions.length)} 个会话`),
        node("strong", "heat-agent-stat", `${number.format(agent.chars)} 字`),
        node("span", "heat-agent-stat muted", percentage), shareBar);
      row.onclick = () => {
        picker.open = false;
        openSessions(agent.agent, project.name, label, agent.sessions);
      };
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
    detail.append(node("h2", "", `${dayLabel(picked)} · ${entry ? number.format(entry.chars) + " 字" : "没有对话"}`));
    if (entry) {
      const grid = node("div", "heat-projects");
      for (const project of entry.projects) grid.append(projectCard(project, dayLabel(picked)));
      detail.append(grid);
    }
  }

  function dayButton(day: string, className: string) {
    const button = node("button", className);
    button.type = "button";
    const chars = days.get(day)?.chars ?? 0;
    const description = `${dayLabel(day)} · ${number.format(chars)} 字`;
    button.setAttribute("aria-label", description);
    button.setAttribute("aria-pressed", String(day === picked));
    const project = days.get(day)?.projects[0];
    button.onmouseenter = (event) => {
      tip.replaceChildren(node("strong", "", description));
      if (project) tip.append(node("span", "", `${project.name} · ${number.format(project.chars)} 字`));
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
    };
    return button;
  }

  function renderGrid(list: string[], max: number) {
    if (list.length <= 7) {
      const tiles = node("div", "heat-tiles");
      for (const day of list) {
        const chars = days.get(day)?.chars ?? 0;
        const tile = dayButton(day, `heat-tile lv${level(chars, max)}`);
        tile.append(node("span", "", dayLabel(day)), node("strong", "", `${number.format(chars)} 字`));
        tiles.append(tile);
      }
      return tiles;
    }

    const lead = (parseDay(list[0]!).getDay() + 6) % 7;
    const weekdays = ["一", "二", "三", "四", "五", "六", "日"];
    if (list.length <= 42) {
      const calendar = node("div", "heat-grid heat-calendar");
      for (const name of weekdays) calendar.append(node("span", "heat-weekday", `周${name}`));
      for (const [index, day] of list.entries()) {
        const chars = days.get(day)?.chars ?? 0;
        const tile = dayButton(day, `heat-tile lv${level(chars, max)}`);
        if (index === 0) tile.style.gridColumnStart = String(lead + 1);
        const date = parseDay(day);
        tile.append(node("span", "", index === 0 || date.getDate() === 1 ? `${date.getMonth() + 1}/${date.getDate()}` : String(date.getDate())));
        if (chars) tile.append(node("strong", "", `${number.format(chars)} 字`));
        calendar.append(tile);
      }
      return calendar;
    }

    const weeks = Math.ceil((lead + list.length) / 7);
    const scroll = node("div", "heat-grid-scroll");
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
      const cell = dayButton(day, `heat-cell lv${level(days.get(day)?.chars ?? 0, max)}`);
      cell.style.gridArea = `${slot % 7 + 2} / ${column}`;
      board.append(cell);
    }
    const scale = node("div", "heat-scale", "少");
    for (let i = 0; i <= 4; i++) scale.append(node("span", `lv${i}`));
    scale.append("多");
    scroll.append(board, scale);
    return scroll;
  }

  function renderDays(list: string[], max: number) {
    const board = node("div", "heat-bars");
    const labelEvery = Math.max(1, Math.ceil(list.length / 12));
    for (const [index, day] of list.entries()) {
      const chars = days.get(day)?.chars ?? 0;
      const bar = dayButton(day, "heat-col");
      const track = node("span", "heat-col-track");
      const fill = node("span", "heat-col-fill");
      fill.style.height = `${chars ? Math.max(3, chars / max * 100) : 0}%`;
      track.append(fill);
      const label = index % labelEvery === 0 ? day.slice(5).replace("-", "/") : "";
      bar.append(track, node("span", "heat-col-label", label));
      board.append(bar);
    }
    return board;
  }

  function renderProjects() {
    const totals = new Map<string, HeatProject>();
    for (const day of days.values()) {
      for (const project of day.projects) {
        const kept = totals.get(project.folder) ?? { ...project, chars: 0, agents: [] };
        kept.chars += project.chars;
        for (const agent of project.agents) {
          const found = kept.agents.find((item) => item.agent === agent.agent);
          if (found) {
            found.chars += agent.chars;
            found.sessions.push(...agent.sessions);
          } else {
            kept.agents.push({ ...agent, sessions: [...agent.sessions] });
          }
        }
        totals.set(project.folder, kept);
      }
    }
    const ranked = [...totals.values()].sort((a, b) => b.chars - a.chars || a.folder.localeCompare(b.folder, "zh"));
    const board = node("div", "heat-projects");
    for (const project of ranked) {
      project.agents.sort((a, b) => b.chars - a.chars || a.agent.localeCompare(b.agent));
      for (const agent of project.agents) agent.sessions = [...new Set(agent.sessions)];
      board.append(projectCard(project, rangeLabel));
    }
    return board;
  }

  function render() {
    hideTip();
    clearCards(view);
    renderDetail();
    if (!result) return;
    if (!result.agents.some((id) => !hidden.has(id))) {
      view.append(node("p", "muted", result.agents.length ? "请选择要统计的 Agent。" : "尚未发现本地 Agent。"));
      return;
    }
    if (mode === "projects") {
      view.append(days.size ? renderProjects() : node("p", "muted", "这段时间没有对话。"));
      return;
    }
    const list = eachDay(result.from, result.to);
    let max = 0;
    for (const day of days.values()) max = Math.max(max, day.chars);
    view.append(mode === "days" ? renderDays(list, max) : renderGrid(list, max));
  }

  function applyAgents() {
    const visible = agentIDs.filter((id) => !hidden.has(id));
    summary.textContent = `Agent ${visible.length}/${agentIDs.length}`;
    if (!result) return;
    days = new Map();
    let total = 0;
    let skipped = 0;
    for (const id of visible) skipped += result.skipped?.[id] ?? 0;
    for (const [date, day] of Object.entries(result.days ?? {})) {
      const projects = day.projects.map((project) => {
        const agents = project.agents.filter((agent) => !hidden.has(agent.agent));
        return { ...project, agents, chars: agents.reduce((sum, agent) => sum + agent.chars, 0) };
      }).filter((project) => project.chars > 0).sort((a, b) => b.chars - a.chars || a.folder.localeCompare(b.folder, "zh"));
      if (!projects.length) continue;
      const chars = projects.reduce((sum, project) => sum + project.chars, 0);
      days.set(date, { chars, projects });
      total += chars;
    }
    const warnings = skipped ? ` · ${number.format(skipped)} 个会话正文不可读取` : "";
    status.textContent = `${rangeLabel} · ${number.format(total)} 字 · ${number.format(days.size)} 天有对话${warnings}`;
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
    mode = button.dataset.style;
    for (const item of styles.querySelectorAll("button")) {
      item.classList.toggle("on", item === button);
      item.setAttribute("aria-pressed", String(item === button));
    }
    render();
  };
}
