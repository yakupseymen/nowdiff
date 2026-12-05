#!/usr/bin/env bash
# Publish the npm shim and one platform package per release archive.
#
# Required environment:
#   VERSION   release version without a leading "v" (e.g. 0.1.0)
#   TAG       release tag (default: v$VERSION)
#   NPM_TOKEN npm automation token (or use trusted publishing / OIDC)
#   GITHUB_REPOSITORY  owner/repo (default: yakupseymen/nowdiff)
#
# Optional:
#   NPM_SCOPE  package scope (default: @nowdiff). Set to an empty string to
#              publish unscoped nowdiff-<os>-<arch> fallback packages.
set -euo pipefail

VERSION="${VERSION:?set VERSION (without a leading v)}"
TAG="${TAG:-v$VERSION}"
REPO="${GITHUB_REPOSITORY:-yakupseymen/nowdiff}"
SCOPE="${NPM_SCOPE-@nowdiff}"

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "Downloading release artifacts for $TAG from $REPO"
gh release download "$TAG" --repo "$REPO" --dir "$WORK/artifacts"

package_name() {
  local plat="$1"
  if [ -n "$SCOPE" ]; then
    printf '%s/%s' "$SCOPE" "$plat"
  else
    printf 'nowdiff-%s' "$plat"
  fi
}

version_exists() {
  local name="$1"
  npm view "${name}@${VERSION}" version >/dev/null 2>&1
}

publish_platform() {
  local goos="$1" goarch="$2" plat="$3" ext="$4"
  local archive="nowdiff_${VERSION}_${goos}_${goarch}.${ext}"
  local dir="$WORK/$plat"
  local unpack="$WORK/unpack-$plat"

  local name
  name="$(package_name "$plat")"

  if version_exists "$name"; then
    echo "Skipping $name@$VERSION (already published)"
    return 0
  fi

  mkdir -p "$dir/bin" "$unpack"

  if [ "$ext" = "zip" ]; then
    unzip -q "$WORK/artifacts/$archive" -d "$unpack"
    cp "$unpack/nowdiff.exe" "$dir/bin/nowdiff.exe"
  else
    tar -xzf "$WORK/artifacts/$archive" -C "$unpack"
    cp "$unpack/nowdiff" "$dir/bin/nowdiff"
    chmod +x "$dir/bin/nowdiff"
  fi

  node - "$dir/package.json" "$name" "$VERSION" "$goos" "$goarch" <<'NODE'
const fs = require("node:fs");
const [file, name, version, goos, goarch] = process.argv.slice(2);
const osName = { darwin: "darwin", linux: "linux", windows: "win32" }[goos] || goos;
const cpuName = { amd64: "x64", arm64: "arm64" }[goarch] || goarch;
const pkg = {
  name,
  version,
  description: `nowdiff binary for ${goos} ${goarch}`,
  license: "MIT",
  homepage: "https://github.com/yakupseymen/nowdiff",
  repository: {
    type: "git",
    url: "git+https://github.com/yakupseymen/nowdiff.git",
  },
  os: [osName],
  cpu: [cpuName],
  files: ["bin/"],
  publishConfig: { access: "public" },
};
fs.writeFileSync(file, JSON.stringify(pkg, null, 2) + "\n");
NODE

  echo "Publishing $name@$VERSION"
  (cd "$dir" && npm publish --provenance --access public)
}

publish_platform darwin amd64 darwin-x64 tar.gz
publish_platform darwin arm64 darwin-arm64 tar.gz
publish_platform linux amd64 linux-x64 tar.gz
publish_platform linux arm64 linux-arm64 tar.gz
publish_platform windows amd64 win32-x64 zip

ROOT="$WORK/root"
cp -R "$PWD/npm/nowdiff" "$ROOT"

node - "$ROOT/package.json" "$VERSION" "$SCOPE" <<'NODE'
const fs = require("node:fs");
const [file, version, scope] = process.argv.slice(2);
const platforms = [
  "darwin-arm64",
  "darwin-x64",
  "linux-arm64",
  "linux-x64",
  "win32-x64",
];
const pkg = JSON.parse(fs.readFileSync(file, "utf8"));
pkg.version = version;
pkg.optionalDependencies = {};
for (const plat of platforms) {
  const name = scope ? `${scope}/${plat}` : `nowdiff-${plat}`;
  pkg.optionalDependencies[name] = version;
}
fs.writeFileSync(file, JSON.stringify(pkg, null, 2) + "\n");
NODE

ROOT_NAME="$(node -e 'process.stdout.write(require(process.argv[1]).name)' "$ROOT/package.json")"

echo "Publishing $ROOT_NAME@$VERSION"
if version_exists "$ROOT_NAME"; then
  echo "Skipping $ROOT_NAME@$VERSION (already published)"
else
  (cd "$ROOT" && npm publish --provenance --access public)
fi

echo "npm publish complete"
