#!/usr/bin/env bash
# Build cross-platform static embedded Edition release archives and SHA256SUMS.
#
# Usage:
#   ./scripts/build-release.sh [--out <dir>] [--skip-web]
#
# Why: Keeps GitHub Release binary packaging reproducible across Linux and macOS
# (amd64 and arm64) using pure-Go CGO_ENABLED=0 embedded builds driven strictly
# by the root VERSION file so Go and embedded web versions never drift.

set -euo pipefail

CALLER_PWD="$(pwd)"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR=""
SKIP_WEB=0

usage() {
  cat <<'EOF'
Usage: build-release.sh [--out <dir>] [--skip-web] [--help]

Reads the release version from the repository root VERSION file and builds
static CGO_ENABLED=0 embedded Edition binaries for:
  linux/amd64, linux/arm64, darwin/amd64, darwin/arm64

Options:
  --out <dir>   Output directory for .tar.gz archives and SHA256SUMS
                (default: <repo>/dist/release-v<version>; relative paths
                resolve against the caller's current directory)
  --skip-web    Reuse existing web/dist instead of running npm run build
  -h, --help    Show this help text
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --out)
      [[ $# -ge 2 && -n "$2" ]] || { echo "error: --out requires a non-empty directory path" >&2; exit 2; }
      OUT_DIR="$2"
      shift 2
      ;;
    --skip-web)
      SKIP_WEB=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

if [[ -n "$OUT_DIR" && "$OUT_DIR" != /* ]]; then
  OUT_DIR="${CALLER_PWD}/${OUT_DIR}"
fi

cd "$ROOT_DIR"

[[ -f VERSION ]] || { echo "error: VERSION file not found at $ROOT_DIR/VERSION" >&2; exit 1; }
VERSION="$(tr -d '[:space:]' < VERSION)"
[[ -n "$VERSION" ]] || { echo "error: VERSION file is empty" >&2; exit 1; }

TAG="v${VERSION#v}"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
if [[ -z "$OUT_DIR" ]]; then
  OUT_DIR="${ROOT_DIR}/dist/release-${TAG}"
fi

mkdir -p "$OUT_DIR"
STAGE_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/edition-release-stage.XXXXXX")"
trap 'rm -rf "$STAGE_ROOT"' EXIT

if [[ "$SKIP_WEB" -eq 0 ]]; then
  echo "Building embedded web bundle for ${TAG}..."
  npm --prefix web run build >/dev/null
fi

[[ -f web/dist/index.html ]] || { echo "error: web/dist/index.html missing; run without --skip-web" >&2; exit 1; }

TARGETS=(
  "linux/amd64"
  "linux/arm64"
  "darwin/amd64"
  "darwin/arm64"
)

LDFLAGS="-s -w -X github.com/obra/edition/internal/version.Version=${VERSION#v} -X github.com/obra/edition/internal/version.Commit=${COMMIT}"
ARCHIVES=()

for target in "${TARGETS[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  ARCHIVE_BASE="edition-${TAG}-${GOOS}-${GOARCH}"
  ARCHIVE_FILE="${ARCHIVE_BASE}.tar.gz"
  STAGE_DIR="${STAGE_ROOT}/${ARCHIVE_BASE}"
  mkdir -p "$STAGE_DIR"

  echo "Compiling ${GOOS}/${GOARCH}..."
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
    go build -tags embed -trimpath -ldflags "$LDFLAGS" \
    -o "${STAGE_DIR}/edition" ./cmd/edition

  cp README.md LICENSE CHANGELOG.md "${STAGE_DIR}/"
  tar -C "$STAGE_ROOT" -czf "${OUT_DIR}/${ARCHIVE_FILE}" "${ARCHIVE_BASE}"
  ARCHIVES+=("${ARCHIVE_FILE}")
done

(
  cd "$OUT_DIR"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "${ARCHIVES[@]}" > SHA256SUMS
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "${ARCHIVES[@]}" > SHA256SUMS
  else
    echo "error: neither sha256sum nor shasum found on PATH" >&2
    exit 1
  fi
)

echo "Release ${TAG} (${COMMIT}) artifacts ready in ${OUT_DIR}:"
ls -lh "$OUT_DIR"
