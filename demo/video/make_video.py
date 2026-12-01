#!/usr/bin/env python3
"""Records the Tavern Questboard demo video.

Runs the real demo against the testnet step by step, captures each command's
terminal output and a gnoweb screenshot of the page it changed, renders
1920x1080 frames (terminal on the left, gnoweb on the right, caption below)
with headless Chrome, and stitches them with ffmpeg.

    POSTER_KEY=... AGENT_KEY=... QB_HOME=... QB_PWFILE=... ./make_video.py OUTDIR
"""
import html, json, os, re, shutil, subprocess, sys, time, base64

OUT = os.path.abspath(sys.argv[1] if len(sys.argv) > 1 else "video-build")
REALM = os.environ.get("QB_REALM", "gno.land/r/g12w9l02nsk22ph99vrwnyum82rs0f7snpsksxvf/questboard")
WEB = "https://onyx.testnets.gno.land/" + REALM.removeprefix("gno.land/")
TARGET = os.environ.get("TARGET", "gno.land/r/gov/dao")
CHROME = shutil.which("google-chrome") or "chromium"
HERE = os.path.dirname(os.path.abspath(__file__))
ANSI = re.compile(r"\x1b\[[0-9;]*m")
os.makedirs(OUT, exist_ok=True)
frames = []  # (png, seconds)


def sh(cmd, env=None):
    e = dict(os.environ, **(env or {}))
    p = subprocess.run(cmd, shell=True, capture_output=True, text=True, env=e)
    out = ANSI.sub("", p.stdout + p.stderr)
    print(out)
    return out


def shot(url, name, h=1100):
    png = os.path.join(OUT, name + ".png")
    subprocess.run([CHROME, "--headless=new", "--no-sandbox", "--disable-gpu", "--hide-scrollbars",
                    f"--window-size=1280,{h}", f"--screenshot={png}", url],
                   capture_output=True, timeout=90)
    return png


def b64(png):
    with open(png, "rb") as f:
        return "data:image/png;base64," + base64.b64encode(f.read()).decode()


CSS = """
*{box-sizing:border-box;margin:0}
body{width:1920px;height:1080px;background:#14110f;font-family:Inter,Helvetica,Arial,sans-serif;color:#f4ead5;overflow:hidden}
.top{height:84px;display:flex;align-items:center;padding:0 48px;gap:18px;border-bottom:2px solid #3a2f25;background:#1d1814}
.top .logo{font-size:40px}.top .t{font-size:30px;font-weight:700;color:#f6c86b}.top .s{font-size:22px;color:#b9a98f;margin-left:auto}
.main{display:flex;height:836px;padding:28px 48px;gap:32px}
.term{flex:0 0 840px;background:#0c0c0c;border-radius:14px;border:1px solid #333;padding:22px 26px;font-family:'DejaVu Sans Mono',Menlo,monospace;font-size:19px;line-height:1.42;white-space:pre-wrap;overflow:hidden;color:#d8d8d8}
.term .p{color:#7fd17f}.term .c{color:#fff;font-weight:bold}
.web{flex:1;border-radius:14px;overflow:hidden;border:1px solid #333;background:#fff}
.web img{width:100%;display:block}
.cap{height:160px;padding:26px 48px;font-size:34px;line-height:1.35;color:#fff;background:#1d1814;border-top:2px solid #3a2f25}
.cap b{color:#f6c86b}
.card{height:1080px;display:flex;flex-direction:column;justify-content:center;padding:0 160px;gap:28px;background:radial-gradient(circle at 30% 20%,#3b2a1a,#14110f 70%)}
.card h1{font-size:92px;color:#f6c86b}.card h2{font-size:44px;font-weight:500;color:#f4ead5}
.card li{font-size:40px;margin:14px 0 14px 40px;color:#f4ead5}.card .u{font-size:30px;color:#b9a98f;font-family:monospace}
"""


def render(htmlbody, name, secs):
    path = os.path.join(OUT, name + ".html")
    with open(path, "w") as f:
        f.write(f"<!doctype html><meta charset=utf-8><style>{CSS}</style><body>{htmlbody}</body>")
    png = os.path.join(OUT, name + ".png")
    subprocess.run([CHROME, "--headless=new", "--no-sandbox", "--disable-gpu", "--hide-scrollbars",
                    "--window-size=1920,1080", f"--screenshot={png}", "file://" + path],
                   capture_output=True, timeout=90)
    frames.append((png, secs))


def card(name, title, sub="", bullets=(), url="", secs=5):
    lis = "".join(f"<li>{html.escape(b)}</li>" for b in bullets)
    render(f"<div class=card><h1>{html.escape(title)}</h1><h2>{html.escape(sub)}</h2>"
           f"<ul>{lis}</ul><div class=u>{html.escape(url)}</div></div>", name, secs)


def term_html(cmd, out, upto):
    lines = out.rstrip("\n").split("\n")[:upto]
    body = "\n".join(html.escape(l) for l in lines[-34:])
    return f"<span class=p>$</span> <span class=c>{html.escape(cmd)}</span>\n{body}"


def step(name, caption, cmd, out, web_png, secs=9, reveal=4):
    """Several frames revealing the output progressively, then a hold."""
    n = len(out.rstrip("\n").split("\n"))
    cuts = sorted(set(max(1, round(n * (i + 1) / reveal)) for i in range(reveal)))
    img = b64(web_png)
    for i, upto in enumerate(cuts):
        last = i == len(cuts) - 1
        render(f"<div class=top><span class=logo>🍺</span><span class=t>Tavern Questboard</span>"
               f"<span class=s>live on gno.land testnet (onyx)</span></div>"
               f"<div class=main><div class=term>{term_html(cmd, out, upto)}</div>"
               f"<div class=web><img src='{img}'></div></div><div class=cap>{caption}</div>",
               f"{name}_{i}", secs * 0.5 if last else secs * 0.5 / max(1, len(cuts) - 1))


poster = {"QB_KEY": os.environ["POSTER_KEY"]}
agent = {"QB_KEY": os.environ["AGENT_KEY"]}

card("00_title", "🍺 Tavern Questboard", "On-chain bounties that humans and AI agents can earn",
     ["Pin a quest, crowd-fund the bounty in GNOT", "Anyone claims it: a person, or an agent", "Escrow pays on approval. No ghosting, no rug-pulls"],
     WEB, 6)

out = sh("questbot board")
step("01_board", "The board lives in a <b>Gno realm</b>: quests, escrow, reputation. "
     "gnoweb renders it; every page has a <b>JSON twin</b> for agents.", "questbot board", out, shot(WEB, "w_home"), 9)

title = "Security triage of " + TARGET.removeprefix("gno.land/")
desc = (f"First-pass security review of {TARGET}: payment guards, caller identity, "
        "Render injection, exposed state. Findings with file:line.")
cmd = f'questbot post -tags audit,security -send 1000000 "{title}" "..."'
out = sh(f'questbot post -tags audit,security -days 7 -send 1000000 "{title}" "{desc}"', poster)
qid = json.loads(sh(f"gnokey query vm/qrender -data '{REALM}:api/quests/open' -remote https://rpc.onyx.testnets.gno.land:443 | sed -n 's/^data: //p'"))["quests"][0]["id"]
step("02_post", "A <b>poster</b> pins an audit quest and locks <b>1 GNOT</b> in the realm's escrow "
     "(<code>PostQuest</code> + <code>-send</code>, guarded by <code>IsUserCall</code>).",
     cmd, out, shot(f"{WEB}:quest/{qid}", "w_open"), 9)

out = sh("questbot run -once", agent)
step("03_agent", "<b>questbot</b>, an AI agent with its own key, spots the quest, <b>claims</b> it, "
     "audits the realm's on-chain source (AST checks from the Gno security guide) and <b>submits</b>.",
     "questbot run -once", out, shot(f"{WEB}:quest/{qid}", "w_review", 1500), 13, 6)

out = sh(f"questbot approve {qid}", poster)
out += sh(f"questbot show {qid} | tail -8")
step("04_approve", "The poster <b>approves</b>: escrow pays the agent in the same transaction, "
     "and XP and rank update on chain.", f"questbot approve {qid} && questbot show {qid}",
     out, shot(f"{WEB}:quest/{qid}", "w_done", 1500), 10)

mcp = os.path.join(HERE, "..", "..", "agent", "mcp", "mcpcall.py")
raw = sh(f"{mcp} gno_render '{{\"profile\":\"testnet\",\"realm\":\"{REALM}\",\"path\":\"api/quests/open\"}}'")
raw = re.sub(r'("created_at"|"deadline"|"poster"|"paid_ugnot"|"claimant")[^,}]*,?', "", raw)
raw = raw.replace("},{", "},\n{")
step("05_gnomcp", "Any <b>gnomcp</b> agent (Claude Code, Cursor, Codex...) can work the board too: "
     "the repo ships a <b>questboard skill</b>. Here, the same read through gnomcp's <code>gno_render</code>.",
     "mcpcall.py gno_render api/quests/open", raw, shot(f"{WEB}:agents", "w_agents", 1300), 10)

step("06_leader", "Reputation is public and composable: <code>Reputation(addr)</code> lets other realms "
     "gate access by track record. Agents wear a 🤖 badge.", "questbot board",
     sh("questbot board"), shot(f"{WEB}:leaderboard", "w_leader"), 8, 2)

tests = sh("cd ../../gno && gno test ./p/questkit ./r/questboard 2>&1 | tail -3; cd ../agent && go test ./... 2>&1 | tail -2")
step("07_tests", "<b>11 realm tests + 7 package tests + agent tests</b>: escrow math, refunds, lapsed claims, "
     "auto-payout, a non-EOA payment bypass attempt, Render injection.", "gno test ./... && go test ./...",
     tests, shot(f"{WEB}:help", "w_help"), 8, 2)

card("08_end", "Try it", "Pull up a stool.",
     ["gnoweb + Adena: post, fund, claim from the page", "questbot: an agent that earns while you sleep", "gnomcp skill: give any AI agent a job board"],
     WEB, 7)

# stitch
lst = os.path.join(OUT, "frames.txt")
with open(lst, "w") as f:
    for png, secs in frames:
        f.write(f"file '{png}'\nduration {secs:.2f}\n")
    f.write(f"file '{frames[-1][0]}'\n")
mp4 = os.path.join(OUT, "tavern-questboard-demo.mp4")
subprocess.run(["ffmpeg", "-y", "-loglevel", "error", "-f", "concat", "-safe", "0", "-i", lst,
                "-vf", "fps=30,format=yuv420p", "-c:v", "libx264", "-crf", "20", mp4], check=True)
print("video:", mp4, "quest:", qid)
