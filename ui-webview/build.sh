#!/usr/bin/env bash
# Builds aquapx-settings (the webview settings window). Run inside the Fedora distrobox, which
# needs: sudo dnf install golang gcc webkit2gtk4.1-devel gtk3-devel
set -euo pipefail
cd "$(dirname "$0")"
cp ../ui/index.html page.html # the CoolerControl page, embedded unchanged
go get github.com/webview/webview_go@latest
go mod tidy
go build -o aquapx-settings .
echo "built $(pwd)/aquapx-settings"
