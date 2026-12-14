#!/system/bin/sh
MODDIR=${0%/*}
echo "context: $(id)"
echo "version: $("$MODDIR/bin/pdctl" version 2>&1)"
echo "sel:     $("$MODDIR/bin/pdctl" sel 2>&1)"
echo "list:"
"$MODDIR/bin/pdctl" list 2>&1 | head -5
echo "cc:"
cmd phone cc get-value -s 0 enhanced_4g_lte_on_by_default_bool 2>&1 | tail -1
echo "log:"
tail -20 /data/adb/pdctl/boot.log 2>&1
