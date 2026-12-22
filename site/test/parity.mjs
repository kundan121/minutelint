// Checks that the browser build reports exactly what the command-line tool
// reports, for every workflow file in the repo's test data.
//
//   node site/test/parity.mjs <minutelint> <minutelint.wasm> <wasm_exec.js>
//
// Run it from the repo root. "make parity" builds both and runs it.

import { execFileSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import { isDeepStrictEqual } from "node:util";
import path from "node:path";

const [cli, wasm, wasmExec] = process.argv.slice(2).map((p) => path.resolve(p));
if (!wasmExec) {
  console.error("usage: node parity.mjs <minutelint> <minutelint.wasm> <wasm_exec.js>");
  process.exit(2);
}

createRequire(import.meta.url)(wasmExec);
const go = new globalThis.Go();
const { instance } = await WebAssembly.instantiate(readFileSync(wasm), go.importObject);
go.run(instance); // returns once main blocks, with minutelintCheck set

function walk(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = `${dir}/${e.name}`;
    if (e.isDirectory()) return walk(p);
    return /\.ya?ml$/.test(e.name) ? [p] : [];
  });
}

// What ML006 sees on disk, which the page asks about with a checkbox.
function repoHasDocs(file) {
  const parts = file.split("/");
  const i = parts.lastIndexOf("workflows");
  if (i < 1 || parts[i - 1] !== ".github" || i !== parts.length - 2) return false;
  const root = parts.slice(0, i - 1).join("/") || ".";
  if (existsSync(`${root}/docs`) && statSync(`${root}/docs`).isDirectory()) return true;
  return readdirSync(root).some((n) => n.endsWith(".md"));
}

const files = [...walk("testdata"), ...walk("internal/load/testdata"), ...walk(".github/workflows")].sort();
if (files.length < 20) {
  console.error(`only found ${files.length} test files; run this from the repo root`);
  process.exit(2);
}

let failed = 0;
let findings = 0;
const rules = new Set();
for (const file of files) {
  let out;
  try {
    out = execFileSync(cli, ["--format", "json", "--fail-on", "none", file], { encoding: "utf8" });
  } catch (e) {
    console.error(`FAIL ${file}: the command-line tool failed: ${e.message}`);
    failed++;
    continue;
  }
  const want = JSON.parse(out);
  const got = JSON.parse(globalThis.minutelintCheck(readFileSync(file, "utf8"), file, repoHasDocs(file)));
  findings += want.findings.length;
  want.findings.forEach((f) => rules.add(f.rule_id));
  if (!isDeepStrictEqual(got, want)) {
    console.error(`FAIL ${file}\ncli:     ${JSON.stringify(want.findings)}\nbrowser: ${JSON.stringify(got.findings ?? got)}`);
    failed++;
  }
}

console.log(`${files.length - failed}/${files.length} files match (${findings} findings, rules ${[...rules].sort().join(" ")})`);
process.exit(failed ? 1 : 0);
