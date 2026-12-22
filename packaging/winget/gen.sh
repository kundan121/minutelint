#!/bin/sh
# Write the three winget manifests for a release, using its checksums.txt.
# Usage: sh packaging/winget/gen.sh 0.1.1 outdir
set -eu

version="${1:?usage: gen.sh <version> <outdir>}"
out="${2:?usage: gen.sh <version> <outdir>}"
base="https://github.com/kundan121/minutelint/releases/download/v$version"
sums=$(curl -fsSL "$base/checksums.txt")

sum() {
	s=$(printf '%s\n' "$sums" | awk -v f="minutelint_${version}_windows_$1.zip" '$2 == f {print toupper($1)}')
	[ -n "$s" ] || { echo "no checksum for windows $1" >&2; exit 1; }
	echo "$s"
}

amd64=$(sum amd64)
arm64=$(sum arm64)
id=Kundan121.minutelint
schema=1.10.0

mkdir -p "$out"

cat >"$out/$id.yaml" <<EOF
# yaml-language-server: \$schema=https://aka.ms/winget-manifest.version.$schema.schema.json
PackageIdentifier: $id
PackageVersion: $version
DefaultLocale: en-US
ManifestType: version
ManifestVersion: $schema
EOF

cat >"$out/$id.installer.yaml" <<EOF
# yaml-language-server: \$schema=https://aka.ms/winget-manifest.installer.$schema.schema.json
PackageIdentifier: $id
PackageVersion: $version
InstallerType: zip
NestedInstallerType: portable
NestedInstallerFiles:
  - RelativeFilePath: minutelint.exe
    PortableCommandAlias: minutelint
Installers:
  - Architecture: x64
    InstallerUrl: $base/minutelint_${version}_windows_amd64.zip
    InstallerSha256: $amd64
  - Architecture: arm64
    InstallerUrl: $base/minutelint_${version}_windows_arm64.zip
    InstallerSha256: $arm64
ManifestType: installer
ManifestVersion: $schema
EOF

cat >"$out/$id.locale.en-US.yaml" <<EOF
# yaml-language-server: \$schema=https://aka.ms/winget-manifest.defaultLocale.$schema.schema.json
PackageIdentifier: $id
PackageVersion: $version
PackageLocale: en-US
Publisher: Kundan Singh Sorout
PublisherUrl: https://github.com/kundan121
PackageName: minutelint
PackageUrl: https://github.com/kundan121/minutelint
License: MIT
LicenseUrl: https://github.com/kundan121/minutelint/blob/v$version/LICENSE
ShortDescription: Find the GitHub Actions minutes your workflows waste.
ManifestType: defaultLocale
ManifestVersion: $schema
EOF
