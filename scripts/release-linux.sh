#!/usr/bin/env bash
set -euo pipefail

repo_dir=$(cd "$(dirname "$0")/.." && pwd)
arch=${1:-amd64}
version=${2:-}
if [[ "$version" != *-test && ! "$version" =~ -test-[0-9a-f]{12}$ ]]; then
  exec bash "$repo_dir/scripts/package-linux.sh" "$@"
fi

case "$arch" in
  amd64|x86_64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "测试包架构须为 amd64 或 arm64" >&2; exit 2 ;;
esac
[[ "$version" =~ ^[0-9A-Za-z._-]+-test(-[0-9a-f]{12})?$ ]] || { echo "使用 <版本>-test，可附加预期的十二位 main 提交号" >&2; exit 2; }
output="$repo_dir/dist"
mkdir -p "$output"
build_root=$(mktemp -d "$output/.main-test.XXXXXXXX")
trap 'rm -rf "$build_root"' EXIT
origin=$(git -C "$repo_dir" remote get-url origin)
git clone --quiet --single-branch --branch main --reference-if-able "$repo_dir" -- "$origin" "$build_root/source"
cd "$build_root/source"
revision=$(git rev-parse HEAD)
if [[ "$version" == *-test ]]; then
  version="${version}-${revision:0:12}"
elif [[ "$version" != *"-test-${revision:0:12}" ]]; then
  echo "指定的测试包与远端 main 不一致，当前提交为 $revision" >&2
  exit 1
fi

archive="devopsplatform-${version}-linux-${arch}.tar.gz"
verify_archive() {
  local recorded
  local -a checksum
  if command -v sha256sum >/dev/null 2>&1; then checksum=(sha256sum); else checksum=(shasum -a 256); fi
  (cd "$output" && "${checksum[@]}" -c "$archive.sha256")
  recorded=$(tar -xOzf "$output/$archive" "${archive%.tar.gz}/support/MAIN-COMMITS" | sed -n '1p')
  [[ "$recorded" == "$revision" ]] || { echo "已有测试包的主干提交不同" >&2; exit 1; }
}
if [[ -f "$output/$archive" && -f "$output/$archive.sha256" ]]; then
  verify_archive
  echo "复用主干提交 $revision 的发布包 $output/$archive"
  exit 0
fi
echo "从远端 main 构建 $version ($revision)"
(cd web && npm ci --prefer-offline --no-audit --no-fund && node --test)
if [[ "${SKIP_WEB_BUILD:-0}" != 1 ]]; then
  bash scripts/build-web.sh
fi
go_bin=${GO_BIN:-go}
test_args=(-race -timeout 20m)
if [[ "$("$go_bin" env GOOS)" == darwin ]]; then
  test_args+=(-ldflags=-linkmode=external)
fi
"$go_bin" test "${test_args[@]}" ./...
SKIP_WEB_BUILD=1 bash scripts/package-linux.sh "$arch" "$version"
python3 - "$output" "$archive" <<'PY'
import fcntl
import os
from pathlib import Path
import sys

output, archive = Path(sys.argv[1]), sys.argv[2]
with (output / ".main-test.lock").open("a") as lock:
    fcntl.flock(lock, fcntl.LOCK_EX)
    if not ((output / archive).is_file() and (output / (archive + ".sha256")).is_file()):
        for name in (archive, "devopsplatformctl", archive + ".sha256"):
            os.replace(Path("dist") / name, output / name)
PY
verify_archive
echo "$output/$archive"
