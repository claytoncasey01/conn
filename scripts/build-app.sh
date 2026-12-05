#!/bin/sh
set -eu

bundle_identifier=io.github.claytoncasey01.conn

docktile_class=ConnDockTile_$(printf '%s' "$bundle_identifier" | tr -c 'A-Za-z0-9' '_')

# Go 1.27 sets the macOS floor.
macos_minimum=13.0

out=${1:?usage: scripts/build-app.sh <out-folder>}

if [ "$(uname -s)" != Darwin ]; then
	echo "build-app: this builds a macOS app and needs a Mac (uname -s is $(uname -s))" >&2
	exit 1
fi

if [ ! -f dist/index.html ]; then
	echo "build-app: dist/index.html is missing: run bun run build first" >&2
	exit 1
fi

bundle_version() {
	core=$(tr -d '[:space:]' <VERSION)
	core=${core#v}
	core=${core%%+*}
	core=${core%%-*}
	if printf '%s\n' "$core" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
		echo "$core"
	else
		echo 0.0.0
	fi
}

# cgo is switched on explicitly because Go switches it off when GOARCH differs from the host.
build_arch() {
	arch=$1
	MACOSX_DEPLOYMENT_TARGET=$macos_minimum CGO_ENABLED=1 \
		CGO_CFLAGS=-mmacosx-version-min=$macos_minimum \
		CGO_LDFLAGS=-mmacosx-version-min=$macos_minimum \
		GOOS=darwin GOARCH=$arch \
		go build -trimpath -ldflags='-s -w' -o "$scratch/conn-app-$arch" ./cmd/conn-app
}

build_docktile() {
	plugin=$1/Contents/PlugIns/ConnDockTile.docktileplugin
	mkdir -p "$plugin/Contents/MacOS"
	clang -bundle -fobjc-arc -O2 -arch arm64 -arch x86_64 \
		-mmacosx-version-min=$macos_minimum -framework Cocoa \
		-DCONN_DOCKTILE_CLASS="$docktile_class" \
		-o "$plugin/Contents/MacOS/ConnDockTile" cmd/conn-app/docktile/ConnDockTile.m
	fill_plist cmd/conn-app/docktile/Info.plist.tmpl >"$plugin/Contents/Info.plist"
	plutil -lint "$plugin/Contents/Info.plist" >/dev/null
}

fill_plist() {
	sed -e "s|@IDENTIFIER@|$bundle_identifier|" \
		-e "s|@DOCKTILE_CLASS@|$docktile_class|" \
		-e "s|@MACOS_MINIMUM@|$macos_minimum|" \
		-e "s|@VERSION@|$(bundle_version)|" \
		"$1"
}

mkdir -p "$out"
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT

build_arch arm64
build_arch amd64

app=$scratch/Conn.app
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
lipo -create -output "$app/Contents/MacOS/conn-app" \
	"$scratch/conn-app-arm64" "$scratch/conn-app-amd64"
fill_plist scripts/Info.plist.tmpl >"$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist" >/dev/null
build_docktile "$app"
cp assets/app/Conn.icns "$app/Contents/Resources/Conn.icns"

# Extended attributes would make ditto store ._ files, which break the signature seal.
xattr -cr "$app"
codesign --force --deep --sign - "$app"

ditto -c -k --keepParent --norsrc --noextattr --noqtn "$app" "$scratch/Conn_darwin_universal.zip"
cp "$scratch/Conn_darwin_universal.zip" "$out/Conn_darwin_universal.zip"

cd "$out"
shasum -a 256 Conn_darwin_universal.zip >checksums-app.txt
