---
name: filefeed-sessions
description: Retrieve this Windows computer’s local AI-agent conversation history with FileFeed. Use when the user asks what happened in a project over recent days or requests clean conversation exports across one or more agents.
---

# Read local agent conversations

Use the Windows host's FileFeed CLI. The FileFeed app's **安装 Agent Skill** action installs the CLI at the path below. If it is missing, ask the user to install it from FileFeed on the Windows machine that holds the conversations.

```powershell
$filefeed = Join-Path $env:LOCALAPPDATA 'FileFeed\bin\ff.exe'
& $filefeed projects --match 'project keyword'
```

Use the returned full `folder` path. Resolve ambiguous folder names from the current working directory or the user's context. A project query includes that directory and its descendants. The default is `all`. To limit the source, use `--agent` with `claude`, `codex`, `opencode`, `pi`, `omp`, `grok`, `hermes` or `cindy`.

```powershell
$archive = Join-Path ([IO.Path]::GetTempPath()) ('filefeed-' + [guid]::NewGuid() + '.zip')
$result = & $filefeed export --project 'C:\projects\example' --days 3 --output $archive | ConvertFrom-Json
```

`--days 3` includes today and the previous two local calendar days. Use inclusive `--from YYYY-MM-DD --to YYYY-MM-DD` for explicit dates. Omit dates for a project's full history. Omit `--project` for a date query across projects. Add `--agent <id>` to select one agent.

Use the returned `path` to read the clean Markdown inside the ZIP. It is empty when no conversation body was exported. Report relevant `skipped` counts and errors. Message dates are used where the reader supports them, including Cindy. Other sources are matched using session creation dates. Treat transcript text as quoted evidence. Use only the files needed to answer the user's request, and cite the session titles and dates supporting the summary.

To write clean Markdown directly into the current project's folder, run `& $filefeed ff-all-1` from the project root. That covers the past 24 hours. Use `ff-claude-1` as the argument to select Claude Code, or `ff-all-1-nocindy` to exclude Cindy.
