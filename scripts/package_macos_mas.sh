#!/usr/bin/env bash
set -euo pipefail

# Mac App Store (MAS) Universal Single-Process Packager (Architecture A1)
# - Single executable: CFBundleExecutable=dive (M1 Read-Only Tutor + 3 offline sandboxes + BYOK + loopback client)
# - Strips M1.5 binaries (dive-launcher, dive-broker, dive-approval, dive-supervisor, dive-runtime, dive-mcp)
# - Compiles darwin/arm64 + darwin/amd64 with -tags=mygo_appstore,mas and verifies 0 private SPI hits
# - Embeds provisioning profile with mandatory chmod 0644 (prevents HTTP 409)
# - Signs with Apple Distribution + builds .pkg with productbuild (3rd Party Mac Developer Installer)
# - NEVER runs notarytool and NEVER uploads automatically to App Store Connect!

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

VERSION="${VERSION:-1.0.0}"
if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "FAIL: MAS VERSION '$VERSION' must be strict 3-part numeric semver X.Y.Z (e.g. 1.0.0)" >&2
  exit 1
fi
SHORT_VERSION="$VERSION"
MAJOR_VER="${SHORT_VERSION%%.*}"
if (( MAJOR_VER < 1 )); then
  echo "FAIL: MAS SHORT_VERSION '$SHORT_VERSION' must have major version >= 1 (e.g. 1.0.0)" >&2
  exit 1
fi

BUILD_NUMBER="${BUILD_NUMBER:-1}"
if [[ ! "$BUILD_NUMBER" =~ ^[1-9][0-9]*$ ]]; then
  echo "FAIL: MAS BUILD_NUMBER '$BUILD_NUMBER' must be a monotonic positive integer (e.g. 1, 2, 3)" >&2
  exit 1
fi

if [[ -n "${GO_BIN:-}" ]]; then
  GO="$GO_BIN"
elif [[ -x "${HOME}/.local/go1.27.5/bin/go" ]]; then
  GO="${HOME}/.local/go1.27.5/bin/go"
else
  GO="$(command -v go)"
fi
if ! command -v "$GO" >/dev/null 2>&1; then
  echo "FAIL: Go binary not found" >&2
  exit 1
fi

export GOTOOLCHAIN=local
if [[ "${GOFLAGS:-}" == *"qa_visible_for_blackbox"* ]]; then
  echo "FAIL: qa_visible_for_blackbox build tag is forbidden in MAS packages" >&2
  exit 1
fi

OUT_DIR="${OUT_DIR:-dist-mas}"
mkdir -p "$OUT_DIR"
OUT_ABS="$(cd "$OUT_DIR" && pwd)"

SIGNING_ID="${APPLE_MAS_SIGNING_IDENTITY:-}"
INSTALLER_ID="${APPLE_MAS_INSTALLER_IDENTITY:-}"
SIGNING_KEYCHAIN="${APPLE_SIGNING_KEYCHAIN:-}"
PROVISION_PROFILE="${APPLE_PROVISIONING_PROFILE:-}"
REQUIRE_SIGNING="${REQUIRE_SIGNING:-0}"
IS_DARWIN=0
if [[ "$(uname -s)" == "Darwin" ]]; then
  IS_DARWIN=1
fi

if [[ "$REQUIRE_SIGNING" == "1" ]]; then
  if [[ "$IS_DARWIN" -ne 1 ]]; then
    echo "FAIL: REQUIRE_SIGNING=1 requires running on macOS (Darwin)" >&2
    exit 1
  fi
  if [[ -z "$SIGNING_ID" || -z "$INSTALLER_ID" || -z "$PROVISION_PROFILE" ]]; then
    echo "FAIL: REQUIRE_SIGNING=1 requires APPLE_MAS_SIGNING_IDENTITY, APPLE_MAS_INSTALLER_IDENTITY, and APPLE_PROVISIONING_PROFILE" >&2
    exit 1
  fi
  if [[ ! -f "$PROVISION_PROFILE" ]]; then
    echo "FAIL: APPLE_PROVISIONING_PROFILE file not found" >&2
    exit 1
  fi
fi

run_codesign() {
  if [[ -n "$SIGNING_KEYCHAIN" ]]; then
    codesign --keychain "$SIGNING_KEYCHAIN" "$@"
  else
    codesign "$@"
  fi
}

run_productbuild() {
  if [[ -n "$SIGNING_KEYCHAIN" && -n "$INSTALLER_ID" ]]; then
    productbuild --keychain "$SIGNING_KEYCHAIN" "$@"
  else
    productbuild "$@"
  fi
}

scan_zero_spi() {
  GO_BIN="$GO" python3 - "$@" <<'PY'
import os, re, subprocess, sys

go_bin = os.environ["GO_BIN"]
mygo_dir = subprocess.check_output(
    [go_bin, "list", "-m", "-f", "{{.Dir}}", "github.com/egoist/mygo"], text=True
).strip()
spi_path = os.path.join(mygo_dir, "internal/darwin/spi.go")
spi_names = re.findall(r'=\s*"([^"]+)"', open(spi_path, encoding="utf-8").read())
extra = [
    "CGSMainConnectionID", "SLSMainConnectionID", "CGSSet", "SLSSet",
    "CGSGet", "SLSGet", "SkyLight", "PrivateFrameworks", "_cornerMask",
    "NSViewCornerRadii", "CGWindowListCreateImage", "CGDisplayCreateImage",
]
failed = False
for bin_path in sys.argv[1:]:
    blob = open(bin_path, "rb").read()
    hits = [n for n in spi_names + extra if n.encode("utf-8") in blob]
    print(f"  -> 0-SPI scan {os.path.basename(bin_path)}: hits={len(hits)}")
    if hits:
        print(f"FAIL: private/forbidden SPI hits in {bin_path}: {hits[:15]}", file=sys.stderr)
        failed = True
sys.exit(1 if failed else 0)
PY
}

WORK_DIR="$(mktemp -d)"
trap 'rm -rf -- "$WORK_DIR"' EXIT

# Stage DiveMakeup.app inside a world-readable 0755 directory so `productbuild --component`
# emits `drwxr-xr-x .` in the cpio Payload instead of inheriting mktemp's `0700` (prevents Apple HTTP 409).
STAGE_DIR="${WORK_DIR}/stage"
mkdir -m 0755 "$STAGE_DIR"
APP_DIR="${STAGE_DIR}/DiveMakeup.app"
MACOS_DIR="${APP_DIR}/Contents/MacOS"
RES_DIR="${APP_DIR}/Contents/Resources"
mkdir -p "$MACOS_DIR" "$RES_DIR"

echo "=== Packaging Dive Makeup MAS ${SHORT_VERSION} (build ${BUILD_NUMBER}) Universal (A1 Single-Process) ==="

if [[ ! -f packaging/assets/AppIcon.icns ]]; then
  "$GO" run ./scripts/gen_icons.go
fi
cp packaging/assets/AppIcon.icns "${RES_DIR}/AppIcon.icns"
cp packaging/macos/PrivacyInfo.xcprivacy "${RES_DIR}/PrivacyInfo.xcprivacy"
if [[ -f LICENSE ]]; then cp LICENSE "${RES_DIR}/LICENSE"; fi
if [[ -f THIRD_PARTY_NOTICES.md ]]; then cp THIRD_PARTY_NOTICES.md "${RES_DIR}/THIRD_PARTY_NOTICES.md"; fi
if [[ -f packaging/PRIVACY.txt ]]; then cp packaging/PRIVACY.txt "${RES_DIR}/PRIVACY.txt"; fi

# Copy all 8 localized InfoPlist.strings bundles for localized macOS TCC prompts.
for lproj in packaging/macos/lproj/*.lproj; do
  [[ -d "$lproj" ]] || continue
  cp -R "$lproj" "${RES_DIR}/$(basename "$lproj")"
done

sed \
  -e "s|__VERSION__|${SHORT_VERSION}|g" \
  -e "s|__BUILD_NUMBER__|${BUILD_NUMBER}|g" \
  packaging/macos/Info.mas.plist.tmpl > "${APP_DIR}/Contents/Info.plist"

# Validate Info.plist, PrivacyInfo.xcprivacy, and entitlements-mas.plist strictly.
python3 - "${APP_DIR}/Contents/Info.plist" "${RES_DIR}/PrivacyInfo.xcprivacy" "packaging/macos/entitlements-mas.plist" <<'PY'
import plistlib, sys

info_p, priv_p, ent_p = sys.argv[1:4]
with open(info_p, "rb") as f:
    info = plistlib.load(f)
assert info["CFBundleIdentifier"] == "com.webcasa.divemakeup", info["CFBundleIdentifier"]
assert info["CFBundleExecutable"] == "dive", info["CFBundleExecutable"]
assert info["LSApplicationCategoryType"] == "public.app-category.productivity", info["LSApplicationCategoryType"]
assert info["ITSAppUsesNonExemptEncryption"] is False, info["ITSAppUsesNonExemptEncryption"]
assert "NSAppleEventsUsageDescription" not in info
assert "NSAccessibilityUsageDescription" not in info

with open(priv_p, "rb") as f:
    priv = plistlib.load(f)
assert priv["NSPrivacyTracking"] is False
assert priv["NSPrivacyTrackingDomains"] == []
assert priv["NSPrivacyCollectedDataTypes"] == []

with open(ent_p, "rb") as f:
    ent = plistlib.load(f)
assert set(ent.keys()) == {
    "com.apple.security.app-sandbox",
    "com.apple.security.network.client",
    "com.apple.security.device.audio-input",
}, f"unexpected MAS entitlements: {sorted(ent.keys())}"
assert all(v is True for v in ent.values())
print("  -> Validated Info.plist, PrivacyInfo.xcprivacy, and minimal 3-key entitlements-mas.plist.")
PY

if [[ "$IS_DARWIN" -eq 1 ]]; then
  plutil -lint "${APP_DIR}/Contents/Info.plist"
  plutil -lint "${RES_DIR}/PrivacyInfo.xcprivacy"
  plutil -lint "packaging/macos/entitlements-mas.plist"
fi

LDFLAGS="-s -w -X github.com/web-casa/divemakeup/internal/ui.AppVersion=${SHORT_VERSION}"
for arch in arm64 amd64; do
  echo "  -> building ./cmd/dive (darwin/${arch}, -tags=mygo_appstore,mas)"
  CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" "$GO" build \
    -trimpath \
    -tags="mygo_appstore,mas" \
    -ldflags="$LDFLAGS" \
    -o "${WORK_DIR}/dive-${arch}" \
    "./cmd/dive"
  chmod 0755 "${WORK_DIR}/dive-${arch}"
done

# Mandatory 0-SPI byte scan on both slices BEFORE lipo.
scan_zero_spi "${WORK_DIR}/dive-arm64" "${WORK_DIR}/dive-amd64"

SIGNED_MAS=0
ARTIFACTS=()

if [[ "$IS_DARWIN" -eq 1 ]]; then
  echo "  -> Combining arm64 + amd64 into Universal Mach-O binary via lipo"
  lipo -create -output "${MACOS_DIR}/dive" "${WORK_DIR}/dive-arm64" "${WORK_DIR}/dive-amd64"
  chmod 0755 "${MACOS_DIR}/dive"
  archs="$(lipo -archs "${MACOS_DIR}/dive")"
  echo "  -> Universal lipo -archs: ${archs}"
  if [[ "$archs" != *"arm64"* || "$archs" != *"x86_64"* ]]; then
    echo "FAIL: Universal binary missing expected arm64/x86_64 slices: $archs" >&2
    exit 1
  fi
  # Re-verify 0-SPI on final Universal binary.
  scan_zero_spi "${MACOS_DIR}/dive"

  # Enforce A1 single-binary hygiene inside Contents/MacOS/.
  macos_files="$(find "$MACOS_DIR" -maxdepth 1 -type f | wc -l | tr -d ' ')"
  if [[ "$macos_files" -ne 1 || ! -f "${MACOS_DIR}/dive" ]]; then
    echo "FAIL: MAS A1 bundle MUST contain ONLY Contents/MacOS/dive (found ${macos_files} files)" >&2
    exit 1
  fi

  # Embed provisioning profile with mandatory 0644 permissions (prevents Apple HTTP 409)
  # and inject Team-derived com.apple.application-identifier + com.apple.developer.team-identifier
  # per Apple TN3125 (kept out of git entitlements-mas.plist so the template stays Team-ID-free).
  ENT_MAS="${ROOT_DIR}/packaging/macos/entitlements-mas.plist"
  if [[ -n "$SIGNING_ID" && -z "$PROVISION_PROFILE" ]]; then
    echo "FAIL: Apple Distribution MAS signing requires APPLE_PROVISIONING_PROFILE (needed for com.apple.application-identifier per TN3125)" >&2
    exit 1
  fi
  if [[ -n "$PROVISION_PROFILE" ]]; then
    cp "$PROVISION_PROFILE" "${APP_DIR}/Contents/embedded.provisionprofile"
    chmod 0644 "${APP_DIR}/Contents/embedded.provisionprofile"
    prof_mode="$(stat -f '%Lp' "${APP_DIR}/Contents/embedded.provisionprofile")"
    if [[ "$prof_mode" != "644" ]]; then
      echo "FAIL: embedded.provisionprofile permissions must be 644, got ${prof_mode}" >&2
      exit 1
    fi
    echo "  -> Embedded provisioning profile with verified mode 0644"

    PROFILE_PLIST="${WORK_DIR}/profile.plist"
    ENT_MAS_EFFECTIVE="${WORK_DIR}/entitlements-mas-effective.plist"
    security cms -D -i "$PROVISION_PROFILE" > "$PROFILE_PLIST"
    python3 - "$PROFILE_PLIST" "$ENT_MAS" "$ENT_MAS_EFFECTIVE" "com.webcasa.divemakeup" <<'PY'
import plistlib, sys

prof_p, base_ent_p, out_ent_p, expected_bundle_id = sys.argv[1:5]
with open(prof_p, "rb") as f:
    prof = plistlib.load(f)
prof_ent = prof.get("Entitlements") or {}
team_id = str(prof_ent.get("com.apple.developer.team-identifier") or "").strip()
if not team_id:
    team_ids = prof.get("TeamIdentifier") or []
    if team_ids:
        team_id = str(team_ids[0]).strip()
app_id = str(prof_ent.get("com.apple.application-identifier") or "").strip()
if not team_id or not app_id:
    raise SystemExit("FAIL: provisioning profile missing com.apple.application-identifier or team-identifier")
expected_app_id = f"{team_id}.{expected_bundle_id}"
if app_id != expected_app_id:
    raise SystemExit(
        f"FAIL: provisioning profile com.apple.application-identifier={app_id!r} does not match expected {expected_app_id!r}"
    )

with open(base_ent_p, "rb") as f:
    ent = plistlib.load(f)
ent["com.apple.application-identifier"] = app_id
ent["com.apple.developer.team-identifier"] = team_id
with open(out_ent_p, "wb") as f:
    plistlib.dump(ent, f, fmt=plistlib.FMT_XML, sort_keys=True)
print(f"  -> Derived effective MAS entitlements with com.apple.application-identifier={app_id}")
PY
    plutil -lint "$ENT_MAS_EFFECTIVE"
    ENT_MAS="$ENT_MAS_EFFECTIVE"
  fi

  # Ensure every staged bundle file/directory is world-readable before codesign/productbuild (prevents Apple HTTP 409).
  chmod 0755 "$STAGE_DIR"
  chmod -R a+rX "$APP_DIR"

  if [[ -n "$SIGNING_ID" ]]; then
    echo "  -> Signing DiveMakeup.app with Apple Distribution & effective MAS sandbox entitlements"
    run_codesign --force --options runtime --timestamp \
      --identifier "com.webcasa.divemakeup" \
      --entitlements "$ENT_MAS" \
      --sign "$SIGNING_ID" \
      "${MACOS_DIR}/dive"
    run_codesign --force --options runtime --timestamp \
      --identifier "com.webcasa.divemakeup" \
      --entitlements "$ENT_MAS" \
      --sign "$SIGNING_ID" \
      "$APP_DIR"
    SIGNED_MAS=1
  else
    echo "  -> Ad-hoc MAS sandbox signing (dry-run; set APPLE_MAS_SIGNING_IDENTITY for App Store Connect candidate)"
    codesign --force --identifier "com.webcasa.divemakeup" --entitlements "$ENT_MAS" --sign - "${MACOS_DIR}/dive"
    codesign --force --identifier "com.webcasa.divemakeup" --entitlements "$ENT_MAS" --sign - "$APP_DIR"
  fi

  codesign --verify --deep --strict --verbose=2 "$APP_DIR"
  if [[ -n "$PROVISION_PROFILE" ]]; then
    signed_ent="$(codesign -d --entitlements :- "$APP_DIR" 2>/dev/null || true)"
    if [[ "$signed_ent" != *"com.apple.application-identifier"* || "$signed_ent" != *"com.apple.developer.team-identifier"* ]]; then
      echo "FAIL: signed MAS app bundle missing com.apple.application-identifier or com.apple.developer.team-identifier" >&2
      exit 1
    fi
    echo "  -> Verified signed MAS entitlements include application-identifier & team-identifier"
  fi

  # Build MAS installer .pkg via productbuild (NEVER notarytool!).
  PKG_SUFFIX="-dev-adhoc"
  if [[ "$SIGNED_MAS" -eq 1 && -n "$INSTALLER_ID" ]]; then
    PKG_SUFFIX=""
  fi
  PKG_NAME="DiveMakeup-${SHORT_VERSION}-b${BUILD_NUMBER}-mas-universal${PKG_SUFFIX}.pkg"
  PKG_PATH="${OUT_ABS}/${PKG_NAME}"
  rm -f "$PKG_PATH"

  if [[ "$SIGNED_MAS" -eq 1 && -n "$INSTALLER_ID" ]]; then
    echo "  -> Building signed MAS installer package via productbuild (3rd Party Mac Developer Installer)"
    run_productbuild \
      --component "$APP_DIR" /Applications \
      --sign "$INSTALLER_ID" \
      "$PKG_PATH"
    pkgutil --check-signature "$PKG_PATH"
  else
    echo "  -> Building unsigned dry-run MAS installer package via productbuild"
    productbuild --component "$APP_DIR" /Applications "$PKG_PATH"
  fi
  ARTIFACTS+=("$PKG_NAME")
  echo "  -> Wrote ${PKG_PATH}"

  # Verify zero non-world-readable entries in the generated .pkg Payload (prevents Apple HTTP 409).
  PKG_CHECK_DIR="${WORK_DIR}/pkg-perm-check"
  pkgutil --expand "$PKG_PATH" "$PKG_CHECK_DIR"
  python3 - "$PKG_CHECK_DIR" <<'PY'
import glob, gzip, os, subprocess, sys
pkg_dir = sys.argv[1]
payloads = sorted(glob.glob(os.path.join(pkg_dir, "*.pkg", "Payload")))
if not payloads:
    raise SystemExit("FAIL: no component Payload found inside expanded MAS .pkg")
bad = []
for pl in payloads:
    p = subprocess.Popen(["cpio", "-itvn"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    with gzip.open(pl, "rb") as gz:
        out, _ = p.communicate(gz.read())
    for line in out.decode("utf-8", errors="replace").splitlines():
        parts = line.split()
        if not parts:
            continue
        mode = parts[0]
        if len(mode) >= 10 and mode[7] != "r":
            bad.append(f"{os.path.basename(os.path.dirname(pl))}: {line}")
if bad:
    raise SystemExit("FAIL: non-world-readable entries in MAS .pkg Payload (HTTP 409 risk):\n" + "\n".join(bad[:10]))
print(f"  -> Verified all entries across {len(payloads)} MAS Payload archive(s) are world-readable (zero HTTP 409 permission risk)")
PY

  AUDIT_SCRIPT="${MAS_AUDIT_SCRIPT:-}"
  if [[ -z "$AUDIT_SCRIPT" && -f "${HOME}/.gemini/config/skills/mas-app-store/scripts/audit-mas-pkg.sh" ]]; then
    AUDIT_SCRIPT="${HOME}/.gemini/config/skills/mas-app-store/scripts/audit-mas-pkg.sh"
  fi
  if [[ -n "$AUDIT_SCRIPT" && -f "$AUDIT_SCRIPT" ]]; then
    echo "  -> Running MAS package static audit: ${AUDIT_SCRIPT}"
    bash "$AUDIT_SCRIPT" "$PKG_PATH"
  fi
else
  # Cross-OS Linux dry-run verification: stage arm64 slice into DiveMakeup.app + emit archive for static checks.
  cp "${WORK_DIR}/dive-arm64" "${MACOS_DIR}/dive"
  chmod -R a+rX "$APP_DIR"
  TAR_NAME="DiveMakeup-${SHORT_VERSION}-b${BUILD_NUMBER}-mas-cross-dryrun.app.tar.gz"
  tar -C "$STAGE_DIR" -czf "${OUT_ABS}/${TAR_NAME}" "DiveMakeup.app"
  ARTIFACTS+=("$TAR_NAME")
  echo "  -> Non-Darwin host: verified both arm64 & amd64 MAS slices (0 SPI) and wrote dry-run bundle ${OUT_ABS}/${TAR_NAME}"
fi

SUM_NAME="SHA256SUMS-mas-universal.txt"
SUM_FILE="${OUT_ABS}/${SUM_NAME}"
: > "$SUM_FILE"
(
  cd "$OUT_ABS"
  for art in "${ARTIFACTS[@]}"; do
    if command -v shasum >/dev/null 2>&1; then
      LC_ALL=C shasum -a 256 "$art" >> "$SUM_NAME"
    else
      sha256sum "$art" >> "$SUM_NAME"
    fi
  done
)

RECEIPT_PATH="${OUT_ABS}/DiveMakeup-MAS-${SHORT_VERSION}-b${BUILD_NUMBER}-receipt.json"
python3 - "$RECEIPT_PATH" "$SHORT_VERSION" "$BUILD_NUMBER" "$SIGNED_MAS" "$OUT_ABS" "${ARTIFACTS[@]}" <<'PY'
import hashlib, json, os, sys
receipt_path, ver, build_num, signed_mas, out_abs = sys.argv[1:6]
arts = sys.argv[6:]
items = []
for a in arts:
    p = os.path.join(out_abs, a)
    h = hashlib.sha256(open(p, "rb").read()).hexdigest()
    items.append({"name": a, "sha256": h, "bytes": os.path.getsize(p)})
receipt = {
    "channel": "mas",
    "architecture_model": "A1-single-process",
    "bundle_id": "com.webcasa.divemakeup",
    "executable": "dive",
    "category": "public.app-category.productivity",
    "short_version": ver,
    "build_number": int(build_num),
    "signed_apple_distribution": signed_mas == "1",
    "zero_spi_verified": True,
    "notarytool_used": False,
    "artifacts": items,
}
with open(receipt_path, "w", encoding="utf-8") as f:
    json.dump(receipt, f, indent=2)
    f.write("\n")
print(f"  -> Wrote receipt {receipt_path}")
PY
cat "$SUM_FILE"
