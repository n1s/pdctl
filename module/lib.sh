#!/system/bin/sh
# Shared helpers for service.sh and ctl.sh. MODDIR must be set by the caller.

# The Magisk app runs action.sh with BusyBox standalone mode (a BusyBox-only
# PATH) and init runs service.sh with a minimal one, so pin a known-good PATH.
PATH=/system/bin:/system/xbin:/data/adb/magisk:/data/adb/ksu/bin:$PATH
export PATH

LOGDIR=/data/adb/pdctl
CONF=$LOGDIR/config
BASELINE=$LOGDIR/baseline.0
SLOT=0
CC_KEYS="carrier_volte_available_bool carrier_volte_provisioned_bool carrier_volte_provisioning_required_bool enhanced_4g_lte_on_by_default_bool hide_enhanced_4g_lte_bool"

mkdir -p "$LOGDIR" 2>/dev/null

log() {
  echo "$(date +%Y-%m-%dT%H:%M:%S) $*" >> "$LOGDIR/boot.log"
  if [ "$(wc -c < "$LOGDIR/boot.log" 2>/dev/null || echo 0)" -gt 200000 ]; then
    tail -500 "$LOGDIR/boot.log" > "$LOGDIR/boot.log.tmp" && mv "$LOGDIR/boot.log.tmp" "$LOGDIR/boot.log"
  fi
}

conf_get() { [ -f "$CONF" ] && sed -n "s/^$1=//p" "$CONF" | tail -1; }

conf_set() {
  key=$1; val=$2
  [ -f "$CONF" ] || : > "$CONF"
  if grep -q "^$key=" "$CONF" 2>/dev/null; then
    sed -i "s|^$key=.*|$key=$val|" "$CONF"
  else
    echo "$key=$val" >> "$CONF"
  fi
}

# Binaries under the module dir are not executable in the module SELinux
# domain, so use the system overlay, else a copy with a data-file context.
resolve_pdctl() {
  if [ -x /system/bin/pdctl ]; then echo /system/bin/pdctl; return; fi
  if [ ! -x /data/local/tmp/pdctl ]; then
    cp "$MODDIR/bin/pdctl" /data/local/tmp/pdctl 2>/dev/null
    chmod 755 /data/local/tmp/pdctl 2>/dev/null
  fi
  echo /data/local/tmp/pdctl
}

cc_get() {
  v=$(cmd phone cc get-value -s "$SLOT" "$1" 2>&1 | tail -1 | awk '{print $NF}')
  [ -z "$v" ] && v=null
  echo "$v"
}

# Record the values as they were before this module ever wrote anything.
# Idempotent: only the first call wins, so a later change cannot overwrite
# the true original state.
save_baseline() {
  [ -f "$BASELINE" ] && return 0
  PDCTL=$(resolve_pdctl)
  {
    echo "# captured $(date +%Y-%m-%dT%H:%M:%S) by $(basename "$MODDIR") $("$PDCTL" version 2>&1)"
    echo "slot=$SLOT"
    for k in $CC_KEYS; do
      echo "cc.$k=$(cc_get "$k")"
    done
    echo "pdc.active=$("$PDCTL" sel 2>/dev/null | awk '{print $NF}')"
  } > "$BASELINE" 2>/dev/null
  log "baseline captured -> $BASELINE"
}

baseline_get() { [ -f "$BASELINE" ] && sed -n "s/^$1=//p" "$BASELINE" | tail -1; }

apply_cc() {
  key=$1; want=$2
  have=$(cc_get "$key")
  if [ "$have" = "$want" ]; then
    echo "  $key already $want"
    log "cc $key already $want"
    return 0
  fi
  if cmd phone cc set-value -s "$SLOT" -p "$key" "$want" >/dev/null 2>&1; then
    echo "  $key $have -> $want"
    log "cc $key $have -> $want"
  else
    echo "  $key FAILED ($have -> $want)"
    log "cc $key FAILED ($have -> $want)"
    return 1
  fi
}

apply_carrier() {
  save_baseline
  apply_cc carrier_volte_available_bool true
  apply_cc carrier_volte_provisioned_bool true
  apply_cc carrier_volte_provisioning_required_bool false
  apply_cc enhanced_4g_lte_on_by_default_bool true
  apply_cc hide_enhanced_4g_lte_bool false
}

# Put every carrier key back to the recorded value, or clear the override
# entirely if the key had no value before. Does not touch the PDC profile.
restore_carrier() {
  if [ ! -f "$BASELINE" ]; then
    echo "no baseline recorded, nothing to restore"
    return 1
  fi
  echo "restoring from $BASELINE"
  for k in $CC_KEYS; do
    want=$(baseline_get "cc.$k")
    have=$(cc_get "$k")
    if [ "$want" = "$have" ]; then
      echo "  $k already $want"
      continue
    fi
    if [ "$want" = "null" ] || [ -z "$want" ]; then
      if cmd phone cc set-value -s "$SLOT" -p "$k" >/dev/null 2>&1; then
        echo "  $k $have -> (override cleared)"
        log "restore $k $have -> null"
      else
        echo "  $k FAILED to clear"
      fi
    elif cmd phone cc set-value -s "$SLOT" -p "$k" "$want" >/dev/null 2>&1; then
      echo "  $k $have -> $want"
      log "restore $k $have -> $want"
    else
      echo "  $k FAILED ($have -> $want)"
    fi
  done
}
