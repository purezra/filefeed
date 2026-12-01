import { defineConfig } from "mygo-cli";

const portable = process.env.FILEFEED_PORTABLE_BUILD === "1";

export default defineConfig({
  name: "FileFeed",
  identifier: "com.local.filefeed",
  version: "0.1.0",
  devUrl: "http://localhost:5173",
  devCommand: "node tools/ff/build.mjs --host && npm run dev:web",
  buildCommand: portable ? "npm run build:web" : "node tools/ff/build.mjs && npm run build:web",
  resourcesExclude: portable ? ["**/ff.exe"] : [],
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
});
