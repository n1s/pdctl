# pdctl — protocol notes

Everything here was established on device and cross-checked against
[libqmi](https://gitlab.freedesktop.org/mobile-broadband/libqmi) 1.38 and
[libqrtr-glib](https://gitlab.freedesktop.org/mobile-broadband/libqrtr-glib)
1.2.2. No code from either is used, linked or vendored; only numeric
constants and wire layouts were reimplemented.

## Transport: QRTR

```
AF_QIPCRTR = 42, SOCK_DGRAM
struct sockaddr_qrtr { u16 sq_family; u32 sq_node; u32 sq_port; }   // 12 bytes
QRTR_NODE_BCAST = 0xffffffff     QRTR_PORT_CTRL = 0xfffffffe
```

- The **local node id is 1** and the **modem is node 0** on this platform. Do
  not assume either.
- Service discovery: send a 20-byte control packet with `cmd = 10`
  (`QRTR_TYPE_NEW_LOOKUP`) to `QRTR_NODE_BCAST`, port `QRTR_PORT_CTRL`.
  Nodes answer with `QRTR_TYPE_NEW_SERVER` packets carrying
  `{service, instance, node, port}`.
- **Sending the lookup to node 0 returns nothing** — it is silently dropped.
  This costs an hour if you do not know it.
- The PDC service is **36 (0x24)**. Its port is *not* the service id; resolve
  it from the lookup reply (`libqmi` calls this `qrtr_node_lookup_port`).

## QMI over QRTR

- Payload is the **raw QMI message** — there is no QMUX header:
  `{u8 type, u16 txn_id, u16 msg_id, u16 length}` + TLVs. Types: `0x00`
  request, `0x02` response, `0x04` indication.
- **No control-service CID allocation.** `libqmi`'s `allocate_client()` is
  purely local bookkeeping: it just opens a QRTR client. The modem identifies
  the client by the source QRTR port. Sending a real `ALLOCATE_CID` (0x0022)
  yields `result=1 error=1` (malformed).
- Bulk payloads (config lists, load progress) arrive as an **indication that
  follows the request acknowledgement**, not inside the response. The ack
  carries status only.
- `Indication Result` is TLV `0x10`. Some indications omit it entirely, which
  means success.
- Array TLVs are prefixed with a length byte (`size-prefix-format`), normally
  `guint8`.

## PDC service (36)

```
0x00 Reset        0x20 Register       0x22 GetSelectedConfig  0x24 ListConfigs
0x25 DeleteConfig 0x26 LoadConfig     0x27 ActivateConfig     0x28 Deactivate
```

`Config Type`: `0` platform, `1` software.

- **ListConfigs** — input `Config Type` TLV **0x11** (`guint32`, mandatory);
  the list comes back in the indication as TLV `0x11`, an array of
  `{u32 type, u8 id_len, id[]}`.
- **GetSelectedConfig** — input uses the *common* `Config Type` TLV **0x01**,
  not `0x11`. Getting this wrong yields `result=1 error=17`.
  Response indication carries `Active Id` (0x11) and `Pending Id` (0x12),
  each an array whose first byte is the length.
- **DeleteConfig** — common `Config Type` (0x01) plus `Id` TLV `0x11`
  (array, `guint8` prefix).
- **ActivateConfig** — takes **no id**. Activation is two messages:
  `SetSelectedConfig (0x23)` carrying the "Type With Id v2" sequence
  `{u32 type, u8 len, id[]}`, then `ActivateConfig (0x27)` with only the
  config type.
- **LoadConfig** — input TLV `0x01` is the sequence
  `{u32 type, u8 id_len, id[], u32 total_size, u16 chunk_len, chunk[]}`.
  Progress arrives as an indication with `Received` (0x11),
  `RemainingSize` (0x12) and `FrameReset` (0x13).

**The `Chunk` array uses a `guint16` length prefix** while the `Id` array in
the same TLV uses `guint8`. A 1024-byte chunk cannot fit a single length byte;
getting this backwards truncates the chunk to 0 and the modem answers
`result=1 error=1`. This is the single easiest way to waste an afternoon.

Chunk size is `0x400`. The client advances its own offset by one chunk and
treats `RemainingSize == 0` as completion; `FrameReset` set means abort.

## Activation timing

`activate` returns as soon as the modem accepts both messages, but the new
config only takes effect at the **next modem start**. Reading the selected
config immediately afterwards still reports the old one — that is not a
failure. Reboot, then verify.

Full cycle measured on a OnePlus 9 Pro `LE2123` (EU model), LineageOS 24.0
(Android 16), Qualcomm SM8350:

```
Common-Commercial (stock)   VoPS=3 (NOT_SUPPORTED)  imsReg=-1  volte=false  no IMS PDN
Proximus_VoLTE   (VoLTE)    VoPS=2 (SUPPORTED)      imsReg=0   volte=true   rmnet_data3 up
```

Both directions reproduce with two `activate` calls and a reboot, and the
config set is unchanged across the cycle.

## Store capacity

The store holds exactly **25** software configs.

- Loading a 26th evicts one (least recently used).
- After a delete frees a slot the modem **repopulates it from firmware**, not
  necessarily with what you removed. Deleting a firmware-backed config is
  therefore effectively a no-op; deleting one you loaded works, and its slot
  gets refilled with some firmware profile.
- Practical consequence: to swap a profile, `delete` then `load` in one
  sequence and re-check the set afterwards. Never assume a delete shrank it.

## Observed error signatures

```
result=1 error=1    malformed message — TLV layout wrong (see Chunk prefix)
result=1 error=17   missing/invalid argument — wrong Config Type TLV id
result=65535        parse failure on our side, not the modem's
frame reset         transfer aborted by the modem, usually a full store
```
