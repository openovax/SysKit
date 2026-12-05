#!/usr/bin/env bash
# package.sh builds the installable desktop app for the platforms asked
# for, and copies the matching CLI binary beside it.
#
#   ./scripts/package.sh darwin/arm64,darwin/amd64,windows/amd64,linux/arm64
#
# The packaging itself is MyGo's: an app bundle and disk image on macOS, an
# executable and installer on Windows, an executable with a desktop entry
# and archives on Linux. This script runs it for the platforms asked for
# and puts the CLI where a person will find it.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

platforms="${1:-darwin/arm64,darwin/amd64}"
appdir="cmd/syskit-gui"
config="$appdir/mygo.json"

# MyGo reads its configuration from the directory of the app it packages,
# and its "out" is where the products go, relative to that directory.
if [[ ! -f "$config" ]]; then
	echo "package.sh: $config is missing; the desktop package needs its name, identifier and version" >&2
	exit 1
fi

version="$(sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' "$config" || true)"
if [[ -z "$version" ]]; then
	echo "package.sh: $config has no version; a package needs one" >&2
	exit 1
fi
out="$(sed -n 's/.*"out": *"\([^"]*\)".*/\1/p' "$config" || true)"
if [[ -z "$out" ]]; then
	echo "package.sh: $config has no out directory" >&2
	exit 1
fi
# The products land under the app's directory; resolve out to the
# repository's terms for the loop below.
outdir="$appdir/$out"

echo "packaging SysKit $version for $platforms"

# MyGo's toolchain is a dependency of this module, so it runs through the
# go command rather than needing a separate install.
#
# Updates are signed: mygo build reads the signing key from
# MYGO_UPDATER_PRIVATE_KEY (the release workflow's secret) and writes, next
# to each platform's installers, the update archive, its deltas and
# update-<platform>.json. Without the key it skips those files, so a local
# `make package` still works; a release must have it, which the workflow
# checks before it builds.
if ! go tool mygo build -platform "$platforms" "./$appdir"; then
	echo "package.sh: mygo build failed" >&2
	exit 1
fi

# The CLI travels with the app: one engine, two interfaces, and a person
# who installs the window usually wants the scriptable half too. Only the
# platforms asked for are touched: a build directory left by an earlier
# run must not gain a CLI it was not asked for.
IFS=',' read -r -a targets <<< "$platforms"

# The publishable files of this run alone: a leftover manifest or archive
# from an earlier version must not travel with this one.
dist="$root/dist"
rm -rf "$dist"
mkdir -p "$dist"

for target in "${targets[@]}"; do
	target="${target// /}"
	platform="${target//\//-}"
	dir="$outdir/$platform"
	if [[ ! -d "$dir" ]]; then
		echo "package.sh: MyGo wrote no $target under $outdir" >&2
		exit 1
	fi
	goos="${target%%/*}"
	goarch="${target##*/}"

	built="bin/syskit-${platform}"
	if [[ "$goarch" == "universal" ]]; then
		# A universal package carries both architectures of the CLI too, so
		# that the machine it installs on runs the one it has.
		CGO_ENABLED=0 GOOS="$goos" GOARCH=arm64 \
			go build -ldflags "-s -w -X main.version=$version" -o "$built.arm64" ./cmd/syskit
		CGO_ENABLED=0 GOOS="$goos" GOARCH=amd64 \
			go build -ldflags "-s -w -X main.version=$version" -o "$built.amd64" ./cmd/syskit
		lipo -create -output "$built" "$built.arm64" "$built.amd64"
		rm -f "$built.arm64" "$built.amd64"
	else
		CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
			go build -ldflags "-s -w -X main.version=$version" -o "$built" ./cmd/syskit
	fi

	# The Linux and Windows apps are themselves named syskit, and a file
	# called syskit would replace the desktop executable on a
	# case-insensitive filesystem (Windows; macOS by default).
	name="syskit-cli"
	[[ "$goos" == "windows" ]] && name="syskit-cli.exe"
	cp "$built" "${dir}/${name}"
	echo "  $platform: CLI at ${dir}/${name}"

	# The publishable files are copied under one name scheme, decided here
	# rather than in the workflow, so that `make package` writes the names
	# a release uploads and they can be read before the tag exists:
	# product, version, system, architecture, then the kind ("setup" for
	# the Windows installer). MyGo's own names vary in all three.
	for file in "$dir"/*; do
		[ -f "$file" ] || continue
		name=$(basename "$file")
		case "$name" in
			*.dmg)
				cp "$file" "$dist/syskit-$version-$platform.dmg" ;;
			*-setup-*.exe)
				cp "$file" "$dist/syskit-$version-$platform-setup.exe" ;;
			*.tar.gz)
				cp "$file" "$dist/syskit-$version-$platform.tar.gz" ;;
			*.deb)
				cp "$file" "$dist/syskit-$version-$platform.deb" ;;
			*.rpm)
				cp "$file" "$dist/syskit-$version-$platform.rpm" ;;
			syskit-cli|syskit-cli.exe)
				ext=""
				if [[ "$name" == *.exe ]]; then ext=".exe"; fi
				cp "$file" "$dist/syskit-cli-$version-$platform$ext" ;;
			update-*.json|*.delta)
				# The signed update manifest and the delta updates keep
				# the names mygo build gave them: an installed app reads
				# update-<platform>.json and the archives it names.
				cp "$file" "$dist/$name" ;;
		esac
	done

	# The release publishes exactly these kinds per platform, and its last
	# job refuses to publish a release that is missing one. Saying so here,
	# where the build is still on screen, beats discovering it after the
	# draft was uploaded with a hole in it.
	expect() {
		if [[ ! -f "$dist/$1" ]]; then
			echo "package.sh: $platform produced no $1${2:+ ($2)}" >&2
			exit 1
		fi
	}
	case "$goos" in
		darwin)
			expect "syskit-$version-$platform.dmg" "MyGo should write a disk image"
			# The macOS archive is the signed update build, which MyGo writes
			# only when the update key is present. Requiring it always broke
			# a local `make package`; a release, which must have the key,
			# still gets the archive checked here.
			if [[ -n "${MYGO_UPDATER_PRIVATE_KEY:-}" ]]; then
				expect "syskit-$version-$platform.tar.gz" "MyGo should write the signed update archive"
			fi
			;;
		windows)
			if [[ ! -f "$dist/syskit-$version-$platform-setup.exe" ]]; then
				echo "package.sh: $platform produced no installer: NSIS (makensis) is missing" >&2
				echo "hint: apt-get install nsis, or install NSIS on Windows, then package again" >&2
				exit 1
			fi
			# As on macOS, the archive is the signed update build and needs
			# the key; without one only a Linux archive is written.
			if [[ -n "${MYGO_UPDATER_PRIVATE_KEY:-}" ]]; then
				expect "syskit-$version-$platform.tar.gz" "MyGo should write the signed update archive"
			fi
			;;
		linux)
			expect "syskit-$version-$platform.deb" "MyGo should write a Debian package"
			expect "syskit-$version-$platform.rpm" "MyGo should write an RPM package"
			expect "syskit-$version-$platform.tar.gz" "MyGo should write an archive"
			;;
	esac
	cli_ext=""
	[[ "$goos" == "windows" ]] && cli_ext=".exe"
	expect "syskit-cli-$version-$platform$cli_ext" "the CLI should travel with the app"
	echo "  $platform: assets under $(basename "$dist")/"
done

echo "done: $outdir/<os>-<arch>/"
