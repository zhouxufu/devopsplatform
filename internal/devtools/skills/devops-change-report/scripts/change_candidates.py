"""Local-only Git path inventory for the current development task."""
import argparse
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path


def git(*args):
    return subprocess.check_output(["git", "--no-optional-locks", "-c", "core.fsmonitor=false", *args])


def paths(*args):
    return [os.fsdecode(p) for p in git(*args).split(b"\0") if p]


def dirty_files():
    result = {}
    for row in paths("status", "--porcelain=v1", "-z", "--no-renames", "-uall"):
        name = row[3:]
        try:
            stat = os.lstat(name)
            result[name] = [row[:2], stat.st_size, stat.st_mtime_ns, stat.st_ctime_ns]
        except FileNotFoundError:
            result[name] = [row[:2]]
    return result


def category(path):
    lower = path.lower()
    if lower.endswith(".sql") or "/migration/" in "/" + lower:
        return "sql"
    if lower.endswith((".yaml", ".yml", ".properties", ".toml", ".json", ".conf")):
        return "configuration"
    if "xxljob" in lower or "xxl-job" in lower or "scheduler" in lower:
        return "scheduler"
    if "redis" in lower:
        return "redis"
    return "other"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--start", action="store_true")
    mode.add_argument("--since", type=Path)
    args = parser.parse_args()
    source = args.since.absolute() if args.since else None
    root = os.fsdecode(git("rev-parse", "--show-toplevel").rstrip(b"\n"))
    os.chdir(root)
    head = git("rev-parse", "--verify", "HEAD").decode().strip()
    current = dirty_files()
    if args.start:
        with tempfile.NamedTemporaryFile("w", prefix="devops-changes-", delete=False) as file:
            json.dump({"root": root, "head": head, "dirty": current}, file)
        print(file.name)
        return
    base = json.loads(source.read_text())
    if base["root"] != root or not re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", base["head"]):
        parser.error("请使用本工作区的起始记录")
    previous = base["dirty"]
    committed = set(paths("diff", "--no-ext-diff", "--no-textconv", "--name-only", "-z",
                          "--no-renames", base["head"], head, "--"))
    changed = {p for p in current.keys() | previous.keys() if current.get(p) != previous.get(p)}
    for path in sorted(committed | changed):
        print(json.dumps({"path": path, "hint": category(path),
                          "preexisting": path in previous, "committed": path in committed,
                          "dirty": path in current}))


if __name__ == "__main__":
    main()
