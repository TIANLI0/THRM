import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from scripts.release_notes import select_notes


CHANGELOG = """# THRM

## [Unreleased]

- 下一个版本

## [3.10.0-rc.1]

- Release candidate

## [3.10.0] - 2026-12-07 · THRM

### 改进 / Improvements

- 支持俄语
  Russian is now available.

## [3.1.0]

- Older version"""


class ReleaseNotesTests(unittest.TestCase):
    def test_exact_version_preserves_markdown_and_omits_adjacent_sections(self):
        text = "\ufeff" + CHANGELOG.replace("\n", "\r\n")
        for tag in ("v3.10.0", "V3.10.0", "3.10.0"):
            self.assertEqual(
                select_notes(text, tag, "stable"),
                ("3.10.0", "### 改进 / Improvements\n\n- 支持俄语\n  Russian is now available."),
            )
        self.assertEqual(select_notes(text, "v3.10.0-rc.1", "stable")[1], "- Release candidate")
        self.assertEqual(select_notes(text, "v3.1.0", "stable")[1], "- Older version")

    def test_stable_never_falls_back(self):
        for tag in ("v3.10", "v3.10.0-rc.2", "v3.11.0"):
            with self.assertRaisesRegex(ValueError, "missing section"):
                select_notes(CHANGELOG, tag, "stable")

    def test_new_empty_unreleased_section_does_not_block_a_tagged_release(self):
        text = "## [Unreleased]\n\n## [3.11.0] - 2026-12-19\n\n- 新版"
        self.assertEqual(select_notes(text, "v3.11.0", "stable"), ("3.11.0", "- 新版"))
        with self.assertRaisesRegex(ValueError, "empty section"):
            select_notes(text, "nightly-20261220", "preview")

    def test_nightly_and_test_fall_back_to_unreleased_with_distinct_notices(self):
        for kind, tag, notice in (
            ("preview", "nightly-20261216", "预览版"),
            ("test", "v0.0.0-test.1", "验证发布流程"),
        ):
            key, body = select_notes(CHANGELOG, tag, kind)
            self.assertEqual(key, "Unreleased")
            self.assertIn(notice, body)
            self.assertTrue(body.endswith("\n\n- 下一个版本"))

    def test_explicit_preview_or_test_section_takes_priority(self):
        for kind, tag in (("preview", "nightly-20261216"), ("test", "v0.0.0-test.1")):
            text = CHANGELOG + f"\n## [{tag}]\n- 指定内容"
            _, body = select_notes(text, tag, kind)
            self.assertTrue(body.endswith("\n\n- 指定内容"))
            self.assertNotIn("下一个版本", body)

    def test_missing_or_empty_preview_does_not_publish_unrelated_notes(self):
        with self.assertRaisesRegex(ValueError, "missing section"):
            select_notes("## [3.1.0]\n- Old", "nightly-1", "preview")
        for body in ("", "  ", "<!-- 待补充 -->", "### 改进\n\n<!-- TODO -->"):
            with self.assertRaisesRegex(ValueError, "empty section"):
                select_notes(CHANGELOG + f"\n## [nightly-1]\n{body}", "nightly-1", "preview")

    def test_ambiguous_or_malformed_headings_fail(self):
        with self.assertRaisesRegex(ValueError, "duplicate section"):
            select_notes(CHANGELOG + "\n## [V3.10.0]\n- Duplicate", "v3.10.0", "stable")
        with self.assertRaisesRegex(ValueError, "expected"):
            select_notes("## [3.1.0]\n- Notes\n## 3.0.0\n- Old", "v3.1.0", "stable")

    def test_comments_and_fenced_examples_are_not_sections(self):
        example = "~~~md\n## [3.1.0]\n~~~"
        text = f"<!--\n## [3.1.0]\n-->\n## [3.1.0]\n{example}"
        self.assertEqual(select_notes(text, "v3.1.0", "stable")[1], example)
        with self.assertRaisesRegex(ValueError, "unclosed code fence"):
            select_notes(text + "\n```", "v3.1.0", "stable")

    def test_cli_writes_only_utf8_markdown_to_stdout(self):
        script = Path(__file__).with_name("release_notes.py").resolve()
        with tempfile.TemporaryDirectory() as directory:
            Path(directory, "CHANGELOG.md").write_text(CHANGELOG, encoding="utf-8")
            result = subprocess.run(
                [sys.executable, script, "test", "--", "v0.0.0-test.1"],
                cwd=directory,
                env={**os.environ, "PYTHONIOENCODING": "gbk"},
                capture_output=True,
                check=True,
            )
        expected = select_notes(CHANGELOG, "v0.0.0-test.1", "test")[1]
        self.assertEqual(result.stdout.decode("utf-8"), expected + "\n")
        self.assertIn(b"[Unreleased]", result.stderr)
