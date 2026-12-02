#!/usr/bin/env python3
"""Check an existing member's CLI read path without recording work content."""
import argparse
import json
import subprocess
import sys


def read(args, command, *options):
    result = subprocess.run(
        [args.cli, *command.split(), *options, "--profile", args.profile, "--json", "--no-input"],
        capture_output=True, timeout=90,
    )
    envelope = json.loads(result.stdout)
    if result.returncode:
        code = (envelope.get("error") or {}).get("code")
        raise ValueError(code if isinstance(code, str) and code.isidentifier() else "CLI_ERROR")
    return envelope["data"]


def verify(args):
    checks = [
        ("account", lambda: read(args, "whoami")["identity"]["id"] == args.account_id),
        ("workspace", lambda: workspace_member(args)),
        ("search", lambda: any(item["id"] == args.work_id and item["teamId"] == args.team
                               for item in read(args, "work search", "--workspace", args.workspace,
                                                "--query", args.query)["search"]["items"])),
        ("detail", lambda: read(args, "work get", args.work_id, "--team-id", args.team)["work"]["id"] == args.work_id),
        ("comments", lambda: isinstance(read(args, "work comments", args.work_id,
                                              "--team-id", args.team)["comments"], list)),
    ]
    for name, check in checks:
        try:
            if not check():
                raise ValueError("EXPECTED_RESULT_MISSING")
        except (OSError, subprocess.TimeoutExpired, ValueError, KeyError, TypeError) as exc:
            code = str(exc) if type(exc) is ValueError and str(exc).isidentifier() else "CLI_RESPONSE_UNAVAILABLE"
            print(f"{name} {code}")
            return 1
        print(f"{name} PASS")
    return 0


def workspace_member(args):
    cursor = None
    seen = set()
    while True:
        options = ("--cursor", cursor) if cursor else ()
        page = read(args, "workspace list", *options)["workspaces"]
        if any(item["id"] == args.workspace for item in page["items"]):
            return True
        cursor = page["nextCursor"]
        if not cursor or cursor in seen:
            return False
        seen.add(cursor)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", default="riido")
    parser.add_argument("--profile", choices=("staging", "production"), required=True)
    for option in ("account-id", "workspace", "team", "query", "work-id"):
        parser.add_argument("--" + option, required=True)
    sys.exit(verify(parser.parse_args()))
