#!/bin/sh
set -eu

app=${1:?usage: scripts/check-app.sh <path-to-Conn.app>}
program=$app/Contents/MacOS/conn-app

codesign --verify --deep --strict "$app"

archs=$(lipo -archs "$program")
echo "archs: $archs"
case "$archs" in
*x86_64*) ;;
*)
	echo "no x86_64 slice" >&2
	exit 1
	;;
esac
case "$archs" in
*arm64*) ;;
*)
	echo "no arm64 slice" >&2
	exit 1
	;;
esac

plugin_archs=$(lipo -archs "$app/Contents/PlugIns/ConnDockTile.docktileplugin/Contents/MacOS/ConnDockTile")
echo "Dock tile plug-in archs: $plugin_archs"
case "$plugin_archs" in
*x86_64*arm64* | *arm64*x86_64*) ;;
*)
	echo "the Dock tile plug-in does not hold both x86_64 and arm64" >&2
	exit 1
	;;
esac

plugin_contents=$app/Contents/PlugIns/ConnDockTile.docktileplugin/Contents
plugin_class=$(plutil -extract NSPrincipalClass raw "$plugin_contents/Info.plist")
echo "Dock tile plug-in class: $plugin_class"
if ! nm -gU "$plugin_contents/MacOS/ConnDockTile" | grep -q "_OBJC_CLASS_\$_$plugin_class\$"; then
	echo "the Dock tile plug-in does not define its principal class $plugin_class" >&2
	exit 1
fi

# --print-env answers before any window code runs, so no display is needed.
# The markers begin with a NUL byte, so only the end marker is searched for.
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT

"$program" --print-env >"$scratch/env.out"
tr -d '\0' <"$scratch/env.out" | grep -q CONN-ENV-END
