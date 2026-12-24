#!/bin/bash
# Builds the version named in update.go and writes latest.json, which the app reads.
set -e
V=$(grep -oP 'var version = "\K[^"]+' update.go); F=MIKU-Bee-$V.exe
sed -i -E "s/(FILEVERSION|PRODUCTVERSION) .*/\1 ${V//./,},0/; s/(\"FileVersion\", )\"[^\"]*\"/\1\"$V\"/" app.rc
x86_64-w64-mingw32-windres app.rc -O coff -o rsrc_windows_amd64.syso
rm -f MIKU-Bee-*.exe
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -s -w" -o "$F" .
printf '{"version":"%s","file":"%s","sha256":"%s","size":%s,"notes":"%s"}\n' "$V" "$F" "$(sha256sum "$F" | cut -d' ' -f1)" "$(stat -c%s "$F")" "$1" > latest.json
cat latest.json
