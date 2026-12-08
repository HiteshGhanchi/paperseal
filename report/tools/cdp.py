"""Tiny Chrome DevTools Protocol helper used to build the project report.

Starts headless Chrome, drives the PaperSeal dashboard to capture screenshots,
and prints HTML to PDF with a running header and footer.
"""
import base64
import json
import os
import shutil
import subprocess
import tempfile
import time
import urllib.request

import websocket

CHROME = shutil.which("google-chrome") or "google-chrome"


class Browser:
    def __init__(self, port=9333, width=1440, height=900, scale=2):
        self.profile = tempfile.mkdtemp(prefix="ps-report-")
        self.proc = subprocess.Popen(
            [CHROME, "--headless=new", f"--remote-debugging-port={port}",
             f"--user-data-dir={self.profile}", "--no-first-run", "--disable-gpu",
             "--hide-scrollbars", f"--window-size={width},{height}", "about:blank"],
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        for _ in range(100):
            try:
                tabs = json.load(urllib.request.urlopen(f"http://127.0.0.1:{port}/json"))
                page = next(t for t in tabs if t["type"] == "page")
                break
            except Exception:
                time.sleep(0.1)
        self.ws = websocket.create_connection(page["webSocketDebuggerUrl"], timeout=120)
        self.n = 0
        self.send("Page.enable")
        self.send("Runtime.enable")
        self.viewport(width, height, scale)

    def send(self, method, **params):
        self.n += 1
        mid = self.n
        self.ws.send(json.dumps({"id": mid, "method": method, "params": params}))
        while True:
            msg = json.loads(self.ws.recv())
            if msg.get("id") == mid:
                if "error" in msg:
                    raise RuntimeError(f"{method}: {msg['error']}")
                return msg.get("result", {})

    def viewport(self, width, height, scale=2, dark=False):
        self.send("Emulation.setDeviceMetricsOverride", width=width, height=height,
                  deviceScaleFactor=scale, mobile=width < 600)
        self.send("Emulation.setEmulatedMedia", features=[
            {"name": "prefers-color-scheme", "value": "dark" if dark else "light"},
            {"name": "prefers-reduced-motion", "value": "reduce"}])

    def goto(self, url, settle=1.5):
        self.send("Page.navigate", url=url)
        time.sleep(settle)

    def js(self, expr):
        r = self.send("Runtime.evaluate", expression=expr, awaitPromise=True, returnByValue=True)
        if "exceptionDetails" in r:
            raise RuntimeError(r["exceptionDetails"].get("exception", {}).get("description", r))
        return r.get("result", {}).get("value")

    def shot(self, path, clip_selector=None, full=False, max_h=None, pad=0):
        params = {"format": "png", "captureBeyondViewport": full}
        if clip_selector:
            rect = self.js(f"""(() => {{ const r = document.querySelector({json.dumps(clip_selector)}).getBoundingClientRect();
                return {{x: r.x + scrollX - {pad}, y: r.y + scrollY - {pad}, width: r.width + 2 * {pad}, height: r.height + 2 * {pad}}}; }})()""")
            if max_h:
                rect["height"] = min(rect["height"], max_h)
            params["clip"] = {**rect, "scale": 1}
            params["captureBeyondViewport"] = True
        data = self.send("Page.captureScreenshot", **params)["data"]
        with open(path, "wb") as f:
            f.write(base64.b64decode(data))

    def pdf(self, path, header, footer):
        data = self.send("Page.printToPDF", printBackground=True, preferCSSPageSize=True,
                         displayHeaderFooter=True, headerTemplate=header, footerTemplate=footer,
                         transferMode="ReturnAsBase64")["data"]
        with open(path, "wb") as f:
            f.write(base64.b64decode(data))

    def close(self):
        try:
            self.ws.close()
        finally:
            self.proc.terminate()
            self.proc.wait(timeout=10)
            shutil.rmtree(self.profile, ignore_errors=True)
