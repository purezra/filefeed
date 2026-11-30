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
replace('!bytes.Contains(b, piMessage) && e.Type != "compaction"', 'e.Type != "message" && e.Type != "compaction"');
replace('var piMessage = []byte(`"type":"message"`)\n\n', '');
replace('if !add(p.Role != "assistant", p) {', 'if !add(branch[i], p.Role != "assistant", p) {');
replace('case "claude", "qoder",', 'case "grok", "hermes", "claude", "qoder",');
replace('switch s.Agent {\n\tcase "opencode":', `switch s.Agent {
	case "grok":
		return fileFeedGrok(s, true, func(_ time.Time, p Part) bool { return add(p.Role == "user", p) })
	case "hermes":
		return fileFeedHermes(s, func(_ time.Time, p Part) bool { return add(p.Role == "user", p) })
	case "opencode":`);
replace('"math"', '"math"\n\t"time"');
writeFileSync(transcript, source);
copyFileSync(
  new URL("magpie_parts.go.txt", import.meta.url),
  new URL("vendor/github.com/yetone/magpie/internal/sessions/filefeed_parts.go", import.meta.url),
);
const opencodeTranscript = new URL("vendor/github.com/yetone/magpie/internal/sessions/transcript_opencode.go", import.meta.url);
let opencodeSource = readFileSync(opencodeTranscript, "utf8");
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
			rows, err := v.db.Query("SELECT id,type,data FROM session_message WHERE session_id=? AND type IN ('user','assistant') ORDER BY seq", s.ID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id, role string
				var raw []byte
				if err := rows.Scan(&id, &role, &raw); err != nil {
					return err
				}`;
if (!opencodeSource.includes(opencodeBefore)) throw new Error("Pinned Magpie OpenCode transcript reader changed");
opencodeSource = opencodeSource.replace(opencodeBefore, opencodeAfter);
const opencodePartsBefore = `				for _, p := range m.Content {
					if !openCodeTranscriptPart(role, m.Model.ID, p, add) {`;
const opencodePartsAfter = `				parts := m.Content
				if len(parts) == 0 {
					parts = side[id]
				}
				for _, p := range parts {
					if !openCodeTranscriptPart(role, m.Model.ID, p, add) {`;
if (!opencodeSource.includes(opencodePartsBefore)) throw new Error("Pinned Magpie OpenCode transcript parts changed");
writeFileSync(opencodeTranscript, opencodeSource.replace(opencodePartsBefore, opencodePartsAfter));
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
writeFileSync(agy, agySource.replace(agyBefore, agyAfter));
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
