#!/bin/bash
# Cross-compile mydouyin-companion for Linux (amd64 + arm64), generate the
# companion-latest.json manifest and POSIX one-line installer install-companion.sh,
# and optionally publish them to Cloudflare R2 and GitHub Releases.
#
# Usage:
#   scripts/publish-companion-linux.sh [--version 0.3.3] [--out DIR] [--dry-run] [--no-upload] [--r2-only | --github-only]
set -euo pipefail

repo=${MYDOUYIN_REPO:-$(cd "$(dirname "$0")/.." && pwd)}
bucket=${R2_BUCKET:-almago-releases}
prefix=${R2_PREFIX:-mydouyin}
public_url=${R2_PUBLIC_URL:-https://mydouyin.pages.dev/mydouyin}
gh_repo=${GH_REPO:-margbug01/MyDouyin}

version_override=""
out_dir=""
dry_run=0
no_upload=0
r2_only=0
github_only=0

die() { printf 'publish-companion-linux: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage: scripts/publish-companion-linux.sh [options]

Builds static Linux amd64/arm64 binaries of cmd/mydouyin-companion, writes
companion-latest.json and install-companion.sh, and uploads them to Cloudflare R2
and GitHub Releases (unless --dry-run or --no-upload is set).

Options:
  --version <ver>   Override version (default: read from mygo.json)
  --out <dir>       Write generated artifacts to <dir> (kept on exit)
  --dry-run         Build artifacts and print planned uploads without mutating remotes
  --no-upload       Build artifacts only (skip upload phase)
  --r2-only         Upload to Cloudflare R2 only
  --github-only     Upload to GitHub Releases only
  -h, --help        Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    --version)
      [[ $# -ge 2 ]] || die "missing value for --version"
      version_override=$2; shift ;;
    --version=*) version_override=${1#*=} ;;
    --out)
      [[ $# -ge 2 ]] || die "missing value for --out"
      out_dir=$2; shift ;;
    --out=*) out_dir=${1#*=} ;;
    --dry-run) dry_run=1 ;;
    --no-upload) no_upload=1 ;;
    --r2-only) r2_only=1 ;;
    --github-only) github_only=1 ;;
    *) die "unknown option: $1" ;;
  esac
  shift
done

if [[ $r2_only -eq 1 && $github_only -eq 1 ]]; then
  die "--r2-only and --github-only cannot be used together"
fi

if [[ -n $version_override ]]; then
  version=${version_override#v}
else
  version=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$repo/mygo.json")
fi
[[ -n $version ]] || die "could not determine version"
tag="v${version}"

work=$(mktemp -d "${TMPDIR:-/tmp}/mydouyin-companion-linux.XXXXXX")
trap 'rm -rf "$work"' EXIT

if [[ -n $out_dir ]]; then
  mkdir -p "$out_dir"
  out=$out_dir
else
  out="$work/out"
  mkdir -p "$out"
fi

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

build_arch() {
  local arch=$1
  local stage="$work/stage-$arch"
  local archive="$out/mydouyin-companion-${version}-linux-${arch}.tar.gz"
  mkdir -p "$stage"
  printf '==> Building mydouyin-companion %s (linux/%s)\n' "$version" "$arch"
  (
    cd "$repo"
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" \
      go build -trimpath \
      -ldflags="-s -w -X douyin/internal/companiond.Version=${version}" \
      -o "$stage/mydouyin-companion" \
      ./cmd/mydouyin-companion
  )
  chmod 0755 "$stage/mydouyin-companion"
  COPYFILE_DISABLE=1 tar -czf "$archive" -C "$stage" mydouyin-companion
}

build_arch amd64
build_arch arm64

amd64_archive="$out/mydouyin-companion-${version}-linux-amd64.tar.gz"
arm64_archive="$out/mydouyin-companion-${version}-linux-arm64.tar.gz"
amd64_sha=$(sha256_of "$amd64_archive")
arm64_sha=$(sha256_of "$arm64_archive")

cat > "$out/companion-latest.json" <<EOF
{
  "version": "${version}",
  "packages": {
    "linux-amd64": {
      "url": "${public_url}/mydouyin-companion-${version}-linux-amd64.tar.gz",
      "sha256": "${amd64_sha}"
    },
    "linux-arm64": {
      "url": "${public_url}/mydouyin-companion-${version}-linux-arm64.tar.gz",
      "sha256": "${arm64_sha}"
    }
  }
}
EOF

cat > "$out/install-companion.sh" <<'INSTALLER'
#!/bin/sh
# One-line installer / upgrader for MyDouyin Companion Server on Linux.
# Downloads the static binary from Cloudflare R2 (Mainland China friendly) with
# automatic GitHub Releases fallback, verifies SHA-256, installs to
# /usr/local/bin/mydouyin-companion, and configures systemd when available.
set -eu

BASE_URL="${MYDOUYIN_BASE_URL:-__PUBLIC_URL__}"
FALLBACK_BASE_URL="${MYDOUYIN_FALLBACK_URL:-https://github.com/__GH_REPO__/releases/latest/download}"
INSTALL_BIN="${MYDOUYIN_INSTALL_BIN:-/usr/local/bin/mydouyin-companion}"
DATA_DIR="${MYDOUYIN_DATA_DIR:-/var/lib/mydouyin-companion}"
SERVICE_NAME="${MYDOUYIN_SERVICE_NAME:-mydouyin-companion}"
SERVICE_USER="${MYDOUYIN_SERVICE_USER:-mydouyin}"
COMPANION_PORT="${MYDOUYIN_COMPANION_PORT:-43220}"
ADMIN_ADDR="${MYDOUYIN_ADMIN_ADDR:-0.0.0.0:43221}"
NO_SYSTEMD="${MYDOUYIN_NO_SYSTEMD:-0}"

log() {
  printf '%s\n' "$*"
}

die() {
  printf 'Error: %s\n' "$*" >&2
  exit 1
}

fetch_file() {
  url=$1
  dest=$2
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --connect-timeout 15 --retry 2 -o "$dest" "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -T 15 -O "$dest" "$url"
  else
    die "curl or wget is required to download mydouyin-companion"
  fi
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "$1" | awk '{print $NF}'
  else
    die "sha256sum, shasum, or openssl is required to verify SHA-256"
  fi
}

parse_manifest() {
  arch=$1
  manifest=$2
  awk -v target="linux-$arch" '
    /"version"[[:space:]]*:/ && ver == "" {
      if (match($0, /"version"[[:space:]]*:[[:space:]]*"[^"]+"/)) {
        s = substr($0, RSTART, RLENGTH)
        sub(/^"version"[[:space:]]*:[[:space:]]*"/, "", s)
        sub(/"$/, "", s)
        ver = s
      }
    }
    $0 ~ ("\"" target "\"[[:space:]]*:") { in_pkg = 1; next }
    in_pkg && /\}/ { in_pkg = 0 }
    in_pkg && /"url"[[:space:]]*:/ {
      if (match($0, /"url"[[:space:]]*:[[:space:]]*"[^"]+"/)) {
        s = substr($0, RSTART, RLENGTH)
        sub(/^"url"[[:space:]]*:[[:space:]]*"/, "", s)
        sub(/"$/, "", s)
        url = s
      }
    }
    in_pkg && /"sha256"[[:space:]]*:/ {
      if (match($0, /"sha256"[[:space:]]*:[[:space:]]*"[^"]+"/)) {
        s = substr($0, RSTART, RLENGTH)
        sub(/^"sha256"[[:space:]]*:[[:space:]]*"/, "", s)
        sub(/"$/, "", s)
        sha = s
      }
    }
    END {
      printf "%s\n%s\n%s\n", ver, url, sha
    }
  ' "$manifest"
}

OS_NAME="${MYDOUYIN_OS:-$(uname -s)}"
if [ "$OS_NAME" != "Linux" ]; then
  die "This installer only supports Linux (detected: $OS_NAME)"
fi

RAW_ARCH="${MYDOUYIN_ARCH:-$(uname -m)}"
case "$RAW_ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) die "Unsupported Linux architecture: $RAW_ARCH (supported: x86_64/amd64, aarch64/arm64)" ;;
esac

TMP_DIR=$(mktemp -d "${TMPDIR:-/tmp}/mydouyin-companion-install.XXXXXX")
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

MANIFEST="$TMP_DIR/companion-latest.json"
MANIFEST_URL="${BASE_URL%/}/companion-latest.json"
log "==> Fetching release manifest: $MANIFEST_URL"
if ! fetch_file "$MANIFEST_URL" "$MANIFEST"; then
  if [ -n "$FALLBACK_BASE_URL" ]; then
    FALLBACK_MANIFEST_URL="${FALLBACK_BASE_URL%/}/companion-latest.json"
    log "==> Primary manifest unavailable, trying fallback: $FALLBACK_MANIFEST_URL"
    fetch_file "$FALLBACK_MANIFEST_URL" "$MANIFEST" || die "Failed to fetch companion-latest.json from primary and fallback mirrors"
  else
    die "Failed to fetch $MANIFEST_URL"
  fi
fi

PARSED=$(parse_manifest "$ARCH" "$MANIFEST")
VERSION=$(printf '%s\n' "$PARSED" | sed -n '1p')
PKG_URL=$(printf '%s\n' "$PARSED" | sed -n '2p')
WANT_SHA=$(printf '%s\n' "$PARSED" | sed -n '3p' | tr 'A-F' 'a-f')

[ -n "$PKG_URL" ] || die "Manifest missing download URL for linux-$ARCH"
[ -n "$WANT_SHA" ] || die "Manifest missing SHA-256 checksum for linux-$ARCH"

TARBALL="$TMP_DIR/mydouyin-companion.tar.gz"
log "==> Downloading mydouyin-companion ${VERSION:-latest} (linux/$ARCH)..."
if ! fetch_file "$PKG_URL" "$TARBALL"; then
  if [ -n "$FALLBACK_BASE_URL" ]; then
    TAR_NAME=$(basename "$PKG_URL")
    FALLBACK_PKG_URL="${FALLBACK_BASE_URL%/}/$TAR_NAME"
    log "==> Primary download failed, trying fallback: $FALLBACK_PKG_URL"
    fetch_file "$FALLBACK_PKG_URL" "$TARBALL" || die "Failed to download $TAR_NAME from primary and fallback mirrors"
  else
    die "Failed to download $PKG_URL"
  fi
fi

GOT_SHA=$(sha256_file "$TARBALL" | tr 'A-F' 'a-f')
if [ "$GOT_SHA" != "$WANT_SHA" ]; then
  die "SHA-256 mismatch: expected $WANT_SHA, got $GOT_SHA"
fi
log "==> SHA-256 verified ($GOT_SHA)"

UNPACK_DIR="$TMP_DIR/unpack"
mkdir -p "$UNPACK_DIR"
tar -xzf "$TARBALL" -C "$UNPACK_DIR"
[ -f "$UNPACK_DIR/mydouyin-companion" ] || die "Archive did not contain mydouyin-companion binary"

BIN_DIR=$(dirname "$INSTALL_BIN")
mkdir -p "$BIN_DIR"
STAGE_BIN="${INSTALL_BIN}.new.$$"
cp "$UNPACK_DIR/mydouyin-companion" "$STAGE_BIN"
chmod 0755 "$STAGE_BIN"
mv -f "$STAGE_BIN" "$INSTALL_BIN"
log "==> Installed binary to $INSTALL_BIN"

mkdir -p "$DATA_DIR"

SYSTEMD_CONFIGURED=0
if [ "$NO_SYSTEMD" != "1" ] && command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  if [ "$(id -u)" -ne 0 ]; then
    log "Note: not running as root; skipping systemd unit setup. Re-run with sudo to install systemd service."
  else
    RUN_USER_LINE=""
    RUN_GROUP_LINE=""
    if id "$SERVICE_USER" >/dev/null 2>&1; then
      chown -R "$SERVICE_USER:$SERVICE_USER" "$DATA_DIR"
      RUN_USER_LINE="User=${SERVICE_USER}"
      RUN_GROUP_LINE="Group=${SERVICE_USER}"
    elif command -v useradd >/dev/null 2>&1 && useradd --system --home-dir "$DATA_DIR" --shell /usr/sbin/nologin --no-create-home "$SERVICE_USER" >/dev/null 2>&1; then
      chown -R "$SERVICE_USER:$SERVICE_USER" "$DATA_DIR"
      RUN_USER_LINE="User=${SERVICE_USER}"
      RUN_GROUP_LINE="Group=${SERVICE_USER}"
    elif command -v adduser >/dev/null 2>&1 && adduser -S -D -H -h "$DATA_DIR" "$SERVICE_USER" >/dev/null 2>&1; then
      chown -R "$SERVICE_USER:$SERVICE_USER" "$DATA_DIR"
      RUN_USER_LINE="User=${SERVICE_USER}"
      RUN_GROUP_LINE="Group=${SERVICE_USER}"
    fi

    UNIT_FILE="/etc/systemd/system/${SERVICE_NAME}.service"
    {
      printf '%s\n' "[Unit]"
      printf '%s\n' "Description=MyDouyin Companion Server"
      printf '%s\n' "After=network-online.target"
      printf '%s\n' "Wants=network-online.target"
      printf '\n'
      printf '%s\n' "[Service]"
      printf '%s\n' "Type=simple"
      [ -n "$RUN_USER_LINE" ] && printf '%s\n' "$RUN_USER_LINE"
      [ -n "$RUN_GROUP_LINE" ] && printf '%s\n' "$RUN_GROUP_LINE"
      printf '%s\n' "Environment=MYDOUYIN_DATA_DIR=${DATA_DIR}"
      printf '%s\n' "Environment=MYDOUYIN_COMPANION_PORT=${COMPANION_PORT}"
      printf '%s\n' "Environment=MYDOUYIN_ADMIN_ADDR=${ADMIN_ADDR}"
      printf '%s\n' "Environment=TZ=Asia/Shanghai"
      printf '%s\n' "ExecStart=${INSTALL_BIN}"
      printf '%s\n' "Restart=on-failure"
      printf '%s\n' "RestartSec=5"
      printf '%s\n' "NoNewPrivileges=true"
      printf '\n'
      printf '%s\n' "[Install]"
      printf '%s\n' "WantedBy=multi-user.target"
    } > "$UNIT_FILE"

    systemctl daemon-reload
    systemctl enable "${SERVICE_NAME}.service" >/dev/null 2>&1 || true
    systemctl restart "${SERVICE_NAME}.service"
    SYSTEMD_CONFIGURED=1
    log "==> Enabled and started systemd service: ${SERVICE_NAME}.service"
  fi
fi

LAN_IP="<SERVER_IP>"
if command -v hostname >/dev/null 2>&1; then
  FIRST_IP=$(hostname -I 2>/dev/null | awk '{print $1}' || true)
  [ -n "$FIRST_IP" ] && LAN_IP="$FIRST_IP"
fi
ADMIN_PORT="${ADMIN_ADDR##*:}"

log ""
log "MyDouyin Companion ${VERSION:-} installation complete!"
log "  WebUI URL:   http://${LAN_IP}:${ADMIN_PORT}"
log "  TV Sync:     ${LAN_IP}:${COMPANION_PORT}"
log "  Admin Token: cat ${DATA_DIR}/admin-token"
if [ "$SYSTEMD_CONFIGURED" -eq 1 ]; then
  log "  Service Log: journalctl -u ${SERVICE_NAME} -n 30 --no-pager"
else
  log "  Run Manually: MYDOUYIN_DATA_DIR=${DATA_DIR} ${INSTALL_BIN}"
fi
if ! command -v java >/dev/null 2>&1; then
  log ""
  log "Optional (TVBox T3 JAR engine only): Java 21 was not detected in PATH."
  log "  Debian/Ubuntu: sudo apt-get update && sudo apt-get install -y openjdk-21-jre-headless"
  log "  Alpine:        sudo apk add openjdk21-jre-headless"
  log "  Fedora/RHEL:   sudo dnf install -y java-21-openjdk-headless"
fi
INSTALLER

python3 - "$out/install-companion.sh" "$public_url" "$gh_repo" <<'PY'
import pathlib, sys
p = pathlib.Path(sys.argv[1])
text = p.read_text()
text = text.replace("__PUBLIC_URL__", sys.argv[2]).replace("__GH_REPO__", sys.argv[3])
p.write_text(text)
PY
chmod 0755 "$out/install-companion.sh"

ls -lh "$out"
cat "$out/companion-latest.json"

if [[ $no_upload -eq 1 ]]; then
  exit 0
fi

upload_r2() {
  local file=$1
  local cache_control=$2
  local content_type=$3
  local base
  base=$(basename "$file")
  if [[ $dry_run -eq 1 ]]; then
    printf '[dry-run] R2 put %s/%s/%s (%s, %s)\n' "$bucket" "$prefix" "$base" "$content_type" "$cache_control"
    return 0
  fi
  printf 'R2 uploading %s -> %s/%s/%s\n' "$base" "$bucket" "$prefix" "$base"
  wrangler r2 object put "${bucket}/${prefix}/${base}" \
    --remote \
    --file "$file" \
    --content-type "$content_type" \
    --cache-control "$cache_control" >/dev/null
}

if [[ $github_only -eq 0 ]]; then
  if [[ $dry_run -eq 0 ]]; then
    command -v wrangler >/dev/null 2>&1 || die "wrangler not found"
  fi
  upload_r2 "$amd64_archive" "public, max-age=31536000, immutable" "application/gzip"
  upload_r2 "$arm64_archive" "public, max-age=31536000, immutable" "application/gzip"
  upload_r2 "$out/companion-latest.json" "no-cache" "application/json; charset=utf-8"
  upload_r2 "$out/install-companion.sh" "no-cache" "text/plain; charset=utf-8"
  if [[ ${R2_PRUNE:-1} != 0 && -f "$repo/scripts/prune-r2.go" ]]; then
    if [[ $dry_run -eq 1 ]]; then
      printf '[dry-run] R2 prune companion archives older than %s in %s/%s\n' "$version" "$bucket" "$prefix"
    else
      GOWORK=off go run "$repo/scripts/prune-r2.go" -config "$repo/mygo.json" -scope companion -bucket "$bucket" -prefix "$prefix" -version "$version"
    fi
  fi
fi

if [[ $r2_only -eq 0 ]]; then
  if [[ $dry_run -eq 1 ]]; then
    printf '[dry-run] GitHub Release %s (%s): 4 files\n' "$tag" "$gh_repo"
  else
    command -v gh >/dev/null 2>&1 || die "gh CLI not found"
    if gh release view "$tag" -R "$gh_repo" >/dev/null 2>&1; then
      gh release upload "$tag" -R "$gh_repo" --clobber \
        "$amd64_archive" "$arm64_archive" "$out/companion-latest.json" "$out/install-companion.sh"
    else
      gh release create "$tag" -R "$gh_repo" --title "MyDouyin ${tag}" \
        --notes "MyDouyin Companion Server ${tag} (Linux amd64/arm64), mirror of ${public_url}/companion-latest.json" \
        "$amd64_archive" "$arm64_archive" "$out/companion-latest.json" "$out/install-companion.sh"
    fi
  fi
fi
