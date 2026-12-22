"""Renders card.html to the share image. Run from the repo root in an image
with Playwright, such as mcr.microsoft.com/playwright/python:

    python site/share/render.py
"""

import pathlib

from playwright.sync_api import sync_playwright

card = pathlib.Path("site/share/card.html").resolve().as_uri()

with sync_playwright() as p:
    browser = p.chromium.launch()
    page = browser.new_page(viewport={"width": 1200, "height": 630})
    page.goto(card)
    page.screenshot(path="site/gen/assets/share.png")
    browser.close()
