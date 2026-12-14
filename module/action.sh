#!/system/bin/sh
# Entry point for the Magisk app "Action" button and the KernelSU action button.
# Both may run with a BusyBox-only PATH, so avoid external commands here and
# let lib.sh pin PATH for everything downstream.
MODDIR=${0%/*}
exec /system/bin/sh "$MODDIR/ctl.sh" status
