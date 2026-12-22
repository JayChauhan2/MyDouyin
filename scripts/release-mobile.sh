#!/usr/bin/env bash
# Mobile (Android + iOS unsigned .ipa) release wrapper.
# Builds Android TV/phone APKs (standard + API 22) and iOS unsigned .ipa,
# generates mobile-latest.json and track SHA256SUMS, uploads immutable assets
# before mutable manifests to R2 (merging SHA256SUMS cleanly without wiping
# Desktop hashes), prunes old mobile R2 objects, and publishes GitHub releases
# mobile-v<ver> and rolling mobile-latest with --latest=false.
#
# Usage:
#   scripts/release-mobile.sh [options]
#
# Options:
#   --version <ver>       Override mobile version (default: mobile-version.txt, fallback 0.4.0)
#   --only android|ios    Build only Android or only iOS
#   --skip-core           Forward --skip-core to Android and iOS build scripts
#   --dry-run             Build/generate artifacts and print planned uploads without mutating remotes
#   --no-upload           Build and generate manifests only (skip R2/GitHub upload and issue close)
#   --r2-only             Upload to Cloudflare R2 only
#   --github-only         Upload to GitHub Releases only
#   --no-prune            Skip R2 mobile pruning after upload
#   --close-issues        Close fixed-in-main mobile issues via scripts/ops/close-fixed.sh
#   --out <dir>           Output directory for staged mobile release artifacts (kept on exit)
#   --jobs <N>            Max concurrent R2 uploads per phase (default: R2_JOBS or 8)
#   -h, --help            Show this help
set -euo pipefail

repo=${MYDOUYIN_REPO:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}
script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
bucket=${R2_BUCKET:-almago-releases}
prefix=${R2_PREFIX:-mydouyin}
public_url=${R2_PUBLIC_URL:-https://mydouyin.pages.dev/mydouyin}
gh_repo=${GH_REPO:-margbug01/MyDouyin}
r2_jobs=${R2_JOBS:-8}

version_override=""
only=""
skip_core=0
dry_run=0
no_upload=0
r2_only=0
github_only=0
no_prune=0
close_issues=0
out_dir=""

die() { printf 'release-mobile: %s\n' "$*" >&2; exit 1; }

usage() {
  sed -n '2,25p' "$0"
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    --version)
      [[ $# -ge 2 ]] || die "missing value for --version"
      version_override=$2; shift ;;
    --version=*)
      version_override=${1#*=} ;;
    --only)
      [[ $# -ge 2 ]] || die "missing value for --only"
      only=$2; shift ;;
    --only=*)
      only=${1#*=} ;;
    --skip-core) skip_core=1 ;;
    --dry-run) dry_run=1 ;;
    --no-upload) no_upload=1 ;;
    --r2-only) r2_only=1 ;;
    --github-only) github_only=1 ;;
    --no-prune) no_prune=1 ;;
    --close-issues) close_issues=1 ;;
    --out)
      [[ $# -ge 2 ]] || die "missing value for --out"
      out_dir=$2; shift ;;
    --out=*)
      out_dir=${1#*=} ;;
    --jobs)
      [[ $# -ge 2 ]] || die "missing value for --jobs"
      r2_jobs=$2; shift ;;
    --jobs=*)
      r2_jobs=${1#*=} ;;
    *)
      die "unknown option: $1" ;;
  esac
  shift
done

if [[ -n $only && $only != "android" && $only != "ios" ]]; then
  die "--only must be android or ios (got: $only)"
fi
if [[ $r2_only -eq 1 && $github_only -eq 1 ]]; then
  die "--r2-only and --github-only cannot be used together"
fi
[[ $r2_jobs =~ ^[1-9][0-9]*$ ]] || die "--jobs must be a positive integer: $r2_jobs"

if [[ -n $version_override ]]; then
  version=${version_override#mobile-v}
  version=${version#v}
elif [[ -f "$repo/mobile-version.txt" ]]; then
  version=$(tr -d '[:space:]' < "$repo/mobile-version.txt")
  version=${version#v}
else
  version="0.4.0"
fi
[[ -n $version ]] || die "could not determine mobile version"

tag="mobile-v${version}"
rolling_tag="mobile-latest"

work=$(mktemp -d "${TMPDIR:-/tmp}/mydouyin-mobile-release.XXXXXX")
trap 'rm -rf "$work"' EXIT

if [[ -n $out_dir ]]; then
  if [[ $out_dir != /* ]]; then
    out_dir="$PWD/$out_dir"
  fi
  mkdir -p "$out_dir"
  stage_dir=$out_dir
elif [[ $no_upload -eq 1 ]]; then
  stage_dir="$repo/build.noindex/mobile-release-${version}"
  mkdir -p "$stage_dir"
else
  stage_dir="$work/stage"
  mkdir -p "$stage_dir"
fi

android_script=${BUILD_ANDROID_TV_SCRIPT:-}
if [[ -z $android_script ]]; then
  if [[ -x "$repo/scripts/build-android-tv.sh" ]]; then
    android_script="$repo/scripts/build-android-tv.sh"
  else
    android_script="$script_dir/build-android-tv.sh"
  fi
fi

ios_script=${BUILD_IOS_IPA_SCRIPT:-}
if [[ -z $ios_script ]]; then
  if [[ -x "$repo/scripts/build-ios-ipa.sh" ]]; then
    ios_script="$repo/scripts/build-ios-ipa.sh"
  else
    ios_script="$script_dir/build-ios-ipa.sh"
  fi
fi

merge_script="$script_dir/merge-sha256sums.py"
prune_script="$script_dir/prune-r2.go"

printf '==> Mobile release %s (version %s)\n' "$tag" "$version"

if [[ $only != "ios" ]]; then
  echo "==> Building Android standard APKs"
  android_args=()
  [[ $skip_core -eq 1 ]] && android_args+=(--skip-core)
  android_args+=(--version "$version" --release-dir "$stage_dir" release)
  "$android_script" "${android_args[@]}"

  echo "==> Building Android API 22 legacy APKs"
  android_api22_args=(--api22)
  [[ $skip_core -eq 1 ]] && android_api22_args+=(--skip-core)
  android_api22_args+=(--version "$version" --release-dir "$stage_dir" release)
  "$android_script" "${android_api22_args[@]}"
fi

if [[ $only != "android" ]]; then
  echo "==> Building iOS unsigned .ipa"
  ios_args=(--version "$version" --release-dir "$stage_dir")
  [[ $skip_core -eq 1 ]] && ios_args+=(--skip-core)
  "$ios_script" "${ios_args[@]}"
fi

asset_files=()
while IFS= read -r -d '' f; do
  base=$(basename "$f")
  dup=0
  for seen in ${asset_files[@]+"${asset_files[@]}"}; do
    if [[ $(basename "$seen") == "$base" ]]; then
      cmp -s "$seen" "$f" || die "$base differs between $seen and $f"
      dup=1
      break
    fi
  done
  [[ $dup -eq 1 ]] || asset_files+=("$f")
done < <(find "$stage_dir" -maxdepth 2 -type f \( -name '*.apk' -o -name '*.ipa' \) -print0 | sort -z)

[[ ${#asset_files[@]} -gt 0 ]] || die "no mobile artifacts (.apk/.ipa) found in $stage_dir"

manifest_path="$stage_dir/mobile-latest.json"
sums_path="$stage_dir/SHA256SUMS"

# When publishing only one mobile OS (--only android or --only ios), carry forward
# the other OS's live entries from existing mobile-latest.json so partial hotfixes
# never wipe Android APKs or iOS .ipa from R2/SHA256SUMS.
existing_manifest=""
if [[ -n $only ]]; then
  existing_manifest="$work/existing-mobile-latest.json"
  if [[ -n ${EXISTING_MOBILE_MANIFEST_FILE+x} ]]; then
    if [[ -n $EXISTING_MOBILE_MANIFEST_FILE && -f $EXISTING_MOBILE_MANIFEST_FILE ]]; then
      cp "$EXISTING_MOBILE_MANIFEST_FILE" "$existing_manifest"
    else
      existing_manifest=""
    fi
  elif [[ $dry_run -eq 0 && $no_upload -eq 0 ]]; then
    if ! curl -fsSL --connect-timeout 5 --max-time 15 "${public_url%/}/mobile-latest.json" -o "$existing_manifest" 2>/dev/null; then
      existing_manifest=""
    fi
  else
    existing_manifest=""
  fi
fi

python3 - "$version" "$repo/CHANGELOG.md" "$manifest_path" "$sums_path" "$only" "$existing_manifest" "${asset_files[@]}" <<'PY'
import hashlib
import json
import os
import pathlib
import re
import sys

ver = sys.argv[1]
changelog_path = pathlib.Path(sys.argv[2])
manifest_path = pathlib.Path(sys.argv[3])
sums_path = pathlib.Path(sys.argv[4])
only_os = sys.argv[5]
existing_manifest_path = sys.argv[6]
files = sys.argv[7:]

changelog = changelog_path.read_text(encoding="utf-8") if changelog_path.is_file() else ""
notes = ""
for pattern in (
    rf'^##[ \t]+\[?mobile-v?{re.escape(ver)}\]?(?=[ \t\r\n]|$)[^\n]*\n(.*?)(?=^##[ \t]+|\Z)',
    rf'^##[ \t]+\[?v?{re.escape(ver)}\]?(?=[ \t\r\n]|$)[^\n]*\n(.*?)(?=^##[ \t]+|\Z)',
):
    m = re.search(pattern, changelog, re.M | re.S)
    if m:
        notes = m.group(1).strip()
        break

assets = {}
if only_os and existing_manifest_path and os.path.isfile(existing_manifest_path):
    try:
        prev = json.loads(pathlib.Path(existing_manifest_path).read_text(encoding="utf-8"))
        for name, entry in (prev.get("assets") or {}).items():
            if not isinstance(entry, dict):
                continue
            sha = str(entry.get("sha256") or "").strip().lower()
            if len(sha) != 64:
                continue
            if only_os == "ios" and name.startswith("mydouyin-tv-") and name.endswith(".apk"):
                assets[name] = {"sha256": sha}
            elif only_os == "android" and name.startswith("mydouyin-ios-") and name.endswith(".ipa"):
                assets[name] = {"sha256": sha}
    except Exception:
        pass

for fpath in sorted(files, key=lambda p: os.path.basename(p)):
    base = os.path.basename(fpath)
    h = hashlib.sha256()
    with open(fpath, "rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    digest = h.hexdigest()
    assets[base] = {"sha256": digest}

assets = dict(sorted(assets.items()))
sum_lines = [f"{entry['sha256']}  {name}\n" for name, entry in assets.items()]

manifest = {
    "version": ver,
    "notes": notes,
    "assets": assets,
}
manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
sums_path.write_text("".join(sum_lines), encoding="utf-8")
PY

printf '==> Generated %s (%d assets) and %s\n' "$manifest_path" "${#asset_files[@]}" "$sums_path"

if [[ $no_upload -eq 1 ]]; then
  printf 'Mobile release artifacts staged in %s\n' "$stage_dir"
  exit 0
fi

content_type_for() {
  case "$(basename "$1")" in
    *.json) echo "application/json; charset=utf-8" ;;
    SHA256SUMS) echo "text/plain; charset=utf-8" ;;
    *.apk) echo "application/vnd.android.package-archive" ;;
    *.ipa) echo "application/octet-stream" ;;
    *) echo "application/octet-stream" ;;
  esac
}

upload_r2_file() {
  local file=$1
  local cache_control=$2
  local base key ct
  base=$(basename "$file")
  key="${prefix}/${base}"
  ct=$(content_type_for "$file")
  if [[ $dry_run -eq 1 ]]; then
    printf '[dry-run] R2 put %s/%s (%s, %s)\n' "$bucket" "$key" "$ct" "$cache_control"
    return 0
  fi
  printf 'R2 uploading %s -> %s/%s\n' "$base" "$bucket" "$key"
  wrangler r2 object put "${bucket}/${key}" \
    --remote \
    --file "$file" \
    --content-type "$ct" \
    --cache-control "$cache_control" >/dev/null
}

upload_r2_batch() {
  local cache_control=$1
  shift
  [[ $# -gt 0 ]] || return 0
  if [[ $dry_run -eq 1 || $r2_jobs -le 1 ]]; then
    local f
    for f in "$@"; do
      upload_r2_file "$f" "$cache_control"
    done
    return 0
  fi
  local pids=()
  local f pid rc=0
  for f in "$@"; do
    upload_r2_file "$f" "$cache_control" &
    pids+=("$!")
    if [[ ${#pids[@]} -ge $r2_jobs ]]; then
      for pid in "${pids[@]}"; do
        wait "$pid" || rc=1
      done
      pids=()
      [[ $rc -eq 0 ]] || return "$rc"
    fi
  done
  for pid in ${pids[@]+"${pids[@]}"}; do
    wait "$pid" || rc=1
  done
  return "$rc"
}

publish_r2() {
  if [[ $dry_run -eq 0 ]]; then
    command -v wrangler >/dev/null 2>&1 || die "wrangler not found (install via brew install cloudflare-wrangler)"
    if [[ $r2_jobs -gt 1 && -z ${CLOUDFLARE_API_TOKEN:-} ]]; then
      wrangler whoami >/dev/null
    fi
  fi

  # Phase 1: immutable versioned .apk/.ipa assets.
  upload_r2_batch "public, max-age=31536000, immutable" "${asset_files[@]}"

  # Merge track SHA256SUMS into existing R2 SHA256SUMS so Desktop entries stay intact.
  local r2_sums="$sums_path"
  if [[ $dry_run -eq 0 ]]; then
    mkdir -p "$work/r2-sums"
    local existing_sums="$work/r2-sums/existing.SHA256SUMS"
    local merged_sums="$work/r2-sums/SHA256SUMS"
    if [[ -n ${EXISTING_SHA256SUMS_FILE+x} ]]; then
      if [[ -n $EXISTING_SHA256SUMS_FILE && -f $EXISTING_SHA256SUMS_FILE ]]; then
        cp "$EXISTING_SHA256SUMS_FILE" "$existing_sums"
      else
        : >"$existing_sums"
      fi
    else
      if ! curl -fsSL --connect-timeout 5 --max-time 15 "${public_url%/}/SHA256SUMS" -o "$existing_sums" 2>/dev/null; then
        : >"$existing_sums"
      fi
    fi
    python3 "$merge_script" --track mobile --existing "$existing_sums" --new "$sums_path" --out "$merged_sums"
    r2_sums="$merged_sums"
  fi

  # Phase 2: mutable manifest + merged SHA256SUMS (after all immutable assets succeed).
  upload_r2_batch "no-cache" "$manifest_path" "$r2_sums"

  if [[ $no_prune -eq 0 && ${R2_PRUNE:-1} != 0 && -f $prune_script ]]; then
    local has_s3
    has_s3=$(python3 -c 'import json,os,sys; d=json.load(open(sys.argv[1])) if os.path.isfile(sys.argv[1]) else {}; ep=os.environ.get("R2_S3_ENDPOINT") or d.get("updates",{}).get("s3",{}).get("endpoint",""); print("1" if ep else "0")' "$repo/mygo.json")
    if [[ $has_s3 == 1 ]]; then
      if [[ $dry_run -eq 1 ]]; then
        printf '[dry-run] R2 prune mobile artifacts older than %s in %s/%s\n' "$version" "$bucket" "$prefix"
      else
        GOWORK=off go run "$prune_script" -config "$repo/mygo.json" -scope mobile -bucket "$bucket" -prefix "$prefix" -version "$version"
      fi
    fi
  fi

  if [[ $dry_run -eq 0 ]]; then
    printf 'Cloudflare R2 mobile manifest updated: %s/mobile-latest.json\n' "${public_url%/}"
  fi
}

publish_github_tag() {
  local target_tag=$1
  local title=$2
  local notes_file=$3
  shift 3
  if [[ $dry_run -eq 1 ]]; then
    printf '[dry-run] GitHub Release %s (%s, --latest=false): %d files\n' "$target_tag" "$gh_repo" "$#"
    return 0
  fi
  if gh release view "$target_tag" -R "$gh_repo" >/dev/null 2>&1; then
    printf 'Updating existing GitHub Release %s...\n' "$target_tag"
    gh release upload "$target_tag" -R "$gh_repo" --clobber "$@"
    gh release edit "$target_tag" -R "$gh_repo" --latest=false --title "$title" --notes-file "$notes_file"
  else
    printf 'Creating GitHub Release %s (--latest=false)...\n' "$target_tag"
    gh release create "$target_tag" -R "$gh_repo" --latest=false --title "$title" --notes-file "$notes_file" "$@"
  fi
}

publish_github() {
  if [[ $dry_run -eq 0 ]]; then
    command -v gh >/dev/null 2>&1 || die "gh CLI not found"
  fi
  local notes_file="$work/mobile-release-notes.md"
  local rolling_notes_file="$work/mobile-latest-notes.md"
  python3 - "$manifest_path" "$version" "$public_url" "$gh_repo" "$notes_file" "$rolling_notes_file" <<'PY'
import json, pathlib, sys

m = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
ver = sys.argv[2]
url = sys.argv[3].rstrip("/")
gh_repo = sys.argv[4]
notes_file = pathlib.Path(sys.argv[5])
rolling_file = pathlib.Path(sys.argv[6])
desktop_url = f"https://github.com/{gh_repo}/releases/latest"

header = (
    "> [!TIP]\n"
    f"> **选包速查**：Android 手机 / 平板 / TV 不确定位数请直接下载 `mydouyin-tv-{ver}-universal.apk`（Android 6.0+）；"
    f"确认架构可选更小的 `arm64-v8a`（64 位）或 `armeabi-v7a`（32 位）；Android 5.1 老电视选 `api22`；iOS 侧载选 `mydouyin-ios-{ver}-unsigned.ipa`。\n"
    f"> 找 **macOS / Windows / Linux 桌面端**？**[点此前往桌面端最新版]({desktop_url})** · [官网全平台加速下载](https://mydouyin.pages.dev/#install)\n\n"
)
body = (m.get("notes") or "").strip() or f"MyDouyin Mobile v{ver}"
footer = (
    "\n\n---\n"
    "iOS 未签名 `.ipa` 适用于 TrollStore / SideStore / AltStore / Sideloadly 侧载安装。\n"
    f"国内非 CF 备用直连（无代理可用）：`https://wget.la/https://github.com/{gh_repo}/releases/download/mobile-latest/mydouyin-tv-{ver}-universal.apk`（官网 [多线路下载](https://mydouyin.pages.dev/#install) 支持一键切换）\n"
)
notes_file.write_text(header + body + footer, encoding="utf-8")
rolling_file.write_text(
    header + f"Rolling mirror of latest MyDouyin Mobile release (`mobile-v{ver}`).\n\n" + body + footer,
    encoding="utf-8",
)
PY

  local gh_assets=("$manifest_path" "$sums_path" "${asset_files[@]}")
  publish_github_tag "$tag" "MyDouyin Mobile v${version}" "$notes_file" "${gh_assets[@]}"
  publish_github_tag "$rolling_tag" "MyDouyin Mobile Latest (v${version})" "$rolling_notes_file" "${gh_assets[@]}"
}

if [[ $github_only -eq 0 ]]; then
  publish_r2
fi
if [[ $r2_only -eq 0 ]]; then
  publish_github
fi

if [[ $close_issues -eq 1 ]]; then
  close_script="$repo/scripts/ops/close-fixed.sh"
  if [[ ! -x $close_script ]]; then
    close_script="$script_dir/ops/close-fixed.sh"
  fi
  if [[ -x $close_script ]]; then
    if [[ $dry_run -eq 1 ]]; then
      "$close_script" mobile "$version" --dry-run
    else
      "$close_script" mobile "$version"
    fi
  else
    printf 'release-mobile: skipping --close-issues (%s not found)\n' "$close_script" >&2
  fi
fi

printf '==> Done publishing %s\n' "$tag"
