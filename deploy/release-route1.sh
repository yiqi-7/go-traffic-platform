#!/usr/bin/env bash
set -euo pipefail
release_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
cd "$release_dir"
sha256sum -c SHA256SUMS
chmod 0755 "$release_dir/server"
original_sub2api_pid=$(systemctl show sub2api --property=MainPID --value)
preview_unit=go-traffic-route1-preview
published=0
backup_dir=''
cleanup_preview() { systemctl stop "$preview_unit" >/dev/null 2>&1 || true; }
trap cleanup_preview EXIT
rollback() {
  result=$?
  trap - ERR
  set +e
  if [ "$published" = 1 ]; then
    printf 'acceptance failed; restoring %s\n' "$backup_dir" >&2
    systemctl stop go-traffic-platform
    install -m 0755 "$backup_dir/server" /opt/go-traffic-platform/server
    if [ -f "$backup_dir/go-traffic-platform.service.d/regions.conf" ]; then
      cp -a "$backup_dir/go-traffic-platform.service.d/regions.conf" /etc/systemd/system/go-traffic-platform.service.d/regions.conf
    else
      rm -f -- /etc/systemd/system/go-traffic-platform.service.d/regions.conf
    fi
    cp "$backup_dir/state.db" /var/lib/go-traffic-platform/state.db
    chown www-data:www-data /var/lib/go-traffic-platform/state.db
    tar -xzf "$backup_dir/frontend.tgz" -C /var/www
    systemctl daemon-reload
    systemctl start go-traffic-platform
  fi
  exit "$result"
}
trap rollback ERR
systemd-run --unit="$preview_unit" --collect --quiet \
  --property=User=www-data --property=Group=www-data \
  --property=RuntimeDirectory=go-traffic-route1-preview \
  --setenv=LISTEN_ADDR=127.0.0.1:18081 \
  --setenv=STATE_PATH=/run/go-traffic-route1-preview/state.db \
  --setenv=DEMO_DATA=false --setenv=DIGITRAFFIC_SOURCE_ENABLED=true \
  --setenv=DIGITRAFFIC_STATION_IDS=23014,23015,23007,23008,23011,23131,23435,23237,23825,23901,20002,21404,23533,23184,23503 \
  --setenv=DIGITRAFFIC_HISTORY_ENABLED=false \
  "$release_dir/server"
python3 verify-regions.py http://127.0.0.1:18081 180
cleanup_preview

backup_dir=/var/backups/traffic-platform/route1-$(date -u +%Y%m%d-%H%M%S)
install -d -m 0700 "$backup_dir"
cp -a /opt/go-traffic-platform/server "$backup_dir/server"
cp -a /etc/systemd/system/go-traffic-platform.service "$backup_dir/"
if [ -d /etc/systemd/system/go-traffic-platform.service.d ]; then
  cp -a /etc/systemd/system/go-traffic-platform.service.d "$backup_dir/"
fi
tar -czf "$backup_dir/frontend.tgz" -C /var/www traffic-platform
python3 - "$backup_dir/state.db" <<'PY'
import sqlite3, sys
source = sqlite3.connect('file:/var/lib/go-traffic-platform/state.db?mode=ro', uri=True)
destination = sqlite3.connect(sys.argv[1])
with destination:
    source.backup(destination)
assert destination.execute('PRAGMA integrity_check').fetchone()[0] == 'ok'
destination.close()
source.close()
PY
printf '%s\n' "$original_sub2api_pid" > "$backup_dir/sub2api.pid"
printf 'backup: %s\n' "$backup_dir"
published=1
install -m 0755 server /opt/go-traffic-platform/server.next
mv -f /opt/go-traffic-platform/server.next /opt/go-traffic-platform/server
mkdir -p /etc/systemd/system/go-traffic-platform.service.d
install -m 0644 go-traffic-platform-regions.conf /etc/systemd/system/go-traffic-platform.service.d/regions.conf
cp -a dist/. /var/www/traffic-platform/
chown -R www-data:www-data /var/www/traffic-platform
systemctl daemon-reload
systemctl restart go-traffic-platform
python3 verify-regions.py http://127.0.0.1:8081 240
systemctl is-active go-traffic-platform nginx sub2api
test "$(systemctl show sub2api --property=MainPID --value)" = "$original_sub2api_pid"
sha256sum /opt/go-traffic-platform/server
printf 'deployed revision: '
cat REVISION
printf 'release successful; backup: %s\n' "$backup_dir"
