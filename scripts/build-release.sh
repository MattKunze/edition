#!/usr/bin/env bash
# Build cross-platform static embedded Edition release archives and SHA256SUMS.
#
# Usage:
#   ./scripts/build-release.sh [--out <dir>] [--version <ver>] [--skip-web]
#
# Why: Keeps GitHub Release binary packaging reproducible across Linux and macOS
# (amd64 and arm64) using pure-Go CGO_ENABLED=0 embedded builds.

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR=""
VERSION_OVERRIDE=""
SKIP_WEB=0

usage() {
  cat <<'EOF'
Usage: build-release.sh [--out <dir>] [--version <ver>] [--skip-web] [--help]

Builds static CGO_ENABLED=0 embedded Edition binaries for:
  linux/amd64, linux/arm64, darwin/amd64, darwin/arm64

Options:
  --out <dir>       Output directory for .tar.gz archives and SHA256SUMS
                    (default: <repo>/dist/release-v<version>)
  --version <ver>   Override version from VERSION file (without leading "v")
  --skip-web        Reuse existing web/dist instead of running npm run build
  -h, --help        Show this help text
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --out)
      [[ $# -ge 2 ]] || { echo "error: --out requires a directory path" >&2; exit 2; }
      OUT_DIR="$2"
      shift 2
      ;;
    --version)
      [[ $# -ge 2 ]] || { echo "error: --version requires a value" >&2; exit 2; }
      VERSION_OVERRIDE="$2"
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

cd "$ROOT_DIR"

if [[ -n "$VERSION_OVERRIDE" ]]; then
  VERSION="${VERSION_OVERRIDE#v}"
else
  [[ -f VERSION ]] || { echo "error: VERSION file not found at $ROOT_DIR/VERSION" >&2; exit 1; }
  VERSION="$(tr -d '[:space:]' < VERSION)"
fi

[[ -n "$VERSION" ]] || { echo "error: resolved version is empty" >&2; exit 1; }

TAG="v${VERSION}"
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

LDFLAGS="-s -w -X github.com/obra/edition/internal/version.Version=${VERSION} -X github.com/obra/edition/internal/version.Commit=${COMMIT}"

for target in "${TARGETS[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  ARCHIVE_BASE="edition-${TAG}-${GOOS}-${GOARCH}"
  STAGE_DIR="${STAGE_ROOT}/${ARCHIVE_BASE}"
  mkdir -p "$STAGE_DIR"

  echo "Compiling ${GOOS}/${GOARCH}..."
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
    go build -tags embed -trimpath -ldflags "$LDFLAGS" \
    -o "${STAGE_DIR}/edition" ./cmd/edition

  cp README.md LICENSE CHANGELOG.md "${STAGE_DIR}/"
  tar -C "$STAGE_ROOT" -czf "${OUT_DIR}/${ARCHIVE_BASE}.tar.gz" "${ARCHIVE_BASE}"
done

(
  cd "$OUT_DIR"
  sha256sum edition-"${TAG}"-*.tar.gz > SHA256SUMS
)

echo "Release ${TAG} (${COMMIT}) artifacts ready in ${OUT_DIR}:"
ls -lh "$OUT_DIR"
