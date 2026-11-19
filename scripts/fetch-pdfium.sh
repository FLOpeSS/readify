#!/usr/bin/env bash
# Downloads a prebuilt PDFium (github.com/bblanchon/pdfium-binaries) into
# third_party/pdfium and writes the pkg-config file go-pdfium needs.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
dest="$root/third_party/pdfium"
case "$(uname -s)-$(uname -m)" in
  Linux-x86_64)  asset=pdfium-linux-x64.tgz ;;
  Linux-aarch64) asset=pdfium-linux-arm64.tgz ;;
  Darwin-arm64)  asset=pdfium-mac-arm64.tgz ;;
  Darwin-x86_64) asset=pdfium-mac-x64.tgz ;;
  *) echo "unsupported platform: $(uname -s)-$(uname -m)" >&2; exit 1 ;;
esac
mkdir -p "$dest"
curl -fsSL "https://github.com/bblanchon/pdfium-binaries/releases/latest/download/$asset" | tar xz -C "$dest"
cat > "$dest/pdfium.pc" <<PC
prefix=$dest
libdir=\${prefix}/lib
includedir=\${prefix}/include

Name: PDFium
Description: PDFium
Version: $(sed -n 's/^BUILD=//p' "$dest/VERSION")
Libs: -L\${libdir} -lpdfium -Wl,-rpath,\${libdir}
Cflags: -I\${includedir}
PC
echo "PDFium $(sed -n 's/^BUILD=//p' "$dest/VERSION") installed in $dest"
