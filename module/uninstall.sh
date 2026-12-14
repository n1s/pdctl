#!/system/bin/sh
# Runs when Magisk/KernelSU removes the module. Timing is not guaranteed and
# /sdcard is often not mounted yet, so nothing here may assume external
# storage or a running system server.
BASELINE=/data/adb/pdctl/baseline.0
KEEP=/data/adb/pdctl-baseline.txt
DEFER=/data/adb/service.d/pdctl-restore.sh
LOG=/data/adb/pdctl-restore.log
CC_KEYS="carrier_volte_available_bool carrier_volte_provisioned_bool carrier_volte_provisioning_required_bool enhanced_4g_lte_on_by_default_bool hide_enhanced_4g_lte_bool"

baseline_get() { [ -f "$BASELINE" ] && sed -n "s/^$1=//p" "$BASELINE" | tail -1; }

# 1. keep a copy of the recorded original values somewhere that outlives the
#    module and does not depend on /sdcard being mounted
if [ -f "$BASELINE" ]; then
  cp "$BASELINE" "$KEEP" 2>/dev/null

  # 2. always defer the restore to late boot: at uninstall time the system
  #    server (and therefore `cmd`) may not exist yet. service.d survives
  #    module removal.
  mkdir -p /data/adb/service.d 2>/dev/null
  {
    echo '#!/system/bin/sh'
    echo '# written by pdctl uninstall: restores carrier config once the system is up'
    echo "LOG=$LOG"
    echo 'i=0'
    echo 'while [ "$(getprop sys.boot_completed)" != "1" ]; do sleep 2; i=$((i+2)); [ $i -ge 180 ] && exit 0; done'
    echo "echo \"\$(date +%Y-%m-%dT%H:%M:%S) pdctl uninstall: restoring from $KEEP\" >> \"\$LOG\""
    for k in $CC_KEYS; do
      want=$(baseline_get "cc.$k")
      [ -z "$want" ] && continue
      if [ "$want" = "null" ]; then
        echo "cmd phone cc set-value -s 0 -p $k >/dev/null 2>&1 && echo '  cleared $k' >> \"\$LOG\""
      else
        echo "cmd phone cc set-value -s 0 -p $k $want >/dev/null 2>&1 && echo '  $k=$want' >> \"\$LOG\""
      fi
    done
    active=$(baseline_get pdc.active)
    [ -n "$active" ] && echo "/system/bin/pdctl activate $active >/dev/null 2>&1 && echo '  modem profile $active (reboot to apply)' >> \"\$LOG\""
    echo 'rm -f "$0"'
  } > "$DEFER" 2>/dev/null
  chmod 755 "$DEFER" 2>/dev/null
fi

rm -f /data/local/tmp/pdctl
rm -rf /data/adb/pdctl
