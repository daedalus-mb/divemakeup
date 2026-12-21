#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

BIN_DIR="${ROOT_DIR}/packaging/aur/divemakeup-bin"
SRC_DIR="${ROOT_DIR}/packaging/aur/divemakeup"

MODE="render"
VERSION=""
SHA_X86_64=""
SHA_AARCH64=""
SHA_SOURCE=""
PKGREL="1"

usage() {
  cat <<'EOF'
Usage:
  ./scripts/render_aur.sh --version X.Y.Z --sha256-x86_64 <hex|SKIP> --sha256-aarch64 <hex|SKIP> --sha256-source <hex|SKIP> [--pkgrel N]
  ./scripts/render_aur.sh --check
EOF
}

validate_sum() {
  local label="$1"
  local val="$2"
  if [[ "$val" == "SKIP" ]]; then
    return 0
  fi
  if [[ ! "$val" =~ ^[0-9a-fA-F]{64}$ ]]; then
    echo "FAIL: ${label} must be 64 hex characters or SKIP (got '${val}')" >&2
    exit 1
  fi
}

render_bin_srcinfo() {
  local ver="$1"
  local rel="$2"
  local sum_x86="$3"
  local sum_arm="$4"
  cat <<EOF
pkgbase = divemakeup-bin
	pkgdesc = Real-time visual desktop AI companion and computer-use agent harness (prebuilt binary)
	pkgver = ${ver}
	pkgrel = ${rel}
	url = https://dive.makeup
	install = divemakeup.install
	arch = x86_64
	arch = aarch64
	license = LicenseRef-MITNC-1.0
	depends = gtk4
	optdepends = vulkan-loader: Vulkan GPU rendering backend for native UI
	optdepends = libsecret: Freedesktop Secret Service keyring storage for API keys
	optdepends = grim: Wayland screen capture helper for wlroots/Hyprland/Sway
	optdepends = xdg-desktop-portal: Wayland ScreenCast and RemoteDesktop portal integration
	optdepends = alsa-lib: Microphone capture and audio playback
	provides = divemakeup
	conflicts = divemakeup
	options = !strip
	options = !debug
	source_x86_64 = DiveMakeup-${ver}-linux-amd64-preview.tar.gz::https://github.com/web-casa/divemakeup/releases/download/v${ver}/DiveMakeup-${ver}-linux-amd64-preview.tar.gz
	sha256sums_x86_64 = ${sum_x86}
	source_aarch64 = DiveMakeup-${ver}-linux-arm64-preview.tar.gz::https://github.com/web-casa/divemakeup/releases/download/v${ver}/DiveMakeup-${ver}-linux-arm64-preview.tar.gz
	sha256sums_aarch64 = ${sum_arm}

pkgname = divemakeup-bin
EOF
}

render_src_srcinfo() {
  local ver="$1"
  local rel="$2"
  local sum_src="$3"
  cat <<EOF
pkgbase = divemakeup
	pkgdesc = Real-time visual desktop AI companion and computer-use agent harness
	pkgver = ${ver}
	pkgrel = ${rel}
	url = https://dive.makeup
	install = divemakeup.install
	arch = x86_64
	arch = aarch64
	license = LicenseRef-MITNC-1.0
	makedepends = go>=1.27
	depends = gtk4
	optdepends = vulkan-loader: Vulkan GPU rendering backend for native UI
	optdepends = libsecret: Freedesktop Secret Service keyring storage for API keys
	optdepends = grim: Wayland screen capture helper for wlroots/Hyprland/Sway
	optdepends = xdg-desktop-portal: Wayland ScreenCast and RemoteDesktop portal integration
	optdepends = alsa-lib: Microphone capture and audio playback
	provides = divemakeup
	conflicts = divemakeup-bin
	options = !strip
	options = !debug
	source = divemakeup-${ver}.tar.gz::https://github.com/web-casa/divemakeup/archive/refs/tags/v${ver}.tar.gz
	sha256sums = ${sum_src}

pkgname = divemakeup
EOF
}

extract_field() {
  local file="$1"
  local key="$2"
  sed -n "s/^${key}=//p" "$file" | head -n 1 | tr -d "'\"()"
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)        VERSION="${2:-}"; shift 2 ;;
    --pkgrel)         PKGREL="${2:-}"; shift 2 ;;
    --sha256-x86_64)  SHA_X86_64="${2:-}"; shift 2 ;;
    --sha256-aarch64) SHA_AARCH64="${2:-}"; shift 2 ;;
    --sha256-source)  SHA_SOURCE="${2:-}"; shift 2 ;;
    --check)          MODE="check"; shift ;;
    -h|--help)        usage; exit 0 ;;
    *)
      echo "FAIL: unknown argument '$1'" >&2
      usage >&2
      exit 1
      ;;
  esac
done

if [[ "$MODE" == "check" ]]; then
  for f in \
    "${BIN_DIR}/PKGBUILD" "${BIN_DIR}/.SRCINFO" "${BIN_DIR}/divemakeup.install" \
    "${SRC_DIR}/PKGBUILD" "${SRC_DIR}/.SRCINFO" "${SRC_DIR}/divemakeup.install"; do
    if [[ ! -f "$f" ]]; then
      echo "FAIL: missing AUR file: $f" >&2
      exit 1
    fi
  done

  bin_ver="$(extract_field "${BIN_DIR}/PKGBUILD" "pkgver")"
  bin_rel="$(extract_field "${BIN_DIR}/PKGBUILD" "pkgrel")"
  bin_x86="$(extract_field "${BIN_DIR}/PKGBUILD" "sha256sums_x86_64")"
  bin_arm="$(extract_field "${BIN_DIR}/PKGBUILD" "sha256sums_aarch64")"

  src_ver="$(extract_field "${SRC_DIR}/PKGBUILD" "pkgver")"
  src_rel="$(extract_field "${SRC_DIR}/PKGBUILD" "pkgrel")"
  src_sum="$(extract_field "${SRC_DIR}/PKGBUILD" "sha256sums")"

  [[ -n "$bin_ver" && "$bin_ver" == "$src_ver" ]] || {
    echo "FAIL: pkgver mismatch between divemakeup-bin (${bin_ver}) and divemakeup (${src_ver})" >&2
    exit 1
  }
  validate_sum "divemakeup-bin sha256sums_x86_64" "$bin_x86"
  validate_sum "divemakeup-bin sha256sums_aarch64" "$bin_arm"
  validate_sum "divemakeup sha256sums" "$src_sum"

  TMP_DIR="$(mktemp -d)"
  trap 'rm -rf -- "$TMP_DIR"' EXIT
  render_bin_srcinfo "$bin_ver" "$bin_rel" "$bin_x86" "$bin_arm" > "${TMP_DIR}/bin.SRCINFO"
  render_src_srcinfo "$src_ver" "$src_rel" "$src_sum" > "${TMP_DIR}/src.SRCINFO"

  diff -u "${BIN_DIR}/.SRCINFO" "${TMP_DIR}/bin.SRCINFO" || {
    echo "FAIL: ${BIN_DIR}/.SRCINFO is out of sync with PKGBUILD" >&2
    exit 1
  }
  diff -u "${SRC_DIR}/.SRCINFO" "${TMP_DIR}/src.SRCINFO" || {
    echo "FAIL: ${SRC_DIR}/.SRCINFO is out of sync with PKGBUILD" >&2
    exit 1
  }
  echo "OK: AUR PKGBUILDs and .SRCINFO files are valid and synchronized (v${bin_ver}-${bin_rel})."
  exit 0
fi

VERSION="${VERSION#v}"
if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "FAIL: --version must match stable semver X.Y.Z (got '${VERSION}')" >&2
  exit 1
fi
if [[ ! "$PKGREL" =~ ^[1-9][0-9]*$ ]]; then
  echo "FAIL: --pkgrel must be a positive integer (got '${PKGREL}')" >&2
  exit 1
fi
validate_sum "--sha256-x86_64" "$SHA_X86_64"
validate_sum "--sha256-aarch64" "$SHA_AARCH64"
validate_sum "--sha256-source" "$SHA_SOURCE"

SHA_X86_64="${SHA_X86_64,,}"
SHA_AARCH64="${SHA_AARCH64,,}"
SHA_SOURCE="${SHA_SOURCE,,}"
[[ "$SHA_X86_64" == "skip" ]] && SHA_X86_64="SKIP"
[[ "$SHA_AARCH64" == "skip" ]] && SHA_AARCH64="SKIP"
[[ "$SHA_SOURCE" == "skip" ]] && SHA_SOURCE="SKIP"

sed -i \
  -e "s/^pkgver=.*/pkgver=${VERSION}/" \
  -e "s/^pkgrel=.*/pkgrel=${PKGREL}/" \
  -e "s/^sha256sums_x86_64=.*/sha256sums_x86_64=('${SHA_X86_64}')/" \
  -e "s/^sha256sums_aarch64=.*/sha256sums_aarch64=('${SHA_AARCH64}')/" \
  "${BIN_DIR}/PKGBUILD"

sed -i \
  -e "s/^pkgver=.*/pkgver=${VERSION}/" \
  -e "s/^pkgrel=.*/pkgrel=${PKGREL}/" \
  -e "s/^sha256sums=.*/sha256sums=('${SHA_SOURCE}')/" \
  "${SRC_DIR}/PKGBUILD"

render_bin_srcinfo "$VERSION" "$PKGREL" "$SHA_X86_64" "$SHA_AARCH64" > "${BIN_DIR}/.SRCINFO"
render_src_srcinfo "$VERSION" "$PKGREL" "$SHA_SOURCE" > "${SRC_DIR}/.SRCINFO"

echo "OK: Rendered AUR PKGBUILDs and .SRCINFO files for v${VERSION}-${PKGREL}."
