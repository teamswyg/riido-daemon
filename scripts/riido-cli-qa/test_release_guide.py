import contextlib
import hashlib
import io
import json
from pathlib import Path
import sys
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import release_guide as guide


def catalogue(version="v0.1.55", extra=None):
    options = {"work search": ["--query", "--json"], **(extra or {})}

    def run(*args, stdin=""):
        if args == ("capabilities", "--json"):
            return json.dumps({"data": {"cli_version": "riido-daemon " + version,
                              "commands": [{"name": name, "status": "available", "modes": ["user"]}
                                           for name in options]}})
        assert args == ("completion", "__complete")
        assert stdin.startswith("words\0") and stdin.endswith("--\0")
        return "\n".join(options.get(" ".join(stdin.split("\0")[1:-2]), []))

    return guide.Catalogue(version, run)


class ReleaseGuideTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.file = self.root / "guide.json"
        self.prod = catalogue(extra={"setup": ["--check"]})
        self.stage = catalogue("v0.1.43")
        self.channels = [self.prod, self.stage]
        self.blocks = [
            guide.table(self.channels),
            {"kind": "code", "code": "riido setup --check claude\nriido-staging work search --query text"},
            {"kind": "heading", "text": guide.DEVELOPMENT},
            {"kind": "code", "code": "riido unreleased feature"},
        ]
        self.original = json.dumps({"blocks": self.blocks}, ensure_ascii=False, indent=2)
        self.file.write_text(self.original)
        self.enterContext(contextlib.redirect_stdout(io.StringIO()))
        self.enterContext(contextlib.redirect_stderr(io.StringIO()))

    def check(self, feeds, write=False):
        with patch.object(guide, "inspect_feed", side_effect=feeds):
            return guide.check(self.file, write)

    def test_two_feeds_keep_distinct_capabilities(self):
        self.assertEqual(self.check(self.channels), 0)
        self.assertEqual(self.blocks[0]["rows"][1][1:], ["지원", "미지원"])
        self.assertEqual(self.file.read_text(), self.original)

    def test_workflow_evidence_records_verified_results_and_preserves_failure(self):
        out = self.root / "out" / "cli-release-guide.json"
        cases = [
            (self.channels, 0, "match"),
            ([self.prod, catalogue("v0.1.44")], 1, "drift"),
            ([self.prod, OSError("failed to fetch")], 1, "incomplete"),
        ]
        for feeds, code, status in cases:
            with self.subTest(status=status), patch.object(guide, "GUIDE", self.file), \
                    patch.object(guide, "inspect_feed", side_effect=feeds), \
                    patch.object(sys, "argv", ["guide", "--evidence-out", str(out)]):
                self.assertEqual(guide.main(), code)
                record = json.loads(out.read_text())
                self.assertEqual(record["status"], status)
                self.assertEqual(self.file.read_text(), self.original)
                if status == "incomplete":
                    self.assertEqual(set(record), {"schema", "status"})
                else:
                    self.assertEqual(record["versions"], {"safe": self.prod.version,
                                                          "staging-safe": feeds[1].version})
                    self.assertEqual(record["examples_checked"], 2)
                    self.assertEqual(record["features"], guide.table(feeds)["rows"])

    def test_evidence_mode_cannot_modify_the_guide(self):
        for args in (["--write", "--evidence-out", "out.json"], ["--evidence-out", str(self.file)]):
            with patch.object(guide, "GUIDE", self.file), patch.object(sys, "argv", ["guide", *args]):
                with self.assertRaises(SystemExit) as error:
                    guide.main()
                self.assertEqual(error.exception.code, 2)
                self.assertEqual(self.file.read_text(), self.original)

    def test_new_version_and_new_options_trigger_review(self):
        for different in [catalogue("v0.1.44"), catalogue("v0.1.43", {"setup": ["--check"]})]:
            self.assertEqual(self.check([self.prod, different]), 1)
            self.assertEqual(self.file.read_text(), self.original)

    def test_explicit_refresh_updates_only_verified_table(self):
        updated = [self.prod, catalogue("v0.1.60", {"setup": ["--check"]})]
        self.assertEqual(self.check(updated, write=True), 0)
        self.assertEqual(self.check(updated), 0)
        self.assertEqual(json.loads(self.file.read_text())["blocks"][1:], self.blocks[1:])

    def test_second_feed_failure_does_not_overwrite_last_known_versions(self):
        with self.assertRaises(OSError):
            self.check([catalogue("v0.1.56"), OSError("CDN unavailable")], write=True)
        self.assertEqual(self.file.read_text(), self.original)

    def test_staging_only_command_cannot_enter_public_production_examples(self):
        with self.assertRaisesRegex(ValueError, "unsupported public example"):
            self.check([self.stage, self.prod], write=True)
        self.assertEqual(self.file.read_text(), self.original)

    def test_unknown_flag_and_separator_are_distinct(self):
        self.assertFalse(self.prod.supports("work search --query-extra test"))
        self.assertTrue(self.prod.supports("work search --query=test -- --not-an-option"))

    def test_reading_relations_does_not_imply_add_or_remove(self):
        read = catalogue(extra={"work relations": ["--type"]})
        self.assertFalse(read.supports("work relations add --type"))
        self.assertFalse(read.supports("work relations remove --type"))

    def test_missing_capability_data_is_not_a_valid_empty_release(self):
        with self.assertRaises(ValueError):
            catalogue(extra={"work search": []})

    def test_only_exact_package_with_unambiguous_checksum_is_accepted(self):
        archive = self.root / "test.tgz"
        target = self.root / "riido"
        with tarfile.open(archive, "w:gz") as tar:
            for name, body in (("./riido", b"CLI"), ("./VERSION", b"v1.2.3\n")):
                member = tarfile.TarInfo(name)
                member.size = len(body)
                tar.addfile(member, io.BytesIO(body))
        digest = hashlib.sha256(archive.read_bytes()).hexdigest()
        line = digest + "  " + guide.ASSET + "\n"
        for invalid in [line + line, "0" * 64 + "  " + guide.ASSET, line.replace("arm64", "amd64")]:
            with self.assertRaises(ValueError):
                guide.unpack(archive, invalid, target)
            self.assertFalse(target.exists())
        self.assertEqual(guide.unpack(archive, line, target), "v1.2.3")
        self.assertEqual(target.read_bytes(), b"CLI")
