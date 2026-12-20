#!/usr/bin/env python3
"""Compare the quickstart with both official macOS arm64 feeds. Never run examples."""
import argparse
import difflib
import functools
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[2]
GUIDE = ROOT / "docs/readme/cli-quickstart-ko.riido.json"
ASSET = "riido-daemon_darwin_arm64.tar.gz"
FEEDS = ("safe", "staging-safe")
DEVELOPMENT = "개발 빌드 · staging에서 검증 중인 기능"
TITLE = "명령과 옵션"
# Check complete tokens from each binary's static catalogue, never text from
# other commands that may appear together on a fallback help page.
FEATURES = {
    "작업 검색 · `work search`": ["work search --query"],
    "AI 도구 확인 · `setup --check`": ["setup --check"],
    "작업 관계 · `work relations add`, `remove`": [
        "work relations add --type", "work relations remove --type"],
    "참여자·라벨 변경 · `work update`": [
        "work update --add-member --remove-member --add-label --remove-label"],
    "상위 작업 설정 · `--parent`": ["work create --parent", "work update --parent"],
    "날짜 지정·해제 · `--start-date`, `--end-date`": [
        "work create --start-date --end-date --timezone",
        "work update --start-date --end-date --timezone --clear-start-date --clear-end-date"],
    "기간 필터 · `work list`, `work mine`": [
        f"work {cmd} --start-from --start-through --due-from --due-through --sort --timezone --project-id"
        for cmd in ("list", "mine")],
    "템플릿 조회·적용 · `work create --template-id`": [
        "work templates", "work template get", "work create --template-id"],
}


def download(channel, name, target):
    url = f"https://cdn.riido.io/releases/{channel}/ai-agent/{name}"
    subprocess.run(["curl", "-q", "-fsSL", "--proto", "=https", "--proto-redir", "=https",
                    "--max-time", "90", "--retry", "2", "--max-filesize", "134217728",
                    "-o", str(target), url], check=True)


def unpack(archive, sums, target):
    digests = [line.split()[0] for line in sums.splitlines()
               if re.fullmatch(r"[0-9a-f]{64}\s+\*?" + re.escape(ASSET), line)]
    if digests != [hashlib.sha256(archive.read_bytes()).hexdigest()]:
        raise ValueError("missing, ambiguous or mismatched SHA256SUMS")
    with tarfile.open(archive, "r:gz") as package:
        def read(name, limit):
            files = [m for m in package if m.name in (name, "./" + name)]
            if len(files) != 1 or not files[0].isfile() or not 0 < files[0].size <= limit:
                raise ValueError(f"invalid package member: {name}")
            return package.extractfile(files[0]).read()
        version = read("VERSION", 128).decode().strip()
        if not re.fullmatch(r"v\d+\.\d+\.\d+(?:-[a-zA-Z0-9.-]+)?", version):
            raise ValueError("unexpected VERSION")
        target.write_bytes(read("riido", 128 << 20))
        target.chmod(0o700)
    return version


class Catalogue:
    def __init__(self, version, run):
        self.version = version
        self.run = run
        data = json.loads(run("capabilities", "--json"))["data"]
        if data["cli_version"] != "riido-daemon " + version:
            raise ValueError("binary disagrees with VERSION")
        self.names = {tuple(c["name"].split()) for c in data["commands"]
                      if c["status"] == "available" and "user" in c["modes"]}
        if ("work", "search") not in self.names or "--query" not in self.options(("work", "search")):
            raise ValueError("incomplete command or completion catalogue")

    @functools.lru_cache(maxsize=None)
    def options(self, path):
        # The words protocol does not evaluate shell variables or commands.
        words = "\0".join(("words", *path, "--", ""))
        return set(self.run("completion", "__complete", stdin=words).splitlines())

    def supports(self, example):
        args = shlex.split(example)
        if "--" in args:
            args = args[:args.index("--")]
        path = max((p for p in self.names if tuple(args[:len(p)]) == p),
                   key=len, default=())
        if not path:
            return False
        if path in {("work", "relations"), ("work", "options")} and len(args) > len(path):
            verb = args[len(path)]
            if verb in {"add", "remove"} or path[-1] == "options":
                path += (verb,)
        options = self.options(path)
        flags = {a.partition("=")[0] for a in args[len(path):] if a.startswith("--")}
        return bool(options) and flags <= options


def inspect_feed(channel, directory):
    home = directory / channel
    home.mkdir()
    exe = home / "riido"
    download(channel, "SHA256SUMS", home / "SHA256SUMS")
    download(channel, ASSET, home / ASSET)
    version = unpack(home / ASSET, (home / "SHA256SUMS").read_text(), exe)
    if channel == "staging-safe":
        (home / "INSTALL_CHANNEL").write_text("staging\n")
    subprocess.run(["/usr/bin/codesign", "--verify", "--strict", str(exe)], check=True)

    def run(*args, stdin=""):
        proc = subprocess.run(
            ["/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)(deny network*)(deny file-write*)",
             str(exe), *args], cwd=home, input=stdin, text=True, capture_output=True,
            timeout=15, env={"PATH": "/usr/bin:/bin", "HOME": str(home), "TMPDIR": str(home)})
        if proc.returncode:
            raise ValueError(f"{channel} {args[0]} probe failed")
        return proc.stdout
    if run("--version").strip() != "riido-daemon " + version:
        raise ValueError(f"{channel} version mismatch")
    return Catalogue(version, run)


def check_examples(blocks, channels):
    checked = 0
    for block in blocks:
        if block.get("text") == DEVELOPMENT and block["kind"] == "heading":
            break
        for line in block.get("code", "").splitlines():
            command, _, args = line.strip().partition(" ")
            if command in ("riido", "riido-staging") and args != "--version":
                channel = channels[1] if command == "riido-staging" else channels[0]
                if not channel.supports(args):
                    raise ValueError(f"unsupported public example: {command} {args}")
                checked += 1
    else:
        raise ValueError("missing development example boundary")
    if not checked:
        raise ValueError("no public examples found")
    print(f"Checked {checked} public CLI examples")
    return checked


def table(channels):
    prod, stage = channels
    rows = []
    for feature, commands in FEATURES.items():
        rows.append([feature, *["지원" if all(c.supports(cmd) for cmd in commands)
                                else "미지원" for c in channels]])
    return {"kind": "table", "columns": [TITLE, f"운영 {prod.version}", f"staging {stage.version}"],
            "rows": rows}


def check(guide, write=False, evidence=None):
    original = guide.read_text()
    blocks = json.loads(original)["blocks"]
    current, = [b for b in blocks if b["kind"] == "table" and b["columns"][0] == TITLE]
    with tempfile.TemporaryDirectory() as temp:
        channels = [inspect_feed(feed, Path(temp)) for feed in FEEDS]
        expected = table(channels)
        print(" / ".join(expected["columns"]))
        checked = check_examples(blocks, channels)
    if evidence is not None:
        evidence.update(status="match" if current == expected else "drift",
                        versions={feed: c.version for feed, c in zip(FEEDS, channels)},
                        examples_checked=checked, features=expected["rows"])
    if current == expected:
        return 0

    def formatted(obj):
        return json.dumps(obj, ensure_ascii=False, indent=2).replace("\n", "\n    ")
    old, new = formatted(current), formatted(expected)
    print("\n".join(difflib.unified_diff(old.splitlines(), new.splitlines(),
                                        "guide", "official feeds", lineterm="")))
    if not write:
        print("Update with python3 scripts/riido-cli-qa/release_guide.py --write "
              "then go run ./tools/readmedocs -write-doc", file=sys.stderr)
        return 1
    if original.count(old) != 1 or guide.read_text() != original:
        raise ValueError("guide changed or table is not uniquely formatted")
    with tempfile.TemporaryDirectory(dir=guide.parent) as temp:
        output = Path(temp) / guide.name
        output.write_text(original.replace(old, new))
        output.chmod(guide.stat().st_mode)
        os.replace(output, guide)
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--write", action="store_true", help="update the verified table in the source JSON")
    mode.add_argument("--evidence-out", type=Path, help="record the read-only comparison as JSON")
    args = parser.parse_args()
    if args.evidence_out and args.evidence_out.resolve() == GUIDE.resolve():
        parser.error("evidence must not overwrite the guide")
    evidence = {"schema": "riido-cli-release-guide.v1", "status": "incomplete"}
    try:
        return check(GUIDE, args.write, evidence)
    except (OSError, ValueError, KeyError, tarfile.TarError, subprocess.SubprocessError) as exc:
        print(f"Release guide verification failed. Kept the last known versions. {exc}", file=sys.stderr)
        return 1
    finally:
        if args.evidence_out:
            args.evidence_out.parent.mkdir(parents=True, exist_ok=True)
            args.evidence_out.write_text(json.dumps(evidence, ensure_ascii=False, indent=2) + "\n",
                                         encoding="utf-8")


if __name__ == "__main__":
    sys.exit(main())
