"""Check the reviewed API/MCP to CLI mapping without credentials or network I/O."""
import argparse
import ast
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

HERE = Path(__file__).resolve().parent
INDEX = HERE / "contracts.json"
ROOT = HERE.parents[1]


def fingerprint(value):
    raw = json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":"))
    return hashlib.sha256(raw.encode()).hexdigest()


def expand(value, schema, stack=()):
    if isinstance(value, list):
        return [expand(v, schema, stack) for v in value]
    if not isinstance(value, dict):
        return value
    key = value.get("$ref")
    if key and key not in stack:
        if not key.startswith("#/"):
            raise ValueError(key)
        ref = schema
        for part in key[2:].split("/"):
            ref = ref[part.replace("~1", "/").replace("~0", "~")]
        return expand(ref, schema, (*stack, key))
    return {k: expand(v, schema, stack) for k, v in value.items()}


def api_contract(root):
    schema = json.loads((root / "api/openapi/workspace-open-api.json").read_text())
    active = {}
    for path, item in schema["paths"].items():
        for verb, op in item.items():
            if verb not in {"get", "post", "delete", "patch", "put"} or op.get("x-runtime-registered") is False:
                continue
            key = verb.upper() + " " + path.split("/v1/")[1]
            fields = [item.get("parameters"), op.get("parameters"), op.get("requestBody")]
            active[key] = [fingerprint(expand(v, schema)) for v in (fields, op["responses"])]
    return active


def mcp_contract(root):
    tools = json.loads((root / "server-info.json").read_text())["tools"]
    tree = ast.parse((root / "main.py").read_text())
    funcs = {f.name: f for f in tree.body if isinstance(f, (ast.FunctionDef, ast.AsyncFunctionDef))}
    result = {}
    for tool in tools:
        name = tool["name"]
        fn = funcs[name]
        params = {p.arg for p in fn.args.args + fn.args.kwonlyargs}
        if params != set(tool["input_schema"]["properties"]):
            raise ValueError(f"{name}: server-info does not match signature")
        # MCP has no declared output schema. Detect drift in return paths,
        # dictionary keys and selected GraphQL fields, including local helpers.
        seen, queue, projection = set(), [name], {}
        while queue:
            current = queue.pop()
            if current in seen:
                continue
            seen.add(current)
            body = funcs[current]
            nodes = list(ast.walk(body))
            queue.extend(n.func.id for n in nodes if isinstance(n, ast.Call)
                         and isinstance(n.func, ast.Name) and n.func.id in funcs)
            projection[current] = [ast.unparse(n) for n in nodes if isinstance(n, (ast.Return, ast.Dict))
                                   or (isinstance(n, ast.Constant) and isinstance(n.value, str)
                                       and "{" in n.value and "}" in n.value)]
        result[name] = [fingerprint(tool["input_schema"]), fingerprint(projection)]
    return result


def verify(expected, observed, label):
    errors = []
    for key in sorted(expected.keys() | observed.keys()):
        if key not in expected or key not in observed:
            errors.append(f"{key}: {label} operation added or removed")
        elif expected[key] != observed[key]:
            errors.append(f"{key}: {label} changed")
    if errors:
        sys.exit("\n".join(errors))


def cli_contract(binary, commands):
    caps = subprocess.check_output([binary, "capabilities", "--json"])
    available = {c["name"] for c in json.loads(caps)["data"]["commands"]
                 if c["status"] == "available" and "user" in c["modes"]}
    result = {}
    for cmd in sorted(commands):
        if cmd not in available:
            sys.exit(f"{cmd}: unavailable in user mode")
        usage = subprocess.check_output([binary, *cmd.split(), "--help"], stderr=subprocess.STDOUT)
        result[cmd] = sorted(set(re.findall(r"--[a-z][a-z0-9-]*", usage.decode())))
    return result


def wire_keys():
    # Shared DTOs are also used by commands whose help text stays unchanged.
    result = {}
    for folder in ("cmd/riido", "internal/userauth", "internal/userapi", "internal/standalonecli"):
        for path in sorted((ROOT / folder).glob("*.go")):
            if path.name.endswith("_test.go"):
                continue
            keys = re.findall(r'json:"([^"]+)"', path.read_text())
            if keys:
                result[str(path.relative_to(ROOT))] = fingerprint(sorted(keys))
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", type=Path, required=True)
    parser.add_argument("--server", type=Path)
    parser.add_argument("--mcp", type=Path)
    args = parser.parse_args()
    index = json.loads(INDEX.read_text())
    routes = index["commands"]
    if set(routes) != set(index["api"]) | set(index["mcp"]) or not all(routes.values()):
        sys.exit("unmapped operation")
    commands = {cmd for group in routes.values() for cmd in group}
    verify(index["options"], cli_contract(args.cli.resolve(), commands), "CLI options")
    verify(index["dto"], wire_keys(), "CLI JSON tags")
    for label, folder, collect in (("api", args.server, api_contract), ("mcp", args.mcp, mcp_contract)):
        if folder:
            actual = collect(folder)
            for i, kind in enumerate(("input", "response")):
                verify({k: v[i] for k, v in index[label].items()}, {k: v[i] for k, v in actual.items()}, label + " " + kind)
        print(label, len(index[label]), "source checked" if folder else "snapshot only")
    print("CLI", len(commands), "commands checked")


if __name__ == "__main__":
    main()
