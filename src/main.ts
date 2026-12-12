import { Service, type SearchQuery, type Config, type Preset, type TypeGroup, type FileItem, type ImageFilter, type VideoFilter } from "./mygo";
import { bindSessions } from "./agent-sessions";
import { bindHeatmap } from "./heatmap";
import { initPricing } from "./pricing";

// ------------------------------------------------------------------ 常量
const TYPE_GROUPS: Record<string, string[]> = {
  doc: ["md", "txt", "doc", "docx", "pdf", "rtf", "odt", "pages"],
  code: ["go", "ts", "tsx", "js", "jsx", "py", "rs", "java", "c", "cpp", "h", "cs", "rb", "php", "sh", "sql", "json", "jsonl", "yaml", "yml", "toml", "xml"],
  image: ["png", "jpg", "jpeg", "gif", "webp", "bmp", "svg", "ico", "tif", "tiff", "heic", "avif"],
  video: ["mp4", "mkv", "mov", "avi", "flv", "wmv", "m4v", "mpg", "mpeg"],
  audio: ["mp3", "wav", "flac", "aac", "m4a", "ogg", "opus", "wma", "aiff"],
  archive: ["zip", "7z", "rar", "tar", "gz", "bz2", "xz", "zst"],
};
const OPTIONAL_TYPES: Record<string, string[]> = {
  doc: ["xls", "xlsx", "csv", "ppt", "pptx", "epub"],
  code: ["html", "css", "kt", "swift", "lua", "bat", "ps1", "ini"],
  image: ["jxl", "jfif", "heif", "apng", "psd", "dng"],
  video: ["webm", "ts", "mts", "m2ts", "mxf", "3gp", "vob", "ogv"],
  audio: ["ac3", "mka", "ape", "alac", "amr"],
  archive: ["tgz", "cab", "iso", "lz4"],
};
const MIN_CARD_WIDTH = 440;

// ------------------------------------------------------------------ 状态
const state = {
  exts: [] as string[],
  quickGroup: "",
  presetImageExts: [] as string[],
  presetVideoExts: [] as string[],
  keyword: "",
  timeMode: "past" as "past" | "range",
  pastValue: 24,
  pastUnit: "hour",
  from: "",
  to: "",
  timeField: "created" as "created" | "modified",
  sortBy: "time",
  limit: 500,
  exclude: [] as string[],
  config: null as Config | null,
  busy: false,
};

/** 当前选中的文件路径 */
const sel = new Set<string>();
/** shift 连选的锚点 */
let anchor: { type: string; index: number } | null = null;
const resultPaths = new Set<string>();
const resultGroups = new Map<string, TypeGroup>();
const foldedTypes = new Set<string>();
const listOffsets = new Map<string, number>();
const grid = document.getElementById("grid")!;
const waterfall = document.getElementById("waterfall")!;
const formatNav = document.getElementById("formatNav")!;
const presetShortcuts = document.getElementById("presetShortcuts")!;
const presetDialog = document.querySelector<HTMLDialogElement>("#modalPresets")!;
let searchPending = false;
let renderedQuery = "";
let renderedGroups = "";
let lastSearchAt = 0;
let refreshTimer: number | undefined;
let quickDraft: Record<string, string[]> = {};
let activePreset: { identity: string; filters: string } | null = null;
let savingPresets = false;

// ------------------------------------------------------------------ 小工具
// eslint-disable-next-line @typescript-eslint/no-explicit-any
const $ = (sel2: string): any => document.querySelector(sel2);

let toastTimer: number | undefined;
function toast(msg: string) {
  const el = $("#toast");
  el.textContent = msg;
  el.classList.add("on");
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => el.classList.remove("on"), 1800);
}

function setStatus(t: string) {
  $("#status").textContent = t;
}

function fmtTime(sec: number) {
  if (!sec) return "";
  const d = new Date(sec * 1000);
  const p = (n: number) => String(n).padStart(2, "0");
  const now = new Date();
  const sameYear = d.getFullYear() === now.getFullYear();
  const date = sameYear
    ? `${p(d.getMonth() + 1)}-${p(d.getDate())}`
    : `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
  return `${date} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

function nowLocalInput(offsetMs = 0) {
  const d = new Date(Date.now() + offsetMs);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

async function copyText(t: string) {
  try {
    await navigator.clipboard.writeText(t);
    return true;
  } catch {
    const ta = document.createElement("textarea");
    ta.value = t;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try { ok = document.execCommand("copy"); } catch { /* ignore */ }
    document.body.removeChild(ta);
    return ok;
  }
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, text?: string) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
}

// ------------------------------------------------------------------ 选择
function updateSelBar() {
  const bar = $("#selBar");
  const n = sel.size;
  $("#selCount").textContent = String(n);
  bar.classList.toggle("hide", n === 0);
}

function togglePath(path: string, on?: boolean) {
  const want = on === undefined ? !sel.has(path) : on;
  if (want) sel.add(path);
  else sel.delete(path);
}

function applyRowSel() {
  document.querySelectorAll<HTMLElement>(".row").forEach((r) => {
    const p = r.dataset.path || "";
    const isSel = sel.has(p);
    r.classList.toggle("sel", isSel);
    const chk = r.querySelector<HTMLInputElement>(".chk");
    if (chk && chk.checked !== isSel) chk.checked = isSel;
  });
  // 卡片头部的全选状态
  waterfall.querySelectorAll<HTMLInputElement>(".cardChk").forEach((chk) => {
    const items = resultGroups.get(chk.dataset.type!)!.items;
    let picked = 0;
    for (const item of items) if (sel.has(item.path)) picked++;
    chk.checked = items.length > 0 && picked === items.length;
    chk.indeterminate = picked > 0 && picked < items.length;
  });
  updateSelBar();
}

// ------------------------------------------------------------------ 类型与媒体筛选
function quickTypes(group: string) {
  return state.config?.quickTypes?.[group] ?? TYPE_GROUPS[group] ?? [];
}

function matchesQuickSelection(exts: string[]) {
  return exts.length > 0 && exts.length === state.exts.length && exts.every((ext) => state.exts.includes(ext));
}

function mediaTypes(group: "image" | "video") {
  if (state.quickGroup === "image" || state.quickGroup === "video") {
    return state.quickGroup === group ? state.exts : [];
  }
  const saved = group === "image" ? state.presetImageExts : state.presetVideoExts;
  const types = new Set([...TYPE_GROUPS[group]!, ...OPTIONAL_TYPES[group]!, ...quickTypes(group), ...saved]);
  return state.exts.filter((ext) => types.has(ext) && (ext !== "ts" || saved.includes(ext)));
}

function updateMediaVisibility() {
  const image = mediaTypes("image").length > 0;
  const video = mediaTypes("video").length > 0;
  for (const [id, visible] of [["#imageFilters", image], ["#videoFilters", video]] as const) {
    const group = $(id);
    group.classList.toggle("hide", !visible);
    group.disabled = !visible;
  }
  $("#mediaFilters").classList.toggle("hide", !image && !video);
}

function renderChips() {
  document.querySelectorAll<HTMLButtonElement>("[data-group]:not([data-group=clear])").forEach((button) => {
    const exts = quickTypes(button.dataset.group!);
    const active = matchesQuickSelection(exts) && (!state.quickGroup || state.quickGroup === button.dataset.group);
    button.disabled = exts.length === 0;
    button.setAttribute("aria-pressed", String(active));
  });
  updateMediaVisibility();
  updatePresetHighlight();
  const box = $("#typeChips");
  box.innerHTML = "";
  if (!state.exts.length) {
    box.appendChild(el("span", "muted small", "未选类型（点右侧「编辑」添加）"));
    return;
  }
  for (const ext of state.exts) {
    const c = el("span", "chip on", ext);
    c.title = "点击移除";
    c.onclick = () => {
      state.exts = state.exts.filter((x) => x !== ext);
      renderChips();
      void runSearch();
    };
    box.appendChild(c);
  }
}

// ------------------------------------------------------------------ 查询
function restoreMediaInputs(image?: ImageFilter, video?: VideoFilter) {
  $("#imageRatio").value = image?.ratio ?? "";
  $("#imageResolutionMode").value = image?.resolutionMode || "min";
  const numbers = {
    imageWidth: image?.width, imageHeight: image?.height,
    imageMinMB: image?.minMB, imageMaxMB: image?.maxMB,
    videoMinMB: video?.minMB, videoMaxMB: video?.maxMB,
    videoMinSeconds: video?.minSeconds, videoMaxSeconds: video?.maxSeconds,
  };
  for (const [id, value] of Object.entries(numbers)) $("#" + id).value = value || "";
}

function buildQuery(): SearchQuery {
  const imageExts = mediaTypes("image");
  const videoExts = mediaTypes("video").filter((ext) => !imageExts.includes(ext));
  const mediaNumber = (id: string, exts: string[]) => exts.length ? Number($(id).value) : 0;
  return {
    exts: state.exts,
    keyword: state.keyword,
    mode: state.timeMode,
    pastValue: state.pastValue,
    pastUnit: state.pastUnit,
    from: state.timeMode === "range" ? state.from : "",
    to: state.timeMode === "range" ? state.to : "",
    timeField: state.timeField,
    exclude: state.exclude,
    limit: state.limit,
    sortBy: state.sortBy,
    image: {
      exts: imageExts,
      ratio: imageExts.length ? $("#imageRatio").value.trim() : "",
      resolutionMode: $("#imageResolutionMode").value,
      width: mediaNumber("#imageWidth", imageExts), height: mediaNumber("#imageHeight", imageExts),
      minMB: mediaNumber("#imageMinMB", imageExts), maxMB: mediaNumber("#imageMaxMB", imageExts),
    },
    video: {
      exts: videoExts,
      minMB: mediaNumber("#videoMinMB", videoExts), maxMB: mediaNumber("#videoMaxMB", videoExts),
      minSeconds: mediaNumber("#videoMinSeconds", videoExts), maxSeconds: mediaNumber("#videoMaxSeconds", videoExts),
    },
  };
}

function mediaQueryError({ image, video }: SearchQuery) {
  if ($("#mediaFilters input:invalid")) return "请填写有效的媒体筛选数值";
  if (image.ratio && !/^(?:横图|竖图|[1-9]\d*\s*[:：]\s*[1-9]\d*)$/.test(image.ratio)) {
    return "图片比例请填写两个正整数，例如 16:9";
  }
  if ((image.maxMB > 0 && image.maxMB < image.minMB) || (video.maxMB > 0 && video.maxMB < video.minMB)) {
    return "最大大小不能小于最小大小";
  }
  if (video.maxSeconds > 0 && video.maxSeconds < video.minSeconds) return "最长时长不能小于最短时长";
  return "";
}

async function runSearch(showValidation = true) {
  const query = buildQuery();
  const validationError = mediaQueryError(query);
  if (validationError) {
    if (showValidation) toast(validationError);
    return;
  }
  if (state.busy) {
    searchPending = true;
    return;
  }
  if (!state.exts.length) {
    renderedQuery = "";
    renderedGroups = "";
    renderGroups([], { empty: "先选一个文件类型，或点击快捷分类" });
    setStatus("未选类型");
    $("#footStat").textContent = "—";
    $("#footRange").textContent = "";
    return;
  }
  state.busy = true;
  setStatus("搜索中…");
  try {
    const res = await Service.search(query);
    if (searchPending) return;
    if (!res.ok) {
      setStatus("出错");
      toast(res.error || "搜索失败");
      return;
    }
    const groups = res.groups ?? [];
    const queryKey = JSON.stringify(query);
    const groupKey = JSON.stringify(groups);
    const keepScroll = queryKey === renderedQuery;
    if (!keepScroll || groupKey !== renderedGroups) {
      renderGroups(groups, { keepScroll });
      renderedQuery = queryKey;
      renderedGroups = groupKey;
    }
    lastSearchAt = Date.now();
    setStatus(`命中 ${res.total} 条 · ${res.elapsedMs} ms`);
    $("#footStat").textContent = `命中 ${res.total} 条 · ${groups.length} 种类型 · 用时 ${res.elapsedMs} ms` +
      (res.mediaSkipped ? ` · ${res.mediaSkipped} 个文件缺少筛选所需属性` : "");
    const lo = res.lo ? fmtTime(res.lo) : "不限";
    const hi = res.hi ? fmtTime(res.hi) : "现在";
    $("#footRange").textContent = `${query.timeField === "created" ? "创建" : "修改"}时间：${lo} → ${hi}`;
  } catch (e) {
    if (!searchPending) {
      setStatus("出错");
      toast(String(e));
    }
  } finally {
    state.busy = false;
    if (searchPending) {
      searchPending = false;
      void runSearch();
    }
  }
}

function scheduleAutoRefresh(seconds: number) {
  window.clearInterval(refreshTimer);
  $("#btn-refresh").title = `立即刷新（Ctrl+R） · 自动每 ${seconds} 秒`;
  refreshTimer = window.setInterval(() => {
    if (!document.hidden && !document.body.classList.contains("show-sessions") && !document.body.classList.contains("show-heat") && !state.busy && state.exts.length) void runSearch(false);
  }, seconds * 1000);
}

// ------------------------------------------------------------------ 渲染
function layoutCards() {
  const cards = Array.from(waterfall.querySelectorAll<HTMLElement>(".card"));
  const gap = parseFloat(getComputedStyle(waterfall).columnGap);
  const width = waterfall.clientWidth;
  const columns = Math.min(cards.length, Math.max(1, Math.floor((width + gap) / (MIN_CARD_WIDTH + gap))));
  waterfall.classList.toggle("masonry", columns > 1);
  if (columns <= 1) {
    waterfall.style.height = "";
    return;
  }

  const cardWidth = (width - (columns - 1) * gap) / columns;
  waterfall.style.setProperty("--card-width", cardWidth + "px");
  const heights = cards.map((card) => card.getBoundingClientRect().height);
  const bottoms: number[] = Array(columns).fill(0);
  cards.forEach((card, index) => {
    const top = Math.min(...bottoms);
    const column = bottoms.indexOf(top);
    card.style.left = column * (cardWidth + gap) + "px";
    card.style.top = top + "px";
    bottoms[column] = top + heights[index]! + gap;
  });
  waterfall.style.height = Math.max(...bottoms) - gap + "px";
}

function renderGroups(groups: TypeGroup[], { empty = "这个条件下没有匹配的文件", keepScroll = false } = {}) {
  const scrollTop = keepScroll ? grid.scrollTop : 0;
  if (keepScroll) {
    waterfall.querySelectorAll<HTMLElement>(".card:not(.folded) .list").forEach((list) => {
      listOffsets.set(list.dataset.type!, list.scrollTop);
    });
  } else {
    listOffsets.clear();
  }
  const cards = document.createDocumentFragment();
  const links = document.createDocumentFragment();
  const multiple = groups.length > 1;

  resultPaths.clear();
  resultGroups.clear();
  anchor = null;
  if (!groups.length) cards.appendChild(el("div", "empty", empty));

  groups.forEach((group, index) => {
    resultGroups.set(group.type, group);
    for (const item of group.items) resultPaths.add(item.path);
    const { card, fold } = renderCard(group, index);
    cards.appendChild(card);

    if (multiple) {
      const format = group.type.toUpperCase();
      const link = el("button", "format-link");
      link.type = "button";
      link.title = "跳转到 " + format;
      link.append(el("span", "format-name", format), el("span", "", String(group.count)));
      link.onclick = () => {
        card.scrollIntoView({ block: "start", inline: "nearest" });
        fold.focus({ preventScroll: true });
      };
      links.appendChild(link);
    }
  });

  for (const path of sel) if (!resultPaths.has(path)) sel.delete(path);
  formatNav.replaceChildren(links);
  formatNav.classList.toggle("hide", !multiple);
  waterfall.replaceChildren(cards);
  waterfall.classList.toggle("single", groups.length === 1);
  applyRowSel();
  layoutCards();
  waterfall.querySelectorAll<HTMLElement>(".card:not(.folded) .list").forEach((list) => {
    list.scrollTop = listOffsets.get(list.dataset.type!) ?? 0;
  });
  grid.scrollTop = scrollTop;
}

function renderCard(g: TypeGroup, index: number) {
  const format = g.type.toUpperCase();
  const card = el("section", "card");
  card.dataset.type = g.type;

  const head = el("div", "card-head");
  const title = el("h2", "ext", format);
  title.id = "format-" + index;
  card.setAttribute("aria-labelledby", title.id);
  const cardChk = el("input", "chk cardChk");
  cardChk.type = "checkbox";
  cardChk.dataset.type = g.type;
  cardChk.title = "全选 " + format + " 已加载的 " + g.items.length + " 个文件";
  cardChk.setAttribute("aria-label", cardChk.title);
  cardChk.onchange = () => {
    for (const it of g.items) togglePath(it.path, cardChk.checked);
    applyRowSel();
  };
  head.append(cardChk, title, el("span", "cnt", g.count + " 个"));
  if (g.items.length < g.count) {
    head.appendChild(el("span", "more", "上限 " + g.items.length));
  }

  const fold = el("button", "foldbtn");
  fold.type = "button";
  const content = el("div");
  content.id = "files-" + index;
  fold.setAttribute("aria-controls", content.id);
  const list = el("div", "list");
  list.dataset.type = g.type;
  list.tabIndex = 0;
  list.setAttribute("role", "group");
  list.setAttribute("aria-label", format + " 文件列表");

  let rendered = 0;
  let queued = false;
  const appendRows = (end: number) => {
    const fragment = document.createDocumentFragment();
    for (; rendered < end; rendered++) fragment.appendChild(renderFileRow(g, g.items[rendered]!, rendered));
    list.appendChild(fragment);
  };
  const continueRows = () => {
    if (queued || rendered >= g.items.length) return;
    queued = true;
    requestIdleCallback(() => {
      queued = false;
      if (!card.isConnected || content.hidden) return;
      appendRows(Math.min(rendered + 64, g.items.length));
      continueRows();
    }, { timeout: 100 });
  };
  const updateFold = () => {
    const folded = foldedTypes.has(g.type);
    fold.textContent = folded ? "展开" : "收起";
    fold.setAttribute("aria-expanded", String(!folded));
    fold.setAttribute("aria-label", fold.textContent + " " + format + " 格式");
    content.hidden = folded;
    card.classList.toggle("folded", folded);
    if (!folded) {
      if (!rendered) {
        const restoring = (listOffsets.get(g.type) ?? 0) > 0;
        appendRows(restoring ? g.items.length : Math.min(32, g.items.length));
      }
      continueRows();
    }
  };
  fold.onclick = () => {
    if (!foldedTypes.delete(g.type)) {
      foldedTypes.add(g.type);
      listOffsets.set(g.type, list.scrollTop);
    }
    updateFold();
    layoutCards();
    if (!content.hidden) list.scrollTop = listOffsets.get(g.type) ?? 0;
  };
  updateFold();
  head.appendChild(fold);

  content.appendChild(list);
  card.append(head, content);
  return { card, fold };
}

function renderFileRow(g: TypeGroup, it: FileItem, idx: number) {
  const row = el("div", "row");
  row.dataset.path = it.path;

  const chk = el("input", "chk") as HTMLInputElement;
  chk.type = "checkbox";
  chk.setAttribute("aria-label", "选择 " + it.name);
  chk.checked = sel.has(it.path);
  row.classList.toggle("sel", chk.checked);
  chk.onclick = (e) => {
    e.stopPropagation();
    togglePath(it.path, chk.checked);
    anchor = { type: g.type, index: idx };
    applyRowSel();
  };
  row.appendChild(chk);

  const body = el("div", "body");

  const name = el("div", "name");
  if (it.isNew) name.appendChild(el("span", "dot"));
  const nameTxt = el("span", "txt", it.name);
  name.appendChild(nameTxt);
  name.title = it.path;
  name.onclick = async (e) => {
    e.stopPropagation();
    const err = await Service.open(it.path);
    if (err) toast("打开失败：" + err);
  };
  // 第一行：文件名 + 操作按钮
  const line1 = el("div", "line1");
  line1.appendChild(name);

  const acts = el("div", "acts");
  const mk = (label: string, kind: string, danger = false) => {
    const b = el("button", "act" + (danger ? " danger" : ""));
    b.textContent = label;
    b.onclick = async (e) => {
      e.stopPropagation();
      await act(kind, [it.path]);
    };
    return b;
  };
  acts.append(
    mk("打开", "open"),
    mk("位置", "reveal"),
    mk("路径", "path"),
    mk("复制", "copy"),
    mk("删除", "delete", true),
  );
  line1.appendChild(acts);
  body.appendChild(line1);

  // 第二行：目录 · 大小 · 时间（占满整行）
  const sub = el("div", "sub");
  const dir = el("span", "dir", it.dir);
  dir.title = it.dir;
  sub.appendChild(dir);
  sub.appendChild(el("span", "sep", "·"));
  sub.appendChild(el("span", "", it.sizeText));
  if (it.media.width && it.media.height) {
    sub.append(el("span", "sep", "·"), el("span", "", `${it.media.width} × ${it.media.height}`));
  }
  if (it.media.durationSeconds) {
    sub.append(el("span", "sep", "·"), el("span", "", `${Number(it.media.durationSeconds.toFixed(2))} 秒`));
  }
  sub.appendChild(el("span", "sep", "·"));
  sub.appendChild(el("span", "", fmtTime(it.stamp)));
  if (it.isNew) sub.appendChild(el("span", "newtag", "新建"));
  body.appendChild(sub);
  row.appendChild(body);

  // 点击行空白处：切换选择；Shift 连选
  row.onclick = (e: MouseEvent) => {
    if ((e.target as HTMLElement).closest(".act, .name, .chk")) return;
    if (e.shiftKey && anchor && anchor.type === g.type) {
      const [a, b] = anchor.index < idx ? [anchor.index, idx] : [idx, anchor.index];
      for (let i = a; i <= b; i++) {
        const it2 = g.items[i];
        if (it2) sel.add(it2.path);
      }
    } else {
      togglePath(it.path);
    }
    anchor = { type: g.type, index: idx };
    applyRowSel();
  };

  return row;
}

// ------------------------------------------------------------------ 操作
async function act(kind: string, paths: string[]) {
  if (!paths.length) return;
  if (kind === "open") {
    if (paths.length > 3 && !confirm(`打开 ${paths.length} 个文件？`)) return;
    let failed = 0;
    for (const p of paths) {
      const err = await Service.open(p);
      if (err) failed++;
    }
    toast(failed ? `已打开 ${paths.length - failed} 个，失败 ${failed} 个` : `已打开 ${paths.length} 个文件`);
    return;
  }
  if (kind === "reveal") {
    const first = paths[0];
    if (!first) return;
    const err = await Service.reveal(first);
    if (err) { toast("定位失败：" + err); return; }
    toast(paths.length > 1 ? `已定位第一个（共选 ${paths.length} 个）` : "已定位");
    return;
  }
  if (kind === "path") {
    const ok = await copyText(paths.join("\r\n"));
    toast(ok ? `已复制 ${paths.length} 条路径` : "复制失败");
    return;
  }
  if (kind === "copy") {
    const err = await Service.copyFiles(paths);
    toast(err ? "复制失败：" + err : `已复制 ${paths.length} 个文件，可粘贴到文件夹`);
    return;
  }
  if (kind === "delete") {
    const tip = paths.length === 1
      ? `把文件移到回收站？\n\n${(paths[0] ?? "").split(/[\\/]/).pop() ?? ""}`
      : `把 ${paths.length} 个文件移到回收站？`;
    if (!confirm(tip)) return;
    const err = await Service.deleteFiles(paths);
    if (err) { toast("删除失败：" + err); return; }
    for (const p of paths) sel.delete(p);
    updateSelBar();
    toast(`已移到回收站（${paths.length} 个）`);
    void runSearch();
  }
}

// ------------------------------------------------------------------ 设置
function renderQuickSettings() {
  const group = $("#cfgQuickGroup").value as string;
  const selected = quickDraft[group]!;
  const choices = new Set([...TYPE_GROUPS[group]!, ...OPTIONAL_TYPES[group]!, ...selected]);
  const container = $("#cfgQuickTypes");
  container.replaceChildren();
  for (const ext of choices) {
    const label = el("label", "quick-option");
    const check = el("input");
    check.type = "checkbox";
    check.checked = selected.includes(ext);
    check.onchange = () => {
      const previous = quickDraft[group]!;
      quickDraft[group] = check.checked ? [...previous, ext] : previous.filter((item) => item !== ext);
    };
    label.append(check, el("span", "", ext));
    container.appendChild(label);
  }
}

function addQuickType() {
  const input = $("#cfgQuickExt");
  const ext = input.value.trim().toLowerCase().replace(/^\./, "");
  if (!/^[a-z0-9][a-z0-9_+-]*$/.test(ext)) {
    toast("请填写单个扩展名，例如 webm");
    return;
  }
  const group = $("#cfgQuickGroup").value as string;
  if (!quickDraft[group]!.includes(ext)) quickDraft[group]!.push(ext);
  input.value = "";
  renderQuickSettings();
  input.focus();
}

// ------------------------------------------------------------------ 外观
let themeSource = "system";

function prefersDark() {
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

// 手动选择优先，否则跟随系统。原生窗口外观由 Go 侧 Theme.SetSource 同步。
function effectiveDark() {
  if (themeSource === "dark") return true;
  if (themeSource === "light") return false;
  return prefersDark();
}

// 页面颜色、页头图标和开关图标都用 data-theme，不依赖 WebView 是否实时刷新
// prefers-color-scheme；CSS 里的媒体查询只在脚本启动前做一次兑底。
function syncTheme() {
  const dark = effectiveDark();
  const mode = dark ? "dark" : "light";
  document.documentElement.dataset.theme = mode;
  try { localStorage.setItem("filefeed.theme", mode); } catch { /* ignore */ }
  const button = $("#btn-theme");
  const label = dark ? "切换到亮色主题" : "切换到暗色主题";
  button.title = label;
  button.setAttribute("aria-label", label);
}

async function applyTheme(source: string) {
  themeSource = await Service.setThemeSource(source);
  syncTheme();
  const select = document.getElementById("cfgTheme") as HTMLSelectElement | null;
  if (select) select.value = themeSource;
}

async function openSettings() {
  const cfg = await Service.config();
  state.config = cfg;
  renderPresetBar();
  $("#cfgExts").value = cfg.exts.join(", ");
  $("#cfgExclude").value = cfg.exclude.join("\n");
  $("#cfgLimit").value = String(cfg.limit);
  $("#cfgRefresh").value = String(cfg.refreshSeconds);
  themeSource = await Service.themeSource();
  $("#cfgTheme").value = themeSource;
  quickDraft = Object.fromEntries(Object.keys(TYPE_GROUPS).map((group) => [group, [...quickTypes(group)]]));
  if (state.quickGroup) $("#cfgQuickGroup").value = state.quickGroup;
  $("#cfgQuickExt").value = "";
  renderQuickSettings();
  $("#modalSettings").classList.remove("hide");
}

async function saveSettings() {
  const exts = ($("#cfgExts").value as string)
    .split(/[,\n]/)
    .map((s: string) => s.trim().replace(/^\./, "").toLowerCase())
    .filter(Boolean);
  const exclude = ($("#cfgExclude").value as string)
    .split("\n")
    .map((s: string) => s.trim())
    .filter(Boolean);
  const limit = Math.max(20, Math.min(5000, parseInt($("#cfgLimit").value) || 500));
  const refreshSeconds = Number($("#cfgRefresh").value);
  await applyTheme(($("#cfgTheme") as HTMLSelectElement).value);
  const typesChanged = exts.join("\n") !== state.config?.exts.join("\n");
  const updateActiveGroup = state.quickGroup && matchesQuickSelection(quickTypes(state.quickGroup));

  const cfg = await Service.saveConfig({
    exts,
    exclude,
    limit,
    refreshSeconds,
    quickTypes: quickDraft,
    presets: state.config?.presets ?? [],
  });
  state.config = cfg;
  if (updateActiveGroup) {
    state.exts = [...quickTypes(state.quickGroup)];
  } else if (typesChanged) {
    state.exts = cfg.exts;
    state.quickGroup = "";
  }
  state.exclude = cfg.exclude;
  state.limit = cfg.limit;
  scheduleAutoRefresh(cfg.refreshSeconds);
  $("#modalSettings").classList.add("hide");
  renderChips();
  renderPresetBar();
  toast("设置已保存");
  void runSearch();
}

// ------------------------------------------------------------------ 方案
function presetDesc(q: SearchQuery) {
  const t =
    q.mode === "range"
      ? `${q.from || "?"} → ${q.to || "现在"}`
      : `过去 ${q.pastValue} ${{ minute: "分钟", hour: "小时", day: "天", week: "周" }[q.pastUnit] || q.pastUnit}`;
  const parts = [t];
  if (q.keyword) parts.push(`含「${q.keyword}」`);
  if (q.exts?.length) parts.push(q.exts.slice(0, 4).join("/") + (q.exts.length > 4 ? ` 等${q.exts.length}种` : ""));
  if (q.image?.ratio || q.image?.width || q.image?.height || q.image?.minMB || q.image?.maxMB) parts.push("图片筛选");
  if (q.video?.minMB || q.video?.maxMB || q.video?.minSeconds || q.video?.maxSeconds) parts.push("视频筛选");
  return parts.join(" · ");
}

function presetFilterKey() {
  const { exclude, limit, ...filters } = buildQuery();
  return JSON.stringify(filters);
}

function updatePresetHighlight() {
  const index = activePreset && activePreset.filters === presetFilterKey()
    ? state.config?.presets?.findIndex((p) => JSON.stringify(p) === activePreset?.identity)
    : -1;
  presetShortcuts.querySelectorAll(".preset-shortcut").forEach((button, i) => {
    button.setAttribute("aria-pressed", String(i === index));
  });
}

function markActivePreset(preset: Preset) {
  activePreset = { identity: JSON.stringify(preset), filters: presetFilterKey() };
  updatePresetHighlight();
}

function renderPresetBar() {
  const list = state.config?.presets ?? [];
  const scrollLeft = presetShortcuts.scrollLeft;
  presetShortcuts.replaceChildren();
  if (!list.length) presetShortcuts.appendChild(el("span", "muted small", "暂无已保存的方案"));
  for (const preset of list) {
    const button = el("button", "btn preset-shortcut", preset.name);
    button.type = "button";
    button.title = `${preset.name}\n${presetDesc(preset.query)}`;
    button.onclick = () => usePreset(preset);
    presetShortcuts.appendChild(button);
  }
  presetShortcuts.scrollLeft = scrollLeft;
  $("#btn-presets").textContent = list.length ? "管理方案" : "保存当前方案";
  $("#btn-presets").disabled = false;
  updatePresetHighlight();
}

function closePresetsToShortcut() {
  if (!presetDialog.open) return;
  presetDialog.close();
  presetShortcuts.querySelector<HTMLButtonElement>('[aria-pressed="true"]')?.focus();
}

function usePreset(preset: Preset) {
  applyQuery(preset.query);
  markActivePreset(preset);
  closePresetsToShortcut();
  void runSearch();
}

function openPresets() {
  if (presetDialog.open) return;
  renderPresetList(state.config?.presets ?? []);
  $("#presetFeedback").textContent = "";
  presetDialog.showModal();
  $("#presetName").focus();
}

function renderPresetList(list: Preset[]) {
  const box = $("#presetList");
  box.replaceChildren();
  if (!list.length) {
    box.appendChild(el("div", "muted small", "暂无已保存的方案"));
    return;
  }
  list.forEach((p, i) => {
    const item = el("div", "preset-item");
    const info = el("span");
    info.append(el("span", "nm", p.name), el("span", "desc", presetDesc(p.query)));
    const apply = el("button", "btn preset-apply");
    apply.type = "button";
    apply.append(info, el("span", "preset-use", "切换"));
    apply.onclick = () => usePreset(p);
    const del = el("button", "btn ghost preset-delete", "删除");
    del.type = "button";
    del.setAttribute("aria-label", `删除方案 ${p.name}`);
    del.onclick = async () => {
      if (!(await savePresetList(list.filter((_, idx) => idx !== i)))) return;
      if (presetDialog.open) {
        renderPresetList(state.config?.presets ?? []);
        $("#presetFeedback").textContent = `已删除「${p.name}」`;
        const actions = presetDialog.querySelectorAll<HTMLButtonElement>(".preset-apply");
        (actions[i] ?? actions[i - 1] ?? $("#presetName")).focus();
      }
    };
    item.append(apply, del);
    box.appendChild(item);
  });
}

async function savePresetList(presets: Preset[]) {
  if (!state.config || savingPresets) return false;
  savingPresets = true;
  $("#btnAddPreset").disabled = true;
  $("#presetFeedback").textContent = "";
  try {
    state.config = await Service.saveConfig({ ...state.config, presets });
    renderPresetBar();
    return true;
  } catch {
    $("#presetFeedback").textContent = "保存方案失败，请重试";
    return false;
  } finally {
    $("#btnAddPreset").disabled = false;
    savingPresets = false;
  }
}

function applyQuery(q: SearchQuery) {
  state.exts = q.exts ?? [];
  state.quickGroup = "";
  state.presetImageExts = q.image?.exts ?? [];
  state.presetVideoExts = q.video?.exts ?? [];
  state.keyword = q.keyword ?? "";
  state.timeMode = (q.mode === "range" ? "range" : "past") as "past" | "range";
  state.pastValue = q.pastValue || 24;
  state.pastUnit = q.pastUnit || "hour";
  state.from = q.from || "";
  state.to = q.to || "";
  state.timeField = (q.timeField === "modified" ? "modified" : "created") as "created" | "modified";
  state.sortBy = q.sortBy || "time";

  $("#kw").value = state.keyword;
  $("#pastValue").value = String(state.pastValue);
  $("#pastUnit").value = state.pastUnit;
  $("#from").value = state.from;
  $("#to").value = state.to;
  $("#timeField").value = state.timeField;
  $("#sortBy").value = state.sortBy;
  document.querySelectorAll("#timeMode button").forEach((b) => {
    b.classList.toggle("on", (b as HTMLElement).dataset.m === state.timeMode);
  });
  $("#pastBox").classList.toggle("hide", state.timeMode !== "past");
  $("#rangeBox").classList.toggle("hide", state.timeMode !== "range");
  restoreMediaInputs(q.image, q.video);
  renderChips();
}

async function addPreset() {
  const name = $("#presetName").value.trim();
  if (!name) { $("#presetFeedback").textContent = "请输入方案名称"; return; }
  const query = buildQuery();
  const validationError = mediaQueryError(query);
  if (validationError) { $("#presetFeedback").textContent = validationError; return; }
  if (!(await savePresetList([...(state.config?.presets ?? []), { name, query }]))) return;
  $("#presetName").value = "";
  const saved = state.config?.presets?.at(-1);
  if (saved) markActivePreset(saved);
  closePresetsToShortcut();
  toast("方案已保存");
}

// ------------------------------------------------------------------ 事件
function bind() {
  const about = $("#aboutDialog") as HTMLDialogElement;
  $("#showAbout").onclick = () => about.showModal();
  document.querySelectorAll("#timeMode button").forEach((b) => {
    b.addEventListener("click", () => {
      const m = (b as HTMLElement).dataset.m as "past" | "range";
      state.timeMode = m;
      document.querySelectorAll("#timeMode button").forEach((x) => x.classList.toggle("on", x === b));
      $("#pastBox").classList.toggle("hide", m !== "past");
      $("#rangeBox").classList.toggle("hide", m !== "range");
      if (m === "range" && !state.from) {
        state.from = nowLocalInput(-24 * 3600 * 1000);
        state.to = nowLocalInput();
        $("#from").value = state.from;
        $("#to").value = state.to;
      }
      updatePresetHighlight();
    });
  });

  $("#kw").addEventListener("input", (e: Event) => { state.keyword = (e.target as HTMLInputElement).value; });
  $("#kw").addEventListener("keydown", (e: KeyboardEvent) => {
    if (e.key === "Enter") void runSearch();
  });

  $("#pastValue").addEventListener("input", (e: Event) => { state.pastValue = parseInt((e.target as HTMLInputElement).value) || 1; });
  $("#pastUnit").addEventListener("change", (e: Event) => { state.pastUnit = (e.target as HTMLSelectElement).value; });
  $("#from").addEventListener("change", (e: Event) => { state.from = (e.target as HTMLInputElement).value; });
  $("#to").addEventListener("change", (e: Event) => { state.to = (e.target as HTMLInputElement).value; });
  $("#timeField").addEventListener("change", (e: Event) => { state.timeField = (e.target as HTMLSelectElement).value as "created" | "modified"; });
  $("#sortBy").addEventListener("change", (e: Event) => { state.sortBy = (e.target as HTMLSelectElement).value; });

  $("#btn-search").addEventListener("click", () => void runSearch());
  $("#btn-refresh").addEventListener("click", () => void runSearch());
  $("#btn-settings").addEventListener("click", () => void openSettings());
  $("#btn-theme").addEventListener("click", () => void applyTheme(effectiveDark() ? "light" : "dark"));
  window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", syncTheme);
  $("#btn-presets").addEventListener("click", openPresets);
  $("#btnSaveCfg").addEventListener("click", () => void saveSettings());
  $("#presetForm").addEventListener("submit", (event: SubmitEvent) => {
    event.preventDefault();
    void addPreset();
  });
  const header = document.querySelector("body > header")!;
  header.addEventListener("input", updatePresetHighlight);
  header.addEventListener("change", updatePresetHighlight);
  $("#btn-types").addEventListener("click", () => void openSettings());
  $("#cfgQuickGroup").addEventListener("change", renderQuickSettings);
  $("#cfgQuickAdd").addEventListener("click", addQuickType);
  $("#cfgQuickExt").addEventListener("keydown", (event: KeyboardEvent) => {
    if (event.key === "Enter") addQuickType();
  });
  $("#mediaFilters").addEventListener("change", () => void runSearch());
  $("#mediaFilters").addEventListener("keydown", (event: KeyboardEvent) => {
    if (event.key === "Enter" && event.target instanceof HTMLInputElement) void runSearch();
  });
  document.querySelectorAll<HTMLButtonElement>("[data-reset-media]").forEach((button) => {
    button.onclick = () => {
      button.closest("fieldset")?.querySelectorAll("input").forEach((input) => { input.value = ""; });
      if (button.dataset.resetMedia === "image") $("#imageResolutionMode").value = "min";
      updatePresetHighlight();
      void runSearch();
    };
  });

  $("#btnClearSel").addEventListener("click", () => {
    sel.clear();
    applyRowSel();
  });

  document.querySelectorAll("[data-bulk]").forEach((b) => {
    b.addEventListener("click", () => void act((b as HTMLElement).dataset.bulk!, [...sel]));
  });

  document.querySelectorAll<HTMLButtonElement>("[data-group]").forEach((b) => {
    b.addEventListener("click", () => {
      const group = b.dataset.group!;
      state.quickGroup = group === "clear" ? "" : group;
      state.presetImageExts = [];
      state.presetVideoExts = [];
      state.exts = group === "clear" ? [] : [...quickTypes(group)];
      renderChips();
      void runSearch();
    });
  });

  document.querySelectorAll("[data-close]").forEach((b) => {
    b.addEventListener("click", () => $("#" + (b as HTMLElement).dataset.close!).classList.add("hide"));
  });

  document.addEventListener("keydown", (e: KeyboardEvent) => {
    if (presetDialog.open || document.body.classList.contains("show-sessions") || document.body.classList.contains("show-heat")) return;
    if (e.key === "Escape") {
      document.querySelectorAll(".modal").forEach((m) => m.classList.add("hide"));
      if (sel.size) {
        sel.clear();
        applyRowSel();
      }
    }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "f") {
      e.preventDefault();
      $("#kw").focus();
    }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "r") {
      e.preventDefault();
      void runSearch();
    }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "a") {
      const t = e.target as HTMLElement;
      if (t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA")) return;
      e.preventDefault();
      for (const p of resultPaths) sel.add(p);
      applyRowSel();
    }
  });
}

// ------------------------------------------------------------------ 启动
async function boot() {
  bind();
  // Bind interactive UI immediately without blocking on IPC round-trips.
  const { openHeatSessions, openProjectMenu } = bindSessions(copyText, () => {
    if (Date.now() - lastSearchAt >= (state.config?.refreshSeconds ?? 0) * 1000) void runSearch(false);
  });
  bindHeatmap(openHeatSessions, openProjectMenu);

  // Fetch theme, config, and pricing cache in parallel.
  const [source, cfg] = await Promise.all([
    Service.themeSource(),
    Service.config(),
    initPricing(),
  ]);
  themeSource = source;
  syncTheme();
  state.config = cfg;
  state.exts = cfg.exts;
  state.exclude = cfg.exclude;
  state.limit = cfg.limit;

  state.from = nowLocalInput(-24 * 3600 * 1000);
  state.to = nowLocalInput();
  $("#from").value = state.from;
  $("#to").value = state.to;

  renderChips();
  renderPresetBar();
  scheduleAutoRefresh(cfg.refreshSeconds);
  if (!document.body.classList.contains("show-sessions")) await runSearch();
}

new ResizeObserver(layoutCards).observe(grid);

void boot();
