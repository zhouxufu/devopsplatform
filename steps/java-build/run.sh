#!/bin/bash
set -e
cd "$LP_WORKSPACE"
if [[ -n "$LP_PRE" && -n "${LP_FROZEN_COMMIT:-}" ]]; then
  # Keep environment exports in this shell. A build may initialize its tool
  # cache, but must not substitute a branch, stage edits or add source files.
  readonly frozen_commit="$LP_FROZEN_COMMIT" frozen_dir="$PWD"
  verify_checkout() {
    local head dirty
    if [[ "$PWD" != "$frozen_dir" ]] ||
       ! head=$(git rev-parse --verify HEAD) || [[ "$head" != "$frozen_commit" ]] ||
       ! dirty=$(git status --porcelain --untracked-files=normal --ignore-submodules=none) || [[ -n "$dirty" ]]; then
      echo "前置命令前后必须保持冻结提交与干净的源码目录，请检查 Git 和构建缓存目录。已停止编译。" >&2
      exit 65
    fi
  }
  verify_checkout
  eval "$LP_PRE"
  verify_checkout
elif [[ -n "$LP_PRE" ]]; then
  eval "$LP_PRE"
fi
eval "$LP_COMMAND"
