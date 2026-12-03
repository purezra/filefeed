import { spawnSync } from "node:child_process";
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const cwd = fileURLToPath(new URL(".", import.meta.url));
const baseEnv = { ...process.env, CGO_ENABLED: "0" };

function go(args, env = baseEnv) {
  const result = spawnSync("go", args, { cwd, stdio: "inherit", env });
  if (result.error) throw result.error;
  if (result.status !== 0) process.exit(result.status ?? 1);
}

// Add the typed transcript entry point to a disposable vendor copy of
// pinned Magpie. Its module omits the updater's generated launcher embed.
// The companion does not import the updater; the build checks its own deps.
go(["mod", "vendor", "-e"]);
const transcript = new URL("vendor/github.com/yetone/magpie/internal/sessions/transcript.go", import.meta.url);
let source = readFileSync(transcript, "utf8");
function replace(before, after) {
  if (!source.includes(before)) throw new Error("Pinned Magpie transcript reader changed: " + before);
  source = source.replace(before, after);
}
// Keep the same branch traversal for dated and full Pi-format reads.
replace('Summary  string `json:"summary"`', 'Timestamp json.RawMessage `json:"timestamp"`\n\tSummary  string `json:"summary"`');
replace('ToolName string          `json:"toolName"`', 'Timestamp json.RawMessage `json:"timestamp"`\n\t\tToolName string          `json:"toolName"`');
replace("func piTranscript(path string, add func(bool, Part) bool) error {", `func piTranscript(path string, add func(bool, Part) bool) error {
	return piTranscriptEntries(path, func(_ piEntry, input bool, part Part) bool { return add(input, part) })
}

func piTranscriptEntries(path string, add func(piEntry, bool, Part) bool) error {`);
replace("func piTranscriptEntries(path string, add func(piEntry, bool, Part) bool) error {", `func piTranscriptEntries(path string, add func(piEntry, bool, Part) bool) error {
	return piTranscriptEntriesWith(path, false, add)
}

func piTranscriptEntriesWith(path string, dialogue bool, add func(piEntry, bool, Part) bool) error {`);
replace("if json.Unmarshal(b, &e) != nil || e.ID", `if dialogue && (gjson.GetBytes(b, "type").String() != "message" ||
		(gjson.GetBytes(b, "message.role").String() != "user" && gjson.GetBytes(b, "message.role").String() != "assistant")) {
		if !json.Valid(b) { return true }
		e.Type = gjson.GetBytes(b, "type").String()
		e.ID = gjson.GetBytes(b, "id").String()
		e.ParentID = gjson.GetBytes(b, "parentId").String()
	} else if json.Unmarshal(b, &e) != nil { return true }
	if e.ID`);
replace("for _, p := range piParts(branch[i]) {", `parts := piParts
		if dialogue { parts = fileFeedPiText }
		for _, p := range parts(branch[i]) {`);
replace('!bytes.Contains(b, piMessage) && e.Type != "compaction"', 'e.Type != "message" && e.Type != "compaction"');
replace('var piMessage = []byte(`"type":"message"`)\n\n', '');
replace('if !add(p.Role != "assistant", p) {', 'if !add(branch[i], p.Role != "assistant", p) {');
replace('case "claude", "qoder",', 'case "grok", "hermes", "claude", "qoder",');
replace('switch s.Agent {\n\tcase "opencode":', `switch s.Agent {
	case "grok":
		return fileFeedGrok(s, true, false, func(_ time.Time, p Part) bool { return add(p.Role == "user", p) })
	case "hermes":
		return fileFeedHermes(s, false, func(_ time.Time, p Part) bool { return add(p.Role == "user", p) })
	case "opencode":`);
replace('"math"', '"math"\n\t"time"');
writeFileSync(transcript, source);
const sessionEngine = new URL("vendor/github.com/yetone/magpie/internal/sessions/sessions.go", import.meta.url);
const engineSource = readFileSync(sessionEngine, "utf8");
const pricing = /func pricer\(\) func\(string\) \*catalog\.Price \{[\s\S]*?\n\}/;
if (!pricing.test(engineSource)) throw new Error("Pinned Magpie pricing entry point changed");
// FileFeed uses token counts and model names only. Skip provider pricing
// and its account/plugin loading while assembling local session rows.
writeFileSync(sessionEngine, engineSource.replace(pricing,
  "func pricer() func(string) *catalog.Price { return func(string) *catalog.Price { return nil } }"));
const usageAlias = new URL("vendor/github.com/yetone/magpie/internal/provider/usagealias.go", import.meta.url);
const aliasSource = readFileSync(usageAlias, "utf8");
const routingGroups = /func usageGroupNames\(\) map\[string\]string \{[\s\S]*?\n\}/;
if (!routingGroups.test(aliasSource)) throw new Error("Pinned Magpie routing entry point changed");
// The local FileFeed engine has no Magpie routing providers. Keep explicit
// model aliases without loading the provider catalog to discover router groups.
writeFileSync(usageAlias, aliasSource.replace(routingGroups,
  "func usageGroupNames() map[string]string { return nil }"));
// These hooks wire Magpie's gateway, sign-in and provider migration. The
// session companion only reads agent stores, so it does not register them.
for (const name of [
  "codex_http1", "hold", "logins", "migrate", "migrate_antigravity", "migrate_factory",
  "migrate_kiro", "migrate_mimo", "migrate_qoder", "migrate_side", "migrate_workbuddy",
  "migrate_zcode", "migrate_zed", "plugins", "zen_bun",
]) {
  const path = new URL(`vendor/github.com/yetone/magpie/internal/provider/${name}.go`, import.meta.url);
  const provider = readFileSync(path, "utf8");
  if (!provider.includes("func init()")) throw new Error(`Pinned Magpie provider hook changed: ${name}`);
  writeFileSync(path, provider.replace("func init()", `func fileFeedUnused_${name}()`));
}
copyFileSync(
  new URL("magpie_parts.go.txt", import.meta.url),
  new URL("vendor/github.com/yetone/magpie/internal/sessions/filefeed_parts.go", import.meta.url),
);
const manage = new URL("vendor/github.com/yetone/magpie/internal/sessions/manage.go", import.meta.url);
const manageSource = readFileSync(manage, "utf8");
const afterRefresh = `	pending, done := readFor(mine, all, quick)
	defer done()
	identities := map[string]CodexIdentity(nil)`;
if (!manageSource.includes(afterRefresh)) throw new Error("Pinned Magpie session listing changed");
writeFileSync(manage, manageSource.replace(afterRefresh, `	pending, done := readFor(mine, all, quick)
	defer done()
	return listAgentParsed(agent, mine, groups, pending)
}

func listAgentParsed(agent string, mine []file, groups map[string][]file, pending map[string]bool) []Managed {
	identities := map[string]CodexIdentity(nil)`) + `
// FileFeedList shares one discovery pass and database handles across agents.
func FileFeedList(agent string) []Managed {
	alias := provider.UsageAlias()
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	all := allFiles()
	if agent == "claude-desktop" {
		agent = "claude"
	}
	if agent != "all" {
		out := listAgent(agent, all)
		aliasManaged(out, alias)
		return out
	}
	refresh(all, all)
	agents := make(map[string][]file)
	for _, f := range all {
		agents[f.agent] = append(agents[f.agent], f)
	}
	var out []Managed
	for id, files := range agents {
		out = append(out, listAgentParsed(id, files, byKey(files, func(*file) bool { return true }), nil)...)
	}
	aliasManaged(out, alias)
	return out
}
`);
const opencodeTranscript = new URL("vendor/github.com/yetone/magpie/internal/sessions/transcript_opencode.go", import.meta.url);
let opencodeSource = readFileSync(opencodeTranscript, "utf8");
const contentFile = new URL("vendor/github.com/yetone/magpie/internal/sessions/content.go", import.meta.url);
const contentSource = readFileSync(contentFile, "utf8");
const codexEvent = 'if !bytes.Contains(b, cxItem) {\n\t\t\tif bytes.Contains(b, cxTurn) {';
if (!contentSource.includes(codexEvent)) throw new Error("Pinned Magpie Codex transcript reader changed");
writeFileSync(contentFile, contentSource.replace(codexEvent, `if !bytes.Contains(b, cxItem) {
			if keep != nil && bytes.Contains(b, []byte("task_complete")) {
				keep(b)
			}
			if bytes.Contains(b, cxTurn) {`));

const opencodeBefore = `		if v, ok := f.m().oc.(ocV2DB); ok {
			rows, err := v.db.Query("SELECT type,data FROM session_message WHERE session_id=? AND type IN ('user','assistant') ORDER BY seq", s.ID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var role string
				var raw []byte
				if err := rows.Scan(&role, &raw); err != nil {
					return err
				}`;
const opencodeAfter = `		if v, ok := f.m().oc.(ocV2DB); ok {
			// Rune leaves content empty and stores the reply in session_part.
			side, err := openCodeSideParts(v.db, s.ID)
			if err != nil {
				return err
			}
			rows, err := v.db.Query("SELECT id,type,data,time_created FROM session_message WHERE session_id=? AND type IN ('user','assistant') ORDER BY seq", s.ID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id, role string
				var raw []byte
				var created int64
				if err := rows.Scan(&id, &role, &raw, &created); err != nil {
					return err
				}
				at = messageTime(created)`;
if (!opencodeSource.includes(opencodeBefore)) throw new Error("Pinned Magpie OpenCode transcript reader changed");
opencodeSource = opencodeSource.replace(opencodeBefore, opencodeAfter);
const opencodePartsBefore = `				for _, p := range m.Content {
					if !openCodeTranscriptPart(role, m.Model.ID, p, add) {`;
const opencodePartsAfter = `				parts := m.Content
				if project && m.Time.Completed > 0 {
					at = messageTime(m.Time.Completed)
				}
				if len(parts) == 0 {
					parts = side[id]
				}
				for _, p := range parts {
					if !openCodeTranscriptPart(role, m.Model.ID, p, add) {`;
if (!opencodeSource.includes(opencodePartsBefore)) throw new Error("Pinned Magpie OpenCode transcript parts changed");
opencodeSource = opencodeSource.replace(opencodePartsBefore, opencodePartsAfter)
  .replace('Text    string            `json:"text"`', 'Time struct { Completed int64 `json:"completed"` } `json:"time"`\n\t\t\t\t\tText string `json:"text"`')
  .replace('"sort"', '"sort"\n\t"time"')
  .replace("func openCodeTranscript(s Session, add func(bool, Part) bool) error {", `func openCodeTranscript(s Session, add func(bool, Part) bool) error {
	return openCodeDatedTranscript(s, false, func(_ time.Time, input bool, p Part) bool { return add(input, p) })
}

func openCodeDatedTranscript(s Session, project bool, say func(time.Time, bool, Part) bool) error {
	messageTime := func(millis int64) time.Time {
		if millis > 0 { return time.UnixMilli(millis) }
		if project { return time.Time{} }
		return s.Start
	}
	at := s.Start
	add := func(input bool, p Part) bool { return say(at, input, p) }`)
  .replace("for _, m := range messages {", `for _, m := range messages {
			at = messageTime(m.Time.Created)
			if project && m.Role == "assistant" && m.Time.Completed > 0 {
				at = messageTime(m.Time.Completed)
			}`);
writeFileSync(opencodeTranscript, opencodeSource);
const agy = new URL("vendor/github.com/yetone/magpie/internal/sessions/agy.go", import.meta.url);
let agySource = readFileSync(agy, "utf8");
const agyBefore = `func agyFiles() []file { return agyFilesIn(AgyDir(), runtime.GOOS) }`;
const agyAfter = `// T3 Code keeps the same layout under each Antigravity profile
// (agyDataDirs), and those conversations are listed with agy's own.
func agyFiles() []file {
	var out []file
	for _, d := range agyDataDirs() {
		out = append(out, agyFilesIn(d, runtime.GOOS)...)
	}
	return out
}`;
if (!agySource.includes(agyBefore)) throw new Error("Pinned Magpie agy lister changed");
const agyReader = "func agyTranscript(path string, keep func([]byte) bool, add func(bool, Part) bool) error {";
if (!agySource.includes(agyReader)) throw new Error("Pinned Magpie agy transcript reader changed");
agySource = agySource.replace(agyBefore, agyAfter).replace(agyReader, `${agyReader}
	return agyDatedTranscript(path, keep, func(_ time.Time, input bool, part Part) bool { return add(input, part) })
}

func agyDatedTranscript(path string, keep func([]byte) bool, add func(time.Time, bool, Part) bool) error {`)
  .replace("for _, p := range agyParts(steps[i]) {\n\t\t\tif !add(p.Role", `at, _ := time.Parse(time.RFC3339Nano, steps[i].CreatedAt)
		for _, p := range agyParts(steps[i]) {
			if !add(at, p.Role`);
writeFileSync(agy, agySource);

const omb = new URL("vendor/github.com/yetone/magpie/internal/sessions/openmausbot.go", import.meta.url);
const ombSource = readFileSync(omb, "utf8");
const ombReader = "func ombTranscript(s Session, add func(bool, Part) bool) error {";
if (!ombSource.includes(ombReader)) throw new Error("Pinned Magpie OpenMausBot transcript reader changed");
const ombAt = ombSource.indexOf(ombReader);
const ombDated = ombSource.slice(ombAt).replace(ombReader, `${ombReader}
	return ombDatedTranscript(s, func(_ time.Time, input bool, part Part) bool { return add(input, part) })
}

func ombDatedTranscript(s Session, say func(time.Time, bool, Part) bool) error {
	var at int64
	add := func(input bool, part Part) bool { return say(ombTime(at), input, part) }`)
  .replace("SELECT role, kind, COALESCE", "SELECT at, role, kind, COALESCE")
  .replace("rows.Scan(&role, &kind, &text, &raw)", "rows.Scan(&at, &role, &kind, &text, &raw)");
writeFileSync(omb, ombSource.slice(0, ombAt) + ombDated);
copyFileSync(
  new URL("agy_t3_test.go.txt", import.meta.url),
  new URL("vendor/github.com/yetone/magpie/internal/sessions/agy_t3_test.go", import.meta.url),
);

if (process.argv.includes("--test")) {
  go(["test", "./..."]);
  process.exit(0);
}

const arches = process.argv.includes("--host")
  ? [process.arch === "arm64" ? "arm64" : "amd64"]
  : ["amd64", "arm64"];

for (const arch of arches) {
  const dir = fileURLToPath(new URL(`../../resources/windows-${arch}/`, import.meta.url));
  mkdirSync(dir, { recursive: true });
  go(["build", "-trimpath", "-ldflags", "-s -w", "-o", `${dir}ff.exe`, "."], { ...baseEnv, GOOS: "windows", GOARCH: arch });
}
