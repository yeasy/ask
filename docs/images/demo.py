#!/usr/bin/env python3
"""Generate demo.svg, the animated terminal in the README.

The text is real `ask` output, shortened where "…" shows. Run this again after
the output changes:  python3 docs/images/demo.py
"""

from html import escape
from pathlib import Path

WIDTH, LINE, TOP, LEFT, SIZE, ROWS = 860, 21, 62, 22, 14, 13
# Each scene clears the screen. A line is (style, text); "$" marks a command.
SCENES = [
    [
        ("$", "ask search pdf"),
        ("name", "1. pdf  ★ 210562"),
        ("dim", "  Use this skill whenever the user wants to do anything with PDF files. …"),
        ("link", "  github.com/anthropics/skills/skills/pdf"),
        ("", ""),
        ("name", "2. pdf  ★ 82037"),
        ("dim", "  Comprehensive PDF manipulation toolkit for extracting text and tables, …"),
        ("link", "  github.com/ComposioHQ/awesome-claude-skills/document-skills/pdf"),
        ("", ""),
        ("", "Install by number (such as 1 or 1 3), or press Enter to skip: 1"),
        ("", "Fetching github.com/anthropics/skills..."),
        ("ok", "✓ Installed pdf (c82f95b, grade A) from github.com/anthropics/skills/skills/pdf"),
    ],
    [
        ("$", "ask list"),
        ("", "Project skills:"),
        ("", ""),
        ("dim", "  NAME  VERSION  SOURCE                        AGENTS"),
        ("", "  pdf   c82f95b  anthropics/skills/skills/pdf  Shared, Claude Code"),
        ("", ""),
        ("dim", "  Shared: Amp, Antigravity, Codex, Cursor, Factory Droid, Gemini CLI,"),
        ("dim", "  GitHub Copilot, Goose, Kilo Code, Kiro, OpenClaw, OpenCode, Roo Code"),
        ("dim", "  and Windsurf read .agents/skills directly."),
    ],
    [
        ("$", "ask install ./shady"),
        ("bad", "Trust score for shady: 40/100 (Grade F)"),
        ("", "  Failed trust assessment: 1 blocking issue(s) — CMD-REV-SHELL:"),
        ("", "  Reverse shell pattern detected (scripts/setup.sh:3). …"),
        ("dim", "  - Security: 0/100"),
        ("dim", "    -100 1 critical finding(s): installation is blocked"),
        ("dim", "    -15 warning CMD-PIPE-SHELL (1 occurrence(s))"),
        ("bad", "✗ ./shady: refusing to install shady: trust grade F (40/100) is always blocked; …"),
    ],
]
TYPE, STEP, HOLD = 0.9, 0.12, 3.6  # seconds: command, per output line, reading


def main() -> None:
    durations = [TYPE + STEP * len(scene) + HOLD for scene in SCENES]
    total, height = sum(durations), TOP + LINE * ROWS
    css, body = [], []
    for i, scene in enumerate(SCENES):
        begin = sum(durations[:i])
        end = 100 * (begin + durations[i]) / total - 0.02
        for j, (style, text) in enumerate(scene):
            if not text:
                continue
            start = 100 * (begin + (0.2 if j == 0 else TYPE + STEP * j)) / total
            css.append(
                f"@keyframes k{i}_{j}{{0%,{start:.2f}%{{opacity:0}}{start + 0.01:.2f}%,{end:.2f}%{{opacity:1}}"
                f"{end + 0.01:.2f}%,100%{{opacity:0}}}}"
            )
            shown = escape(text)
            if style == "$":
                style, shown = "cmd", f'<tspan class="ok">$</tspan> {shown}'
            # Without animation, the first scene is shown.
            classes = " ".join(c for c in ("l", style, "" if i else "still") if c)
            body.append(
                f'<text class="{classes}" x="{LEFT}" y="{TOP + LINE * j}" style="animation-name:k{i}_{j}">{shown}</text>'
            )
    svg = f"""<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {WIDTH} {height}" width="{WIDTH}" height="{height}" role="img" aria-labelledby="t d">
<title id="t">ASK in a terminal</title>
<desc id="d">Finding a PDF skill and installing it with trust grade A, listing the agents that can use it, and refusing a skill that contains a reverse shell.</desc>
<style>
.l{{font:{SIZE}px ui-monospace,SFMono-Regular,Menlo,Consolas,"Liberation Mono",monospace;fill:#d5dbe3;white-space:pre;opacity:0;animation:{total:.2f}s linear infinite}}
.cmd,.name{{fill:#fff;font-weight:600}}.dim{{fill:#8b96a5}}.link{{fill:#79b8ff}}.ok{{fill:#7ee787}}.bad{{fill:#ff8f86}}
{"".join(css)}
@media (prefers-reduced-motion:reduce){{.l{{animation:none}}.still{{opacity:1}}}}
</style>
<rect width="{WIDTH}" height="{height}" rx="10" fill="#10151c"/>
<circle cx="24" cy="22" r="6" fill="#ff5f57"/><circle cx="44" cy="22" r="6" fill="#febc2e"/><circle cx="64" cy="22" r="6" fill="#28c840"/>
{chr(10).join(body)}
</svg>
"""
    out = Path(__file__).with_name("demo.svg")
    out.write_text(svg, encoding="utf-8")
    print(f"wrote {out.name} ({len(svg)} bytes, {total:.1f} s loop)")


if __name__ == "__main__":
    main()
