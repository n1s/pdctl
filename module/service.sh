#!/system/bin/sh
# Late-start script: must never block or delay boot.
MODDIR=${0%/*}
. "$MODDIR/lib.sh"

waited=0
while [ "$(getprop sys.boot_completed)" != "1" ]; do
  sleep 2
  waited=$((waited + 2))
  if [ "$waited" -ge 180 ]; then
    log "boot_completed timeout after ${waited}s, giving up"
    exit 0
  fi
done

PDCTL=$(resolve_pdctl)
log "=== boot (waited ${waited}s, ctx $(id | sed 's/.*context=//')) ==="
log "pdctl $("$PDCTL" version 2>&1) via $PDCTL"
log "active: $("$PDCTL" sel 2>&1)"

if [ "$(conf_get carrier_config)" = "1" ]; then
  log "carrier_config=1, applying"
  apply_carrier >/dev/null
else
  log "carrier_config off"
fi

target=$(conf_get pdc_target_id)
if [ "$(conf_get pdc_assert)" = "1" ] && [ -n "$target" ]; then
  active=$("$PDCTL" sel 2>/dev/null | awk '{print $NF}')
  if [ "$active" = "$target" ]; then
    log "pdc_assert: already $target"
  else
    log "pdc_assert: $active -> $target (reboot required)"
    "$PDCTL" activate "$target" >/dev/null 2>&1 || log "pdc_assert activate FAILED"
  fi
fi
log "=== done ==="
