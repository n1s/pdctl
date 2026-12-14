# pdctl — on-device PDC over QRTR

Static aarch64 binary that reads the modem's PDC (Persistent Device
Configuration) store from the phone itself. No laptop, no diag cable, no
qmi-proxy, no libqmi.

    GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "-s -w"

Run on device:

    adb push pdctl /data/local/tmp/pdctl && adb shell chmod 755 /data/local/tmp/pdctl
    adb shell su -c /data/local/tmp/pdctl list

## Use case: VoLTE / IMS on LineageOS

On Qualcomm phones running LineageOS (or any AOSP-based ROM), VoLTE frequently
never comes up — even when the carrier supports it and has provisioned the
line. The usual cause is that the modem is running a generic, VoLTE-disabled
MCFG profile. The modem then advertises no IMS voice in the attach request,
the network answers "VoPS not supported", and every call falls back to
2G/3G with data dropping mid-call.

`pdctl` provides the two things a ROM otherwise gives you no way to do:

1. read what the modem actually has loaded and active (`list`, `sel`)
2. switch it to a VoLTE-capable profile (`activate`), or upload one (`load`)

On a OnePlus 9 Pro running LineageOS 24, this moved `mVopsSupport` from
`3` (NOT_SUPPORTED) to `2` (SUPPORTED), brought up the IMS PDN
(`rmnet_data3`) and registered IMS on LTE — with no PC, no diag cable and
no QPST.

Note that the modem half is only one of two gates. The framework must also
permit VoLTE for the carrier, via carrier config keys such as
`carrier_volte_available_bool` and `enhanced_4g_lte_on_by_default_bool`.
`pdctl` does not touch those.

## Commands

    nodes               enumerate QRTR services, mark the PDC service
    probe               raw QRTR self-test: socket state, lookup, packet dump
    list                list software configs in the PDC store      (read-only)
    sel                 print the active software config id         (read-only)
    activate <id>       set selected + activate (two QMI messages)  (write)
    delete <id>         remove a config from the store              (write)
    load <file.mbn>     chunked MBN upload, id = SHA-1 of the file  (write)

## Store behaviour (measured, important)

- The store holds exactly **25** software configs. Loading a 26th evicts one
  (least recently used).
- After a delete frees a slot, the modem **repopulates it from firmware**, and
  not necessarily with the config you removed. Deleting a firmware-backed
  config is therefore effectively a no-op, while deleting one *you* loaded
  works and its slot gets refilled with some firmware profile.
- Practical consequence: to swap a profile, `delete` then `load` in one
  sequence, and re-check the set afterwards. Never assume a delete shrank it.
- Verify with: list, sort the ids, and diff against a saved baseline.

## Protocol notes (verified against libqmi 1.38 + libqrtr-glib 1.2.2)

- Transport: AF_QIPCRTR (42), SOCK_DGRAM. sockaddr_qrtr = {u16 family, u32 node, u32 port}.
- The local node id is 1 and the modem is node 0 — do not assume.
- Lookups must be sent to QRTR_NODE_BCAST (0xffffffff), port QRTR_PORT_CTRL
  (0xfffffffe), with a 20-byte control packet whose cmd = 10 (NEW_LOOKUP).
  Sending to node 0 silently returns nothing.
- QMI over QRTR carries the RAW QMI message: 7-byte header
  {u8 type, u16 txn, u16 msgid, u16 len} + TLVs. There is no QMUX header.
- There is NO control-service CID allocation. libqmi's allocate_client() is
  purely local bookkeeping; the modem identifies the client by the source
  QRTR port. Sending a real ALLOCATE_CID gets result=1 error=1 (malformed).
- PDC returns bulk payloads as an INDICATION that follows the request ack.
  The ack carries status only; the data is in type=0x04, same msg id.
- Config Type TLV differs per message: List Configs uses 0x11 (u32),
  Get Selected Config uses the common 0x01 (u32).
- Indication Result is TLV 0x10; some indications omit it entirely, which
  means success.
- Array TLVs are prefixed with a guint8 element/byte count.

## PDC message ids

    0x00 Reset   0x20 Register   0x22 GetSelected   0x24 ListConfigs
    0x25 Delete  0x26 LoadConfig 0x27 Activate      0x28 Deactivate

LoadConfig input TLV 0x01 = Config Type(u32) + Id(u8-len + bytes) +
TotalSize(u32) + Chunk(u16-len + bytes); progress arrives as an indication
with Received / RemainingSize / FrameReset.

## Rollback target

The stock config is:

    Common-Commercial  ACC3DB7833403618F2D9221F043A3F516E0FD3B1

## Verified on device (2026-12-11)

    nodes/list/sel        match the laptop qmicli output exactly
    activate              idempotent re-activation, active unchanged
    load                  W_One 46780B, 46 chunks, remaining=0, appeared
    delete                W_One removed, slot refilled by firmware
    round trip            delete SPUSU + load Coopvoce -> set identical to baseline

## Activation timing (measured)

`activate` returns as soon as the modem accepts Set Selected + Activate, but the
new config only takes effect at the next modem start. Reading `sel` immediately
afterwards still reports the OLD active id — do not treat that as failure.
Reboot, then verify.

Full cycle measured 2026-12-11, Proximus_VoLTE <-> Common-Commercial:

    Common-Commercial (rollback)   VoPS=3  imsReg=-1  volte=false  no IMS PDN
    Proximus_VoLTE   (restored)    VoPS=2  imsReg=0   volte=true   rmnet_data3 up

Both directions reproducible with two commands and a reboot. Store set
unchanged (25) across the cycle.

## Chunk size

The Chunk array inside Load Config uses a **guint16** size prefix (a 1024-byte
chunk cannot fit a single length byte). The Id array uses guint8. Getting this
backwards yields result=1 error=1 (malformed).

## Credits

Inspired by the XDA guide that established the PDC-store diagnosis for VoLTE
on LineageOS — the finding that the running modem uses its PDC store, not the
`mcfg_sw.mbn` files on the firmware partition:

- [[GUIDE] Enable carrier VoLTE by loading a bundled MCFG via QMI PDC (docomo on OnePlus 8 example)](https://xdaforums.com/t/guide-enable-carrier-volte-by-loading-a-bundled-mcfg-via-qmi-pdc-docomo-on-oneplus-8-example.4809054/)

Protocol details were cross-checked against libqmi and libqrtr-glib.

## License

MIT — see `LICENSE`. The `NOTICE` file carries the BSD-3-Clause notice for
`golang.org/x/sys`, which is statically linked into the binary; reproduce it
alongside any binary distribution.

Protocol details were verified against libqmi (LGPL-2.1+) and libqrtr-glib
(LGPL-2.1+). No code from either is included, linked, or vendored — only
numeric constants and wire layouts were reimplemented, which is why their
copyleft does not apply here.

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
