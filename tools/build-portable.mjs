import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { constants, copyFileSync, existsSync, mkdirSync, readdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { gunzipSync, gzipSync } from "node:zlib";

const root = fileURLToPath(new URL("../", import.meta.url));
const arch = { x64: "amd64", arm64: "arm64" }[process.arch];
if (process.platform !== "win32" || !arch) {
  throw new Error("便携版打包需要 Windows x64 或 ARM64");
}

const stage = join(root, "build", "portable");
const history = join(stage, "previous");
mkdirSync(history, { recursive: true });
const release = /^FileFeedGo_0\.0\.(\d{3})_\d{8}\.exe$/;
const old = readdirSync(root).filter((name) => release.test(name));
const versions = [...old, ...readdirSync(history)].map((name) => Number(release.exec(name)?.[1] ?? 0));
const version = Math.max(0, ...versions) + 1;
if (version > 999) throw new Error("便携版的三位版本号已用完");

function run(executable, args, env = process.env) {
  const result = spawnSync(executable, args, { cwd: root, env, stdio: "inherit" });
  if (result.error) throw result.error;
  if (result.status !== 0) process.exit(result.status ?? 1);
}

async function portablePacker() {
  const version = "5.3.1";
  const [platform, zipHash, exeHash] = arch === "arm64"
    ? ["win32", "2241ad04f82f801ba47aa58c3fe8a01e9ea3235389b1950122bf2c0e2585787f", "3e47c1f34ebe98cfdd3a3c0c1c94cf28fa299b41957b147a5289a0289d6ee7bf"]
    : ["win64", "9ff51d1646153b33e8c595b02a4f042fe76be6e7f0abcb752918373ac1f9af04", "ec61b675940c2dae13d1fbff06dfce064f189ec046eb80a2319812f0a13956cb"];
  const directory = `upx-${version}-${platform}`;
  const zip = join(stage, `${directory}.zip`);
  const packer = join(stage, directory, "upx.exe");
  const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");
  if (existsSync(packer) && sha256(readFileSync(packer)) === exeHash) {
    return packer;
  }
  const response = await fetch(`https://github.com/upx/upx/releases/download/v${version}/${directory}.zip`, {
    signal: AbortSignal.timeout(120_000),
  });
  if (!response.ok) throw new Error(`UPX 下载失败：HTTP ${response.status}`);
  const archive = Buffer.from(await response.arrayBuffer());
  if (sha256(archive) !== zipHash) {
    throw new Error("UPX 安装包校验失败");
  }
  writeFileSync(zip, archive);
  run("tar.exe", ["-xf", zip, "-C", stage, `${directory}/upx.exe`]);
  if (sha256(readFileSync(packer)) !== exeHash) throw new Error("UPX 程序校验失败");
  return packer;
}

const packer = await portablePacker();
run(process.execPath, ["tools/ff/build.mjs", "--host"]);
const ffBytes = readFileSync(join(root, "resources", `windows-${arch}`, "ff.exe"));
const ffSha = createHash("sha256").update(ffBytes).digest("hex").slice(0, 16);
writeFileSync(join(root, "assets", "portable-ff.exe.gz"), gzipSync(ffBytes, { level: 6 }));
writeFileSync(join(root, "assets", "portable-ff.meta"), `${ffSha}:${ffBytes.length}\n`);
const media = readFileSync(join(root, "assets", `mediainfo-${arch}.dll.gz`));
writeFileSync(join(root, "assets", "portable-mediainfo.dll"), gunzipSync(media));
run(process.execPath, ["node_modules/mygo-cli/bin/mygo.js", "build", "-platform", `windows/${arch}`, "-skip-installer", "-o", stage], {
  ...process.env,
  FILEFEED_PORTABLE_BUILD: "1",
  GOFLAGS: [process.env.GOFLAGS, "-tags=filefeed_portable"].filter(Boolean).join(" "),
});
const executable = join(stage, `windows-${arch}`, "FileFeed.exe");
// Use fast NRV compression instead of slow LZMA so cold startup decompression takes ~20ms instead of >1s.
run(packer, ["--no-env", "--strip-relocs=0", "--best", executable]);
run(packer, ["-t", executable]);

const now = new Date();
const time = [now.getMonth() + 1, now.getDate(), now.getHours(), now.getMinutes()]
  .map((part) => String(part).padStart(2, "0")).join("");
const name = `FileFeedGo_0.0.${String(version).padStart(3, "0")}_${time}.exe`;
const output = join(root, name);
copyFileSync(executable, output, constants.COPYFILE_EXCL);
for (const previous of old) renameSync(join(root, previous), join(history, previous));
console.log(`\n便携版：${output}`);
