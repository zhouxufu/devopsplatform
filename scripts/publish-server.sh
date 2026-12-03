#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "用法: $0 用户@服务器 发布包.tar.gz" >&2
  exit 2
fi

server=$1
archive=$2
script_dir=$(cd "$(dirname "$0")" && pwd)
repo_dir=$(cd "$script_dir/.." && pwd)
ctl="$repo_dir/deploy/devopsplatformctl"

[ -f "$archive" ] || { echo "发布包不存在: $archive" >&2; exit 1; }
[ -f "${archive}.sha256" ] || { echo "校验文件不存在: ${archive}.sha256" >&2; exit 1; }

name=$(basename "$archive")
[[ "$name" =~ ^devopsplatform-[A-Za-z0-9._-]+-linux-(amd64|arm64)\.tar\.gz$ ]] || { echo "发布包文件名无效" >&2; exit 1; }
stage=$(ssh "$server" 'mktemp -d /tmp/devopsplatform-publish.XXXXXXXX')
[[ "$stage" =~ ^/tmp/devopsplatform-publish\.[A-Za-z0-9]{8}$ ]] || exit 1
scp "$archive" "${archive}.sha256" "$ctl" "$server:$stage/"
ssh -t "$server" "set -e
  if /usr/local/bin/devopsplatformctl version source 2>/dev/null | grep -Eq '^[0-9a-f]{40}$'; then
    sudo /usr/local/bin/devopsplatformctl apply '$stage/$name'
  else
    chmod +x '$stage/devopsplatformctl'
    sudo '$stage/devopsplatformctl' apply '$stage/$name'
  fi
  rm -rf '$stage'"

