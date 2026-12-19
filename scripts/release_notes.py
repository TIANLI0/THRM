"""Select a single THRM release body from CHANGELOG.md."""

import argparse
import re
import sys
from pathlib import Path


NOTICES = {
    "preview": (
        "> 这是预览版，功能和行为仍可能调整。\n"
        "> This is a preview build. Features and behavior may change."
    ),
    "test": (
        "> ⚠️ 此版本仅用于验证发布流程，请勿用于生产环境。\n"
        "> ⚠️ This build is for testing the release pipeline only."
    ),
}


def version_key(tag: str) -> str:
    # Only strip the version prefix. Keep suffixes and custom preview tags intact.
    return re.sub(r"^[vV](?=[0-9])", "", tag)


def select_notes(changelog: str, tag: str, kind: str) -> tuple[str, str]:
    sections: dict[str, list[str]] = {}
    current = None
    fence = None
    changelog = re.sub(r"<!--.*?-->", "", changelog, flags=re.DOTALL)
    for number, line in enumerate(changelog.lstrip("\ufeff").splitlines(), 1):
        # Markdown examples may themselves contain version headings.
        if marker := re.match(r"^ {0,3}(`{3,}|~{3,})(.*)$", line):
            if not fence:
                fence = marker[1]
            elif marker[1].startswith(fence) and not marker[2].strip():
                fence = None
        elif not fence and re.match(r"^ {0,3}##[ \t]+", line):
            heading = re.fullmatch(r" {0,3}##[ \t]+\[([^\]\s]+)\](?:[ \t]+.*)?", line)
            if not heading:
                raise ValueError(f"line {number}: expected '## [version]' or '###' for a subsection")
            key = version_key(heading[1])
            if key in sections:
                raise ValueError(f"line {number}: duplicate section [{key}]")
            current = sections[key] = []
            continue
        if current is not None:
            current.append(line)
    if fence:
        raise ValueError("unclosed code fence")

    key = version_key(tag)
    if key not in sections and kind in NOTICES:
        key = "Unreleased"
    if key not in sections:
        raise ValueError(f"missing section [{key}] for {tag}")
    lines = sections[key]
    if not any(line.strip() and not re.match(r"^#{1,6}\s", line) for line in lines):
        raise ValueError(f"empty section [{key}] for {tag}")
    body = "\n".join(lines).strip("\n")
    if kind in NOTICES:
        body = f"{NOTICES[kind]}\n\n{body}"
    return key, body


def main() -> None:
    # Windows pipes can otherwise encode redirected Markdown using the local code page.
    sys.stdout.reconfigure(encoding="utf-8", newline="\n")
    sys.stderr.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("kind", choices=("stable", "preview", "test"))
    parser.add_argument("tag")
    args = parser.parse_args()
    try:
        changelog = Path("CHANGELOG.md").read_text(encoding="utf-8")
        key, body = select_notes(changelog, args.tag, args.kind)
    except (OSError, ValueError) as exc:
        sys.exit(f"CHANGELOG.md: {exc}")
    print(f"Using CHANGELOG.md [{key}] for {args.tag}", file=sys.stderr)
    print(body)


if __name__ == "__main__":
    main()
