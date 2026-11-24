#!/bin/sh
# Export the installed core and geodata for its short-lived config compiler.
# This script never starts an additional Xray server.
set -eu
container=${1:-remnawave-node}
destination=${2:-.runtime}
mkdir -p "$destination"
chmod 755 "$destination"
for entry in xray geoip.dat geosite.dat ca-certificates.crt; do
 case "$entry" in
  xray) source=/usr/local/bin/xray ;;
  geoip.dat|geosite.dat) source=/usr/local/share/xray/$entry ;;
  *) source=/etc/ssl/certs/ca-certificates.crt ;;
 esac
 temporary="$destination/.$entry.tmp"
 docker cp "$container:$source" "$temporary"
 chmod 644 "$temporary"
 if [ "$entry" = xray ]; then chmod 755 "$temporary"; fi
 mv "$temporary" "$destination/$entry"
done
printf '%s\n' 'Installed Xray compiler and assets exported; no server was started.'
