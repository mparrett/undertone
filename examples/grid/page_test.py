#!/usr/bin/env python3
# /// script
# requires-python = ">=3.10"
# dependencies = ["playwright==1.65.2"]
# ///
"""The grid page, driven in a real browser.

Builds the page into a temporary folder, serves it on localhost, and works it
in headless Chromium as a hand would: slots, the chain, follow, undo, the
ghost of the next steps, looping drum lanes. It makes no sound (the browser is
muted) but it does play: several checks wait on the playhead, so the run is
as long as the patterns they wait for. It prints its time at the end.

    uv run examples/grid/page_test.py           # or: just grid-test
    uvx playwright@1.65.2 install chromium      # once, for the browser

The page keeps its state in script-level variables (st, slot, patRun, ...),
and its functions (encode, readLink, theChain), and the checks use those
where the screen does not say enough. A check that
breaks on a rename is this file's to fix, not the page's to avoid.
"""
import functools
import http.server
import json
import os
import shutil
import subprocess
import sys
import tempfile
import threading
import time

from playwright.sync_api import Error as BrowserError
from playwright.sync_api import TimeoutError as BrowserTimeout
from playwright.sync_api import sync_playwright

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
REST = "." * 32
FAST = 160  # a pattern is three seconds at this tempo

failures = []


def check(name, cond, detail=""):
    print(("ok    " if cond else "FAIL  ") + name, "" if cond else detail, flush=True)
    if not cond:
        failures.append(name)


def build(site):
    """The page as the pages workflow lays it out: index.html, main.wasm, wasm_exec.js."""
    env = dict(os.environ, GOOS="js", GOARCH="wasm")
    subprocess.run(["go", "build", "-o", os.path.join(site, "main.wasm"), "./examples/grid"], cwd=REPO, env=env, check=True)
    goroot = subprocess.run(["go", "env", "GOROOT"], cwd=REPO, capture_output=True, text=True, check=True).stdout.strip()
    shutil.copy(os.path.join(goroot, "lib", "wasm", "wasm_exec.js"), site)
    shutil.copy(os.path.join(HERE, "index.html"), site)


def serve(site):
    class Quiet(http.server.SimpleHTTPRequestHandler):
        def log_message(self, *a):
            pass

    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(Quiet, directory=site))
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv, f"http://127.0.0.1:{srv.server_address[1]}/"


def link(tempo, lead, kick=REST):
    return f"#v1;t={tempo};m=overworld;v=kalimba;s=1;bed=1;L={lead};B=0000000000000000;P=1;D={kick},{REST},{REST}"


class Page:
    """A fresh browser profile on the page, with the given slots kept in it."""

    def __init__(self, browser, url, slots, chain=0, width=1440, height=900, hash="", answer=None, touch=False):
        # touch: a finger for a pointer, which the page's controls grow for
        self.ctx = browser.new_context(viewport={"width": width, "height": height}, has_touch=touch)
        self.pg = self.ctx.new_page()
        self.errors = []
        self.pg.on("pageerror", lambda e: self.errors.append(str(e)))
        # a grid the engine's reader refuses is logged ("grid: …") and not played, and the
        # page built it, so it is a page error too
        self.pg.on("console", lambda m: m.text.startswith("grid:") and self.errors.append(m.text))
        # the page asks before a chain's link replaces slots: answer says what it is told, and
        # asked keeps what it said. Unanswered, a question is a failure of the check that met it.
        self.asked, self.answer = [], answer
        self.pg.on("dialog", self.reply)
        # Before the page's own script, and once: seeded after a first load, the page could keep
        # its opening pattern over slot 1 on its way out.
        self.ctx.add_init_script(
            "if (!localStorage.getItem('seeded')) { localStorage.setItem('seeded', '1'); localStorage.setItem('undertone-grid-slots', %s);"
            " localStorage.setItem('undertone-grid-slot', '0'); localStorage.setItem('undertone-grid-chain', '%d'); }"
            % (json.dumps(json.dumps([s and {"link": s} for s in slots])), chain)
        )
        self.pg.goto(url + hash)
        self.pg.wait_for_function("document.getElementById('play').disabled === false", timeout=60000)

    def reply(self, dialog):
        self.asked.append(dialog.message)
        if self.answer:
            dialog.accept()
        else:
            dialog.dismiss()

    def __enter__(self):
        return self

    def __exit__(self, *a):
        self.ctx.close()

    def js(self, expr):
        return self.pg.evaluate(expr)

    def wait(self, expr, timeout=20):
        self.pg.wait_for_function(expr, timeout=timeout * 1000)

    def reaches(self, expr, timeout=20):
        """wait, for a check of its own: False where wait would end the group."""
        try:
            self.wait(expr, timeout)
            return True
        except BrowserTimeout:
            return False

    def settle(self):
        """Past the 600 ms in which changes count as one undo step."""
        time.sleep(0.8)

    def key(self, k):
        self.pg.keyboard.press(k)
        time.sleep(0.2)

    def click_cell(self, lane, deg, step):
        self.pg.locator(f"#{lane} .c[data-deg='{deg}'][data-step='{step}']").click()

    def chain(self, label):
        self.pg.click(".pick.chain .pickbtn")
        self.pg.locator("#chain .chip", has_text=label).click()
        self.pg.keyboard.press("Escape")
        time.sleep(0.2)

    def tempo(self, bpm):
        self.js(f"(() => {{ const f = document.getElementById('bpm'); f.value = {bpm}; f.dispatchEvent(new Event('input')); f.dispatchEvent(new Event('change')); }})()")
        self.settle()

    def play(self):
        self.pg.click("#play")

    def links(self):
        return self.js("JSON.parse(localStorage.getItem('undertone-grid-slots')).map((s) => s && s.link)")

    def lead(self):
        return self.js("st.lead.join('')")

    def undo_off(self):
        return self.js("document.getElementById('undo').disabled")


# the kick lane of the ghost, and of the grid: x where a cell is drawn on
GHOST_KICK = "[...document.querySelectorAll('#drums .ghost .g')].filter((c) => c.dataset.r === '0').map((c) => c.classList.contains('on') ? 'x' : '.').join('')"
GRID_KICK = "[...document.querySelectorAll('#drums .c[data-drum=\"0\"]')].map((c) => c.classList.contains('on') ? 'x' : '.').join('')"


def looping_lanes(browser, url):
    """A lane that loops at its own length is drawn where the engine plays it, pass after pass."""
    loop = "x.."
    with Page(browser, url, [link(FAST, "1000000000000000", loop + "|"), link(FAST, "0200000000000000", "x....|")]) as p:
        check("stopped, the ghost shows a loop of 3 running on", p.js(GHOST_KICK) == ".x..x..x", p.js(GHOST_KICK))
        p.play()
        # the cells against the engine's own rule, from the run it reports with the playhead
        offsets, wrong, samples = set(), 0, 0
        t0 = time.time()
        while time.time() - t0 < 7.5:
            row, _, run = p.js("undertoneGrid.at()")
            drawn = p.js(GRID_KICK)
            if row >= 0:
                at = (2 * (run - row)) % len(loop)
                want = "".join(loop[(at + i) % len(loop)] for i in range(32))
                samples += 1
                wrong += drawn != want
                offsets.add(at)
            time.sleep(0.05)
        # a sample may straddle the turn of a pattern: read just before it, drawn just after
        check("playing, the looping lane is drawn by the run", samples > 50 and wrong <= 2, f"{wrong} of {samples} samples differ")
        check("and its place moves from pass to pass", len(offsets) >= 2, offsets)
        p.play()
        p.key("r")
        check("stopped and rewound, the run starts over", p.js("patRun") == 0, p.js("patRun"))
        p.chain("1–2")
        check("in a chain, the ghost shows the next slot's loop of 5", p.js(GHOST_KICK) == "...x....", p.js(GHOST_KICK))

        # A chain unlinked while it plays hands back to the grid mid-pattern, so the run begins
        # partway through one and the pattern's start is before it.
        p.play()
        # early enough that the clicks land before the engine has rendered into the next pattern
        p.wait("(() => { const r = undertoneGrid.at()[0]; return r >= 4 && r <= 7; })()")
        p.chain("off")
        low, whole, t0 = 0, True, time.time()
        while time.time() - t0 < 2.5:
            run, ok = p.js("[patRun, !!st.drums[0].loop && [...Array(32)].every((_, i) => 'Xxo.?f'.includes(shown(0, i)))]")
            low, whole = min(low, run), whole and ok
            time.sleep(0.05)
        check("unlinked mid-pattern, the run begins partway through it", low < 0, low)
        check("and the looping lane is still drawn whole", whole)
        p.play()
        check("no page errors (looping lanes)", not p.errors, p.errors)


def links(browser, url):
    """A link read and written is the same link, and the page opens on the one it was given."""
    opened = link(90, "1000000000000000", "x..|")
    # every key a link may carry, in the order the page writes them
    full = "#v1;t=100;m=dungeon;v=kalimba;bv=none;s=7;bed=0;L=1234567812345678;B=0000111100002222;P=a5a5;D=x..|,....o...,?f?f;g=four;dc=0;oc=-1;gn=pad,pulse,drums;ar=lead,bass;vr=lead;bz=40;tn=20;fl=30"
    with Page(browser, url, [opened]) as p:
        check("the address is the slot's link", p.js("location.hash") == opened, p.js("location.hash"))
        check("the pattern on screen writes that link", p.js("encode()") == opened, p.js("encode()"))
        got = p.js(f"writeLink(readLink({json.dumps(full)}))")
        check("a link with every key comes back as it went in", got == full, got)
        check("what is not a link is no pattern", p.js("readLink('#v1;t=90') === null && readLink('#nonsense') === null && readLink('') === null"))
        # an old link names its mood by a letter and has no drums: it is kept as spelled, not as the screen would spell it
        old = "#v1;t=120;m=d;v=kalimba;s=3;L=1000000000000000;B=0000000000000000;P=0"
        got = p.js(f"writeLink(readLink({json.dumps(old)}))")
        check("an old link keeps its spelling, and gains only the bed", got == old.replace(";L=", ";bed=1;L="), got)
        check("no page errors (links)", not p.errors, p.errors)
    # a slot this page cannot read is not its to drop: an edit elsewhere leaves it in storage as it was
    with Page(browser, url, [opened, "#v2;from-a-newer-build", opened], chain=3) as p:
        p.click_cell("lead", 5, 4)
        p.settle()
        p.tempo(100)
        ls = p.links()
        check("an unreadable slot is kept as it was", ls[1] == "#v2;from-a-newer-build", ls[1])
        check("and the chain plays round it", p.js("[theChain().slots[1], chainGrids().from]") == [None, [0, 2]], p.js("[theChain().slots[1], chainGrids().from]"))
        check("while the slots beside it take the chain's tempo", "t=100;" in ls[0] and "t=100;" in ls[2], [x[:12] for x in ls])
        check("no page errors (unreadable slot)", not p.errors, p.errors)


def chain_link(browser, url):
    """A chain's link holds its settings once and each slot's lanes, and opens into slots 1 on."""
    a, b, c = "1000000000000000", "0200000000000000", "0030000000000000"
    lanes = lambda lead, kick=REST: f"bed=1;L={lead};B=0000000000000000;P=1;D={kick},{REST},{REST}"
    want = f"#v1;t={FAST};m=overworld;v=kalimba;s=1/{lanes(a, 'x..|')}/{lanes(c)}"
    # slot 2 empty: the link leaves it out
    with Page(browser, url, [link(FAST, a, "x..|"), None, link(90, c)], chain=3) as p:
        got = p.js("writeChain(theChain())")
        check("a chain's link: the settings once, then each slot's lanes", got == want, got)
        check("it reads back as each pattern's own link", p.js(f"readChain({json.dumps(want)}).map(writeLink)") == [link(FAST, a, "x..|"), link(FAST, c)])
        check("a pattern's link is not a chain's", p.js("readChain(encode())") is None)
        p.ctx.grant_permissions(["clipboard-read", "clipboard-write"])
        p.pg.click("#share")
        copied = p.js("navigator.clipboard.readText()")
        check("copy link, in a chain, copies the chain's", copied.endswith(want) and copied.startswith("http"), copied)
        check("and the address stays the pattern's", p.js("location.hash") == link(FAST, a, "x..|"), p.js("location.hash"))
        check("no page errors (chain link, written)", not p.errors, p.errors)

    # into an empty browser: no question, slots 1 and 2, chained
    with Page(browser, url, [], hash=want) as p:
        check("opened where nothing is kept, it does not ask", not p.asked, p.asked)
        check("its patterns are slots 1 and 2", p.links() == [link(FAST, a, "x..|"), link(FAST, c)], p.links())
        check("and they are chained, slot 1 on screen", p.js("[chain, slot, st.lead.join('')]") == [2, 0, a], p.js("[chain, slot, st.lead.join('')]"))
        p.play()
        check("the chain plays: the grid follows to slot 2", p.reaches("slot === 1 && heardSlot === 1"))
        p.play()
        check("no page errors (chain link, opened)", not p.errors, p.errors)

    # over slots that hold something else: it asks, and no leaves everything as it was
    mine = [link(90, b), link(90, b), link(90, b)]
    with Page(browser, url, mine, hash=want, answer=False) as p:
        check("opened over other patterns, it asks", len(p.asked) == 1 and "slots 1 to 2" in p.asked[0], p.asked)
        check("no: the slots are as they were", p.links() == mine and p.js("chain") == 0, p.links())
        check("and the slot picked is what opens", p.js("st.lead.join('')") == b and p.js("location.hash") == mine[0], p.js("location.hash"))
    with Page(browser, url, mine, hash=want, answer=True) as p:
        check("yes: slots 1 and 2 are the link's, slot 3 is left", p.links() == [link(FAST, a, "x..|"), link(FAST, c), mine[2]], p.links())
        p.pg.click("#undo")
        check("undo in slot 1 brings back its notes", p.lead() == b, p.lead())
        check("under the link's settings, which stay the chain's", p.js("st.bpm") == FAST and p.links()[1] == link(FAST, c), [p.js("st.bpm"), p.links()[1]])
        check("with nothing behind that step", p.undo_off())
        p.key("2")
        check("slot 2 has what it held as a step back too", not p.undo_off())
        p.pg.click("#undo")
        check("which undo brings back", p.lead() == b, p.lead())
        check("no page errors (chain link, over slots)", not p.errors, p.errors)

    # a slot the page cannot read has nothing to step back to, and the question says so
    with Page(browser, url, [link(90, b), "#v2;from-a-newer-build"], hash=want, answer=False) as p:
        check("it says which slot would be gone for good", len(p.asked) == 1 and "Not slot 2" in p.asked[0], p.asked)
        check("and no leaves that slot as it was", p.links()[1] == "#v2;from-a-newer-build", p.links())

    # pasted over the address of an open page, from a slot past the chain's end
    with Page(browser, url, [link(90, b), None, None, link(90, b)], answer=True) as p:
        # two steps of this session in slot 1, which the link must leave to step back through
        p.click_cell("lead", 5, 4)
        p.settle()
        p.click_cell("lead", 6, 8)
        p.settle()
        p.key("4")
        p.js(f"location.hash = {json.dumps(want)}")
        p.wait("chain === 2")
        check("pasted over the address, it opens the same way", p.js("[slot, st.lead.join(''), st.bpm]") == [0, a, FAST], p.js("[slot, st.lead.join(''), st.bpm]"))
        check("leaving the slots past it alone", p.links()[3] == link(90, b), p.links())
        back = []
        while not p.undo_off() and len(back) < 6:
            p.pg.click("#undo")
            back.append(p.lead())
        check("slot 1 steps back through what it held and the edits before", back == ["0200500060000000", "0200500000000000", b], back)
        check("no page errors (chain link, pasted)", not p.errors, p.errors)


def chain_settings(browser, url):
    """A chain's settings are written to each of its slots; a slot outside it keeps its own."""
    with Page(browser, url, [link(90, "1000000000000000"), link(140, "0200000000000000"), link(120, "0030000000000000")]) as p:
        p.chain("1–2")
        ls = p.links()
        check("chaining gives slot 2 the tempo on screen and keeps its notes", "t=90;" in ls[1] and "L=0200000000000000" in ls[1], ls[1])
        check("slot 3, outside the chain, keeps its own", "t=120;" in ls[2], ls[2])
        p.tempo(FAST)
        ls = p.links()
        check("a tempo change reaches both slots", all(f"t={FAST};" in s for s in ls[:2]), ls[:2])
        got = p.js("(() => { const c = theChain(); return [c.settings.t, c.slots.length, c.slots[0].lead.join(''), c.slots[1].lead.join('')]; })()")
        check("the chain is its settings and each slot's lanes", got == [str(FAST), 2, "1000000000000000", "0200000000000000"], got)
        p.key("3")
        check("from a slot past its end there is no chain to play", p.js("theChain()") is None)
        check("and that slot's own tempo is on screen", p.js("st.bpm") == 120, p.js("st.bpm"))
        check("no page errors (chain settings)", not p.errors, p.errors)


def undo_per_slot(browser, url):
    """Each slot has its own undo, and in a chain it does not take back a setting changed from another."""
    one, two = "1000000000000000", "0200000000000000"
    with Page(browser, url, [link(FAST, one), link(FAST, two)], chain=2) as p:
        p.pg.click("#follow")  # off: the grid stays where it is put
        p.click_cell("lead", 5, 4)
        p.settle()
        p.key("2")
        check("slot 2 arrives with nothing to undo", p.undo_off())
        p.click_cell("lead", 6, 8)
        p.settle()
        p.key("1")
        check("back on slot 1 its step is still there", not p.undo_off() and p.lead() != one, p.lead())
        p.pg.click("#undo")
        check("undo takes slot 1's note back", p.lead() == one, p.lead())
        check("and leaves slot 2's", "L=020000006" in p.links()[1], p.links()[1])
        p.key("2")
        p.pg.click("#undo")
        check("undo on slot 2 takes its own back", p.lead() == two, p.lead())

        p.key("1")
        p.click_cell("lead", 5, 4)
        p.settle()
        p.key("2")
        p.tempo(100)
        p.key("1")
        p.pg.click("#undo")
        got = p.js("[st.lead.join(''), st.bpm]")
        check("undo on slot 1 leaves a tempo set from slot 2", got == [one, 100], got)
        check("with nothing more to undo there", p.undo_off())
        check("no page errors (undo)", not p.errors, p.errors)


def follow(browser, url):
    """Follow shows the slot playing, and waits while the one on screen is being edited."""
    with Page(browser, url, [link(FAST, "1000000000000000"), link(FAST, "0200000000000000")], chain=2) as p:
        p.play()
        p.wait("slot === 1 && heardSlot === 1")
        check("the grid moves to slot 2 as it starts", p.lead() == "0200000000000000", p.lead())
        p.wait("slot === 0 && heardSlot === 0")

        # a hand at work: a cell every quarter second for more than two patterns
        seen, held, k, t0 = set(), False, 0, time.time()
        while time.time() - t0 < 7:
            p.click_cell("bass", 3, k % 16)
            k += 1
            sl, h = p.js("[slot, document.getElementById('follow').classList.contains('held')]")
            seen.add(sl)
            held = held or h
            time.sleep(0.25)
        check("the grid stays on slot 1 while it is edited", seen == {0}, seen)
        check("and follow shows that it is waiting", held)
        check("it moves on once the hand stops", p.reaches("slot === 1", timeout=10))

        # typing in the pattern box is an edit too: applied after the turn, it would land in the next slot
        p.wait("slot === 0 && heardSlot === 0")
        p.js("(() => { showEDNBox(true); document.getElementById('patedn').focus(); })()")
        seen, t0 = set(), time.time()
        while time.time() - t0 < 4.5:
            seen.add(p.js("slot"))
            time.sleep(0.1)
        check("the grid stays while the pattern box has the cursor", seen == {0}, seen)
        p.js("(() => { document.activeElement.blur(); showEDNBox(false); })()")

        p.key("1")
        check("picking a slot by hand turns follow off", p.js("follow") is False)
        p.play()
        check("no page errors (follow)", not p.errors, p.errors)


def layout(browser, url):
    """The ghost goes inside the grid's column, and only where there is room for it."""
    slots = [link(110, "1000000000000000")]
    width = "Math.round(document.querySelector('#lead .c').getBoundingClientRect().width)"
    scroll = "document.documentElement.scrollWidth <= innerWidth"
    with Page(browser, url, slots) as p:
        col = p.js("(() => { const g = document.getElementById('lead').getBoundingClientRect(), h = document.querySelector('#lead .ghost').getBoundingClientRect(); return Math.round(h.right - g.left); })()")
        check("next on: the grid and the ghost fill the 16-step column", 930 <= col <= 946, col)
        p.pg.click("#nextbtn")
        check("next off: a cell is 56px at this width", p.js(width) == 56, p.js(width))
        check("no sideways scroll at 1440", p.js(scroll))
        check("no page errors (layout)", not p.errors, p.errors)
    with Page(browser, url, slots, width=390, height=844, touch=True) as p:
        check("on a phone the ghost is not shown", p.js("getComputedStyle(document.querySelector('.ghost')).display") == "none")
        check("where its controls are a finger's size", p.js("matchMedia('(pointer: coarse)').matches"))
        check("no sideways scroll on a phone", p.js(scroll))
        # a lane's bar: the voice and who plays it on one row, and nothing in it laid over anything else
        rows = "(() => { const b = document.querySelector('.lanebar'), t = (e) => Math.round(e.getBoundingClientRect().top); return t(b.querySelector('.pickbtn')) === t(b.querySelector('.seg')); })()"
        check("on a phone a lane's voice and its switch share a row", p.js(rows))
        slider = p.js("(() => { const r = (id) => document.getElementById(id).getBoundingClientRect(); return [Math.round(r('bpm').width), Math.abs(r('bpm').top - r('seed').top) < 20, r('moodtempo').right <= innerWidth]; })()")
        check("the tempo's slider keeps a usable width beside the seed, its button on the page", slider[0] >= 60 and slider[1] and slider[2], slider)
        check("and the seed's step sits beside the seed", p.js("Math.abs(document.getElementById('reseed').getBoundingClientRect().top - document.getElementById('seed').getBoundingClientRect().top) < 8"))
        view = "(() => { const bs = [...document.querySelectorAll('.pair button')].filter((b) => b.getBoundingClientRect().width); return [new Set(bs.map((b) => Math.round(b.getBoundingClientRect().top))).size, bs.map((b) => b.id).join()]; })()"
        check("the view's buttons are on one row, without next, which shows nothing here", p.js(view) == [1, "mixbtn,echobtn,ednbtn"], p.js(view))
        over = """(() => { const out = []; for (const bar of document.querySelectorAll('.lanebar')) {
            const es = [...bar.querySelectorAll('button, .lab, input')].filter((e) => e.getBoundingClientRect().width).map((e) => [e, e.getBoundingClientRect()]);
            for (let i = 0; i < es.length; i++) for (let j = i + 1; j < es.length; j++) { const [a, r] = es[i], [b, q] = es[j];
              if (a.contains(b) || b.contains(a)) continue;
              if (Math.min(r.right, q.right) - Math.max(r.left, q.left) > 2 && Math.min(r.bottom, q.bottom) - Math.max(r.top, q.top) > 2) out.push(a.textContent.trim() + ' over ' + b.textContent.trim()); } }
          return out; })()"""
        check("and none of its controls lies over another", p.js(over) == [], p.js(over))
        p.pg.click(".lanebar .pick.drums .pickbtn")
        edge = p.js("(() => { const r = document.querySelector('.lanebar .pick.drums .drawer').getBoundingClientRect(); return [Math.round(r.left), Math.round(r.right), innerWidth]; })()")
        check("a lane's drawer opens within the screen", edge[0] >= 0 and edge[1] <= edge[2], edge)
        p.pg.keyboard.press("Escape")
    # 360 is the narrowest the page fits: at 320 the lanes' strips already ran past the edge before the bars
    with Page(browser, url, slots, width=360, height=640, touch=True) as p:
        check("at 360 wide a lane's voice and its switch still share a row", p.js(rows))
        check("and nothing scrolls sideways", p.js(scroll))
        check("the view's buttons are one row there too", p.js(view)[0] == 1, p.js(view))
        # with the arc's panel open
        p.pg.click("#arcbtn")
        p.pg.click("#arcmode [data-arc=phrasing]")
        check("still with no sideways scroll", p.js(scroll))
        check("and the help says nothing of next", p.js("getComputedStyle(document.getElementById('helpnext')).display") == "none")
        check("no page errors (phone)", not p.errors, p.errors)


def generated_notes(browser, url):
    """A lane handed to the generator shows what the generator plays on it."""
    marks = "document.querySelectorAll('#lead .c.gen').length"
    with Page(browser, url, [link(FAST, "1000000000000000")]) as p:
        p.play()
        time.sleep(1.5)
        check("a written lane has no generator's marks", p.js(marks) == 0, p.js(marks))
        p.pg.click("[data-gen=lead] [data-who=generated]")
        check("generated, the lead's cells show what it plays", p.reaches(f"{marks} > 0", 40), p.js(marks))
        check("and, dimmer, what it played the pass before", p.reaches("document.querySelectorAll('#lead .c.was:not(.gen)').length > 0", 40))
        check("no more than one to a step", p.js("(() => { const s = [...document.querySelectorAll('#lead .c.gen')].map((c) => c.dataset.step); return new Set(s).size === s.length; })()"))
        p.pg.click("[data-gen=lead] [data-who=written]")
        check("written again, the marks go", p.js("document.querySelectorAll('#lead .c.gen, #lead .c.was').length") == 0)
        check("no page errors (generated notes)", not p.errors, p.errors)


def bed_strips(browser, url):
    """The bed's layers each have a strip, drawn while the bed plays, greyed while it does not, and folded away by their name."""
    # columns of a strip with anything drawn but the cursor, which is one column of near white
    drawn = """(name) => { const c = document.querySelector(`.strip[data-bed=${name}]`), d = c.getContext('2d').getImageData(0, 0, c.width, c.height).data;
        const cols = new Set(); for (let i = 0; i < d.length; i += 4) if (d[i + 3] && d[i + 2] > d[i + 1]) cols.add((i / 4) % c.width); return cols.size; }"""
    shown = "getComputedStyle(document.getElementById('bedlanes')).display"
    # 1000 tall: at 900 the rows are already the 20px they are never less than, now the view's
    # switches have a row over the lanes, and cells that cannot shrink or grow show nothing here
    with Page(browser, url, [link(FAST, "1000000000000000")], height=1000) as p:
        check("with the bed on, its strips show", p.js(shown) == "block", p.js(shown))
        # the rows are sized by what the strips are said to take, so the two must agree
        took = "(() => { const g = document.getElementById('bedgroup'), b = document.getElementById('bedlanes'); return [Math.round(g.getBoundingClientRect().height + parseFloat(getComputedStyle(b).marginBottom)), parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--bedh'))]; })()"
        check("and take, with their name, the height the rows give up for them", p.js(took)[0] == p.js(took)[1], p.js(took))
        p.play()
        check("playing, the drone's strip fills", p.reaches(f"({drawn})('drone') > 40"), p.js(f"({drawn})('drone')"))
        row = "Math.round(document.querySelector('#lead .c').getBoundingClientRect().height)"
        tall = p.js(row)
        p.pg.click("#nobed")
        dim = "+getComputedStyle(document.querySelector('.strip[data-bed=drone]')).opacity"
        check("bed off: the strips stay, greyed", p.js(shown) == "block" and p.reaches(f"{dim} < 0.5", 3), [p.js(shown), p.js(dim)])
        check("and the switch says none", p.js("[document.getElementById('bed').classList.contains('on'), document.getElementById('nobed').classList.contains('on')]") == [False, True])
        check("and the cells are the size they were", p.js(row) == tall, [tall, p.js(row)])
        p.pg.click("#bed")
        check("bed on again: they are lit again", p.reaches(f"{dim} > 0.9", 3), p.js(dim))
        # folded by its name, as a lane is
        high = p.js("document.documentElement.scrollHeight")
        p.pg.click("#bedhead span")
        check("the bed's name folds its strips away", p.js("getComputedStyle(document.querySelector('#bedlanes .lane')).display") == "none")
        check("and its switch with them", p.js("getComputedStyle(document.getElementById('bedbar')).display") == "none")
        one = "(() => { const c = document.getElementById('bedsum'), r = c.getBoundingClientRect(), s = document.querySelector('.strip[data-lane=lead]').getBoundingClientRect(); if (!r.width) return [0]; const d = c.getContext('2d').getImageData(0, 0, c.width, c.height).data; let n = 0; for (let i = 3; i < d.length; i += 4) if (d[i]) n++; return [Math.round(r.width - s.width), Math.round(r.left - s.left), n > 50, Math.abs((r.top + r.bottom) / 2 - (document.querySelector('#bedhead span').getBoundingClientRect().top + document.querySelector('#bedhead span').getBoundingClientRect().bottom) / 2) < 4]; })()"
        if not p.js("playing"):
            p.play()
        check("folded, the bed is drawn on one strip beside its name, as wide as a lane's", p.reaches(f"JSON.stringify({one}) === '[0,0,true,true]'", 20), p.js(one))
        check("and the rows are given the room", p.js(took)[0] == p.js(took)[1] and p.js(row) >= tall, [p.js(took), tall, p.js(row)])
        # the cells take up what the strips gave, so the page is as tall either way, to a rounding of a row
        check("the page is no taller either way", abs(p.js("document.documentElement.scrollHeight") - high) <= 17, [high, p.js("document.documentElement.scrollHeight")])
        p.pg.reload()
        p.pg.wait_for_function("document.getElementById('play').disabled === false", timeout=60000)
        check("folded is kept through a reload", p.js("document.documentElement.classList.contains('bedshut')"))
        p.pg.click("#bedhead span")
        check("and its name opens them again", p.js("getComputedStyle(document.querySelector('#bedlanes .lane')).display") != "none")
        check("no page errors (bed strips)", not p.errors, p.errors)
def written_random(browser, url):
    """Random writes notes and leaves the seed; the seed is the engine's and leaves the notes."""
    lanes = "[st.lead.join(), st.bass.join(), st.pulse.join(), drumStrings().join()]"
    with Page(browser, url, [link(FAST, "1000000000000000", "x...x...|")]) as p:
        was, seed = p.js(lanes), p.js("st.seed")
        p.pg.click("#reseed")
        seeded = p.js("st.seed")
        p.pg.click("#unseed"); p.pg.click("#unseed"); p.pg.click("#reseed")
        check("the seed steps back as it steps on, round past 1", p.js("st.seed") == seeded - 1 or (seeded == 1 and p.js("st.seed") == 9999), [seeded, p.js("st.seed")])
        p.pg.click("#reseed")
        check("the next seed is another seed", p.js("st.seed") == seed + 1, p.js("st.seed"))
        check("and leaves what is written", p.js(lanes) == was, [was, p.js(lanes)])
        seed = p.js("st.seed")
        p.settle()
        p.pg.click("[data-dice=lead]")
        now = p.js(lanes)
        check("a lane's random writes that lane", now[0] != was[0], now[0])
        check("and no other", now[1:] == was[1:], [was[1:], now[1:]])
        check("and keeps the seed", p.js("st.seed") == seed, p.js("st.seed"))
        p.settle()
        p.pg.click("#undo")
        check("undo takes it back", p.js(lanes) == was, [was, p.js(lanes)])
        p.settle()
        p.pg.click("[data-gen=bass] [data-who=generated]")
        check("a generated lane's random is off", p.js("document.querySelector('[data-dice=bass]').disabled"))
        p.settle()
        p.pg.click("#dice")
        now = p.js(lanes)
        check("random writes every written lane", all(now[i] != was[i] for i in (0, 2, 3)), [was, now])
        check("and leaves a generated lane's notes", now[1] == was[1], [was[1], now[1]])
        check("and keeps the seed too", p.js("st.seed") == seed, p.js("st.seed"))
        check("the drums it wrote are a named groove", p.js("document.querySelector('.pick.drums .pickbtn').textContent") not in ("mood's", "none"))
        p.settle()
        for n in ("lead", "pulse", "drums"):
            p.pg.click(f"[data-gen={n}] [data-who=generated]")
        check("with every lane generated, random is off", p.js("document.getElementById('dice').disabled"))
        check("no page errors (written random)", not p.errors, p.errors)
    # no link: the drums are the mood's own, and the lane's random must still change them
    with Page(browser, url, []) as p:
        was = p.js("drumStrings().join()")
        p.pg.click("[data-dice=drums]")
        check("the mood's own drums are changed by the lane's random", p.js("drumStrings().join()") != was, was)


def reset(browser, url):
    """Reset erases what the page keeps and opens it as new, once asked; the listening volume stays."""
    kept = "Object.keys(localStorage).filter((k) => k.startsWith('undertone-grid-')).sort().join()"
    state = "[st.mood, st.seed, st.lead.join(), location.hash, localStorage.getItem('undertone-grid-vol-db'), JSON.parse(localStorage.getItem('undertone-grid-slots') || '[]').filter((s, i) => s && i).length]"
    with Page(browser, url, []) as p:
        fresh = p.js(state)
    slots = [link(FAST, "1000000000000000", "x...x...|"), link(FAST, "0000100000000000", "x.......|")]
    with Page(browser, url, slots, answer=False) as p:
        p.js("localStorage.setItem('undertone-grid-vol-db', '-20')")
        p.pg.click("#mixbtn")
        p.pg.click("#helpbtn")
        before = p.js(state)
        p.pg.click("#reset")
        check("reset asks first", len(p.asked) == 1, p.asked)
        check("and told no, erases nothing", p.js(state) == before and before[5] == 1, [before, p.js(state)])
    with Page(browser, url, slots, answer=True) as p:
        p.js("localStorage.setItem('undertone-grid-vol-db', '-20')")
        p.pg.click("#mixbtn")
        p.pg.click("#helpbtn")
        # the page open in another tab too, and a chain playing here as reset is pressed
        other = p.ctx.new_page()
        other.goto(url)
        other.wait_for_function("document.getElementById('play').disabled === false", timeout=60000)
        p.pg.bring_to_front()
        p.js("document.getElementById('play').click()")
        with p.pg.expect_navigation():
            p.pg.click("#reset")
        p.pg.wait_for_function("document.getElementById('play').disabled === false", timeout=60000)
        now = p.js(state)
        check("told yes, the page opens as new", now[:4] == fresh[:4] and now[5] == 0, [fresh, now])
        check("keeping only the listening volume", now[4] == "-20" and not {"undertone-grid-chain", "undertone-grid-mix"} & set(p.js(kept).split(",")), [now[4], p.js(kept)])
        check("with the mix strip and the help shut again", not p.js("document.documentElement.classList.contains('mix') || document.documentElement.classList.contains('help')"))
        other.evaluate("document.getElementById('clear').click()")
        p.pg.wait_for_timeout(300)
        back = p.js("JSON.parse(localStorage.getItem('undertone-grid-slots') || '[]').map((s) => !!s)")
        check("an edit in another tab keeps that tab's slot", back[:1] == [True], back)
        check("and does not bring slot 2 back", not any(back[1:]), back)
        check("no page errors (reset)", not p.errors, p.errors)


def mood_tempo(browser, url):
    """The tempo is the slider's unless it is given to the mood, where tension quickens it."""
    tempo = "[st.bpm, document.getElementById('bpm').disabled, +document.getElementById('bpmv').textContent]"
    tense = lambda p, v: p.js(f"(() => {{ const t = document.getElementById('tension'); t.value = {v}; t.dispatchEvent(new Event('input')); t.dispatchEvent(new Event('change')); }})()")
    with Page(browser, url, [link(FAST, "1000000000000000", "x...x...|")]) as p:
        mine = p.js(tempo)
        tense(p, 100)
        check("the slider's tempo is not moved by tension", p.js(tempo) == mine and not mine[1], [mine, p.js(tempo)])
        tense(p, 0)
        p.pg.click("#moodtempo")
        rest = p.js(tempo)
        check("the mood's tempo is the engine's own", rest[0] == round(p.js("undertoneGrid.moodBpm()")) and rest[0] == rest[2], [rest, p.js("undertoneGrid.moodBpm()")])
        check("and the slider only shows it", rest[1])
        check("manual is unlit", p.js("document.getElementById('moodtempo').getAttribute('aria-pressed')") == "false")
        tense(p, 100)
        high = p.js(tempo)
        check("tension quickens it by 30", high[0] == rest[0] + 30, [rest, high])
        check("the link says the tempo is the mood's", ";tm=1" in p.js("location.hash"), p.js("location.hash"))
        p.settle()
        p.pg.click("#moodtempo")
        check("manual again, the slider starts from where it was left", p.js(tempo) == [high[0], False, high[0]], p.js(tempo))
        check("and the link no longer says so", ";tm=" not in p.js("location.hash"), p.js("location.hash"))
        tense(p, 0)
        check("and tension leaves it again", p.js(tempo)[0] == high[0], p.js(tempo))
        check("the settings written out carry a tempo while it is the slider's", ":bpm" in p.js("settingsEDN()"))
        # a slow mood, whose tempo the slider must be able to keep
        p.settle()
        p.js("[...document.querySelectorAll('#moods .chip')].find((c) => c.dataset.v === 'void').click()")
        p.pg.click("#moodtempo")
        slow = p.js(tempo)[0]
        check("with the mood's, they carry none", ":bpm" not in p.js("settingsEDN()"), p.js("settingsEDN()"))
        p.pg.click("#moodtempo")
        p.settle()
        p.pg.reload()
        p.pg.wait_for_function("document.getElementById('play').disabled === false", timeout=60000)
        check("a slow mood's tempo is kept by the slider, and through a reload", slow < 60 and p.js(tempo) == [slow, False, slow], [slow, p.js(tempo)])
        check("no page errors (mood tempo)", not p.errors, p.errors)
    with Page(browser, url, [link(FAST, "1000000000000000", "x...x...|") + ";tm=1;tn=100"]) as p:
        got = p.js(tempo)
        check("a link opens with the mood's tempo", got[1] and got[0] == round(p.js("undertoneGrid.moodBpm()")), got)


def tooltips(browser, url):
    """A title is shown in the page's own box under the mouse, and is the element's again once it goes."""
    shown = "(() => { const t = document.getElementById('tip'); return t.hidden ? null : t.textContent; })()"
    title = "document.getElementById('dice').getAttribute('title')"
    with Page(browser, url, []) as p:
        want = p.js(title)
        p.pg.hover("#dice")
        check("the tooltip waits a moment", p.js(shown) is None, p.js(shown))
        check("then shows the title", p.reaches("!document.getElementById('tip').hidden", 3) and p.js(shown) == want, [want, p.js(shown)])
        check("which the element is without meanwhile, so the browser shows none of its own", p.js(title) is None, p.js(title))
        box = p.js("(() => { const r = document.getElementById('tip').getBoundingClientRect(); return [r.left >= 0, r.right <= innerWidth, r.top >= 0, r.bottom <= innerHeight]; })()")
        check("it is within the window", all(box), box)
        p.pg.hover("h1")
        check("the mouse gone, so is the tooltip", p.js(shown) is None, p.js(shown))
        check("and the title is the element's again", p.js(title) == want, p.js(title))
        # a title set by script while it is showing, as the page does for a looping lane's pass
        p.pg.hover("#dice")
        p.wait("!document.getElementById('tip').hidden", 3)
        p.js("document.getElementById('dice').title = 'another'")
        check("a title set meanwhile is shown in the box", p.reaches("document.getElementById('tip').textContent === 'another'", 3), p.js(shown))
        check("and still not left for the browser to show", p.js(title) is None, p.js(title))
        p.pg.hover("h1")
        check("and is the element's once the mouse goes", p.js(title) == "another", p.js(title))
        # onto a disabled button, which may give the page no event of its own
        p.pg.hover("#clear")
        p.wait("!document.getElementById('tip').hidden", 3)
        p.pg.hover("#undo", force=True)
        p.pg.wait_for_timeout(100)
        check("moving onto a disabled button takes the tooltip of the one left", p.js(shown) != p.js("document.getElementById('clear').title"), p.js(shown))
        p.pg.hover("#dice")
        p.wait("!document.getElementById('tip').hidden", 3)
        p.js("document.getElementById('dice').hidden = true")
        check("a control hidden under the mouse loses its tooltip", p.reaches("document.getElementById('tip').hidden", 3))
        p.js("document.getElementById('dice').hidden = false")
        p.pg.hover("h1")
        p.pg.hover("#tension")
        check("a slider's title shows too", p.reaches("!document.getElementById('tip').hidden", 3) and "tension" in (p.js(shown) or ""), p.js(shown))
        check("no page errors (tooltips)", not p.errors, p.errors)


def help_names(browser, url):
    """In the help a section's name has the colour it has on the page."""
    with Page(browser, url, [link(FAST, "1000000000000000")]) as p:
        p.pg.click("#helpbtn")
        col = "(q) => getComputedStyle(document.querySelector(q)).color"
        pairs = p.js(f"[['#helpsec .n.lead', '.lane.of-lead span'], ['#helpsec .n.bass', '.lane.of-bass span'], ['#helpsec .n.pulse', '.lane.of-pulse span'], ['#helpsec .n.drums', '.lane.of-drums span'], ['#helpsec .n.bed', '#bedhead span'], ['#helpsec .n.arc', '#arcbtn']].map(([a, b]) => [({col})(a), ({col})(b)])")
        check("the help's names of the lanes, the bed and the arc are in their colours", all(a == b for a, b in pairs) and len({a for a, _ in pairs}) == 6, pairs)
        tense = p.js("(() => { const e = document.createElement('i'); e.style.color = 'var(--tense)'; document.body.append(e); const c = getComputedStyle(e).color; e.remove(); return [getComputedStyle(document.querySelector('#helpsec .n.tense')).color, c]; })()")
        check("and tension's pink is drawn in it", tense[0] == tense[1] and tense[0] not in {a for a, _ in pairs}, tense)
        check("no page errors (help names)", not p.errors, p.errors)


def help_key(browser, url):
    """The ? key opens and closes the help, but not while it is being typed into a field."""
    open_ = "document.documentElement.classList.contains('help')"
    with Page(browser, url, []) as p:
        p.pg.keyboard.press("?")
        check("? opens the help", p.js(open_))
        p.pg.keyboard.press("?")
        check("and closes it", not p.js(open_))
        p.pg.focus("#tension")
        p.pg.keyboard.press("?")
        check("it opens from a slider too, which keeps the focus after a drag", p.js(open_))
        p.pg.keyboard.press("?")
        p.pg.focus("#seed")
        p.pg.keyboard.press("?")
        check("but not from the seed's field", not p.js(open_))
        p.pg.click("#ednbtn")
        p.pg.focus("#patedn")
        p.pg.keyboard.type("?")
        check("typed into the pattern box, it is a character", not p.js(open_))
        check("no page errors (help key)", not p.errors, p.errors)


def bed_ticks(browser, url):
    """The bed's strips mark a change made on the page, on the layers it reaches, and the chord moving."""
    # How many columns of a strip are in the page's pale foreground (redder than blue, as the bed's own
    # colour is not, and greener than tension's pink): the cursor is one, a change made on the page one more, the chord moving four.
    pale = """(name) => { const c = document.querySelector(`.strip[data-bed=${name}]`), d = c.getContext('2d').getImageData(0, c.height >> 1, c.width, 1).data;
        let n = 0; for (let x = 0; x < c.width; x++) if (d[4 * x + 3] > 60 && d[4 * x] > 190 && d[4 * x] - d[4 * x + 1] < 40 && d[4 * x] > d[4 * x + 2]) n++; return n; }"""
    # how many columns of a strip are pink, the colour of tension: far more red than green, as neither the bed's purple nor a mark is
    pink = """(name) => { const c = document.querySelector(`.strip[data-bed=${name}]`), d = c.getContext('2d').getImageData(0, c.height >> 1, c.width, 1).data;
        let n = 0; for (let x = 0; x < c.width; x++) if (d[4 * x + 3] > 60 && d[4 * x] - d[4 * x + 1] > 90) n++; return n; }"""
    n = lambda p, name: p.js(f"({pale})('{name}')")
    tense = lambda p, v: p.js(f"(() => {{ const t = document.getElementById('tension'); t.value = {v}; t.dispatchEvent(new Event('input')); t.dispatchEvent(new Event('change')); }})()")
    with Page(browser, url, [link(FAST, "1000000000000000")]) as p:
        tense(p, 60)
        p.play()
        p.wait(f"({pale})('air') >= 1")
        check("stopped, a change marks nothing", n(p, "air") == 1, n(p, "air"))
        check("the chord moving marks the drone's strip", p.reaches(f"({pale})('drone') >= 4", 30), n(p, "drone"))
        # the air is where a change made on the page is counted: the chord, which comes and goes on its own, never marks it
        check("and not the air's, which has no chord", n(p, "air") <= 1, n(p, "air"))
        tense(p, 20)
        check("tension marks the air's strip", p.reaches(f"({pale})('air') >= 2", 5), n(p, "air"))
        both = p.js(f"[({pale})('fifth'), ({pale})('drone')]")
        check("and the fifth's, and not the drone's, which it does not reach", both[0] > both[1], both)
        # a slider dragged: a change every fifth of a second for a second and a half
        p.wait(f"({pale})('air') <= 1")
        p.js("(async () => { const t = document.getElementById('tension'); for (let v = 25; v <= 60; v += 5) { t.value = v; t.dispatchEvent(new Event('input')); await new Promise((r) => setTimeout(r, 200)); } })()")
        p.pg.wait_for_timeout(1000)
        check("a drag marks where it began and where it came to rest, not every step of it", n(p, "air") == 3, n(p, "air"))
        p.wait(f"({pale})('air') <= 1")
        tense(p, 100)
        check("tension at its most turns the pad's strip pink", p.reaches(f"({pink})('pad') > 20", 6), p.js(f"({pink})('pad')"))
        check("and not the drone's", p.js(f"({pink})('drone')") == 0, p.js(f"({pink})('drone')"))
        tense(p, 20)
        check("and at rest it is purple again, a pass on", p.reaches(f"({pink})('pad') == 0", 10), p.js(f"({pink})('pad')"))
        p.wait(f"({pale})('air') <= 1")  # a pass on, the cursor has taken the mark up again
        p.pg.click("#nobed")
        check("the backing switched marks them", p.reaches(f"({pale})('air') >= 2", 5), n(p, "air"))
        p.wait(f"({pale})('air') <= 1")
        tense(p, 70)
        p.pg.wait_for_timeout(1200)
        check("with the backing none, a change marks no strip: nothing plays on them", n(p, "air") <= 1, n(p, "air"))
        check("no page errors (bed ticks)", not p.errors, p.errors)


def slot_frame(browser, url):
    """What is a slot's own is with the pattern, and the slot on screen is named beside the lanes and says so when it changes."""
    a, b = link(FAST, "1000000000000000"), link(FAST, "0000000010000000")
    strip = "[document.querySelector('#slotstrip span').textContent, document.getElementById('slotstrip').classList.contains('flash'), getComputedStyle(document.getElementById('slotstrip')).display]"
    with Page(browser, url, [a, b], chain=2) as p:
        check("the backing's switch is under the bed's name, over its strips", p.js("(() => { const t = (q) => document.querySelector(q).getBoundingClientRect().top; return !!document.querySelector('#bedgroup #bed') && t('#bedhead') < t('#bed') && t('#bed') < t('#bedlanes'); })()"))
        check("play and restart end the pattern's row", p.js("(() => { const r = (e) => e.getBoundingClientRect(); return r(document.querySelector('#pattern')).right - r(document.getElementById('restart')).right < 2 && r(document.getElementById('play')).left > r(document.getElementById('clear')).right; })()"))
        check("the slot on screen is named down the left of the lanes", p.js(strip) == ["slot 1", False, "block"], p.js(strip))
        left = p.js("(() => { const r = (e) => e.getBoundingClientRect(); return [r(document.getElementById('slotstrip')).right, r(document.querySelector('.lanegroup .lane span')).left, r(document.getElementById('slotstrip')).left]; })()")
        check("clear of the lanes' names, and on the page", left[0] <= left[1] and left[2] >= 0, left)
        p.js("pickSlot(1)")
        check("another slot picked, it names that one and flashes", p.reaches("document.querySelector('#slotstrip span').textContent === 'slot 2'", 3) and p.js(strip)[1], p.js(strip))
        check("and the slot's chip, which stands for its button in a chain, flashes with it", p.js("document.querySelectorAll('#slots .chip')[1].classList.contains('flash')"))
        check("and the cells blink in", p.js("document.querySelector('section').classList.contains('flash') && getComputedStyle(document.querySelector('#lead .c')).animationName === 'cellsin' && getComputedStyle(document.querySelector('#lead .ghost')).animationName !== 'cellsin'"))
        check("the view's switches head the lanes, under the header", p.js("(() => { const r = (e) => e.getBoundingClientRect(); return !document.querySelector('header .pair') && r(document.querySelector('section > .pair')).top >= r(document.querySelector('header')).bottom && r(document.querySelector('section > .pair')).bottom <= r(document.getElementById('bedgroup')).top; })()"))
        check("the flash is taken off again", p.reaches("!document.querySelector('.flash')", 3))
        p.pg.click("#nextbtn")
        p.js("pickSlot(0)")
        check("with next off too", p.reaches("document.querySelector('#slotstrip span').textContent === 'slot 1'", 3), p.js(strip))
        check("no page errors (slot frame)", not p.errors, p.errors)


def arc_row(browser, url):
    """The arc's sections as they play are drawn beside its name, there with the panel shut."""
    with Page(browser, url, [link(FAST, "1000000000000000")], width=1000) as p:
        p.pg.click("#arcbtn")
        p.pg.click("#arcmode [data-arc=both]")
        p.pg.click("#arcbtn")
        p.play()
        marks = "document.querySelectorAll('#arclog .p').length"
        check("the arc's marks are drawn as it plays", p.reaches(f"{marks} >= 2", 40), p.js(marks))
        ring = "(() => { const ps = [...document.querySelectorAll('#arclog .p')], n = ps.filter((e) => e.classList.contains('now')); return [n.length, n[0] === ps[ps.length - 1], n[0] ? getComputedStyle(n[0].querySelector('i')).outlineStyle : '']; })()"
        check("the pattern playing is ringed, the newest and only it", p.js(ring) == [1, True, "solid"], p.js(ring))
        p.pg.click("#play")
        check("stopped, nothing is ringed", p.reaches("document.querySelectorAll('#arclog .p.now').length === 0", 5))
        p.play()
        p.wait(f"{marks} >= 2", 40)
        at = "(() => { const r = (id) => document.getElementById(id).getBoundingClientRect(), m = document.querySelector('#arclog .p:last-child').getBoundingClientRect(); return [document.getElementById('arcstrip').hidden, m.width > 0 && m.height > 0, Math.abs((m.top + m.bottom) / 2 - (r('arcbtn').top + r('arcbtn').bottom) / 2) < 4, m.left > r('arcsay').right, r('archead').height]; })()"
        got = p.js(at)
        check("with the panel shut, on the name's row and after the mode", got[:4] == [True, True, True, True], got)
        check("the name's row is as tall with marks as without", got[4] <= 14.5, got)
        # more marks than the row holds: the newest stay, and none runs past the row
        p.js("(() => { for (let k = 0; k < 80; k++) arcLog.push({ ...arcLog[arcLog.length - 1], Pattern: arcLog[arcLog.length - 1].Pattern + 1 }); while (arcLog.length > 56) arcLog.shift(); paintArc(arcLog[arcLog.length - 1]); })()")
        fits = p.js("(() => { const l = document.getElementById('arclog'), ps = [...l.children], last = arcLog[arcLog.length - 1].Pattern; return [ps.length < 56, ps.length > 10, ps[ps.length - 1].getBoundingClientRect().right <= l.getBoundingClientRect().right + 1, ps[ps.length - 1].title.startsWith('pattern ' + last + ':')]; })()")
        check("a long run shows its newest marks, within the row", fits == [True, True, True, True], fits)
        fitq = "(() => { const l = document.getElementById('arclog'), ps = [...l.children], last = arcLog[arcLog.length - 1].Pattern; return [ps.length < 56, ps.length > 10, ps[ps.length - 1].getBoundingClientRect().right <= l.getBoundingClientRect().right + 1, ps[ps.length - 1].title.startsWith('pattern ' + last + ':')]; })()"
        p.pg.click("#play")
        p.pg.set_viewport_size({"width": 900, "height": 900})
        check("stopped and narrowed, the newest are still within the row", p.reaches(f"JSON.stringify({fitq}) === '[true,true,true,true]'", 5), p.js(fitq))
        mid = p.js("(() => { arcLog[arcLog.length - 1].Slot = 3; paintLog(); const m = document.querySelector('#arclog .p:last-child'), i = m.querySelector('i').getBoundingClientRect(), g = document.createRange(); g.selectNodeContents(m); const t = g.getBoundingClientRect(); return Math.abs((t.left + t.right) / 2 - (i.left + i.right) / 2); })()")
        check("a slot's number is in the middle of its mark", mid < 1.5, mid)
        p.pg.click("#arcbtn")
        p.pg.click("#arcmode [data-arc='']")
        p.pg.click("#arcmode [data-arc=phrasing]")
        check("off and on again while stopped: the marks are kept, as what has played", p.js("document.querySelectorAll('#arclog .p').length") > 10)
        p.pg.click("#arcbtn")
        p.pg.click("#arcbtn")
        left = "Math.round(document.getElementById('arclog').getBoundingClientRect().left)"
        was = p.js(left)
        p.pg.click("#arcmode [data-arc=phrasing]")
        check("a longer mode's name does not move the marks", p.js(left) == was, [was, p.js(left)])
        p.pg.click("#arcmode [data-arc='']")
        check("the arc off, the marks stay where they were", p.js(marks) > 10 and p.js(left) == was, p.js(marks))
        # played with the arc off, a pattern gets an empty dashed box after them
        if not p.js("playing"):
            p.pg.click("#play")
        offs = "document.querySelectorAll('#arclog .p.off').length"
        check("a pattern played with the arc off is marked", p.reaches(f"{offs} >= 2", 40), p.js(offs))
        box = p.js("(() => { const ps = [...document.querySelectorAll('#arclog .p')], o = ps.findIndex((e) => e.classList.contains('off')), s = getComputedStyle(ps[ps.length - 1].querySelector('i')); return [o >= 0 && ps.slice(o).every((e) => e.classList.contains('off')), s.borderTopStyle, s.backgroundColor, ps[ps.length - 1].title.includes('arc was off')]; })()")
        check("as an empty dashed box, after any marks the arc made", box == [True, "dashed", "rgba(0, 0, 0, 0)", True], box)
        # put on partway through a pattern, the arc does not remake that pattern's mark
        p.wait("(() => { const l = arcLog[arcLog.length - 1]; return l.Off && undertoneGrid.arc() && JSON.parse(undertoneGrid.arc()).Pattern === l.Pattern; })()", 20)
        held = p.js("arcLog[arcLog.length - 1].Pattern")
        p.pg.click("#arcmode [data-arc=memory]")
        p.pg.wait_for_timeout(450)
        kept = p.js(f"(() => {{ const e = arcLog.find((x) => x.Pattern === {held}); return !e || !!e.Off; }})()")
        check("a pattern begun with the arc off keeps its dashed box when the arc is put on", kept)
        check("and the arc on again, its marks follow those", p.reaches("(() => { const ps = [...document.querySelectorAll('#arclog .p')]; return !ps[ps.length - 1].classList.contains('off') && ps.some((e) => e.classList.contains('off')); })()", 40))
        cols = p.js("['#arcbtn', '#bedhead span', '.lanegroup .lane span'].map((q) => getComputedStyle(document.querySelector(q)).color)")
        check("the arc's name and the bed's each have a colour of their own, as a lane's has", len(set(cols)) == 3 and p.js("getComputedStyle(document.documentElement).getPropertyValue('--mut')") and all(c != "rgb(138, 133, 118)" for c in cols), cols)
        check("no page errors (arc row)", not p.errors, p.errors)


def top_row(browser, url):
    """The title at the top left, the links and the help at the top right; the status, play and restart end the pattern's row."""
    at = "(() => { const r = (id) => document.getElementById(id).getBoundingClientRect(), h = document.querySelector('header').getBoundingClientRect(), col = document.getElementById('pattern').getBoundingClientRect(); return { order: ['share', 'helpbtn'].map((id) => Math.round(r(id).left)), row: [document.querySelector('h1').getBoundingClientRect(), r('share'), r('helpbtn')].map((b) => Math.round(b.top + b.height / 2)), low: ['dice', 'status', 'play', 'restart'].map((id) => Math.round(r(id).left)), lowrow: ['dice', 'play', 'restart'].map((id) => Math.round(r(id).top + r(id).height / 2)), lowend: Math.round(col.right - r('restart').right), end: Math.round(col.right - r('helpbtn').right), title: Math.round(document.querySelector('h1').getBoundingClientRect().left - col.left) }; })()"
    with Page(browser, url, [link(FAST, "1000000000000000")]) as p:
        got = p.js(at)
        check("copy link and then the help, on the title's row", got["order"] == sorted(got["order"]) and max(got["row"]) - min(got["row"]) <= 3, got)
        check("ending at the column's right edge, the title at its left", abs(got["end"]) <= 2 and abs(got["title"]) <= 2, got)
        check("the status, play and restart end the pattern's row", got["low"] == sorted(got["low"]) and max(got["lowrow"]) - min(got["lowrow"]) <= 2 and abs(got["lowend"]) <= 2, got)
        # what the page says changes length, and may be long: the buttons stay where they are
        for words in ("", "x" * 400):
            p.js(f"document.getElementById('status').textContent = '{words}'")
            now = p.js(at)
            check(f"and its whole text is the status's title ({len(words)})", p.js("document.getElementById('status').title") == words)
            check(f"a status of {len(words)} characters leaves the buttons in place, on the one row", now["low"][2:] == got["low"][2:] and now["lowrow"] == got["lowrow"] and now["row"] == got["row"] and now["end"] == got["end"], now)
        p.pg.click("#helpbtn")
        check("the help opens from there", p.js("document.documentElement.classList.contains('help')"))
        # narrowed to a phone's width and back: each goes where that width has it, and returns
        p.pg.set_viewport_size({"width": 600, "height": 900})
        p.pg.wait_for_function("document.getElementById('helpbtn').parentElement.id === 'transport'")
        check("narrow, the help is back in play's bar and the links in the pattern's", p.js("helpbtn.parentElement.id === 'transport' && share.closest('#pattern') !== null && document.getElementById('status').parentElement.tagName === 'HEADER'"))
        p.pg.set_viewport_size({"width": 1440, "height": 900})
        p.pg.wait_for_function("document.getElementById('helpbtn').parentElement.tagName === 'HEADER'")
        check("and wide again, as it was", p.js(at) == got, p.js(at))
        check("no page errors (top row)", not p.errors, p.errors)
    with Page(browser, url, [link(FAST, "1000000000000000")], width=390, height=700, touch=True) as p:
        got = p.js("(() => { const r = (id) => document.getElementById(id).getBoundingClientRect(); return [Math.abs(r('helpbtn').top - r('play').top) < 12, innerWidth - r('helpbtn').right, r('helpbtn').left > r('restart').right]; })()")
        check("on a phone the help ends play's row", got[0] and 0 <= got[1] <= 32 and got[2], got)  # within the page's own side padding of the edge


def no_drums(browser, url):
    """The drums picker offers none: empty lanes, kept through a mood change, and named for what they are."""
    label = "document.querySelector('.pick.drums .pickbtn').textContent"
    hits = "drumStrings().join('').replace(/[.|]/g, '').length"
    pick = lambda p, name: p.js(f"[...document.querySelectorAll('#drumsec .chip')].find((c) => c.textContent === {json.dumps(name)}).click()")
    with Page(browser, url, [link(FAST, "1000000000000000", "x...x...|")]) as p:
        check("drums written by hand are not called none", p.js(label) != "none" and p.js(hits) > 0, [p.js(label), p.js(hits)])
        p.settle()
        pick(p, "none")
        check("none empties the drum lanes", p.js(hits) == 0, p.js("drumStrings()"))
        check("and the picker says none", p.js(label) == "none", p.js(label))
        p.js("[...document.querySelectorAll('#moods .chip')].find((c) => c.dataset.v !== st.mood).click()")
        check("a mood change leaves them empty", p.js(hits) == 0 and p.js(label) == "none", [p.js("drumStrings()"), p.js(label)])
        p.settle()
        pick(p, "stomp")
        check("a groove picked after it fills them again", p.js(hits) > 0 and p.js(label) == "stomp", [p.js(hits), p.js(label)])
        p.settle()
        p.pg.click("#clear")
        check("clear leaves the picker on none too", p.js(label) == "none", p.js(label))
        p.settle()
        p.pg.click("#undo")
        check("undo brings the drums back", p.js(hits) > 0 and p.js(label) != "none", [p.js(hits), p.js(label)])
        check("no page errors (no drums)", not p.errors, p.errors)


def grid_sets(browser, url):
    """A grid's octave and its three sets of layers: the controls, the link and the EDN say the same."""
    opened = link(90, "1000000000000000", "x..|")
    with Page(browser, url, [opened]) as p:
        check("a grid starts with no octave and empty sets", p.js("[st.octave, st.generated, st.arc, st.varies]") == [0, [], [], []], p.js("[st.octave, st.generated, st.arc, st.varies]"))
        check("the arc's panel is closed, and its dials wait for their modes", p.js("arcstrip.hidden && document.getElementById('dial-breaks').disabled && document.getElementById('dial-leap').disabled"))
        p.pg.click("[data-gen=drums] [data-who=generated]")
        p.pg.click("#octup")
        p.pg.click("#arcbtn")
        arcs = "[document.getElementById('arcsay').textContent + ' ' + document.getElementById('arcbtn').getAttribute('aria-expanded'), document.getElementById('arcstrip').hidden, [...document.querySelectorAll('.arcgroup')].map((g) => g.classList.contains('off')), document.getElementById('dial-breaks').disabled, document.getElementById('dial-leap').disabled]"
        check("the arc's name opens its panel, every group dim while the arc is off", p.js(arcs) == ["off true", False, [True, True], True, True], p.js(arcs))
        p.pg.click("#arcmode [data-arc=memory]")
        check("memory lights its own group and leaves phrasing's dim", p.js(arcs) == ["memory true", False, [True, False], True, False], p.js(arcs))
        p.pg.click("#arcbtn")
        check("closed, the mode still shows beside the name", p.js(arcs)[:2] == ["memory false", True] and p.js("document.getElementById('arcsay').getBoundingClientRect().width > 0"), p.js(arcs))
        heads = p.js("['archead', 'bedhead'].map((id) => { const r = document.querySelector('#' + id + ' span').getBoundingClientRect(); return [Math.round(r.right), Math.round(r.top)]; })")
        check("the arc's name stands over the bed's, in line with it", heads[0][0] == heads[1][0] and heads[0][1] < heads[1][1], heads)
        p.pg.focus("#arcbtn")
        p.pg.keyboard.press("Enter")
        check("and Enter on the name opens it", p.js(arcs)[:2] == ["memory true", False], p.js(arcs))
        was = p.js("playing")
        p.pg.keyboard.press(" ")
        check("space on the name shuts it, and does not play or stop", p.js(arcs)[:2] == ["memory false", True] and p.js("playing") == was, p.js(arcs))
        p.pg.keyboard.press(" ")
        p.pg.click("#arcbtn")
        p.pg.click("#arcbtn")
        check("a grid's own two buttons work in a dim group: a link's can be taken off in any mode", p.js("!arclanesbtn.disabled && !variesbtn.disabled"))
        p.pg.click("#arcmode [data-arc=both]")
        check("both lights the two", p.js(arcs)[2] == [False, False], p.js(arcs))
        p.pg.click("#arclanesbtn")
        p.pg.click("#variesbtn")
        p.settle()
        got = p.js("[st.octave, st.generated, st.arc, st.varies]")
        check("the controls set them", got == [1, ["drums"], ["lead", "bass", "pulse", "drums"], ["lead"]], got)
        check("a lane the generator plays is dimmed", p.js("drums.classList.contains('given') && !lead.classList.contains('given')"))
        who = "[...document.querySelectorAll('.seg[data-gen]')].map((g) => g.dataset.gen + ':' + g.querySelector('.on').dataset.who).join()"
        check("each lane says who plays it", p.js(who) == "lead:written,bass:written,pulse:written,drums:generated", p.js(who))
        p.pg.click("[data-gen=bass] [data-who=generated]")
        check("the bass too, which then rests", p.js("bass.classList.contains('given') && st.generated.join() === 'drums,bass'"), p.js("st.generated"))
        p.pg.click("[data-gen=bass] [data-who=written]")
        check("the link carries them", "oc=1;gn=drums;ar=lead,bass,pulse,drums;vr=lead" in p.js("location.hash"), p.js("location.hash"))
        g = p.js("liveGrid()")
        check("and so does the grid the engine is sent", [g["octave"], g["generated"], g["arc"], g["varies"], g["bed"]] == [1, ["drums"], ["lead", "bass", "pulse", "drums"], ["lead"], True], g)
        edn = p.js("patternEDN()")
        check("the EDN spells them", all(x in edn for x in (":octave 1", ":generated [:slot/drums]", ":arc [:slot/lead :slot/bass :slot/pulse :slot/drums]", ":varies [:slot/lead]")), edn)
        back = p.js("(() => { const g = gridOf(patternEDN()); return [g.octave, g.generated, g.arc, g.varies, g.bed]; })()")
        check("and reads them back", back == [1, ["drums"], ["lead", "bass", "pulse", "drums"], ["lead"], True], back)
        spelled = p.js("(() => { const g = gridOf('{:lead [1] :generated [:slot/drums :slot/air :slot/pad :slot/fifth :slot/drone]}'); return [g.bed, g.generated]; })()")
        check("the bed's four layers spelled out are the bed", spelled == [True, ["drums"]], spelled)
        for bad in ("{:lead [1] :arc [:slot/pad]}", "{:lead [1] :generated [:slot/drumz]}", "{:lead [1] :generated [:drums]}", "{:lead [1] :varies [:patch/lead]}", "{:lead [1] :varies :lead}", "{:lead [1] :octave 2}"):
            threw = p.js(f"(() => {{ try {{ gridOf({json.dumps(bad)}); return false; }} catch (e) {{ return true; }} }})()")
            check(f"{bad} is refused", threw)
        p.pg.click("#octup")
        p.pg.click("[data-gen=drums] [data-who=written]")
        p.pg.click("#arclanesbtn")
        p.pg.click("#variesbtn")
        p.settle()
        check("turned off again, the link is as it began", p.js("location.hash") == opened, p.js("location.hash"))
        check("no page errors (grid sets)", not p.errors, p.errors)
    # each slot of a chain keeps its own, and the chain's theme says so
    kept = opened + ";oc=-1;vr=lead"
    with Page(browser, url, [kept.replace(";bz", ";bz"), opened], chain=2) as p:
        gs = p.js("chainGrids().grids.map((g) => [g.octave, g.varies])")
        check("each slot of a chain keeps its own", gs == [[-1, ["lead"]], [0, []]], gs)
        check("no page errors (grid sets in a chain)", not p.errors, p.errors)


def main():
    began = time.time()
    site = tempfile.mkdtemp(prefix="undertone-grid-")
    try:
        build(site)
        srv, url = serve(site)
        with sync_playwright() as pw:
            # muted, and allowed to start audio without a tap: the playhead follows the audio clock
            browser = pw.chromium.launch(args=["--autoplay-policy=no-user-gesture-required", "--mute-audio"])
            for group in (links, grid_sets, chain_link, looping_lanes, chain_settings, undo_per_slot, follow, layout, bed_strips, bed_ticks, slot_frame, arc_row, top_row, no_drums, generated_notes, written_random, reset, mood_tempo, tooltips, help_names, help_key):
                # a wait that times out ends its group, not the run: the rest still report
                try:
                    group(browser, url)
                except BrowserError as e:
                    check(f"{group.__name__} ran to its end", False, str(e).splitlines()[0])
            browser.close()
        srv.shutdown()
    finally:
        shutil.rmtree(site, ignore_errors=True)
    took = f"in {time.time() - began:.0f}s"
    if failures:
        print(f"\n{len(failures)} failed {took}: " + "; ".join(failures))
        sys.exit(1)
    print(f"\nall passed {took}")


if __name__ == "__main__":
    main()
