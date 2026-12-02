#!/usr/bin/env python3
"""Verify title and key search in an existing staging user session."""
import argparse
import json
import subprocess
import sys
import time


def check(cli, workspace, query, field, work_id):
    start = time.monotonic()
    run = subprocess.run(
        [cli, "work", "search", "--profile", "staging", "--workspace", workspace,
         "--query", query, "--json", "--no-input"],
        capture_output=True, timeout=90,
    )
    result = json.loads(run.stdout)
    if run.returncode:
        status = (result.get("error") or {}).get("code", "CLI_ERROR")
    else:
        page = result["data"]["search"]
        found = any(item["id"] == work_id and field in item["matchedFields"]
                    for item in page["items"])
        status = "PASS" if found and page["workspaceId"] == workspace else "EXPECTED_MATCH_MISSING"
    return {"field": field, "status": status, "elapsed_ms": round((time.monotonic() - start) * 1000)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", default="riido-staging")
    for option in ("workspace", "work-id", "key", "title"):
        parser.add_argument("--" + option, required=True)
    args = parser.parse_args()
    checks = []
    for field in ("key", "title"):
        try:
            result = check(args.cli, args.workspace, getattr(args, field), field, args.work_id)
        except (OSError, subprocess.TimeoutExpired, KeyError, TypeError, ValueError):
            result = {"field": field, "status": "CLI_RESPONSE_UNAVAILABLE"}
        checks.append(result)
    print(json.dumps(checks))
    return 0 if all(item["status"] == "PASS" for item in checks) else 1


if __name__ == "__main__":
    sys.exit(main())
