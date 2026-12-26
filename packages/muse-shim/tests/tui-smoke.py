"""Interactive TUI smoke test under a real pseudo-console (ConPTY).

Spawns bare `muse --provider echo` (interactive TUI, echo provider so no
network/model is involved) twice: once through the muse-fast shim and
once through the original muse.cmd chain. Both must reach a live TUI
frame and behave the same on Ctrl+C. TUI byte streams contain timing
redraws, so this compares markers + liveness, not exact bytes.

Run with the project venv:
    .venv\\Scripts\\python.exe tests\\tui-smoke.py [shim|orig|all]
"""
import os
import re
import sys
import threading
import time

from winpty import PtyProcess

MUSE_DIR = os.path.join(os.environ["LOCALAPPDATA"], "Programs", "muse")
SHIM = os.path.join(MUSE_DIR, "muse.exe")
ORIGINAL_CMD = os.path.join(MUSE_DIR, "muse.cmd")
WS = os.path.join(os.environ.get("TEMP", r"C:\Windows\Temp"), "muse-fast-test", "ws")
STRIP = {
    "MUSE_RELEASE_INFO", "MUSE_DEFAULT_SAFE_MODE", "MUSE_CHANNEL",
    "MUSE_SYNC_UPDATE", "MUSE_UPDATE_INTERVAL_SECONDS",
    "MUSE_INTERNAL_UPDATE", "MUSE_LAUNCHER_INSTALL", "MUSE_NO_AUTO_UPDATE",
    "MUSE_FAST_DEBUG", "MUSE_FAST_QUIET", "MUSE_FAST_IN_SHIM",
}
ANSI = re.compile(
    r"\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)"  # OSC (window title etc.)
    r"|\x1b\[[0-9;?]*[A-Za-z]"  # CSI sequences
    r"|\x1b[()][0-9A-B]"  # charset selects
    r"|\x1b[=>]"  # keypad modes
)


def clean(s: str) -> str:
    return ANSI.sub("", s).replace("\r", "\n")


def run(label, argv, observe_s=14):
    env = {k: v for k, v in os.environ.items() if k.upper() not in STRIP}
    start = time.monotonic()
    proc = PtyProcess.spawn(argv, cwd=WS, env=env, dimensions=(30, 100))
    chunks = []
    first_at = []

    def reader():
        try:
            while True:
                data = proc.read()
                if not data:
                    break
                if not first_at:
                    first_at.append(time.monotonic() - start)
                chunks.append(data)
        except Exception:
            pass

    t = threading.Thread(target=reader, daemon=True)
    t.start()
    deadline = start + observe_s
    while time.monotonic() < deadline and proc.isalive():
        time.sleep(0.1)
    alive_before_ctrlc = proc.isalive()
    exited_at = None
    if alive_before_ctrlc:
        try:
            proc.sendintr()
        except Exception:
            pass
        t_end = time.monotonic() + 4
        while time.monotonic() < t_end and proc.isalive():
            time.sleep(0.1)
        if not proc.isalive():
            exited_at = round(time.monotonic() - start, 1)
    if proc.isalive():
        try:
            proc.terminate(force=True)
        except Exception:
            pass
    time.sleep(0.3)
    text = clean("".join(chunks))
    flat = re.sub(r"\s+", " ", text).strip()
    markers = {
        "mentions muse": "muse" in flat.lower(),
        "mentions echo": "echo" in flat.lower(),
        "mentions trust": "trust" in flat.lower(),
        "trust prompt option": "trust and continue" in flat.lower(),
        "has prompt-ish /help or feedback": ("/help" in flat or "feedback" in flat.lower()),
    }
    print(f"== {label}")
    print(f"   first_output_s={first_at[0]:.2f}" if first_at else "   first_output_s=None")
    print(f"   alive_before_ctrlc={alive_before_ctrlc} exited_on_ctrlc_at={exited_at}")
    print(f"   exitstatus={proc.exitstatus}")
    for k, v in markers.items():
        print(f"   {k}: {v}")
    raw = "".join(chunks)
    print(f"   raw_len={len(raw)} raw_tail: {raw[-300:]!r}")
    print(f"   text_tail: {flat[-400:]!r}")
    return {
        "alive": alive_before_ctrlc,
        "first": first_at[0] if first_at else None,
        "markers": markers,
        "ctrlc_exit": exited_at is not None,
    }


def main():
    os.makedirs(WS, exist_ok=True)
    mode = sys.argv[1] if len(sys.argv) > 1 else "all"
    observe = int(os.environ.get("SMOKE_OBSERVE", "14"))
    results = {}
    if mode in ("all", "shim"):
        results["shim"] = run("shim muse.exe --provider echo",
                              [SHIM, "--provider", "echo"], observe)
    if mode in ("all", "orig"):
        results["orig"] = run("original muse.cmd --provider echo",
                              ["cmd.exe", "/c", ORIGINAL_CMD, "--provider", "echo"], observe)
    if mode == "all":
        shim, orig = results["shim"], results["orig"]
        ok = (
            shim["alive"] and orig["alive"]
            and shim["markers"]["trust prompt option"] and orig["markers"]["trust prompt option"]
            and shim["ctrlc_exit"] == orig["ctrlc_exit"]
        )
        print(f"RESULT: {'pass' if ok else 'FAIL'} "
              f"(shim first={shim['first']}, original first={orig['first']}, "
              f"ctrlc_exit shim={shim['ctrlc_exit']} orig={orig['ctrlc_exit']})")
        sys.exit(0 if ok else 1)
    r = next(iter(results.values()))
    ok = r["alive"] and r["markers"]["trust prompt option"]
    print(f"RESULT: {'pass' if ok else 'FAIL'} (single mode {mode})")
    sys.exit(0 if ok else 1)


if __name__ == "__main__":
    main()
