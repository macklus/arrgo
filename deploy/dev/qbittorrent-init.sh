#!/bin/bash
# Test stack only: let arrgo use the qBittorrent API from the compose network without the
# random first-run password. Never use this on a real installation.
CONF=/config/qBittorrent/qBittorrent.conf
mkdir -p /config/qBittorrent
[ -f "$CONF" ] || cp /defaults/qBittorrent.conf "$CONF"
grep -q '^WebUI\\AuthSubnetWhitelistEnabled=true' "$CONF" && exit 0
sed -i -e '/^WebUI\\AuthSubnetWhitelist/d' -e '/^WebUI\\LocalHostAuth/d' -e '/^WebUI\\HostHeaderValidation/d' \
  -e '/^WebUI\\CSRFProtection/d' -e '/^Downloads\\SavePath/d' "$CONF"
grep -q '^\[Preferences\]' "$CONF" || printf '\n[Preferences]\n' >> "$CONF"
sed -i '/^\[Preferences\]/a WebUI\\AuthSubnetWhitelistEnabled=true\nWebUI\\AuthSubnetWhitelist=10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 127.0.0.0/8\nWebUI\\LocalHostAuth=false\nWebUI\\HostHeaderValidation=false\nWebUI\\CSRFProtection=false\nDownloads\\SavePath=/data/downloads/torrent/' "$CONF"
grep -q '^\[LegalNotice\]' "$CONF" || printf '\n[LegalNotice]\nAccepted=true\n' >> "$CONF"
echo "[arrgo] qBittorrent API open to private networks (test stack)"
