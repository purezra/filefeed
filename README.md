<picture>
  <source media="(prefers-color-scheme: dark)" srcset="src/filefeed-owl-dark.svg">
  <img src="src/filefeed-owl-light.svg" width="80" height="80" alt="FileFeed 图标：衔着文件的猫头鹰">
</picture>

# FileFeed

> Windows 桌面小工具：一屏看清「最近新增/改动的文件」，并把本机各 Coding Agent 的会话按时间或项目导出成干净的 Markdown。

用 **MyGo**（Go 后端 + WebView2 + TypeScript 前端）写成，无 Python 依赖，打包成单文件便携版 exe，双击即用。

## 目录

- [这是什么](#这是什么)
- [快速开始](#快速开始)
- [文件看板](#文件看板)
- [Agent 会话](#agent-会话)
- [热力图](#热力图)
- [CLI 速查表](#cli-速查表)
- [数据与配置](#数据与配置)
- [开发与打包](#开发与打包)
- [目录结构](#目录结构)
- [实现要点](#实现要点)
- [常见问题](#常见问题)
- [第三方组件与许可](#第三方组件与许可)

## 这是什么

FileFeed 把两件互不相干、但都围绕「时间」的事情放在一个窗口里：

| 页面 | 解决什么问题 |
| --- | --- |
| **文件看板** | 过去 N 分钟/小时/天里，这台电脑新增或改动了哪些文件？按类型分好组，可直接打开、定位、复制路径或文件本身。 |
| **Agent 会话** | 本机的 Claude Code / Codex / Pi / Cindy 等 Agent 最近都聊了什么？按时间、按项目导出成纯净 Markdown 或 ZIP。 |
| **热力图** | 每天、每个项目、每个 Agent 到底产生了多少对话字数？点进去就能看具体会话。 |

检索走 [Everything](https://www.voidtools.com/) 的全盘索引，因此无需自己遍历磁盘；会话读取由内置的 `ff.exe`（基于 Magpie）完成，同样随 exe 一起分发。

## 快速开始

### 直接使用（推荐）

1. 拿到仓库根目录的便携版，例如 `FileFeedGo_0.0.016_12032041.exe`。
2. 确认 **Everything 1.4+ 正在运行**（否则文件看板无结果）。
3. 双击运行。首次使用时会按需把内置组件释放到 `%LOCALAPPDATA%\FileFeed`，配置也保存在那里。

无需安装，也不需要管理员权限。设置、CLI 和归档都在用户目录内，卸载时删除 `%LOCALAPPDATA%\FileFeed` 即可。

### 系统要求

| 项 | 要求 |
| --- | --- |
| 系统 | Windows 10 / 11，x64 或 ARM64（按打包机架构生成） |
| Everything | 1.4 及以上，且**必须处于运行状态**（程序通过它的 `es.exe` 取索引） |
| WebView2 | 运行时；Win10/11 一般自带，缺少时需装 Evergreen Runtime |

### 首次打开

应用启动后默认进入「Agent 会话」，通过顶部分段按钮切换「文件看板 / Agent 会话 / 热力图」。
「设置」里可以调整扩展名、排除路径、每个类型的结果上限、自动刷新间隔与外观。
顶部右侧的月亮 / 太阳按钮可在亮色与暗色之间一键切换；设置里的「外观」可选「跟随系统 / 亮色 / 暗色」，选择会记住，窗口标题栏与任务栏图标也会同步。

## 文件看板

### 检索条件

| 条件 | 说明 |
| --- | --- |
| 搜索 | 匹配文件名或路径，可留空 |
| 类型 | 任意扩展名多选；「快捷」一键切换文档 / 代码 / 图片 / 视频 / 音频 / 压缩包，各分类包含哪些扩展名可在设置里改 |
| 时间 | 「过去」N 分钟 / 小时 / 天 / 周，或「区间」自定义（精确到分钟） |
| 时间依据 | 按创建时间（Windows 创建时间）或按修改时间 |
| 排序 | 按时间 / 大小 / 名称，参与排序的时间与「时间依据」一致 |
| 图片筛选 | 比例（如 `16:9`）、像素分辨率（宽/高，至少 / 至多 / 等于）、文件大小（MB） |
| 视频筛选 | 文件大小（MB）、时长（秒） |
| 排除路径 | 路径包含这些片段就跳过；默认排除 `node_modules`、`Windows`、`.git`、回收站等 |
| 每类上限 | 默认每个类型最多显示 500 条 |

### 结果展示

- 按扩展名分组，自适应瀑布流；顶部格式导航可跳到任意格式，每个卡片可单独折叠。
- 展开的卡片内可滚动浏览该格式的全部结果。
- 需要读取图片/视频属性时，结果栏会显示「缺少属性」的文件数，便于判断筛选是否完整。
- 开始时间在最近 7 天内时，用 Everything 的 `rc:`（最近变更，USN 索引）粗筛；更早的区间退回 `dm:`（修改时间，全量索引），再由 Go 精确过滤。

### 文件操作

选中文件后底部出现批量操作条，每行也有同样五个动作：

| 动作 | 行为 |
| --- | --- |
| 打开 | 用系统默认程序打开 |
| 位置 | 在资源管理器中定位 |
| 路径 | 复制路径文本 |
| 文件 / 复制 | 复制文件本身（`CF_HDROP`），可直接粘贴到文件夹 |
| 删除 | 移到回收站（不是永久删除） |

### 筛选方案与自动刷新

- 在「类型」下方可直接点方案名切换；「管理筛选方案」可保存当前条件或删除方案。
- 自动刷新默认 60 秒，可在设置里选 5 / 10 / 15 / 30 / 60 秒。
- 顶部「刷新」或 `Ctrl+R` 立即重查。

## Agent 会话

### 支持的 Agent

Claude Code、Codex、OpenCode、Pi、OMP、Grok Build、Hermes Agent、Cindy（含 Claude Desktop 等可识别来源）。
Cindy 还可细分来源：自动化、电脑端、Telegram Bot 私聊、Telegram 群、Discord。

### 三种用法

| 入口 | 用途 |
| --- | --- |
| **按时间导出** | 选今天、最近 3 天或自定义日期，一键保存全部 Agent 的纯净 ZIP |
| **按项目导出** | 搜索并选择项目目录，导出该目录及子目录的全部对话；ZIP 可按 Agent 分文件夹，或平铺到项目目录 |
| **浏览会话** | 按最近活跃时间列出项目和会话，搜索、筛选、预览，再单条或分组导出 |

### 浏览与搜索

- 默认按最近活跃时间排序，可切换升序/降序。
- 右侧正文按 Markdown 渲染：标题、列表、表格、代码块与链接都按阅读样式显示；图片不加载，链接在系统浏览器打开。
- 搜索覆盖标题、项目目录、渠道、话题和会话 ID 等字段。
- 按渠道分类时，Telegram 群按「群 → 话题 → 会话」展开；群标题显示命中的话题数与本地已识别的话题总数。
- 话题名只存在于 Telegram 界面时，可在 `%LOCALAPPDATA%\FileFeed\AgentTopics.json` 补充，键为 `<chat_id>#<话题 ID>`。

### 导出

- **纯净导出（问答正文）**：省略思考、工具调用、工具结果和附件占位；未勾选时导出完整 Markdown。
- 单条会话导出 Markdown；选中分组后组标题出现「导出 ZIP」。
- 导出对话框可直接指定日期范围，也能「合并 Markdown」把多个话题合成一个文件。
- 日期按 Windows 本地时区计算，**含开始和结束日期**。
  - Cindy 按每条消息的日期截取。
  - Pi 和其他 Agent 按会话创建日期筛选，跨已发现的工作目录查找。
  - 缺少消息时间支持的来源，按会话创建日期导出。
- 默认文件名用 Agent 名称与本地导出时间（精确到分钟），例如 `pi_202611211523_filefeed_clean.md`。

### 归档工具

需要保留当天活跃会话的完整上下文时，用「归档工具」或直接运行：

```powershell
.\ff.exe ff-cindy-20261122
.\ff.exe save all 20261122 --output 'D:\AgentArchives'
```

- 选中当天开始、最后活动或有消息及调用记录的会话。
- 默认输出 `%LOCALAPPDATA%\FileFeed\AgentArchives\ff-<agent>-<YYYYMMDD>.zip`。
- ZIP 内附 `manifest.json`，记录匹配结果与读取失败原因。
- 重复保存会先写新归档，成功后再替换同名文件；部分导出时保留 ZIP 并返回非零退出码。

### Agent Skill

点击「安装 Agent Skill」可为 Claude Code、Codex、OpenCode、Pi、OMP、Grok Build、Hermes Agent 和 Cindy 安装同一份 `filefeed-sessions`。
Codex、Pi、Cindy 使用用户共享的 `~/.agents/skills`，安装器也会写入其余客户端可发现的目录。

安装后可以直接问：

> FileFeedGo 最近 3 天，各 Agent 做了什么？

### 终端命令

点击「启用终端命令」（或 `ff install`）会把 `%LOCALAPPDATA%\FileFeed\bin` 加入当前用户的 PATH，并生成 `ff-<agent>-<天数>` 快捷命令。

```powershell
ff-claude-1          # 最近 24 小时的 Claude Code 对话
ff-all-1             # 最近 24 小时的全体 Agent
ff-all-1-nocindy     # 同上，但排除 Cindy
ff ff-all-90         # 任意天数：1–31 天有快捷命令，更长用完整写法
```

- 纯净 Markdown 写到当前项目目录下的**同名文件夹**。
- 直接命令支持 1–31 天；其他 Agent 或更长区间用 `ff ff-<agent>-<天数>`。
- PATH 修改需要**重开终端**才生效。

## 热力图

- 时间范围：近几小时 / 近几天 / 近几周 / 近几月，或今天 / 本周 / 本月 / 自选日期。
- 可按 Agent 过滤（勾选状态会记住）。
- 三种视图：热力图（不足 7 天为方块，更多天为日历格，超过 42 天改用可横向滚动的长轴）、每日（柱状）、项目（跨全部日期按项目汇总）。
- 字数口径是「说出来的话」：只统计 user 与 assistant 的文本。有消息时间的会话按消息计入，其余按会话开始时间计入。
- 点某一天看当天的项目明细；点项目卡片中的 Agent 行，会跳到「浏览会话」并只保留这批会话（可用「清除热力图筛选」还原）。
- 在项目卡片上右键可导出该项目的对话。

## CLI 速查表

`ff.exe` 位于 `%LOCALAPPDATA%\FileFeed\bin`，也可在应用内「启用终端命令」后直接调用。

| 命令 | 作用 |
| --- | --- |
| `ff projects [--match <名字>]` | 列出本机有会话的项目目录 |
| `ff export --project <目录> --days 3 --output <ZIP>` | 导出项目最近 3 天全部 Agent 对话为 ZIP |
| `ff export --project <目录> --from 2026-11-01 --to 2026-11-30 --output <ZIP>` | 指定日期区间 |
| `ff export --days 3 --output <ZIP>` | 不限定项目，导出全部来源 |
| `ff save <agent\|all> <YYYYMMDD> [--output <目录>]` | 按天完整归档 |
| `ff ff-<agent>-<YYYYMMDD>`，如 `ff ff-cindy-20261122` | 归档快捷写法 |
| `ff ff-<agent>-<天数>`，如 `ff ff-all-90` | 在项目目录导出最近 N 天 |
| `ff install` | 安装 CLI 快捷命令并加入用户 PATH |

- 可加 `--agent cindy` 等参数限定来源；省略日期时导出项目的全部历史。
- 命令返回 JSON，包含 ZIP 路径与导出计数。
- `ff export --days 3` 含今天和前两个自然日。

## 数据与配置

全部位于 `%LOCALAPPDATA%\FileFeed`：

| 路径 | 内容 |
| --- | --- |
| `config.json` | 扩展名、排除路径、每类上限、自动刷新间隔、快捷分类、筛选方案 |
| `es.exe` | 从 exe 释放的 Everything 命令行工具 |
| `ff-<hash>.exe` / `bin\ff.exe` | 会话读取后端与安装后的 CLI |
| `MediaInfo-<hash>.dll` | 读取图片/视频属性用的 MediaInfo |
| `AgentArchives\` | 完整归档 ZIP，默认输出位置 |
| `session-memo-v1\` | 会话元数据缓存（仅较大的常规文件），按路径与修改时间失效 |
| `AgentTopics.json` | 可选，补充 Telegram 话题名称 |
| `agent-preview-sources-v1.json` | 会话预览的来源映射 |

运行时释放的文件名带内容哈希，升级后旧文件不会被误用。

## 开发与打包

需要 Go 工具链（见 `go.mod`，当前 1.27.3）、Node.js 与 npm。

```bash
npm ci
npm run dev        # 开发预览：构建本机会话后端 + Vite 热更新
npm run generate   # 改过 Go 结构体后重新生成 src/mygo.ts
npm run typecheck  # TypeScript 类型检查
npm run build      # 打包便携版单文件 exe 到仓库根目录
```

`npx mygo build` 走普通构建（非便携单文件），输出到 `build/`；便携版的文件名与归档规则见下。

### 测试

```bash
node tools/ff/build.mjs --test   # 准备会话后端并跑 go test ./...
go test ./...                    # 根模块（文件检索、媒体属性、会话服务）
npm run typecheck
```

### 便携版打包规则

`npm run build` 实际调用 `tools/build-portable.mjs`：

1. 按**打包机架构**（x64 / ARM64）构建 `ff.exe` 并放到 `assets/`。
2. `mygo build -platform windows/<arch> -tags filefeed_portable`：以该标记把 `ff.exe`、`es.exe` 与 MediaInfo DLL 一起嵌入，并跳过安装包。
3. 用 UPX 5.3.1（LZMA）压缩产物并回读校验；UPX 首次从 GitHub 下载并按 SHA-256 校验，缓存于 `build/portable`。
4. 版本号取「根目录 + `build/portable/previous`」中最大的 `0.0.NNN` 加一，最多 999。
5. 命名为 `FileFeedGo_0.0.NNN_MMDDHHmm.exe`（打包时刻为本地时间），旧版本移入 `build/portable/previous`。

仓库根目录只保留最新一份便携版；`FileFeedGo_*.exe` 已在 `.gitignore` 中。

## 目录结构

```
.
├── main.go                  # MyGo 窗口入口
├── service.go               # 文件检索、配置、方案、批量操作（绑定到前端）
├── theme.go                 # 外观偏好（system/light/dark）的读取与切换
├── es.go                    # 调用 es.exe，rc:/dm: 粗筛
├── media.go                 # 图片/视频属性读取（MediaInfo + purego）
├── ctime_windows.go         # Windows 创建时间
├── clipboard_windows.go     # CF_HDROP 复制文件
├── hidewin_windows.go       # 隐藏 es.exe 控制台窗口
├── agent_sessions.go        # 会话列表、预览、导出，调用内置 ff.exe
├── session_cli.go           # 释放并缓存内置会话后端
├── session_skill.go         # 安装 filefeed-sessions Skill
├── runtime_assets.go        # 原子写入运行时组件
├── index.html               # 单页界面（文件看板 / 会话 / 热力图）
├── src/                     # TypeScript 前端与品牌图标
│   ├── main.ts              # 文件看板
│   ├── agent-sessions.ts    # 会话浏览、导出、归档、热力图联动
│   ├── heatmap.ts           # 热力图看板
│   ├── markdown.ts          # 会话正文的 Markdown 渲染与净化
│   ├── filefeed-owl-light.svg / filefeed-owl-dark.svg   # 页头图标（跟随主题）
│   ├── mygo.ts              # 由 mygo generate 生成，勿手改
│   └── style.css
├── skills/filefeed-sessions/SKILL.md   # 安装到各 Agent 的 Skill
├── tools/
│   ├── build-portable.mjs   # 便携版打包
│   └── ff/                  # 会话后端 ff.exe（Go 模块，基于 Magpie）
├── assets/                  # es.exe、MediaInfo DLL（gzip）、窗口与任务栏图标
├── resources/               # exe 图标、平台构件、第三方许可
└── mygo.config.ts           # MyGo 构建配置
```

## 实现要点

- **性能**：全盘 64 万个候选文件直接 `stat` 要 40 秒。先用 Everything 的 `rc:` 把候选压到几千条（约 0.1 秒），再在 Go 里精确过滤创建/修改时间。实测 180–220 ms（2119 条结果）。
- **单文件分发**：`es.exe`、`ff.exe`、MediaInfo DLL 全部 `go:embed`，首次使用时释放到 `%LOCALAPPDATA%\FileFeed`，文件名带内容哈希，避免升级后用到旧组件。
- **零 CGO**：MediaInfo 通过 `purego` 在运行时动态加载，构建与分发都不需要 CGO 工具链。
- **会话后端**：`ff.exe` 以 `--filefeed` 子命令对外提供服务，Go 侧调用后按 JSON 解析，前端只处理结构化结果。
- **删除即回收站**：走 `Microsoft.VisualBasic.FileIO.FileSystem.DeleteFile(..., SendToRecycleBin)`，误删可恢复。
- **高 DPI**：MyGo 的 WebView2 直接使用物理像素窗口边界（`GetClientRect`），不再做额外 DPI 换算，避免覆盖区域缩小。

## 常见问题

**文件看板报「调用 es.exe 失败」或没有结果**
确认 Everything 1.4+ 正在运行、已完成索引，并检查 `%LOCALAPPDATA%\FileFeed\es.exe` 是否被杀软隔离。

**结果里提示有文件缺少属性**
说明 MediaInfo 没能读到这些文件的尺寸/时长，通常是格式不支持或文件损坏；可用「缺少属性」计数判断筛选是否可靠。

**超过 7 天的区间明显变慢**
`rc:`（USN 最近变更）只保留最近一段时间的记录，更长区间会退回 `dm:` 全量索引粗筛，再逐文件精确过滤，这是预期行为。

**便携版被 Windows Defender 或杀软报毒**
单文件 exe 经过 UPX 压缩，容易被启发式规则误判。可自行用 `npx mygo build` 生成未压缩版本，或对 exe 加白名单。

**Agent 会话为空**
确认对应 Agent 确实在本机使用过，且其会话目录/数据库可读；Cindy 的数据库被占用时部分会话可能只读出元数据。

**导出的 ZIP 里少了会话**
压缩包内的 `manifest.json` 会写明匹配结果与读取失败原因；「无法读取」通常表示当前读取器只支持该会话的元数据。

**`ff-all-7` 提示找不到命令**
先点「启用终端命令」（或 `ff install`），然后**重开终端**；PATH 只在进程启动时读取。

**根目录的旧 exe 去哪了**
每次打包会把旧版本移到 `build/portable/previous`，根目录只保留最新一份。

## 第三方组件与许可

- `assets/es.exe`：voidtools 的 [Everything 命令行工具 ES 1.1.0.27](https://www.voidtools.com/ES-1.1.0.27.x86.zip)，许可见 [ES-LICENSE.txt](resources/ES-LICENSE.txt)。
- 媒体属性：随程序打包的 [MediaInfo 26.10](https://mediaarea.net/en/MediaInfo/Download/Windows)，许可见 [MediaInfo-LICENSE.html](resources/MediaInfo-LICENSE.html)。
- 会话发现与解析：[Magpie v0.1.4662](https://github.com/yetone/magpie/tree/v0.1.4662)，MIT，许可见 [Magpie-LICENSE.txt](resources/Magpie-LICENSE.txt)。
- 桌面框架：[MyGo](https://github.com/egoist/mygo)（`github.com/egoist/mygo` v0.10.0）。
- 会话正文渲染：[marked](https://github.com/markedjs/marked)（MIT）与 [DOMPurify](https://github.com/cure53/DOMPurify)（Apache-2.0 / MPL-2.0）。
- 本仓库自身目前未附带 LICENSE 文件；对外分发或再发布前请先与作者确认。
