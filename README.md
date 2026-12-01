# FileFeed (MyGo / Go 版)

基于 **MyGo** 的 Windows 桌面版「新增文件看板」。无需 Python，便携版内置会话读取与归档组件 `ff.exe`。

## 成品

`npm run build` 在项目根目录生成单文件便携版，例如 `FileFeedGo_0.0.002_12010033.exe`，双击即可运行。
文件名包含递增版本号和本地打包时间，旧版移至 `build/portable/previous`。
首次打包会从 GitHub 下载并校验固定版本的 UPX，后续打包使用本地缓存。

首次使用时自动将内置组件释放到 `%LOCALAPPDATA%\FileFeed`，配置存到同目录的 `config.json`。

## 依赖

- **Everything 1.4+** 必须在运行（程序通过它的 `es.exe` 拿全盘索引）
- WebView2 运行时（Win10/11 一般自带）

## 功能

- 类型多选：任意扩展名，可一键切换到「文档 / 代码 / 图片 / 视频 / 音频 / 压缩包」分类。各分类包含的扩展名可在设置里勾选，也可以添加自己的扩展名。
- 图片可按比例、像素分辨率和文件大小筛选，视频可按文件大小和时长筛选。需要读取属性时，结果栏会显示缺少相应属性的文件数。
- 多格式结果：自适应瀑布流，可跳转到任意格式并独立收起卡片。展开的卡片内可滚动浏览该格式的结果。
- 时间筛选：过去 N 分钟 / 小时 / 天 / 周，或自定义区间（精确到分钟）
- 时间依据：按创建时间 或 按修改时间
- 关键词：匹配文件名与路径
- 排序：时间 / 大小 / 名称
- 每行操作：**打开 / 位置 / 路径 / 文件 / 删除**
  - 路径 = 复制路径文本
  - 文件 = 复制文件本身（CF_HDROP，可直接粘贴到文件夹）
- 顶部「刷新」按钮 + Ctrl+R
- 筛选方案：在类型筛选下方直接点方案名切换，通过「管理方案」保存当前条件或删除方案
- 自动刷新：默认每 60 秒，可在设置中选择 5、10、15、30 或 60 秒

## Agent 会话

应用打开后进入「Agent 会话」。在「按时间导出」选择今天、最近 3 天或自定义日期，直接保存全部 Agent 的纯净 ZIP。在「按项目导出」搜索并选择项目目录，可导出该目录及子目录的全部对话。ZIP 中的 Markdown 按项目、Agent 和可识别的 Cindy 渠道归档。

「浏览会话」默认按最近活跃时间显示项目和会话，可切换排序方向，按标题、目录、渠道、话题和会话 ID 搜索。选择 Cindy 可按自动化、电脑端、Telegram Bot 私聊、Telegram 群等来源筛选。自动化标记来自 Cindy 的任务记录，同一会话也可以保留它的原渠道。按渠道分类时，Telegram 群按「群 → 话题 → 会话」展开，群标题显示命中的话题数和本地已识别的话题总数。可在 `%LOCALAPPDATA%\FileFeed\AgentTopics.json` 补充话题名称，键为 `<chat_id>#<话题 ID>`。

单条会话可导出 Markdown。选中分组后，组标题显示「导出 ZIP」。导出对话框可选择纯净正文，也可直接指定日期范围。

日期按 Windows 本地时区计算，含开始和结束日期。首页 ZIP 按可读取的消息时间截取，缺少消息时间支持的来源按会话创建日期导出。浏览页的「按日期查找」支持单边范围，也可导出搜索命中的全部会话，包括列表中尚未展开的组。

- **Cindy** 按每条消息的日期截取。点击「今天」，可以搜索 `Telegram` 缩小范围，再用「合并 Markdown」将多个话题保存为一个文件，或「导出结果为 ZIP」将会话分开保存。
- **Pi 和其他 Agent** 按会话的创建日期筛选，跨已发现的工作目录查找，匹配的会话导出完整内容。

「纯净显示」打开后先显示最新一页。上滑到顶部可继续加载更早消息。

点击「安装 Agent Skill」可为 Claude Code、Codex、OpenCode、Pi、OMP、Grok Build、Hermes Agent 和 Cindy 安装同一份 `filefeed-sessions`。Codex、Pi 和 Cindy 使用用户共享的 `~/.agents/skills`，安装器也写入其余客户端可发现的用户目录。Skill 调用本机的 FileFeed CLI，可以直接问「FileFeedGo 最近 3 天，各 Agent 做了什么？」。

```powershell
.\ff.exe projects --match 'FileFeedGo'
.\ff.exe export --project 'C:\Users\Administrator\FileFeedGo' --days 3 --output 'D:\filefeed-project.zip'
```

可加 `--agent cindy` 等参数限定来源。省略日期时导出项目的全部历史。命令返回 JSON，包含 ZIP 路径和导出计数。

点击「启用终端命令」会把 FileFeed CLI 加入当前 Windows 用户的 PATH。重开终端后，在项目目录执行 `ff-claude-1`、`ff-all-1` 或 `ff-all-1-nocindy`，会将过去 24 小时的纯净 Markdown 写到同名文件夹内。直接命令支持 1–31 天，例如 `ff-all-7`。更长范围或其他 Agent 可通过 `ff ff-<agent>-<天数>` 调用。顶部「关于」中可随时查看完整命令示例。

导出单条会话时，勾选「纯净显示」可按问答导出正文，省略思考、工具调用、工具结果和附件占位。未勾选时导出完整 Markdown。
默认文件名使用 Agent 名称与本地导出时间（精确到分钟），例如 `pi_202611211523_filefeed_clean.md` 或 `claudecode_202611110021_filefeed.md`。

如需完整归档当天活跃的会话，可打开「归档工具」。点击「复制命令」可取得带完整路径的 PowerShell 命令。在 `ff.exe` 所在目录也可直接运行以下命令。

```powershell
.\ff.exe ff-cindy-20261122
.\ff.exe save all 20261122 --output 'D:\AgentArchives'
```

日期按 Windows 本地时区计算。归档选择当天开始、最后活动或有消息及调用记录的会话，保存这些会话的完整 Markdown 以保留上下文，另外写入 `manifest.json` 记录匹配结果和读取失败原因。默认路径为 `%LOCALAPPDATA%\FileFeed\AgentArchives\ff-<agent>-<YYYYMMDD>.zip`。重复保存会在新归档写完后更新同名文件。CLI 部分导出时保留 ZIP 并返回非零退出码。

## 开发

```bash
npm ci
npx mygo dev      # 开发预览（热更新）
npx mygo build    # 打包
```

改 Go 结构体后要跑 `npx mygo generate` 重新生成 `src/mygo.ts`。

运行 `node tools/ff/build.mjs --test` 可验收会话归档及纯净导出。

## 性能要点

全盘 64 万个候选文件，直接 stat 要 40 秒。做法是：

1. 先用 Everything 的 **`rc:`（最近变更，走 USN 索引）** 粗筛，64 万 → 几千条，0.1 秒
2. 再在 Go 里精确过滤创建/修改时间

实测 **180–220 ms**（2119 条结果）。

## Windows 高 DPI

MyGo 的 WebView2 采用物理像素作为窗口边界，直接使用 `GetClientRect` 返回的尺寸。旧版的额外 DPI 换算会缩小 WebView2 的覆盖区域，已恢复 MyGo v0.10.0 的实现。

## 第三方组件

`assets/es.exe` 来自 voidtools 的 [Everything 命令行工具 ES 1.1.0.27](https://www.voidtools.com/ES-1.1.0.27.x86.zip)。许可文本见 [ES-LICENSE.txt](resources/ES-LICENSE.txt)。

媒体属性由随程序打包的 [MediaInfo 26.10](https://mediaarea.net/en/MediaInfo/Download/Windows) 在本地读取。许可文本见 [MediaInfo-LICENSE.html](resources/MediaInfo-LICENSE.html)。

会话发现与解析使用 [Magpie v0.1.4662](https://github.com/yetone/magpie/tree/v0.1.4662)。MIT 许可文本见 [Magpie-LICENSE.txt](resources/Magpie-LICENSE.txt)。
