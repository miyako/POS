# pos-devices (POSDevices) technical specification

`miyako/POS` is a 4D component, namespace `POSDevices`, backed by one bundled Go
executable, `posdev`. It controls receipt printers and printer-driven cash
drawers through a vendor-neutral receipt job and a small, versioned CLI protocol.

The component follows `miyako/4d-component-template`:

- `_CLI` resolves `/RESOURCES/bin/<platform>/posdev` (`.exe` on Windows).
- `_Process` runs it with `4D.SystemWorker`, an explicit quoted command line, a
  closed stdin and a 30-second kill timeout.
- `_Device` binds one device URI, invokes the CLI and decodes its JSON envelope.
- `ReceiptPrinter`, `Receipt` and `CashDrawer` expose the feature API.

This is a CLI-backed component, not a native 4D plug-in. None of the transport or
printer protocol code lives in 4D, so a host can inspect or reproduce the exact
device bytes with the same executable (`render`).

## 0. Normative language

The key words MUST, MUST NOT, SHOULD, SHOULD NOT and MAY are normative:
MUST/MUST NOT are release-blocking, SHOULD requires a documented reason when
not followed, MAY is optional. Sections marked **Protocol 1** describe the
implemented contract; sections marked **Planned (protocol 2)** are deliberate
extensions that the current implementation does not yet provide.

## 1. Scope and non-goals

In scope for protocol 1:

- ESC/POS, StarPRNT, Star Line Mode, Star Graphic and Epson ePOS-Print.
- APG standalone serial drawer pulses.
- Raw TCP (typically port 9100), serial, HTTP/HTTPS (ePOS) and file transports.
- Text rows, QR, PNG raster images, feed, cut and drawer pulses.
- Printer/drawer status queries where the device supports them.
- Exact dry-run rendering without touching a device.

Out of scope, deliberately:

- OS print queues (CUPS/Windows spooler), direct USB printer-class access,
  Bluetooth discovery, network discovery.
- 1D barcodes, PDF/ReceiptLine layout, dithering, image resizing beyond the
  print-head width check.
- A raw-bytes API in 4D. `render` exists for diagnostics, not for injecting
  arbitrary commands in production.
- Persistent background agents or automatic job retries in protocol 1. Each CLI
  call is a single-shot process. Caller-side queueing, if any, belongs to the
  host. (A monitored agent is a planned protocol 2 extension, section 10.)
- CloudPRNT / Epson Server Direct Print, which are server-side pull protocols.
- USB HID cash drawers, coin dispensers, customer displays, scales, scanners,
  firmware updates and payment terminals.
- A claim that a dialect/profile is verified against physical hardware when it
  has not been. The maintainer has no physical devices at the start of the
  project; every profile ships as `specification` until a documented hardware
  report promotes it (section 11).

## 2. Technical landscape

| Area | What matters for the design |
| --- | --- |
| Epson ESC/POS | De facto receipt command set. Drawer kick: `ESC p` (queued) or `DLE DC4` (real-time). Status: `DLE EOT`. |
| Epson ePOS-Print | XML/SOAP over HTTP(S); the reply carries a status word. |
| Star | Line Mode, StarPRNT and Graphic (raster) are distinct command families. TSP100/II/III are raster-only; TSP100IV speaks StarPRNT. Drawer: `ESC BEL` + `BEL`/`SUB`. |
| Standalone drawers | APG offers serial, USB and Ethernet interfaces; the v1 support is a serial pulse. |
| OS print queues | CUPS has deprecated raw queues; spoolers are a poor base for precise control. |
| Pull printing | Star CloudPRNT and Epson Server Direct Print reverse the connection: the printer polls a server. |
| Standards | UnifiedPOS/OPOS/JavaPOS are older cross-vendor models; this component keeps a small explicit model instead. |

Vendor SDKs are not required: StarXpand targets mobile, and a desktop CLI can
speak the wire protocol itself. Three independent axes MUST NOT be collapsed
into one class:

- **Transport**: how bytes move (`tcp`, `serial`, `file`, ePOS HTTP/S).
- **Dialect**: how a receipt job becomes bytes and how status bytes parse
  (`escpos`, `starprnt`, `starline`, `stargraphic`, `apg`, `epos`).
- **Capability profile**: columns, printable dots, features, drawer preset and
  supported encodings. Protocol 1 carries these as device URI parameters; the
  profile registry is the planned protocol 2 form (section 11).

## 3. Architecture

```
4D host
  Receipt (vendor-neutral document)   ReceiptPrinter   CashDrawer
                     └──────── _Device → _CLI → _Process ────────┘
posdev (one process per operation)
  argument/device parsing → job validation → DIALECT (encode everything)
  → per-address lock → TRANSPORT (open/write/confirm) → JSON envelope
  dialects:   escpos | starprnt | starline | stargraphic | apg | epos
  transports: tcp | serial | file | epos/eposs (HTTP/HTTPS)
```

Transport and dialect are independent axes, except for ePOS whose XML format
and HTTP transport are one feature. A device is selected by a URI; a new vendor
is a new `Dialect` implementation (encode, pulse, status, fence, features) or,
for a compatible printer, just `driver=escpos`.

### 3.1 Device URI

```
tcp://192.168.1.50:9100?driver=escpos
serial://COM3?driver=starprnt&baud=38400
serial:///dev/cu.usbserial-10?driver=escpos&encoding=shiftjis
epos://192.168.1.60?devid=local_printer
file:///tmp/receipt.bin?driver=stargraphic        (dry run / test)
```

Query parameters:

| Parameter | Default | Meaning |
| --- | --- | --- |
| `driver` | required | `escpos`, `starprnt`, `starline`, `stargraphic`, `apg`; ePOS URIs select `epos`. |
| `encoding` | `cp437` | `cp437`, `cp858`, `shiftjis`, `utf8`. |
| `columns` | `48` | Text columns used for `row` layout. |
| `dots` | `576` | Print-head width in dots; images wider than this are rejected. |
| `openLevel` | unset | `high` or `low`; when set, drawer status is reported as open/closed. Unset keeps `drawerOpen` absent. Polarity is wiring-dependent and MUST NOT be guessed. |
| `baud` | `9600` | Serial baud rate (`apg` defaults to 9600). |
| `data` | `8` | Serial data bits (`apg`: 7). |
| `parity` | `n` | `n`, `o`, `e` (`apg`: `o`). |
| `devid` | `local_printer` | ePOS device id. |

Serial and TCP are the production transports. `file` is a test/dry-run
transport: it writes the exact encoded bytes to a new file and refuses to
overwrite (`O_EXCL`). On macOS, prefer `/dev/cu.*` over `/dev/tty.*`. USB
printers are used through their virtual COM port.

Requirements:

- The CLI MUST validate the device URI completely before opening a transport.
- Serial devices SHOULD be opened exclusively where the OS supports it; the CLI
  MUST NOT fail solely because a USB CDC device ignores the requested baud rate.
- On Windows, COM10 and above MUST work (including the `\\.\COMn` form
  internally where required); macOS port discovery SHOULD prefer and
  deduplicate `/dev/cu.*`.
- Raw TCP printer ports are unauthenticated and MUST be documented as belonging
  on a trusted LAN segment. Anyone who can reach the socket can print and may
  be able to kick the drawer.
- TCP connect success is NOT printer online; the two are separate facts.
- Closing the transport MUST NOT intentionally pulse drawer lines.

### 3.2 Job document

A job is one JSON object; 4D sends it as a temporary file, never in argv:

```json
{
  "schema": 1,
  "ops": [
    {"op": "text", "value": "SHOP", "align": "center", "bold": true, "double": true},
    {"op": "row", "left": "Coffee", "right": "4.50"},
    {"op": "qr", "value": "https://example.com/r/1001", "size": 6, "align": "center"},
    {"op": "image", "path": "/tmp/logo.png", "align": "center"},
    {"op": "feed", "lines": 2},
    {"op": "cut", "mode": "partial"},
    {"op": "drawer", "pin": 1, "ms": 100}
  ]
}
```

The 4D `Receipt` builder writes this shape. The CLI validates the whole job
before it opens any transport. `DisallowUnknownFields`, the 1 MiB job-file
limit, the schema version and bounded per-operation values are all enforced.

| Field | Rules |
| --- | --- |
| `op` | `text`, `row`, `qr`, `image`, `feed`, `cut`, `drawer`. |
| `value`, `left`, `right` | Control characters other than LF are stripped, so text can never become a printer command. |
| `align` | `""`, `left`, `center`, `right`. |
| `bold`, `double` | Style flags; `double` doubles both width and height. |
| `lines` | 1–20 (feed). |
| `size` | QR module size 0–8 (0 means default 6, minimum output 3). |
| `pin` | 1 or 2 (1 is connector pin 2, 2 is connector pin 5). |
| `ms` | Drawer pulse 20–500 ms. |
| `path` | PNG path for `image`; file must be readable and not wider than `dots`. |
| `mode` | `partial` or `full` for `cut`. |

Display width counts East Asian wide/fullwidth runes as two columns; `row`
pads between left and right cells and wraps the right cell only when it cannot
fit. Encodings that cannot represent a character fail the request before I/O;
there is no lossy substitution. Style state MUST be reset at job end so one
receipt cannot leak bold, size, alignment, invert or kanji mode into the next.

Protocol 2 job extensions (schema 1 jobs remain valid): `rule`, `columns`,
`barcode`, `raw`, per-block `underline`, `font`, `width`/`height` multipliers,
`wrap`, `errorCorrection`, and a job-level `onUnmappable` policy
(`error` default, `replace`, `skip` with warnings). Protocol 1 deliberately
rejects unknown fields instead of silently ignoring them.

### 3.3 Dialects

- **ESC/POS**: initializes, selects the code page or Japanese kanji mode,
  aligns, bolds, doubles, feeds, cuts (`GS V`), kicks the drawer (`ESC p m t1 t2`,
  `m=0` pin 2 / `m=1` pin 5, times in 2 ms units), encodes QR (`GS ( k`) and
  raster images (`GS v 0`), queries real-time status (`DLE EOT 1/2/4`) and
  fences a job in buffer order with `GS r 1`.
- **StarPRNT / Line / Graphic**: text, feed, cut, drawer (`ESC BEL n1 n2` with
  10 ms units, `BEL`/`SUB` for drawer 1/2), QR (native models), raster images,
  status; `stargraphic` is raster-only and rejects text/rows/QR/feed even before
  TSP100-family hardware is touched.
- **ePOS**: builds the XML operation document and posts it to
  `/cgi-bin/epos/service.cgi`; the reply status word is parsed into the same
  normalized status. HTTP redirects are refused.
- **APG**: standalone serial drawer pulse only (`[[`); printing and status are
  explicitly unsupported. The current pulse ignores the requested pin and
  duration on the wire and SHOULD be treated as fixed after a model check.

Unsupported feature combinations fail with `delivery:"not_sent"` before any
byte leaves the machine.

Japanese and encoding (protocol 1 subset): host input is always UTF-8; the
printer encoding is chosen per device (`shiftjis` for Japanese models). ESC/POS
enters Kanji mode with `FS &`/`FS C`; StarPRNT uses `ESC $ n` where required
and leaves kanji mode for ASCII runs. Unmappable characters fail before I/O.
The yen sign (`0x5C` ambiguity) MUST be covered by a golden vector per profile
before that profile is reported as supported.

### 3.4 Safety and delivery state

The CLI reports a **delivery** state, not a boolean:

| State | Meaning | Retry rule |
| --- | --- | --- |
| `not_sent` | Validation, capability, lock or connect failure before bytes; or a dry run. | Safe to retry after correction. |
| `sent` | Bytes were accepted by the local transport; no device acknowledgement. | Do not automatically retry. |
| `processed` | The device answered after consuming everything (ESC/POS `GS r 1` fence or ePOS success). Not proof that paper emerged. | No automatic retry. |
| `unknown` | Failure or timeout after writing began, or the process was killed mid-operation. | Never retry automatically. |

Additional rules:

1. **Encode before I/O.** Every operation is fully validated and encoded first.
2. **No command injection.** Text control characters are stripped. Raster and
   QR payload bytes that contain Epson real-time sequences (`DLE EOT/ENQ/DC4`)
   are altered before transmission so an image cannot pulse the drawer. There is
   deliberately no arbitrary raw-bytes API.
3. **Timeouts.** The caller passes `--timeout-ms` (500–25000, default 15000).
   The CLI arms a deadline above that value and exits `unknown` if it fires,
   staying below the component's 30-second process kill.
4. **One machine, one lock per device address.** A hash of the address selects a
   lock file; a second CLI invocation receives `device_busy`/`not_sent`. When
   several hosts share a printer, serialize jobs on one machine.
5. **File transport no-clobber.** It creates a new file only; it never overwrites
   (a future explicit `overwrite` option is the only exception).
6. **No software retry.** The caller owns any retry policy and must use the
   delivery state. A successful write MUST NOT be reported as `processed`
   without confirmation.
7. **Status is not guessed.** Unknown drawer polarity leaves `drawerOpen` absent;
   fields the device cannot report are omitted or explicit `unknown`, never
   converted to "online"/"paper ok"/"cover closed". `drawerOpen` is null when
   the sensor or its polarity is not configured.
8. **Drawer block ordering.** A drawer pulse is queued in stream order; it MUST
   NOT use a real-time pulse that jumps ahead of preceding print data unless the
   dialect has no queued equivalent and the profile documents it.
9. **Reset coordination.** A full initialize MUST NOT silently disable the
   monitoring mode; a monitored agent re-enables ASB after a job (section 10).

### 3.5 Cash drawer presets and wiring

A drawer preset is separate from the dialect and profile. A Star printer in
ESC/POS emulation may still have Star DK wiring, and a generic ESC/POS printer
may have nonstandard wiring; the preset MUST NOT be inferred solely from the
dialect. Protocol 1 exposes `pin` (1 = connector pin 2, 2 = connector pin 5)
and `ms`; the preset registry is the protocol 2 form.

| Preset | Drive pins | Supply | Sensor | Command family |
| --- | --- | --- | --- | --- |
| `epson` | 2 and 5 | Pin 4, +24 V | Pin 3, ground pin 6 | ESC/POS |
| `citizen` | 2 and 5 | Pin 4, 24 VDC | Pin 3 `DRSW`, ground pin 6 | ESC/POS emulation |
| `bixolon` | 2 and 5 | Pin 4, +24 V | Pin 3 | ESC/POS |
| `generic-escpos` | 2 and 5 | Pin 4 | Pin 3 | ESC/POS |
| `star` | 2 `DRD1`, 5 `DRD2` | Pins 3 and 4, +24 V | Pin 6 `DRSNS` | StarPRNT |
| `custom` | Explicit | Explicit | Explicit or none | Raw or named |

- ESC/POS pulse `ESC p m t1 t2`: `m=0` pin 2, `m=1` pin 5, times in 2 ms
  units. Star pulse width `ESC BEL n1 n2` in 10 ms units, then `BEL`/`SUB`.
- Encoders round pulse times to dialect units and MUST report when rounding
  changes the request (grader warning in protocol 2).
- `pin: both` MUST pulse sequentially, never simultaneously, and warn.
- Software cannot change DK supply voltage; a voltage mismatch is diagnostic
  metadata only.
- If the sensor is absent, or the status source cannot report it, `drawerOpen`
  is null, not false.
- Drawer opening authorisation and audit remain host responsibilities.

## 4. CLI contract (protocol 1)

```
posdev --version
posdev <ports|capabilities|status|print|render|drawer-open|drawer-status>
       [--device URI] [--job FILE] [--out FILE] [--pin 1|2] [--pulse-ms N] [--timeout-ms N]
```

- stdout: one UTF-8 JSON line `{"protocol":1,...}` on success, exit `0`.
- stderr: one UTF-8 JSON line `{"protocol":1,"error":{code,message,delivery}}`
  on failure, exit `2` for request/validation errors and `3` for device errors.
- `--version` returns `{"protocol":1,"version":"<component version>"}`.
- `ports` lists serial ports on the current machine.
- `capabilities` reports the selected driver's feature list plus `columns` and
  `dots`.
- `print` encodes a job and writes it through the transport, then fences.
- `render` writes the exact encoded payload to a new file; no transport opens.
- `drawer-open` sends only the pulse; `drawer-status` / `status` query and
  normalize status.
- The job travels in a file, so the template's "close stdin immediately" rule
  remains true.

Every error MUST name the offending field/value within the feature's privacy
limits (a generic "schema violation" cannot be diagnosed from 4D). The error
catalogue:

| Code | Exit | Delivery | Meaning |
| --- | --- | --- | --- |
| `invalid_arguments` | 2 | `not_sent` | Missing/unknown/duplicate flag or out-of-range value. |
| `invalid_device` | 2 | `not_sent` | Bad URI, address, driver or scheme. |
| `invalid_job` | 2 | `not_sent` | Job file missing, oversize, unknown field, bad value or image. |
| `unsupported` | 2 | `not_sent` | Dialect cannot perform the requested operation. |
| `enumeration_failed` | 3 | `not_sent` | Serial port enumeration failed. |
| `connect_failed` | 3 | `not_sent` | Transport could not open. |
| `device_busy` | 3 | `not_sent` | Another process holds the address lock. |
| `write_failed` | 3 | `unknown` | Write failed after some bytes. |
| `no_confirmation` | 3 | `unknown` | Write succeeded but the fence/status failed. |
| `invalid_response` / `device_error` | 3 | `not_sent` or `unknown` | ePOS reply missing or rejected. |
| `http_failed` | 3 | `not_sent` or `unknown` | ePOS HTTP failure (dial failure is `not_sent`). |
| `status_failed` | 3 | `not_sent` | Status query failed before status data. |
| `deadline_exceeded` | 3 | `unknown` | CLI deadline fired after I/O may have started. |
| `internal_error` | 3 | `unknown` | Unexpected CLI error. |

The 4D `_Device` adds `.delivery`, `.value` and `.error` to the process result.
Malformed JSON, wrong protocol version, a non-object payload, a killed process
or a launch failure is an explicit error, never a silent success. An executable
name is resolved only inside the component's `Resources/bin`; there is no PATH
fallback or shell.

## 5. 4D API

```4d
var $target : Text
$target:="macOS-universal"
If (Is Windows)
    $target:="Windows-x64"
End if

var $receipt : cs.POSDevices.Receipt
$receipt:=cs.POSDevices.Receipt.new()
$receipt.line("MY SHOP"; New object("align"; "center"; "double"; True))
$receipt.row("Coffee"; "4.50").row("TOTAL"; "4.50"; New object("bold"; True))
$receipt.qr("https://example.com/r/1001").feed(2).cut("partial").openDrawer()

var $printer : cs.POSDevices.ReceiptPrinter
$printer:=cs.POSDevices.ReceiptPrinter.new($target; "tcp://192.168.1.50:9100?driver=escpos")
$result:=$printer.printReceipt($receipt)
```

- `ReceiptPrinter`: `printReceipt(receipt)`, `preview(receipt; outFile)`,
  `status()`, `ports()`, `capabilities()`, constructor `(target; uri)`.
- `CashDrawer`: constructor `(target; uri)`, `open(pin; pulseMs)`, `status()`.
- `Receipt`: chainable `line`, `row`, `qr`, `image`, `cut`, `openDrawer`,
  `toObject()`.
- Every result has `ok`; failures have `error{code,message}` and `delivery`.
  Hosts must branch on `delivery` before retrying.

Calls are synchronous (up to `timeoutMs`, default 15 s). Run them from a worker
process, not the UI process. Drawer-opening authorization, audit logging and
who-may-open policy are host responsibilities. Raw TCP printer ports are
unauthenticated: isolate printers on a trusted LAN segment or VLAN.

## 6. Limits and operational notes

| Limit | Value |
| --- | --- |
| Job file | 1 MiB, schema 1, non-empty `ops` (file size is the hard bound) |
| Single text value | 2000 bytes |
| Row left/right | 2000 bytes each, control characters stripped |
| Image | PNG, narrower than `dots`, height ≤ 8000, threshold bitmap |
| Drawer pulse | 20–500 ms; ESC/POS 2 ms units; Star 10 ms units |
| CLI timeout | 500–25000 ms (default 15000) |
| Process timeout in 4D | 30 s |

Serial writes can block on a stuck handshake; `apg` defaults to 7O1 because
that is the factory APG SerialPRO setting. Serial flow control is not
configured by the current implementation; prefer USB CDC or Ethernet for large
images. macOS paths in jobs/arguments use POSIX paths (`fk posix path`); Windows
uses native platform paths. The CLI MUST NOT follow image path input into
command execution, and MUST NOT execute shell commands from job or device data.

## 7. Status model

Protocol 1 normalizes what each dialect can report:

| Field | Values |
| --- | --- |
| `online` | Boolean or null |
| `coverOpen` | Boolean or null |
| `paperEnd` / `paperNearEnd` | Boolean or null |
| `drawerSignalHigh` | Boolean (raw pin state) |
| `drawerOpen` | Boolean, only when `openLevel=high` or `low` is configured |

Unknown MUST be explicit. Missing status MUST NOT be converted to online, paper
ok, cover closed or drawer closed. The source is `DLE EOT` for ESC/POS, the
`ESC ACK SOH` status block for Star (UNVERIFIED on hardware) and the ePOS
status word for ePOS. Raw status frames SHOULD be retained for diagnostics
without logging receipt content.

Protocol 2 extends this to a full normalized snapshot with `connection`,
`source`, `rawHex`, `sampledAt` and an explicit `unknown` for every field the
device cannot report (section 10).

## 8. Testing and verification

Unit and golden tests MUST cover, for every dialect where applicable:

- ASCII text left/centre/right, bold, double, columns with CJK and money,
  rule, feed, partial/full cut.
- Drawer pin 2, pin 5 and both; pulse rounding per dialect unit.
- QR, raster image threshold, CJK kanji and halfwidth katakana, yen sign,
  long Japanese wrapping and unmappable-character failures.
- ASB/poll status transitions (paper near end, paper end, cover, drawer),
  partial status frames across read boundaries, interleaved completion,
  disconnect during idle and active job (outcome unknown, no replay),
  queue full, cancel-queued, stale facade, duplicate `device.id`, two devices
  concurrently.
- Agent protocol framing, sequence, epoch and restart with no replay.
- Diagnose bundle with no receipt content and no unredacted network host.

Human-visible verification levels for profiles/profiles-related claims:

- `specification`: implemented from command documentation and golden vectors.
- `community`: promoted after a complete hardware report with evidence and a
  regression vector.
- `verified`: tested by the maintainer on physical hardware.

No profile may be described as "supported" without its verification level.
Hardware reports (model, firmware, interface, dialect/emulation, paper width,
drawer preset/pin/voltage, Japanese/QR/barcode/cut/status results, diagnose
bundle, photo with personal data removed) promote a profile; a later
incompatible report demotes or splits it.

## 9. Security and privacy

- Receipt jobs may contain personal, payment, tax and health data. The component
  MUST NOT log job content; job content travels over stdin, not argv.
- Compile/render bytes are returned only on explicit request.
- Diagnose bundles MUST redact Ethernet host, serial path details beyond the
  basename and store/customer-identifying labels.
- Raw Ethernet printer access is unauthenticated; documentation warns against
  exposing printer ports.
- Drawer opening is a physical security action; hosts MUST authorise and audit
  it. The component MUST NOT present `openDrawer` as safe merely because it is
  a library call.
- File transport MUST NOT overwrite existing files unless explicitly requested.

## 10. Planned extension (protocol 2): monitored agent

This section records the design taken from the maintainer's earlier POS
peripheral work. It is **not implemented by protocol 1**; the one-shot contract
above remains authoritative.

When monitoring is started, a long-lived `posdev serve` process owns the
transport for one device. It opens the port/socket, queries initial status,
enables ASB where supported, falls back to polling, parses unsolicited status
frames, accepts print/drawer requests as NDJSON on stdin, serializes jobs FIFO
per device, emits status/job frames on stdout, reconnects after transport loss
and **never replays** a job after reconnect or process restart.

- Public API: `Printer.start(options; event)`, `stop()`, `state()`,
  `printAsync`, `openDrawerAsync`, `status`, `cancelQueued`; class-level
  `terminateAll()`. `printAsync`/`openDrawerAsync` fail with
  `agent_not_running` rather than spawning a one-shot process.
- Multiple monitored devices: one agent/epoch/queue/callback generation per
  host-supplied `device.id`; duplicate `start` fails; `terminateAll()` stops
  every agent.
- Callback snapshot: `starting`, `running`, `status`, `job`, `restarting`,
  `failed`, `stopped`; strictly increasing `seq` per epoch; epoch changes on
  restart; terminal notification after registry cleanup so restart from the
  callback does not race the old registration; stale facades cannot stop a
  replacement generation.
- Monitoring modes `auto`, `asb`, `poll`, `off`; `auto` falls back to polling
  with a recorded `fallbackReason`; forced `asb` never silently falls back;
  forced `poll` never enables ASB. Polling synthesises the same event shape.
- Queue: one active job per device, FIFO, default 16 waiting; queue full is
  `notSent`/`queue_full`; queued jobs fail on stop/disconnect/restart; cancel
  only succeeds for waiting jobs.
- Restart: backoff 1/2/4/8/16 s, at most 5 restarts in 10 minutes, never after
  requested stop, configuration error or protocol violation; 45 s without a
  frame marks the agent hung.
- Frames: `hello`, `print`, `openDrawer`, `status`, `cancelQueued`, `ping`
  from 4D; `ready`, `status`, `result`, `pong`, `failed` from the CLI; one JSON
  object per LF-terminated frame, max 4 MiB; stdin EOF is the authoritative
  stop; stderr carries diagnostics only; unknown request fields are rejected
  rather than silently accepted.
- Outcome model: `notSent`, `sent`, `confirmed`, `unknown`; completion is
  profile-gated (`GS ( H` process id for ESC/POS, `ESC GS ETX` print-end
  counter for StarPRNT, queued status where documented), otherwise `sent`.
- `diagnose` returns a shareable redacted bundle without printing or kicking
  the drawer unless `testPage`/`testDrawer` is explicitly true.

The earlier reference work also proposed a 4D dependency on the `workers`
component for callback lifecycle. Protocol 1 has no such dependency; the
agent design would add it.

## 11. Planned extension (protocol 2): profile and capability registry

`cli/profiles.json` would be the single source of truth for profiles and
`capabilities` would be generated from it. Each profile would record `id`,
`label`, `dialect`, `paperWidthMm`, `printableDots`, `columns`, `columnsFontB`,
`cutter`, `qr`, `barcode`, `imageMode`, `statusMode`, `completionMode`,
`supportedEncodings`, `drawerPreset`, `verification` (`specification` /
`community` / `verified`), `source` and `notes`. Profile overrides may change
capabilities but never the dialect; a dialect/profile disagreement fails
validation. Initial profiles would be `generic-escpos-58`, `generic-escpos-80`,
`epson-tm-t20iii-80`, `epson-tm-t88-80`, `citizen-ct-s310-80`,
`bixolon-srp350-80`, `generic-starprnt-80`, `star-tsp100-starprnt-80`,
`star-tsp143-starprnt-80` and `star-mc-print3-starprnt-80`, all initially
`specification`. Defaults subject to model verification: 80 mm Font A 48
columns / 576 dots; 58 mm Font A 32 columns / 384 dots.

Constraints for any profile implementation: code page numbers come from profile
data (Epson `ESC t` numbering is not universal); Star command bytes must cite a
recorded specification revision; reset/initialize must not silently disable
monitoring; and every profile claim carries its verification level.

## 12. Verification status (protocol 1)

The Go package is covered by unit tests for drawer pulse bytes, ESC/POS fence
behavior, command injection, delivery classification, status parsing, real-time
sequence guarding, CJK row width, raster-only rejection and ePOS. Native macOS
builds and Windows cross-builds are produced by the template pipeline; 4D
source and compiled host tests exercise the unpacked component and the bundled
CLI. Hardware verification is separate: no physical printer or drawer is
assumed by this specification. ESC/POS status bits and Star status framing
should be confirmed against a real device before being relied on in production.
All profiles/dialects above are `specification` unless a hardware report says
otherwise.

## 13. References

- Epson ESC/POS real-time drawer and status commands:
  https://download4.epson.biz/sec_pubs/pos/reference_en/escpos/dle_dc4_fn1.html
  and https://download4.epson.biz/sec_pubs/pos/reference_en/escpos/dle_eot.html
- Epson ePOS-Print SDK:
  https://download4.epson.biz/sec_pubs/pos/reference_en/epos_print_sdk/
- Epson TM-T20III Technical Reference Guide:
  https://files.support.epson.com/pdf/pos/bulk/tm-t20iii_trg_en_reva.pdf
- StarPRNT SDK command reference:
  https://star-m.jp/products/s_print/sdk/starprnt_sdk/manual/en/
- Star Graphic command reference:
  https://starmicronics.com/support/Mannualfolder/star_graphic_cm_en.pdf
- Star CloudPRNT protocol guide:
  https://star-m.jp/products/s_print/sdk/StarCloudPRNT/manual/en/protocol-guide.html
- CUPS raw queue deprecation:
  https://github.com/OpenPrinting/cups/issues/1357
- APG drawers: https://apgsolutions.com/
