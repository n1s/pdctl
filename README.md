# pdctl — on-device modem PDC control over QRTR

Reads and writes the modem's Persistent Device Configuration (PDC) store from
the phone itself. No laptop, no diag cable, no QPST, no `qmi-proxy`, no libqmi.

It exists to fix one thing: **VoLTE / IMS on Qualcomm phones running
LineageOS.**

## The problem it solves

OxygenOS has a way in: **EngineerMode** and **LogKit**, reached with `*#804#`.
Neither is part of the ROM image — they circulate as separate APKs that you
sideload, they are built against OOS framework bits, and they do not work on
LineageOS. So on a custom ROM there has been no way to switch the modem profile
without a Windows PC and Qualcomm's QPST.

`pdctl` replaces that route with a command-line tool that runs on the phone.

## When this helps

- **A phone used outside the market it was sold for** — imported, relocated or
  on a long stay — where the modem firmware has no MCFG profile for the local
  carrier, so it falls back to a generic profile with VoLTE disabled.
- **Carriers the OEM never certified**: MVNOs, regional operators, anything
  absent from the ~170 operator profiles baked into the firmware.
- **Any case where the carrier does support VoLTE and has provisioned the
  line**, but the modem still answers `VoPS not supported`.

The symptom is always the same: calls drop to 2G/3G, data dies mid-call, and
`mVopsSupport` sits at `3` (NOT_SUPPORTED) no matter what the framework is
told.

## Why calls fall back to 3G

VoLTE needs two independent gates open:

1. **Modem** — the active MCFG profile must advertise IMS voice. On a generic
   profile the modem tells the network it has no IMS voice, the network
   answers `VoPS not supported`, and every call falls back to 2G/3G with data
   dropping mid-call.
2. **Framework** — the carrier config must allow VoLTE
   (`carrier_volte_available_bool`, `enhanced_4g_lte_on_by_default_bool`).

`pdctl` covers gate 1. Gate 2 is a carrier-config override, run once from a
root shell — see [Closing gate 2](#closing-gate-2--carrier-config) below.

## Install as a module (recommended)

The simplest route is the **Magisk / KernelSU module** published with every
release — `pdctl-magisk-ksu-vX.Y.Z.zip` on the
[releases page](https://github.com/n1s/pdctl/releases).

Download the zip straight to your phone, then install it:

- **Magisk app** → Modules → *Install from storage* → pick the zip
- **KernelSU app** → Modules → install button → pick the zip
- or tap the zip in your file manager and choose Magisk / KernelSU to open it

No computer or cable needed.

The module records your carrier-config values before changing anything, so
`restore` — or uninstalling — puts them back.

Module commands (run in a terminal app on the phone):
```bash
su -c 'sh /data/adb/modules/pdctl/ctl.sh status'      # what is set right now
su -c 'sh /data/adb/modules/pdctl/ctl.sh carrier on'  # keep the config applied
su -c 'sh /data/adb/modules/pdctl/ctl.sh restore'     # back to the original values
```

## Manual install

```bash
./build.sh
adb push pdctl /data/local/tmp/pdctl
adb shell chmod 755 /data/local/tmp/pdctl

# 1. what is loaded, and what is active?
adb shell su -c '/data/local/tmp/pdctl list'
adb shell su -c '/data/local/tmp/pdctl sel'

# 2. activate a VoLTE-capable profile (any id from the list), then reboot
adb shell su -c '/data/local/tmp/pdctl activate 7F4C45933B05956A51F792B7233D7579DFFEE8D0'
adb reboot
```

Config ids are the SHA-1 of the MBN file, so they are stable and comparable
across devices. To go back:

```bash
adb shell su -c '/data/local/tmp/pdctl activate ACC3DB7833403618F2D9221F043A3F516E0FD3B1'
adb reboot
```

`ACC3DB78…3C51` is the generic `Common-Commercial` profile — the stock
fallback, no VoLTE. `7F4C4593…E8D0` is `Proximus_VoLTE`, the example profile
used for testing; pick whichever VoLTE profile exists on your device.

## Verify it worked

Place a call from another phone and watch the phone during it.

**The blunt test — does coverage drop?** If the status bar falls back to
3G/H+ when the call connects, or mobile data dies mid-call, you are still on
CSFB and VoLTE is not active. If it stays on LTE/5G and data keeps flowing,
VoLTE is working.

**The precise test — IMS status.**

1. Dial `*#*#4636#*#*` to open the testing menu
2. **Phone information**
3. Scroll to **IMS Service Status**

If your dialer blocks `*#*#4636#*#*`, the same screen opens from a shell:

```bash
adb shell am start -n 'com.android.settings/.Settings$TestingSettingsActivity'
```

Expect `IMS Registration: Registered`, a populated `IMS Provider`, and VoLTE
shown as available. If it says `Not registered`, or IMS is absent entirely,
the modem or the carrier config is still not lined up.

**From a shell**, the network's view:

```bash
adb shell dumpsys telephony.registry | grep -oE "mVopsSupport = [0-9]"
# 2 = SUPPORTED (good), 3 = NOT_SUPPORTED (still CSFB)
```

## Commands

| Command | Effect |
|---|---|
| `list` | list software configs in the PDC store (read-only) |
| `sel` | print the active software config id (read-only) |
| `nodes` | enumerate QRTR services, marking PDC (read-only) |
| `probe` | raw QRTR self-test with packet dump (read-only) |
| `activate <id>` | select and activate a config (write, reboot to apply) |
| `delete <id>` | remove a config from the store (write) |
| `load <file.mbn>` | chunked MBN upload, id = SHA-1 of the file (write) |
| `version` | print the build version |

## The store holds 25 configs

Loading a 26th evicts one, and a deleted slot is repopulated from firmware —
not necessarily with what you removed. To swap a profile, `delete` then `load`
in one sequence and re-check. Details in [PROTOCOL.md](PROTOCOL.md).

## Closing gate 2 — carrier config

The modem half alone is not always enough. When the carrier has no entry in
the framework's carrier-config table, every key falls back to the AOSP default,
which is deliberately pessimistic. On a rooted LineageOS build:

```bash
adb root

# allow VoLTE for this subscription (slot 0)
adb shell cmd phone cc set-value -s 0 -p carrier_volte_available_bool true
adb shell cmd phone cc set-value -s 0 -p carrier_volte_provisioned_bool true
adb shell cmd phone cc set-value -s 0 -p carrier_volte_provisioning_required_bool false

# these two are what actually unblocked IMS on our device
adb shell cmd phone cc set-value -s 0 -p enhanced_4g_lte_on_by_default_bool true
adb shell cmd phone cc set-value -s 0 -p hide_enhanced_4g_lte_bool false

# verify
adb shell cmd phone cc get-value -s 0 enhanced_4g_lte_on_by_default_bool
adb reboot
```

`-s 0` is the SIM slot, `-p` makes the override persistent (survives reboots,
not a factory reset). Use `-s 1` for a second SIM; there is one set of overrides
per slot.

`enhanced_4g_lte_on_by_default_bool` is the fallback that
`com.android.ims.ImsManager.isEnhanced4gLteModeSettingEnabledByUser()` reads
when the per-subscription `volte_vt_enabled` property is unset:

```java
int s = getIntegerSubscriptionProperty(subId, "volte_vt_enabled", -1);
if (s != -1) return s == 1;
return getBooleanCarrierConfig("enhanced_4g_lte_on_by_default_bool");
```

With that key `false`, the framework told the modem `VOICE_OVERLTE_ENABLED = 0`
and never retried, so IMS never started even after VoPS was granted. Setting it
to `true` is what completed the chain: IMS PDN up, SIP registered on LTE.

## Supported hardware

Verified on **OnePlus 9 Pro `LE2123` (EU)**, Qualcomm **SM8350** / Snapdragon
888, LineageOS 24.0 (Android 16). The whole OnePlus 9 Pro family shares that
platform — `LE2120`, `LE2121`, `LE2123`, `LE2125`, `LE2127` — so the same
procedure applies to all of them. Result: `mVopsSupport` 3 → 2, IMS PDN
`rmnet_data3` up, IMS registered on LTE.

The same procedure is reported working on the **OnePlus 8** (**SM8250** /
Snapdragon 865) via QPST/`qmicli`, so expect `pdctl` to work on that generation
too. In practice this covers Qualcomm platforms that expose the PDC service
over QRTR — the SM8250 and SM8350 families (OnePlus 8/8 Pro/8T, 9/9 Pro/9R/9RT)
and most recent Qualcomm SoCs.

Not expected to work where QMI is only reachable over a USB composition with
no QRTR bus, or on non-Qualcomm modems.

## Build

```bash
./build.sh                      # linux/arm64, static, runs on Android
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o pdctl_amd64 .
```

Releases are built by GitHub Actions from `v*` tags; see
[`.goreleaser.yaml`](.goreleaser.yaml). Each release publishes the binaries,
checksums and the module package, and refreshes `update.json` so the Magisk and
KernelSU apps can offer the update.

## Credits

Inspired by the XDA guide that established the PDC-store diagnosis for VoLTE
on LineageOS — the finding that the running modem uses its PDC store, not the
`mcfg_sw.mbn` files on the firmware partition:

- [[GUIDE] Enable carrier VoLTE by loading a bundled MCFG via QMI PDC (docomo on OnePlus 8 example)](https://xdaforums.com/t/guide-enable-carrier-volte-by-loading-a-bundled-mcfg-via-qmi-pdc-docomo-on-oneplus-8-example.4809054/)

Protocol details were cross-checked against libqmi and libqrtr-glib; see
[PROTOCOL.md](PROTOCOL.md).

## License

MIT — see `LICENSE`. The `NOTICE` file carries the BSD-3-Clause notice for
`golang.org/x/sys`, which is statically linked into the binary; reproduce it
alongside any binary distribution.

No code from libqmi or libqrtr-glib (both LGPL-2.1+) is included, linked or
vendored — only numeric constants and wire layouts were reimplemented, which
is why their copyleft does not apply here.

## Disclaimer

This tool reads and writes the modem's persistent device configuration (PDC).
Incorrect use can change or remove modem profiles, and may leave the modem
misconfigured until it is restored. The store-mutating commands (`activate`,
`delete`, `load`) are not reversible by the tool alone.

Provided **as-is, with no warranty of any kind**, express or implied, including
but not limited to merchantability, fitness for a particular purpose, title and
non-infringement. You use it at your own risk and are responsible for any
change made to your device.

Not affiliated with, authorised by, or endorsed by Qualcomm, OnePlus, Google or
any mobile network operator. Product and protocol names are used descriptively.
