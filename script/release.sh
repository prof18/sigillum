#!/usr/bin/env bash
#
# Builds a notarized release of sigillum:
#   SIGILLUM_SIGN_IDENTITY="Developer ID Application: …" script/release.sh VERSION
# Notarization goes through the asc CLI, which must already be authenticated
# (`asc auth status`).
# Output: dist/sigillum-VERSION-darwin-universal.tar.gz, its .sha256 and
# dist/sigillum.rb. Publishing is left to the user.
set -euo pipefail

cd "$(dirname "$0")/.."

if [ "$#" -ne 1 ] || [ -z "$1" ]; then
  echo "usage: script/release.sh VERSION" >&2
  exit 2
fi
version="$1"

if [ -z "${SIGILLUM_SIGN_IDENTITY:-}" ]; then
  echo "release: set SIGILLUM_SIGN_IDENTITY in the environment" >&2
  exit 1
fi
if ! asc auth status >/dev/null; then
  echo "release: asc is not authenticated; run asc auth login first" >&2
  exit 1
fi

if [ -n "$(git status --porcelain)" ]; then
  echo "release: the working tree is dirty; commit or remove the changes first" >&2
  exit 1
fi

dist=dist
work="$dist/work"
rm -rf "$work"
mkdir -p "$work/bin" "$work/libexec"

ldflags="-s -w -X github.com/prof18/sigillum/internal/cli.version=$version"
for arch in arm64 amd64; do
  GOOS=darwin GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" \
    -o "$work/sigillum-$arch" ./cmd/sigillum
done
lipo -create -output "$work/bin/sigillum" "$work/sigillum-arm64" "$work/sigillum-amd64"
rm "$work/sigillum-arm64" "$work/sigillum-amd64"

# build-helper.sh signs with SIGILLUM_SIGN_IDENTITY (Developer ID, hardened runtime).
script/build-helper.sh "$version" --universal
app=helper/build/SigillumCapture.app
archs="$(lipo -archs "$app/Contents/MacOS/SigillumCapture")"
case "$archs" in
  *x86_64*arm64* | *arm64*x86_64*) ;;
  *) echo "release: helper is not universal (archs: $archs)" >&2; exit 1 ;;
esac

codesign --force --options runtime --timestamp -s "$SIGILLUM_SIGN_IDENTITY" "$work/bin/sigillum"
ditto "$app" "$work/libexec/SigillumCapture.app"

# Notarize the CLI and the app together. The zip is only the submission; a bare
# executable cannot be stapled, so only the app gets the ticket attached.
zip="$dist/notarize-$version.zip"
ditto -c -k --keepParent "$work" "$zip"
result="$dist/notarization-$version.json"
asc notarization submit --file "$zip" --wait --timeout 1h --output json >"$result"
status="$(jq -r '.data.attributes.status // .status // empty' "$result")"
if [ "$status" != "Accepted" ]; then
  cat "$result" >&2
  echo "release: notarization returned ${status:-an unknown status}" >&2
  exit 1
fi
xcrun stapler staple "$work/libexec/SigillumCapture.app"
rm "$zip"

tarball="$dist/sigillum-$version-darwin-universal.tar.gz"
tar -C "$work" -czf "$tarball" bin libexec
sha="$(shasum -a 256 "$tarball" | awk '{print $1}')"
echo "$sha  $(basename "$tarball")" >"$tarball.sha256"

url="https://github.com/prof18/sigillum/releases/download/v$version/sigillum-$version-darwin-universal.tar.gz"
sed -e "s|@VERSION@|$version|g" -e "s|@URL@|$url|g" -e "s|@SHA256@|$sha|g" \
  packaging/sigillum.rb.tmpl >"$dist/sigillum.rb"
rm -rf "$work"

echo "$tarball"
echo "$dist/sigillum.rb"
echo "Publish the tarball on a release tagged v$version: the formula url points there."
