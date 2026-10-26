#!/usr/bin/env bash
#
# Builds helper/build/SigillumCapture.app from the helper package.
#   script/build-helper.sh [VERSION] [--universal]
# Signs ad hoc unless SIGILLUM_SIGN_IDENTITY names a Developer ID identity.
set -euo pipefail

cd "$(dirname "$0")/.."

version="0.0.0-dev"
universal=0
for arg in "$@"; do
  case "$arg" in
    --universal) universal=1 ;;
    -*) echo "unknown flag $arg" >&2; exit 2 ;;
    *) version="$arg" ;;
  esac
done

build=(swift build -c release --package-path helper --product SigillumCapture)
if [ "$universal" = 1 ]; then
  build+=(--arch arm64 --arch x86_64)
fi
"${build[@]}"
bin="$("${build[@]}" --show-bin-path)/SigillumCapture"

app=helper/build/SigillumCapture.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$bin" "$app/Contents/MacOS/SigillumCapture"
# The icon is drawn by script/make-icon.swift; regenerate AppIcon.icns with
# script/make-icon.sh when the drawing changes.
cp helper/Resources/AppIcon.icns "$app/Contents/Resources/AppIcon.icns"
cat >"$app/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleIdentifier</key><string>com.prof18.sigillum.capture</string>
  <key>CFBundleExecutable</key><string>SigillumCapture</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundleName</key><string>SigillumCapture</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${version}</string>
  <key>CFBundleVersion</key><string>${version}</string>
  <key>LSMinimumSystemVersion</key><string>15.0</string>
  <key>LSUIElement</key><true/>
</dict>
</plist>
EOF
/usr/bin/plutil -lint "$app/Contents/Info.plist" >/dev/null

if [ -n "${SIGILLUM_SIGN_IDENTITY:-}" ]; then
  codesign --force --options runtime --timestamp -s "$SIGILLUM_SIGN_IDENTITY" "$app"
else
  codesign --force -s - "$app"
fi
echo "$app"
