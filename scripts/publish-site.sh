#!/bin/bash
# Deploys docs/ to Cloudflare Pages (https://mydouyin.pages.dev), with the
# page's version (download links, release tag, softwareVersion) stamped to
# the release being published, so the site never lags a release.
set -euo pipefail

repo=${MYDOUYIN_REPO:-$(cd "$(dirname "$0")/.." && pwd)}
project=${PAGES_PROJECT:-mydouyin}
site_url=${PAGES_URL:-https://mydouyin.pages.dev}

die() { printf 'publish-site: %s\n' "$*" >&2; exit 1; }

version=${1:-$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$repo/mygo.json")}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "bad version: $version"
command -v wrangler >/dev/null 2>&1 || die "wrangler not found (install via brew install cloudflare-wrangler)"

stage=$(mktemp -d "${TMPDIR:-/tmp}/mydouyin-site.XXXXXX")
trap 'rm -rf "$stage"' EXIT
cp -R "$repo/docs/." "$stage/"

# The version docs/index.html was last written for, as its softwareVersion says.
old=$(sed -n 's/.*"softwareVersion": "\([0-9.]*\)".*/\1/p' "$stage/index.html" | head -n 1)
[[ -n $old ]] || die "softwareVersion not found in docs/index.html"
if [[ $old != "$version" ]]; then
  sed -i '' "s/${old//./\\.}/${version}/g" "$stage/index.html"
fi
grep -q "\"softwareVersion\": \"$version\"" "$stage/index.html" || die "stamping $version failed"

# Stamp mobile version (Android APK + iOS IPA static R2 links) from mobile-version.txt when present.
if [[ -f "$repo/mobile-version.txt" ]]; then
  mobile_ver=$(tr -d '[:space:]' < "$repo/mobile-version.txt")
  mobile_ver=${mobile_ver#v}
  old_mobile=$(sed -n 's/.*data-mobile-version="\([0-9.]*\)".*/\1/p' "$stage/index.html" | head -n 1 || true)
  if [[ -n $mobile_ver && -n $old_mobile && $old_mobile != "$mobile_ver" ]]; then
    python3 - "$stage/index.html" "$old_mobile" "$mobile_ver" <<'PY'
import pathlib, sys
p = pathlib.Path(sys.argv[1])
old_m, new_m = sys.argv[2], sys.argv[3]
s = p.read_text(encoding="utf-8")
for pat in (
    f'data-mobile-version="{old_m}"',
    f'mobile-v{old_m}',
    f'mydouyin-tv-{old_m}-',
    f'mydouyin-tv-api22-{old_m}-',
    f'mydouyin-ios-{old_m}-',
):
    s = s.replace(pat, pat.replace(old_m, new_m))
p.write_text(s, encoding="utf-8")
PY
  fi
fi

# Serve the install scripts of the latest release from the site. Releases up to
# v0.3.32 have the suspended dl.imclawd.tech baked in.
mkdir -p "$stage/mydouyin"
for f in install.ps1 install.sh install-companion.sh; do
  curl -fsSL --connect-timeout 10 --max-time 60 "https://github.com/margbug01/MyDouyin/releases/latest/download/$f" |
    sed "s#https://dl\.imclawd\.tech/mydouyin#$site_url/mydouyin#g" > "$stage/mydouyin/$f"
  [[ -s "$stage/mydouyin/$f" ]] || die "could not fetch $f from the latest release"
done

printf 'Deploying site %s (v%s, was v%s) to Pages project %s\n' "$site_url" "$version" "$old" "$project"
wrangler pages deploy "$stage" --project-name "$project" --branch main --commit-dirty=true

live=$(curl -fsS -H 'Cache-Control: no-cache' "$site_url/?v=$version" | sed -n 's/.*"softwareVersion": "\([0-9.]*\)".*/\1/p' | head -n 1 || true)
[[ $live == "$version" ]] || die "site still reports v${live:-?} after deploy"
printf 'Site live at %s (v%s)\n' "$site_url" "$live"
