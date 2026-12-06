#!/bin/bash
# Test stack only: let arrgo use the qBittorrent API from the compose network without the
# random first-run password. Never use this on a real installation.
# qBittorrent 4.x keeps WebUI settings as "WebUI\Key" under [Preferences]; 5.x under [WebUI].
CONF=/config/qBittorrent/qBittorrent.conf
mkdir -p /config/qBittorrent
[ -f "$CONF" ] || cp /defaults/qBittorrent.conf "$CONF"
grep -q '^# arrgo-test-stack' "$CONF" && exit 0
sed -i -e '/^WebUI\\AuthSubnetWhitelist/d' -e '/^WebUI\\LocalHostAuth/d' -e '/^WebUI\\HostHeaderValidation/d' \
  -e '/^WebUI\\CSRFProtection/d' -e '/^Downloads\\SavePath/d' \
  -e '/^AuthSubnetWhitelist/d' -e '/^LocalHostAuth/d' -e '/^HostHeaderValidation/d' -e '/^CSRFProtection/d' "$CONF"
grep -q '^\[Preferences\]' "$CONF" || printf '\n[Preferences]\n' >> "$CONF"
grep -q '^\[WebUI\]' "$CONF" || printf '\n[WebUI]\n' >> "$CONF"
NETS='10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 127.0.0.0/8'
sed -i "/^\[Preferences\]/a WebUI\\\\AuthSubnetWhitelistEnabled=true\nWebUI\\\\AuthSubnetWhitelist=$NETS\nWebUI\\\\LocalHostAuth=false\nWebUI\\\\HostHeaderValidation=false\nWebUI\\\\CSRFProtection=false\nDownloads\\\\SavePath=/data/downloads/torrent/" "$CONF"
sed -i "/^\[WebUI\]/a AuthSubnetWhitelistEnabled=true\nAuthSubnetWhitelist=$NETS\nLocalHostAuth=false\nHostHeaderValidation=false\nCSRFProtection=false" "$CONF"
grep -q '^\[LegalNotice\]' "$CONF" || printf '\n[LegalNotice]\nAccepted=true\n' >> "$CONF"
sed -i '1i # arrgo-test-stack' "$CONF"
echo "[arrgo] qBittorrent API open to private networks (test stack)"
