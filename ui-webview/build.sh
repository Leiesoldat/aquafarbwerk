#!/usr/bin/env bash
# Builds aquapx-settings (the webview settings window). Run inside the Fedora distrobox, which
# needs: sudo dnf install golang gcc-c++ webkit2gtk4.1-devel gtk3-devel
set -euo pipefail
cd "$(dirname "$0")"
cp ../ui/index.html page.html # the CoolerControl page, embedded unchanged

# webview_go asks pkg-config for webkit2gtk-4.0, which current distributions no longer ship;
# 4.1 has the same API (it only moves to libsoup 3). Point the old name at 4.1 if needed.
if ! pkg-config --exists webkit2gtk-4.0 && pkg-config --exists webkit2gtk-4.1; then
	mkdir -p pkgconfig
	cat >pkgconfig/webkit2gtk-4.0.pc <<'PC'
Name: webkit2gtk-4.0
Description: Alias for webkit2gtk-4.1 (same API), for webview_go
Version: 2.0
Requires: webkit2gtk-4.1
PC
	export PKG_CONFIG_PATH="$PWD/pkgconfig${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
fi

go get github.com/webview/webview_go@latest
go mod tidy
go build -o aquapx-settings .
echo "built $(pwd)/aquapx-settings"
