#!/bin/sh
# Builds the add-on archive dist/homematic-mqtt-<version>.tar.gz
set -e
cd "$(dirname "$0")"
VERSION=$(cat VERSION)
OUT=dist/package
rm -rf $OUT
mkdir -p $OUT/bin $OUT/licenses
cp -R addon/. $OUT/
cp VERSION $OUT/

build() {
  CGO_ENABLED=0 GOOS=linux GOARCH=$1 GOARM=$2 go build -trimpath \
    -ldflags "-s -w -X main.version=$VERSION" -o "$OUT/bin/homematic-mqtt.$1" ./cmd/homematic-mqtt
}
build amd64 "" & A=$!
build arm64 "" & B=$!
build arm 7 & C=$!
wait $A; wait $B; wait $C

# Licenses of everything that is linked into the binary
cp LICENSE $OUT/licenses/homematic-mqtt.txt
cp "$(go env GOROOT)/LICENSE" $OUT/licenses/go.txt
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/homematic-mqtt | sort -u |
while read -r path dir; do
  for f in "$dir"/LICENSE* "$dir"/NOTICE* "$dir"/edl-v10; do
    [ -f "$f" ] && cp "$f" "$OUT/licenses/$(echo "$path" | tr / _)-$(basename "$f").txt"
  done
  :
done

chmod 755 $OUT/update_script $OUT/rc.d/* $OUT/www/config.cgi $OUT/bin/*
chmod 644 $OUT/licenses/* $OUT/etc/* $OUT/VERSION
tar --owner=root --group=root --sort=name --mode=go-w -C $OUT -czf "dist/homematic-mqtt-$VERSION.tar.gz" .
rm -rf $OUT
ls -l "dist/homematic-mqtt-$VERSION.tar.gz"
