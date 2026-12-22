#!/bin/bash
set -euo pipefail

repo=${MYDOUYIN_REPO:-$(cd "$(dirname "$0")/.." && pwd)}
build_root="$repo/build.noindex"
bucket=${R2_BUCKET:-almago-releases}
prefix=${R2_PREFIX:-mydouyin}
public_url=${R2_PUBLIC_URL:-https://mydouyin.pages.dev/mydouyin}
gh_repo=${GH_REPO:-margbug01/MyDouyin}

release_dir=""
r2_only=0
github_only=0
dry_run=0
site=1
no_prune=0
version_override=""
r2_jobs=${R2_JOBS:-8}
script_dir=$(cd "$(dirname "$0")" && pwd)

die() { printf 'publish-release: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage: scripts/publish-release.sh [options] [release-dir]

Dual-publishes a MyDouyin release built by scripts/build-release.sh:
  1. Uploads artifacts to Cloudflare R2 (almago-releases/mydouyin) via wrangler
     (immutable installers/archives/deltas first, then no-cache manifests/scripts).
  2. Creates or updates the corresponding GitHub Release v<version> so older
     clients and GitHub visitors stay seamlessly bridged.
  3. Deploys the site (docs/) to Cloudflare Pages with this version stamped
     in (scripts/publish-site.sh), unless only R2 or only GitHub is published.

Options:
  --version <ver>   Override release version (default: inferred from manifest/mygo.json)
  --r2-only         Upload to Cloudflare R2 only (skip GitHub Releases)
  --github-only     Upload to GitHub Releases only (skip Cloudflare R2)
  --jobs <N>        Max concurrent R2 uploads per phase (default: R2_JOBS or 8)
  --dry-run         Print planned uploads without mutating R2 or GitHub
  --no-site         Skip deploying the site to Cloudflare Pages
  --no-prune        Skip pruning older release versions in R2 after upload
  -h, --help        Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    --r2-only) r2_only=1 ;;
    --github-only) github_only=1 ;;
    --dry-run) dry_run=1 ;;
    --no-site) site=0 ;;
    --no-prune) no_prune=1 ;;
    --version)
      [[ $# -ge 2 ]] || die "missing value for --version"
      version_override=$2; shift ;;
    --version=*)
      version_override=${1#*=} ;;
    --jobs)
      [[ $# -ge 2 ]] || die "missing value for --jobs"
      r2_jobs=$2; shift ;;
    --jobs=*)
      r2_jobs=${1#*=} ;;
    -*)
      die "unknown option: $1" ;;
    *)
      [[ -z $release_dir ]] || die "unexpected extra argument: $1"
      release_dir=$1 ;;
  esac
  shift
done

if [[ $r2_only -eq 1 && $github_only -eq 1 ]]; then
  die "--r2-only and --github-only cannot be used together"
fi
[[ $r2_jobs =~ ^[1-9][0-9]*$ ]] || die "--jobs must be a positive integer: $r2_jobs"

if [[ -z $release_dir ]]; then
  release_dir=$(ls -dt "$build_root"/release-* 2>/dev/null | head -n 1 || true)
fi
[[ -n $release_dir && -d $release_dir ]] || die "release directory not found (pass a path or run ./scripts/build-release.sh first)"

# Collect publishable files from the release output directory (both root and platform subdirs).
immutable_files=()
mutable_files=()
github_files=() # unversioned build output (MyDouyin.exe): GitHub Release only
all_files=()

collect_file() {
  local f=$1
  local base parent seen
  base=$(basename "$f")
  case "$base" in
    SOURCE_COMMIT|.DS_Store|*.app|*.exe.sig) return 0 ;;
  esac
  # Only windows-amd64 publishes its unversioned bare stage MyDouyin.exe to
  # GitHub Releases. Other Windows arches (e.g. windows-arm64) ship their
  # versioned installer/archive and would collide on the bare basename or
  # serve an ARM64 binary under the legacy x64 MyDouyin.exe name.
  if [[ $base == *.exe && $base != *[0-9].[0-9]* ]]; then
    parent=$(basename "$(dirname "$f")")
    if [[ $parent == windows-* && $parent != windows-amd64 ]]; then
      return 0
    fi
  fi
  # Both darwin-arm64 and darwin-amd64 get the same install.sh, and both
  # windows-amd64 and windows-arm64 get the same install.ps1; R2 and GitHub
  # assets are keyed by name, so publish one and refuse names that differ.
  for seen in ${all_files[@]+"${all_files[@]}"}; do
    [[ $(basename "$seen") == "$base" ]] || continue
    cmp -s "$seen" "$f" || die "$base differs between $seen and $f"
    return 0
  done
  case "$base" in
    update-*.json|companion-latest.json|SHA256SUMS|install.sh|install.ps1|install-companion.sh)
      mutable_files+=("$f")
      all_files+=("$f")
      ;;
    *.dmg|*.exe|*.tar.gz|*.delta|*.zip|*.deb|*.rpm|*.apk)
      # R2 caches these for a year as immutable, which only a name that
      # changes every release can bear. The bare build, as MyDouyin.exe,
      # keeps its name: on R2 it would stay the version first cached, and
      # nothing (updater, install scripts, README) fetches it from there.
      case "$base" in
        *[0-9].[0-9]*) immutable_files+=("$f") ;;
        *) github_files+=("$f") ;;
      esac
      all_files+=("$f")
      ;;
  esac
}

while IFS= read -r -d '' f; do
  collect_file "$f"
done < <(find "$release_dir" -maxdepth 2 -type f -print0 | sort -z)

[[ ${#all_files[@]} -gt 0 ]] || die "no release artifacts found in $release_dir"

detect_version() {
  if [[ -n $version_override ]]; then
    printf '%s\n' "${version_override#v}"
    return
  fi
  local m
  for m in "${mutable_files[@]}"; do
    if [[ $(basename "$m") == update-*.json ]]; then
      python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$m"
      return
    fi
  done
  python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$repo/mygo.json"
}

version=$(detect_version)
[[ -n $version ]] || die "could not determine release version"
tag="v${version}"

content_type_for() {
  case "$(basename "$1")" in
    *.json) echo "application/json; charset=utf-8" ;;
    *.sh|*.ps1|SHA256SUMS) echo "text/plain; charset=utf-8" ;;
    *.tar.gz) echo "application/gzip" ;;
    *.dmg) echo "application/x-apple-diskimage" ;;
    *.exe) echo "application/vnd.microsoft.portable-executable" ;;
    *.deb) echo "application/vnd.debian.binary-package" ;;
    *.rpm) echo "application/x-rpm" ;;
    *.apk) echo "application/vnd.android.package-archive" ;;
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
  command -v wrangler >/dev/null 2>&1 || die "wrangler not found (install via brew install cloudflare-wrangler)"
  if [[ $dry_run -eq 0 && $r2_jobs -gt 1 && -z ${CLOUDFLARE_API_TOKEN:-} ]]; then
    wrangler whoami >/dev/null
  fi
  upload_r2_batch "public, max-age=31536000, immutable" ${immutable_files[@]+"${immutable_files[@]}"}

  local r2_mutable_files=()
  local merge_tmp=""
  local f
  for f in ${mutable_files[@]+"${mutable_files[@]}"}; do
    if [[ $dry_run -eq 0 && $(basename "$f") == "SHA256SUMS" && -f "$script_dir/merge-sha256sums.py" ]]; then
      merge_tmp=$(mktemp -d "${TMPDIR:-/tmp}/mydouyin-pub-sums.XXXXXX")
      local existing_sums="$merge_tmp/existing.SHA256SUMS"
      local merged_sums="$merge_tmp/SHA256SUMS"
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
      if ! python3 "$script_dir/merge-sha256sums.py" --track desktop --existing "$existing_sums" --new "$f" --out "$merged_sums"; then
        rm -rf "$merge_tmp"
        return 1
      fi
      r2_mutable_files+=("$merged_sums")
    else
      r2_mutable_files+=("$f")
    fi
  done

  local mut_rc=0
  upload_r2_batch "no-cache" ${r2_mutable_files[@]+"${r2_mutable_files[@]}"} || mut_rc=$?
  [[ -n $merge_tmp ]] && rm -rf "$merge_tmp"
  [[ $mut_rc -eq 0 ]] || return "$mut_rc"

  if [[ $no_prune -eq 0 && ${R2_PRUNE:-1} != 0 && -f "$script_dir/prune-r2.go" ]]; then
    local has_s3
    has_s3=$(python3 -c 'import json,os,sys; d=json.load(open(sys.argv[1])) if os.path.isfile(sys.argv[1]) else {}; ep=os.environ.get("R2_S3_ENDPOINT") or d.get("updates",{}).get("s3",{}).get("endpoint",""); print("1" if ep else "0")' "$repo/mygo.json")
    if [[ $has_s3 == 1 ]]; then
      if [[ $dry_run -eq 1 ]]; then
        printf '[dry-run] R2 prune desktop release artifacts older than %s in %s/%s\n' "$version" "$bucket" "$prefix"
      else
        GOWORK=off go run "$script_dir/prune-r2.go" -config "$repo/mygo.json" -scope desktop -bucket "$bucket" -prefix "$prefix" -version "$version"
      fi
    fi
  fi
  if [[ $dry_run -eq 0 ]]; then
    printf 'Cloudflare R2 updated: %s/\n' "$public_url"
  fi
}

publish_github() {
  command -v gh >/dev/null 2>&1 || die "gh CLI not found"
  if [[ $dry_run -eq 1 ]]; then
    printf '[dry-run] GitHub Release %s (%s): %d files\n' "$tag" "$gh_repo" "${#all_files[@]}"
    return 0
  fi
  if gh release view "$tag" -R "$gh_repo" >/dev/null 2>&1; then
    printf 'Updating existing GitHub Release %s...\n' "$tag"
    gh release upload "$tag" -R "$gh_repo" --clobber "${all_files[@]}"
  else
    local notes_file
    notes_file=$(mktemp "${TMPDIR:-/tmp}/mydouyin-notes.XXXXXX")
    python3 - "$repo/CHANGELOG.md" "$version" "$public_url" "$gh_repo" > "$notes_file" <<'PY'
import re, sys, pathlib
changelog = pathlib.Path(sys.argv[1]).read_text() if pathlib.Path(sys.argv[1]).exists() else ""
ver, url, gh_repo = sys.argv[2], sys.argv[3], sys.argv[4]
mobile_url = f"https://github.com/{gh_repo}/releases/tag/mobile-latest"
m = re.search(rf'^##\s+\[?v?{re.escape(ver)}\]?.*?\n(.*?)(?=^##\s+|\Z)', changelog, re.M | re.S)
body = m.group(1).strip() if m else f"MyDouyin v{ver}"
print("> [!TIP]")
print("> **下载 Android（手机 / 平板 / TV `.apk`）或 iOS（侧载 `.ipa`）？**")
print(f"> 桌面端与移动端已拆分独立发版，本页仅包含桌面端（macOS / Windows / Linux）与 Linux 伴侣安装包。")
print(f"> **[点此直达移动端最新版（`mobile-latest`）下载 APK / IPA]({mobile_url})** · [官网全平台加速下载](https://mydouyin.pages.dev/#install)")
print(">")
print(f"> **Looking for Android APKs or iOS IPA?** Mobile builds are published separately on **[`mobile-latest`]({mobile_url})**.")
print()
print(body)
print("\n---\nmacOS 需要 13 Ventura 及以上（Apple Silicon 选 `arm64.dmg`，Intel 选 `amd64.dmg`；macOS 12 Monterey 及更早版本暂不支持）。")
print("macOS 13 Ventura or later is required (Apple Silicon: `arm64.dmg`, Intel: `amd64.dmg`; macOS 12 Monterey and earlier are not supported yet).")
print(f"\n国内非 CF 备用直连镜像（无代理时可用）：`https://wget.la/https://github.com/{gh_repo}/releases/latest/download/`（官网 [多线路下载](https://mydouyin.pages.dev/#install) 亦支持一键切换线路）")
print("\n喜欢 MyDouyin 的话，可以在 [爱发电](https://afdian.com/a/margbug01) 支持开发。Like MyDouyin? Sponsor it on [Afdian](https://afdian.com/a/margbug01).")
PY
    printf 'Creating GitHub Release %s...\n' "$tag"
    local gh_rc=0
    gh release create "$tag" -R "$gh_repo" --title "MyDouyin ${tag}" --notes-file "$notes_file" "${all_files[@]}" || gh_rc=$?
    rm -f "$notes_file"
    [[ $gh_rc -eq 0 ]] || return "$gh_rc"
  fi
}

printf 'Publishing MyDouyin %s from %s\n' "$tag" "$release_dir"
printf '  Immutable files: %d\n' "${#immutable_files[@]}"
printf '  Mutable files:   %d\n' "${#mutable_files[@]}"
printf '  GitHub only:     %d\n' "${#github_files[@]}"

if [[ $dry_run -eq 0 && $github_only -eq 0 && $r2_only -eq 0 ]]; then
  publish_r2 &
  r2_pid=$!
  publish_github &
  gh_pid=$!
  pub_rc=0
  wait "$r2_pid" || pub_rc=1
  wait "$gh_pid" || pub_rc=1
  [[ $pub_rc -eq 0 ]] || exit "$pub_rc"
else
  if [[ $github_only -eq 0 ]]; then
    publish_r2
  fi
  if [[ $r2_only -eq 0 ]]; then
    publish_github
  fi
fi

if [[ $site -eq 1 && $r2_only -eq 0 && $github_only -eq 0 ]]; then
  if [[ $dry_run -eq 1 ]]; then
    printf '[dry-run] Pages deploy docs/ stamped v%s\n' "$version"
  else
    "$repo/scripts/publish-site.sh" "$version"
  fi
fi

printf 'Done publishing %s\n' "$tag"
