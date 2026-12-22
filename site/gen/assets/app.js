// The try-it page. Everything happens here in the browser: the only requests
// are for the site's own files.
"use strict";

const $ = (id) => document.getElementById(id);
const input = $("workflow");
const hasDocs = $("has-docs");
const statusLine = $("status");
const list = $("findings");
const example = $("example").content.textContent;
// Far bigger than a real workflow; beyond this the tab can stall or run out of
// stack.
const maxSize = 200000;
const maxShown = 200;
let ready = false;
let timer = 0;

function el(tag, text, className) {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (className) e.className = className;
  return e;
}

function selectLine(line, col) {
  const lines = input.value.split("\n");
  const start = lines.slice(0, line - 1).reduce((n, l) => n + l.length + 1, 0);
  input.focus();
  input.setSelectionRange(start + Math.max(col - 1, 0), start + (lines[line - 1] || "").length);
  const height = input.scrollHeight / lines.length;
  input.scrollTop = Math.max(0, (line - 4) * height);
}

function item(f) {
  const li = el("li", undefined, f.severity);
  const head = el("p", undefined, "head");
  const where = el("button", `line ${f.line}`, "where");
  where.type = "button";
  where.addEventListener("click", () => selectLine(f.line, f.col));
  head.append(where, " ", el("span", f.severity, "severity"), " ");
  if (f.rule_id !== "ML000") {
    const a = el("a", `${f.rule_id} ${f.rule_name}`);
    a.href = `rules/${f.rule_id}/`;
    // Keep what was pasted: the rule page opens next to it.
    a.target = "_blank";
    head.append(a);
  }
  li.append(head, el("p", f.message));
  return li;
}

function check() {
  if (!ready) return;
  list.replaceChildren();
  if (input.value.trim() === "") {
    statusLine.textContent = "Paste a workflow above, or load the example.";
    return;
  }
  if (input.value.length > maxSize) {
    statusLine.textContent = `That's too big for this page (over ${maxSize / 1000} KB). Use the command-line tool.`;
    return;
  }
  let result;
  try {
    result = JSON.parse(globalThis.minutelintCheck(input.value, "workflow.yml", hasDocs.checked));
  } catch (e) {
    result = { error: String(e) };
  }
  if (result.error) {
    statusLine.textContent = `The check failed: ${result.error}. Reload the page to try again.`;
    return;
  }
  const n = result.findings.length;
  if (result.findings.some((f) => f.rule_id === "ML000")) {
    statusLine.textContent = "This isn't a workflow file minutelint can read, so none of the rules ran. Fix this first:";
  } else if (n === 0) {
    statusLine.textContent = "No findings. None of the ten rules matched this file.";
  } else {
    statusLine.textContent = n === 1 ? "1 finding" : `${n} findings`;
    if (n > maxShown) statusLine.textContent += `, showing the first ${maxShown}`;
  }
  list.append(...result.findings.slice(0, maxShown).map(item));
}

function later() {
  clearTimeout(timer);
  timer = setTimeout(check, 300);
}

function showExample() {
  input.value = example;
  hasDocs.checked = true;
  check();
}

input.addEventListener("input", later);
hasDocs.addEventListener("change", check);
$("load-example").addEventListener("click", showExample);
$("copy-link").addEventListener("click", async (event) => {
  // Only ever the example: what was pasted never goes into a URL.
  const url = `${location.origin}${location.pathname}#example`;
  try {
    await navigator.clipboard.writeText(url);
    event.target.textContent = "Link copied";
  } catch {
    prompt("Copy this link", url);
  }
});
window.addEventListener("hashchange", () => {
  if (location.hash === "#example") showExample();
});
if (location.hash === "#example") input.value = example;

(async () => {
  try {
    const go = new Go();
    const response = await fetch("minutelint.wasm");
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const { instance } = await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
    go.run(instance);
    ready = true;
    check();
  } catch (e) {
    statusLine.textContent = `Couldn't load the linter (${e.message}). Reload the page, or use the command-line tool.`;
  }
})();
