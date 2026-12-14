#!/system/bin/sh
# User-facing control. Works on Magisk and KernelSU:
#   su -c 'sh /data/adb/modules/pdctl/ctl.sh status'
MODDIR=${0%/*}
. "$MODDIR/lib.sh"
PDCTL=$(resolve_pdctl)

show_status() {
  echo "pdctl module"
  echo "  context:      $(id | sed 's/.*context=//')"
  echo "  binary:       $PDCTL ($("$PDCTL" version 2>&1))"
  echo "  baseline:     $([ -f "$BASELINE" ] && echo "saved ($(sed -n '1p' "$BASELINE" | sed 's/^# //'))" || echo "not yet captured")"
  echo "  carrier_conf: $(conf_get carrier_config | grep . || echo 0)  (1 = re-apply at boot)"
  echo "  pdc_assert:   $(conf_get pdc_assert | grep . || echo 0)"
  echo "  pdc_target:   $(conf_get pdc_target_id | grep . || echo none)"
  echo
  echo "modem:"
  echo "  $("$PDCTL" sel 2>&1)"
  echo
  echo "framework:"
  for k in $CC_KEYS; do
    printf "  %-40s %s\n" "$k" "$(cc_get "$k")"
  done
}

case "$1" in
  status) show_status ;;
  baseline)
    if [ -f "$BASELINE" ]; then
      echo "baseline already captured, showing it:"; cat "$BASELINE"
    else
      save_baseline; cat "$BASELINE"
    fi
    ;;
  carrier)
    case "$2" in
      on)
        conf_set carrier_config 1
        echo "boot-time re-apply: enabled"
        apply_carrier
        echo
        echo "if VoLTE does not come up, reboot once."
        ;;
      off)
        conf_set carrier_config 0
        echo "boot-time re-apply: disabled (current values untouched; use 'restore' to revert)"
        ;;
      *) echo "usage: ctl.sh carrier on|off" ;;
    esac
    ;;
  restore)
    conf_set carrier_config 0
    conf_set pdc_assert 0
    restore_carrier
    want=$(baseline_get pdc.active)
    if [ -n "$want" ]; then
      have=$("$PDCTL" sel 2>/dev/null | awk '{print $NF}')
      if [ "$have" = "$want" ]; then
        echo "  modem profile already $want"
      else
        echo "  modem profile $have -> $want"
        "$PDCTL" activate "$want" >/dev/null 2>&1 || echo "  activate FAILED"
        echo "  reboot required: activation applies at modem start."
      fi
    fi
    echo
    echo "automation disabled and original values restored."
    ;;
  target)
    case "$2" in
      ""|none)
        conf_set pdc_assert 0; conf_set pdc_target_id ""
        echo "pdc assert disabled"
        ;;
      *)
        id=$(echo "$2" | tr -d ' :-' | tr 'a-f' 'A-F')
        if [ ${#id} -ne 40 ]; then echo "config id must be 40 hex chars"; exit 1; fi
        save_baseline
        conf_set pdc_assert 1; conf_set pdc_target_id "$id"
        echo "pdc assert set to $id"
        active=$("$PDCTL" sel 2>/dev/null | awk '{print $NF}')
        if [ "$active" = "$id" ]; then
          echo "already active, nothing to do"
        else
          "$PDCTL" activate "$id" 2>&1 | tail -1
          echo "reboot required: activation applies at modem start."
        fi
        ;;
    esac
    ;;
  log) tail -"${2:-25}" "$LOGDIR/boot.log" ;;
  *)
    echo "usage: ctl.sh <status|baseline|carrier on|off|target <id>|none|restore|log [n]>"
    ;;
esac
