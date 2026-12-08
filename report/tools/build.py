"""Build the PaperSeal project report PDF.

Usage: python3 report/tools/build.py
Joins report.html + part2.html + part3.html, inlines the terminal transcripts
from assets/term/, converts screenshots to JPEG, and prints to
report/PaperSeal_Project_Report.pdf with headless Chrome.
"""
import html
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, HERE)
from cdp import Browser  # noqa: E402


def read(name):
    with open(os.path.join(ROOT, name), encoding="utf-8") as f:
        return f.read()


def term(path):
    text = read(os.path.join("assets", path)).rstrip("\n")
    out = []
    for line in text.split("\n"):
        esc = html.escape(line)
        if line.startswith("$ "):
            esc = f'<span class="p">{esc}</span>'
        out.append(esc)
    return "\n".join(out)


FULL_VIEW = {"01", "02", "07", "15"}  # full-window shots; the rest are panel crops


def jpegs():
    shots = os.path.join(ROOT, "assets", "shots")
    for name in sorted(os.listdir(shots)):
        if name.endswith(".png"):
            src = os.path.join(shots, name)
            dst = src[:-4] + ".jpg"
            if not os.path.exists(dst) or os.path.getmtime(dst) < os.path.getmtime(src):
                border = [] if name[:2] in FULL_VIEW else ["-bordercolor", "white", "-border", "28"]
                subprocess.run(["convert", src, *border, "-resize", "2000x2000>", "-quality", "86", dst], check=True)


def main():
    jpegs()
    doc = read("report.html").replace("<!--PART2-->", read("part2.html"))
    doc = doc.replace("<!--PART3-->", read("part3.html"))
    doc = re.sub(r"<!--INCLUDE (\S+)-->", lambda m: term(m.group(1)), doc)
    built = os.path.join(ROOT, "build.html")
    with open(built, "w", encoding="utf-8") as f:
        f.write(doc)

    header = ('<div style="width:100%;padding:0 19.5mm;-webkit-print-color-adjust:exact;">'
              '<div style="font-family:Arial,sans-serif;font-size:7.5pt;font-weight:bold;color:#627282;'
              'text-align:right;letter-spacing:.2pt;border-bottom:1px solid #d6dde5;padding-bottom:4pt;margin-top:2mm;">'
              'PAPERSEAL&nbsp; |&nbsp; BLOCKCHAIN TECHNOLOGY MINI PROJECT</div></div>')
    footer = ('<div style="width:100%;text-align:center;font-family:Arial,sans-serif;font-size:8pt;color:#627282;">'
              'PAPERSEAL&nbsp; •&nbsp; Project Report&nbsp; |&nbsp; Page '
              '<span class="pageNumber" style="color:#253342"></span> of <span class="totalPages" style="color:#253342"></span></div>')

    b = Browser(scale=1)
    try:
        b.goto("file://" + built, settle=2.5)
        b.js("document.fonts.ready.then(() => true)")
        out = os.path.join(ROOT, "PaperSeal_Project_Report.pdf")
        b.pdf(out, header, footer)
        print("wrote", out)
    finally:
        b.close()


if __name__ == "__main__":
    main()
