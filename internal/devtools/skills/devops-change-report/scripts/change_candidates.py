"""Local-only Git path inventory for the current development task."""
import argparse
import hashlib
import stat
import json
import os
import re
import subprocess
import sys
import tempfile
import uuid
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


# Match only changed source lines; never emit the source, keys or literal values.
SIGNALS = {
    "nacos": (r"@(?:Value|ConfigurationProperties)\b|(?:getProperty|getRequiredProperty)\(", "配置引用发生变化"),
    "elasticsearch": (r'''@IndexName\s*\(|@Document\s*\(.*(?:indexName|index_name)|FieldType\.Nested|\b(?:putMapping|PutMappingRequest|CreateIndexRequest)\b|["']mappings["']\s*:''', "核对 ES 索引与 Mapping 字段"),
    "xxl_job": (r"@XxlJob\b|IJobHandler\b", "定时任务处理器发生变化"),
    "redis": (r"(?i)redis(?:Template|Client|Operations)?\s*\.|redisson\s*\.", "Redis 调用发生变化"),
    "api": (r"@(?:Get|Post|Put|Delete|Patch|Request)Mapping\b|@(?:RestController|ApiOperation)\b", "接口声明发生变化"),
    "mysql": (r"(?i)\b(?:alter|create|drop)\s+(?:table|(?:unique\s+)?index|view)\b", "源代码中有数据库结构变动线索"),
}


def example_or_test(path):
    file = Path(path)
    directories = {"test", "tests", "__tests__", "testdata", "fixtures", "examples", "example"}
    return (any(p.lower() in directories for p in file.parts[:-1])
            or file.name.endswith(("Test.java", "Tests.java", "Test.kt"))
            or bool(re.search(r"(^test_|[._](test|spec)\.)", file.name.lower())))


def inventory(path, root, head, service, preexisting):
    if example_or_test(path):
        return []
    hint = category(path)
    labels = {"sql": ("mysql", "数据库脚本变动"), "configuration": ("nacos", "配置文件变动"),
              "scheduler": ("xxl_job", "定时任务文件变动"), "redis": ("redis", "Redis 文件变动")}
    found = {}
    if hint in labels:
        kind, label = labels[hint]
        found[kind] = label
    if path.lower().endswith(".json") and re.search(r"(?:mapping|elasticsearch)", path, re.I):
        found["elasticsearch"] = "ES Mapping 文件变动"
    if path.lower().endswith((".java", ".kt", ".go", ".ts", ".js", ".py", ".vue", ".xml")):
        found["code"] = "应用代码变动"
        file = Path(path)
        content = b""
        if not file.is_symlink() and (not file.exists() or file.is_file() and file.stat().st_size <= 1024 * 1024):
            if not file.exists() or git("ls-files", "-z", "--", path):
                patch = git("diff", "--no-ext-diff", "--no-textconv", "--no-renames",
                            "--unified=0", head, "--", path)
                content = b"\n".join(line[1:] for line in patch.splitlines()
                                     if line.startswith((b"+", b"-")) and not line.startswith((b"+++", b"---")))
            elif stat.S_ISREG(file.lstat().st_mode) and file.resolve().parent.is_relative_to(Path(root)):
                content = file.read_bytes()
        for kind, (pattern, label) in SIGNALS.items():
            if kind in {"xxl_job", "api", "nacos"} and not path.endswith((".java", ".kt")):
                continue
            if re.search(pattern, content.decode("utf-8", "replace")):
                found[kind] = label
    findings = []
    for kind, label in found.items():
        scope = service or root
        token = "\0".join([scope, kind, path])
        key = hashlib.sha256(os.fsencode(token)).hexdigest()[:24]
        item = {"key": key, "label": label, "kind": kind, "state": "review",
                "reason": "开发前已有修改，需区分本轮范围" if preexisting else "需对照实际差异确认交付意图"}
        if kind == "elasticsearch":
            item["reason"] += "，核对索引资源别名、字段类型和嵌套路径，使用 elasticsearch 变更"
        if kind == "xxl_job":
            item["reason"] += "，核对 Handler 和执行周期，明确手动任务才用 NONE"
        if service:
            item["service"] = service
        findings.append(item)
    return findings


def delta(base, head, current):
    previous = base["dirty"]
    committed = set(paths("diff", "--no-ext-diff", "--no-textconv", "--name-only", "-z",
                          "--no-renames", base["head"], head, "--"))
    changed = {p for p in current.keys() | previous.keys() if current.get(p) != previous.get(p)}
    return committed, sorted(committed | changed)


def fingerprint(path):
    # Local only. A commit or staging the same bytes must not cause another upload.
    file = Path(path)
    if not file.resolve().is_relative_to(Path.cwd()) or file.is_symlink():
        return "link"
    if not file.is_file():
        return "absent"
    digest = hashlib.sha256()
    with file.open("rb") as stream:
        for block in iter(lambda: stream.read(65536), b""):
            digest.update(block)
    return digest.hexdigest()


def scan(state, head, current, service, prefix):
    observations = state["observations"]
    base = state["base"]
    if prefix in state["scopes"] and state["scopes"][prefix] != service:
        raise ValueError("该目录已按其他应用采集，请核对原会话与应用")
    state["scopes"][prefix] = service
    committed, changed = delta(base, head, current)
    seen = set()
    other = []
    for path in changed:
        if not path.startswith(prefix) or example_or_test(path):
            continue
        preexisting = path in base["dirty"]
        hints = inventory(path, base["root"], base["head"], service, preexisting)
        if not hints:
            other.append(path)
            continue
        version = fingerprint(path)
        for hint in hints:
            key = hint["key"]
            seen.add(key)
            old = observations.get(key, {})
            if old.get("version") == version:
                continue
            hint["scan_id"] = uuid.uuid4().hex
            observations[key] = {"path": path, "version": version, "finding": hint,
                                 "preexisting": preexisting, "committed": path in committed}
    for key, row in observations.items():
        hint = row["finding"]
        if (key not in seen and row["version"] != "removed" and row["path"].startswith(prefix)
                and hint.get("service", "") == service):
            # A revert is a new observation. Don't drop or retire the original draft.
            row["version"] = "removed"
            row.pop("receipt", None)
            hint.update(scan_id=uuid.uuid4().hex, reason="原线索已消失，核对是否撤回及原交付范围")
    return other


def reconcile(state, receipt):
    if "items" in receipt:
        items = receipt["items"]
        if len(items) != 1 or receipt.get("has_more"):
            raise ValueError("需要按原 ref 回读唯一会话")
        receipt = items[0]
    revision = receipt.get("revision")
    if (receipt.get("ref") != state["ref"] or type(revision) is not int
            or revision < max(1, state["revision"])):
        raise ValueError("会话不匹配或回执已过期")
    for finding in receipt.get("findings", []):
        row = state["observations"].get(finding["key"])
        if not row:
            continue
        if any(finding.get(k) != row["finding"].get(k) for k in ("kind", "service", "scan_id")):
            row.pop("receipt", None)
            continue
        status = finding["state"]
        number = finding.get("change_id")
        if status == "registered" and (type(number) is not int or number <= 0):
            raise ValueError("已登记线索缺少变更编号")
        if status in {"needed", "review", "registered", "excluded", "withdrawn"}:
            row["receipt"] = status
    state["revision"] = revision


def summary(state):
    counts = {}
    for row in state["observations"].values():
        status = row.get("receipt", "pending")
        counts[status] = counts.get(status, 0) + 1
    return {"ref": state["ref"], "revision": state["revision"], "counts": counts}


def current_branch():
    # Detached HEAD has no branch. Never substitute a remote default or target.
    return os.fsdecode(git("branch", "--show-current").rstrip(b"\n")) or None


def branch_context(state, head):
    start, current = state["base"].get("branch"), current_branch()
    shared = {"main", "master", "dev", "develop", "development", "dev-common",
              "test", "test-release", "staging", "prod", "production"}
    remote_head = subprocess.run(["git", "symbolic-ref", "-q", "refs/remotes/origin/HEAD"],
                                 capture_output=True, text=True).stdout.strip()
    if remote_head.startswith("refs/remotes/origin/"):
        shared.add(remote_head[len("refs/remotes/origin/"):].lower())

    def eligible(name):
        return (name and name.lower() not in shared and not name.startswith(("origin/", "refs/"))
                and re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_./-]{0,190}", name))

    source = state.get("source_branch")
    if not source:
        source = start if eligible(start) else current
    if eligible(source):
        state["source_branch"] = source
    else:
        source = None
    return {"start": start, "current": current, "head": head,
            "switched": start != current if start and current else None,
            "candidate": source, "needs_review": not source or source != current}


def session_command(args, root, head, current):
    import fcntl
    folder = Path.home() / ".cache" / "devops-change-report" / hashlib.sha256(os.fsencode(root)).hexdigest()
    folder.mkdir(mode=0o700, parents=True, exist_ok=True)
    if args.sessions:
        for path in sorted(folder.glob("*.json")):
            print(json.dumps(summary(json.loads(path.read_text()))))
        return
    target = folder / (hashlib.sha256(args.session.encode()).hexdigest() + ".json")
    with (folder / ".lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if target.exists():
            state = json.loads(target.read_text())
            if state["base"]["root"] != root or state["ref"] != args.session:
                raise ValueError("会话不属于本工作区")
        elif args.start:
            state = {"ref": args.session, "revision": 0, "observations": {}, "scopes": {},
                     "base": {"head": head, "root": root, "dirty": current, "branch": current_branch()}}
        else:
            raise ValueError("未找到本会话基线，先核对历史差异与原会话")
        if args.reconcile:
            reconcile(state, json.load(sys.stdin))
        result = summary(state)
        if args.inventory:
            scope = Path(args.scope)
            if scope.is_absolute() or ".." in scope.parts:
                raise ValueError("请提供仓库内相对目录")
            prefix = str(scope) + "/" if scope.parts else ""
            other = scan(state, head, current, args.service, prefix)
            result = summary(state)
            result["other_paths"] = other
            result["pending"] = [{k: v for k, v in row.items() if k != "version"}
                                 for row in state["observations"].values() if not row.get("receipt")
                                 and row["path"].startswith(prefix) and row["finding"].get("service", "") == args.service]
        if args.start or args.inventory:
            result["branch_context"] = branch_context(state, head)
        if args.finish:
            # Check again under the lock; edits may have arrived during MCP calls.
            for prefix, service in state["scopes"].items():
                scan(state, head, current, service, prefix)
            result = summary(state)
            if state["scopes"] and state["revision"] and not result["counts"].get("pending"):
                target.unlink()
                print(json.dumps(result))
                return
        if not args.start or not target.exists():
            with tempfile.NamedTemporaryFile("w", dir=folder, delete=False) as tmp:
                json.dump(state, tmp)
            os.replace(tmp.name, target)
        if args.finish:
            raise ValueError("未完成扫描或仍有未回读的线索，保留本地记录")
        print(json.dumps(result, ensure_ascii=False))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--start", action="store_true")
    mode.add_argument("--since", type=Path)
    mode.add_argument("--sessions", action="store_true", help="列出本工作区保留的会话和上次核对计数")
    mode.add_argument("--reconcile", action="store_true", help="从标准输入核对平台会话回执")
    mode.add_argument("--finish", action="store_true", help="清理已核对会话的本地基线")
    parser.add_argument("--session", help="本次开发的稳定会话标识")
    parser.add_argument("--scope", default=".", help="单仓多应用时指定应用相对目录")
    parser.add_argument("--inventory", action="store_true", help="生成仅含候选类型和稳定标识的查漏线索")
    parser.add_argument("--service", default="", help="已核实的应用标识")
    args = parser.parse_args()
    if args.session is not None:
        if (not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._:-]{0,127}", args.session)
                or args.since or args.sessions or sum([args.start, args.inventory, args.reconcile, args.finish]) != 1):
            parser.error("请提供有效的会话编号和单个会话操作")
    elif not (args.start or args.since or args.sessions) or args.scope != ".":
        parser.error("请提供 --session 或 --start / --since")
    if args.service and not re.fullmatch(r"[A-Za-z0-9_.-]{1,128}", args.service):
        parser.error("应用标识不合法")
    os.environ["GIT_LITERAL_PATHSPECS"] = "1"
    source = args.since.absolute() if args.since else None
    root = os.fsdecode(git("rev-parse", "--show-toplevel").rstrip(b"\n"))
    os.chdir(root)
    head = git("rev-parse", "--verify", "HEAD").decode().strip()
    current = dirty_files()
    if args.session or args.sessions:
        try:
            session_command(args, root, head, current)
        except (KeyError, AttributeError, TypeError, ValueError) as exc:
            parser.error(str(exc))
        return
    if args.start:
        with tempfile.NamedTemporaryFile("w", prefix="devops-changes-", delete=False) as file:
            json.dump({"root": root, "head": head, "dirty": current}, file)
        print(file.name)
        return
    base = json.loads(source.read_text())
    if base["root"] != root or not re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", base["head"]):
        parser.error("请使用本工作区的起始记录")
    previous = base["dirty"]
    committed, changed = delta(base, head, current)
    for path in changed:
        if args.inventory:
            print(json.dumps({"path": path, "preexisting": path in previous, "committed": path in committed,
                              "dirty": path in current, "example_or_test": example_or_test(path),
                              "findings": inventory(path, root, base["head"], args.service, path in previous)}, ensure_ascii=False))
            continue
        print(json.dumps({"path": path, "hint": category(path),
                          "preexisting": path in previous, "committed": path in committed,
                          "dirty": path in current}))


if __name__ == "__main__":
    main()
