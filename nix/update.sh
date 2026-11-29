#!/usr/bin/env bash
# 把 nix/thrm.nix 升级到最新的正式版 tag，并重新计算三个固定输出哈希。
#
#   nix/update.sh            升级到最新正式版（vX.Y.Z，忽略 nightly 和其他 tag）
#   nix/update.sh 3.10.0     升级到指定版本
#   nix/update.sh --check    只检查，有新版本时退出码为 10
#
# 只改 nix/thrm.nix，失败时恢复原文件；不会提交、推送或发布任何东西。
set -euo pipefail

ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
NIX_FILE="$ROOT/nix/thrm.nix"
REPO_URL=https://github.com/TIANLI0/THRM.git
FAKE_HASH="sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

log() { printf '%s\n' "$*" >&2; }
die() { log "error: $*"; exit 1; }

check_only=false
target=""
case "${1:-}" in
  "") ;;
  --check) check_only=true ;;
  -h | --help) sed -n '2,8p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
  v[0-9]* | [0-9]*) target=${1#v} ;;
  *) die "unknown argument: $1" ;;
esac

get_attr() { sed -nE "s/^  $1 = \"([^\"]*)\";$/\1/p" "$NIX_FILE"; }
set_attr() { sed -i -E "s|^  $1 = \"[^\"]*\";$|  $1 = \"$2\";|" "$NIX_FILE"; }

current=$(get_attr version)
[[ -n "$current" ]] || die "cannot read version from $NIX_FILE"

if [[ -z "$target" ]]; then
  target=$(git ls-remote --tags --refs "$REPO_URL" \
    | sed -nE 's|.*refs/tags/v([0-9]+\.[0-9]+\.[0-9]+)$|\1|p' \
    | sort -V | tail -n1)
  [[ -n "$target" ]] || die "cannot determine the latest stable tag"
fi
[[ "$target" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "invalid version: $target"

log "packaged: $current, target: $target"
if [[ "$target" == "$current" ]]; then
  log "already up to date"
  exit 0
fi
if $check_only; then
  log "update available: $current -> $target"
  exit 10
fi

backup=$(mktemp)
cp -- "$NIX_FILE" "$backup"
trap 'status=$?; if ((status != 0)); then cp -- "$backup" "$NIX_FILE"; log "restored $NIX_FILE"; fi; rm -f -- "$backup"' EXIT

set_attr version "$target"
for attr in srcHash vendorHash frontendDepsHash; do
  set_attr "$attr" "$FAKE_HASH"
done

# 每轮构建会在第一个哈希不匹配的固定输出派生处失败，按派生名回填对应的哈希。
for attempt in 1 2 3 4; do
  log "build attempt $attempt"
  if out=$(nix build "$ROOT#thrm" --no-link 2>&1); then
    break
  fi
  drv=$(sed -nE "s/.*hash mismatch in fixed-output derivation '([^']+)'.*/\1/p" <<<"$out" | head -n1)
  got=$(sed -nE 's/.*got:[[:space:]]*(sha256-[A-Za-z0-9+/=]+).*/\1/p' <<<"$out" | head -n1)
  if [[ -z "$drv" || -z "$got" ]]; then
    tail -n 40 <<<"$out" >&2
    die "nix build failed for a non-hash reason"
  fi
  case "$drv" in
    *-source.drv) attr=srcHash ;;
    *-go-modules.drv) attr=vendorHash ;;
    *-thrm-frontend-deps-*.drv) attr=frontendDepsHash ;;
    *) die "unexpected fixed-output derivation: $drv" ;;
  esac
  log "  $attr = $got"
  set_attr "$attr" "$got"
  if ((attempt == 4)); then
    die "hashes did not converge"
  fi
done

log "running nix flake check"
nix flake check "$ROOT"
log "updated to $target"
