"""Capture dashboard screenshots for the report from a running backend.

Usage: python3 report/tools/screenshots.py [base_url]
Creates a fresh "Mathematics Paper III" exam (start in 8 minutes) to show the
locked states, and reuses existing exams for the open and traced states.
"""
import json
import os
import sys
import time

sys.path.insert(0, os.path.dirname(__file__))
from cdp import Browser  # noqa: E402

BASE = sys.argv[1] if len(sys.argv) > 1 else "http://localhost:8080"
OUT = os.path.join(os.path.dirname(__file__), "..", "assets", "shots")
os.makedirs(OUT, exist_ok=True)
PHYSICS = os.environ.get("PS_EXAM_PHYSICS", "EXAM-1796742164")
CHEM = os.environ.get("PS_EXAM_CHEM", "EXAM-MXEUDA5B")

b = Browser()
D = "Alpine.$data(document.body)"


def act(code, settle=0.8):
    b.js(f"(async () => {{ const d = {D}; {code} }})()")
    time.sleep(settle)


def login(user, exam=None, tab=None):
    act(f"d.logout(); await d.login('{user}');" + (f" await d.selectExam('{exam}');" if exam else "")
        + (f" d.tab = '{tab}';" if tab else "") + " window.scrollTo(0, 0);")


def scroll_to(selector, offset=90):
    b.js(f"(() => {{ const e = document.querySelector({json.dumps(selector)}); if (e) window.scrollTo(0, e.getBoundingClientRect().top + scrollY - {offset}); }})()")
    time.sleep(0.4)


def shot(name):
    path = os.path.join(OUT, name + ".png")
    b.shot(path)
    print("saved", name)


try:
    b.goto(BASE + "/", settle=2)
    b.js("localStorage.removeItem('ps_token')")
    b.goto(BASE + "/", settle=2)
    shot("01-signin")

    # Board creates a new exam starting in 8 minutes.
    login("board1")
    act("d.openCreate(); d.form.title = 'Mathematics Paper III';"
        "const s = new Date(d.ledgerNow.getTime() + 8*60*1000); const p = n => String(n).padStart(2,'0');"
        "d.form.start = `${s.getFullYear()}-${p(s.getMonth()+1)}-${p(s.getDate())}T${p(s.getHours())}:${p(s.getMinutes())}`;"
        "window.scrollTo(0,0);")
    shot("02-board-create")
    act("await d.createExam();", settle=2)
    act("await d.loadSample(); await d.uploadPaper(); window.scrollTo(0,0);", settle=2)
    math = b.js(f"{D}.selectedId")
    print("math exam", math)
    shot("03-board-sealed")
    scroll_to(".record")
    shot("04-board-commitments")

    # Board hands centre1's packet to the courier, courier delivers with a wrong seal.
    act("d.tab = 'custody'; await d.$nextTick();"
        "d.hand['centre1'] = {to: 'courier1', location: 'Govt Press, Mumbai', sealNo: 'MH-2026-0457', note: ''};"
        "await d.handover('centre1');", settle=2)
    login("courier1", math, "custody")
    act("d.hand['centre1'] = {to: 'centre1', location: 'Centre 1 strongroom, Mumbai', sealNo: 'MH-2026-0475', note: 'Outer envelope re-taped'};"
        "await d.handover('centre1');", settle=2)
    login("board1", math, "custody")
    scroll_to(".tablist")
    shot("05-custody")

    # Custodian tries to release before the start time.
    login("custodian1", math)
    act("d.releasePassword = 'paperseal'; const dlg = document.getElementById('release-dialog');"
        "dlg.returnValue = 'release'; await d.onReleaseClose({target: dlg}); window.scrollTo(0,0);", settle=2)
    shot("06-custodian-early")

    # Dialog itself
    act("d.openRelease(); d.$refs.relpw.value = 'paperseal';", settle=0.6)
    shot("07-release-dialog")
    act("document.getElementById('release-dialog').close('cancel');", settle=0.4)

    # Centre sees a locked paper.
    login("centre1", math)
    shot("08-centre-locked")

    # Release log and audit on the physics exam (early attempt, accepted, duplicate).
    login("board1", PHYSICS, "attempts")
    scroll_to(".tablist")
    shot("09-release-attempts")
    login("board1", PHYSICS, "audit")
    scroll_to(".tablist")
    shot("10-audit")

    # Opened chemistry exam: board view with all shares in.
    login("board1", CHEM)
    shot("11-board-open")

    # Centre opens its own variant.
    login("centre2", CHEM)
    act("await d.openPaper();", settle=2)
    scroll_to(".tablist")
    shot("12-centre-paper")
    variant = b.js(f"JSON.stringify({D}.paperView.variant)")

    # Investigator: partial leak (3 questions) and full leak.
    login("investigator1", CHEM, "leak")
    act(f"d.leakText = JSON.stringify({variant}, null, 2);"
        "const p = JSON.parse(d.leakText); p.questions = [p.questions[1], p.questions[4], p.questions[6]];"
        "d.leakText = JSON.stringify(p, null, 2); await d.traceLeak();", settle=2)
    scroll_to(".verdict", 40)
    shot("13-trace-partial")
    act(f"d.leakText = JSON.stringify({variant}, null, 2); await d.traceLeak();", settle=2)
    scroll_to(".verdict", 40)
    shot("14-trace-exact")

    # Phone, dark theme.
    b.viewport(390, 844, scale=3, dark=True)
    login("centre2", CHEM)
    shot("15-mobile-dark")
    b.viewport(1440, 900)
    print("math exam id:", math)
finally:
    b.close()
