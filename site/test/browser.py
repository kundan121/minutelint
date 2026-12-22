"""Drives the built site in headless Chromium at a phone's width.

    sh scripts/build-site.sh bin/site
    CGO_ENABLED=0 go build -o bin/minutelint ./cmd/minutelint
    python site/test/browser.py [screenshot-dir]

Run it from the repo root, in an image with Playwright, such as
mcr.microsoft.com/playwright/python.
"""

import functools
import json
import os
import subprocess
import sys
import threading
import time
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer

from playwright.sync_api import sync_playwright


class Quiet(SimpleHTTPRequestHandler):
    extensions_map = {**SimpleHTTPRequestHandler.extensions_map, ".wasm": "application/wasm"}

    def log_message(self, *args):
        pass


def check(ok, what):
    print(("ok   " if ok else "FAIL ") + what)
    if not ok:
        check.failed = True


check.failed = False

server = ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(Quiet, directory="bin/site"))
threading.Thread(target=server.serve_forever, daemon=True).start()
base = f"http://127.0.0.1:{server.server_port}/"
shots = sys.argv[1] if len(sys.argv) > 1 else None


def has_docs(path):
    parts = path.split("/")
    if len(parts) < 3 or parts[-3:-1] != [".github", "workflows"]:
        return False
    root = "/".join(parts[:-3]) or "."
    return os.path.isdir(root + "/docs") or any(n.endswith(".md") for n in os.listdir(root))


with sync_playwright() as p:
    browser = p.chromium.launch()
    context = browser.new_context(viewport={"width": 375, "height": 740}, device_scale_factor=2, is_mobile=True, has_touch=True)
    page = context.new_page()
    requests, errors = [], []
    page.on("request", lambda r: requests.append((r.method, r.url)))
    page.on("console", lambda m: m.type == "error" and errors.append(m.text))
    page.on("pageerror", lambda e: errors.append(str(e)))

    def wide():
        return page.evaluate("document.documentElement.scrollWidth")

    def status():
        return page.inner_text("#status")

    def type_in(text):
        page.fill("#workflow", text)
        page.wait_for_timeout(600)

    page.goto(base)
    # Not wait_for_function: it needs eval, which the page's policy forbids.
    page.wait_for_selector("#status:has-text('Paste a workflow')", timeout=60000)
    check(status().startswith("Paste a workflow"), "empty page asks for a workflow")
    check(wide() <= 375, f"front page fits a phone ({wide()}px)")
    if shots:
        page.screenshot(path=f"{shots}/start.png")

    page.click("#load-example")
    found = sorted({t.split()[0] for t in page.locator("#findings a").all_inner_texts()})
    check(len(found) >= 6, f"example has findings: {status()} {found}")
    check(wide() <= 375, f"findings fit a phone ({wide()}px)")
    if shots:
        page.screenshot(path=f"{shots}/example.png", full_page=True)

    page.locator("#findings .where").first.click()
    check(page.evaluate("document.activeElement.id") == "workflow", "a line button jumps to the box")

    type_in("jobs: [")
    check("isn't a workflow file" in status(), "broken YAML gets a clear message")
    check(page.locator("#findings li").count() > 0, "with the error and its line")
    if shots:
        page.screenshot(path=f"{shots}/invalid.png", full_page=True)
    type_in("just some words")
    check("isn't a workflow file" in status(), "plain text gets the same")
    secret = "name: private-thing\non: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    timeout-minutes: 5\n    steps:\n      - run: echo <img src=x onerror=alert(1)>\n"
    type_in(secret)
    check(status() == "1 finding", f"paste is checked as you type: {status()}")
    page.uncheck("#has-docs")
    big = "on: push\njobs:\n" + "".join(f"  j{i}:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n" for i in range(300))
    # Set the value directly: typing emulation is slow on thousands of lines.
    paste = "t => { const b = document.querySelector('#workflow'); b.value = t; b.dispatchEvent(new Event('input')) }"
    started = time.monotonic()
    page.evaluate(paste, big)
    page.wait_for_selector("#status:has-text('showing the first')", timeout=120000)
    print(f"     300 jobs took {time.monotonic() - started:.1f}s")
    check("showing the first 200" in status() and page.locator("#findings li").count() == 200, f"a long list is cut off: {status()}")
    page.evaluate(paste, "#" * 200001)
    page.wait_for_selector("#status:has-text('too big')", timeout=120000)
    check("too big" in status(), "a huge paste is turned away")
    type_in(secret)
    check(status().startswith("No findings"), "without docs ML006 goes quiet")
    check("private-thing" not in page.url and "#" not in page.url, "the paste is not in the URL")

    context.grant_permissions(["clipboard-read", "clipboard-write"])
    page.click("#copy-link")
    link = page.evaluate("navigator.clipboard.readText()")
    check(link == base + "#example", f"copied link is only the example: {link}")
    other = context.new_page()
    other.goto(link)
    other.wait_for_selector("#findings li")
    check("fetch-depth" in other.input_value("#workflow"), "the link opens the example with its findings")
    other.close()

    # The same files as parity.mjs, this time in a real browser.
    files = sorted(
        f"{top}/{name}".replace(os.sep, "/")
        for root in ("testdata", "internal/load/testdata", ".github/workflows")
        for top, _, names in os.walk(root)
        for name in names
        if name.endswith((".yml", ".yaml"))
    )
    same = 0
    for f in files:
        want = json.loads(subprocess.run(["bin/minutelint", "--format", "json", "--fail-on", "none", f], check=True, capture_output=True).stdout)
        source = open(f, encoding="utf-8", newline="").read()
        got = json.loads(page.evaluate("([s, p, d]) => minutelintCheck(s, p, d)", [source, f, has_docs(f)]))
        same += got == want
    check(len(files) >= 20 and same == len(files), f"browser matches the command-line tool on {same}/{len(files)} files")

    foreign = [u for _, u in requests if not u.startswith(base)]
    check(not foreign, f"no requests to other hosts {foreign}")
    check(all(m == "GET" for m, _ in requests), "only GET requests, nothing is sent")

    urls = ["rules/", "survey/"] + [f"rules/ML{i:03d}/" for i in range(1, 11)] + ["licenses.html"]
    for u in urls:
        r = page.goto(base + u)
        check(r.ok and wide() <= 375, f"{u} loads and fits a phone ({wide()}px)")
        if shots and u in ("rules/", "rules/ML001/", "survey/"):
            page.screenshot(path=f"{shots}/{u.strip('/').replace('/', '-')}.png", full_page=True)

    check(not errors, f"no console errors {errors}")
    browser.close()

server.shutdown()
sys.exit(1 if check.failed else 0)
