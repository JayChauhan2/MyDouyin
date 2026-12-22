#!/bin/bash
set -euo pipefail

repo=${MYDOUYIN_REPO:-$(cd "$(dirname "$0")/.." && pwd)}
public_url=${R2_PUBLIC_URL:-https://mydouyin.pages.dev/mydouyin}
key_file=${MYGO_UPDATER_KEY_FILE:-$HOME/Library/Application Support/mygo/update-keys/MyDouyin/mygo-update.key}

use_default=0
dry_run=0
config_file=""
key_override=""

die() { printf 'publish-hg-config: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage: scripts/publish-hg-config.sh [options] (--default | <config.json>)

Signs a Hongguo PlaybackConfig JSON with the MyDouyin Ed25519 updater key,
verifies it locally against the embedded public key, writes it to
docs/mydouyin/hg-playback.json, deploys the site, and verifies the live file.

Options:
  --default      Sign and publish the built-in hg.DefaultPlaybackConfig()
  --key <path>   Override Ed25519 private key file (default: MYGO_UPDATER_PRIVATE_KEY
                 env or $MYGO_UPDATER_KEY_FILE)
  --dry-run      Sign & verify locally and print the target without changing docs/ or the site
  -h, --help     Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    --default) use_default=1 ;;
    --dry-run) dry_run=1 ;;
    --key)
      [[ $# -ge 2 ]] || die "missing value for --key"
      key_override=$2; shift ;;
    --key=*)
      key_override=${1#*=} ;;
    -*)
      die "unknown option: $1" ;;
    *)
      [[ -z $config_file ]] || die "unexpected extra argument: $1"
      config_file=$1 ;;
  esac
  shift
done

if [[ $use_default -eq 1 && -n $config_file ]]; then
  die "--default and <config.json> cannot be used together"
fi
if [[ $use_default -eq 0 && -z $config_file ]]; then
  usage >&2
  die "pass --default or a PlaybackConfig JSON file"
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/mydouyin-hg-config.XXXXXX")
trap 'rm -rf "$work"' EXIT

input_json="$work/input.json"
signed_json="$work/hg-playback.json"

if [[ $use_default -eq 1 ]]; then
  (cd "$repo" && go run ./cmd/hgdiag --dump-default-config) > "$input_json"
else
  [[ -f $config_file ]] || die "config file not found: $config_file"
  cp "$config_file" "$input_json"
fi

key_args=()
if [[ -n $key_override ]]; then
  [[ -r $key_override ]] || die "private key file not readable: $key_override"
  key_args=(--key "$key_override")
elif [[ -z ${MYGO_UPDATER_PRIVATE_KEY:-} ]]; then
  [[ -r $key_file ]] || die "private key not found (set MYGO_UPDATER_PRIVATE_KEY or provide $key_file)"
  key_args=(--key "$key_file")
fi

(cd "$repo" && go run ./cmd/hgdiag --sign-config "$input_json" ${key_args[@]+"${key_args[@]}"} --out "$signed_json")

target="$repo/docs/mydouyin/hg-playback.json"
live_url="${public_url%/}/hg-playback.json"

if [[ $dry_run -eq 1 ]]; then
  printf '[dry-run] signed and locally verified %s (%d bytes)\n' "$signed_json" "$(wc -c < "$signed_json" | tr -d ' ')"
  printf '[dry-run] would write %s and deploy the site\n' "$target"
  printf '[dry-run] live verify URL: %s\n' "$live_url"
  exit 0
fi

mkdir -p "$(dirname "$target")"
cp "$signed_json" "$target"
"$repo/scripts/publish-site.sh"

printf 'Verifying live config: %s\n' "$live_url"
(cd "$repo" && go run ./cmd/hgdiag --verify-r2 --config-url "$live_url")
printf 'Done publishing %s (commit %s)\n' "$live_url" "docs/mydouyin/hg-playback.json"
