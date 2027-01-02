# POS (POSDevices) — receipt printers and cash drawers for 4D

## Approved 4D component migration

- The root `Info.plist` is authoritative at `21.0.1`; its `CFBundleShortVersionString` and `CFBundleVersion` must match `template.json` and `package.json`.
- Release archives use `<name>.4dbase/Contents/`, including `Contents/Info.plist`, `Contents/Resources/`, `Contents/Libraries/`, and `Contents/<name>.4DZ`. Source component folders retain their original project layout.
- **Build** is the only release dispatch. Its `mode` input defaults to `patch`; the integrated bump job reads the plist, commits and pushes synchronized source, and preflight/build/publication use the resulting SHA and prefix-free tag. `bump-version.yml` is retired. Earlier text describing a separate Bump workflow or an old package layout is superseded by this contract.


A 4D component that drives receipt printers and cash drawers from macOS and
Windows hosts. It ships a bundled Go command-line executable, `posdev`, which
the 4D classes launch as a separate process. The component exposes:

- `cs.POSDevices.ReceiptPrinter` — print receipts, preview encoded bytes, query
  status, ports and capabilities.
- `cs.POSDevices.CashDrawer` — open the drawer (pulse pin 1/2) and query drawer
  status.
- `cs.POSDevices.Receipt` — a chainable receipt builder that produces the job
  document sent to the CLI.

Supported dialects: ESC/POS, StarPRNT, Star Line, Star Graphic, APG (cash
drawer) and ePOS over HTTP. Receipts can include text, rows, QR codes, PNG
images, feed, cut and drawer pulses.

The released `POS.zip` is signed with an Apple Developer ID and notarized
(the notarization is carried by the stapled `POS.dmg`), and the bundled Windows
`posdev.exe` is Authenticode-signed through
[miyako/4d-windows-signing](https://github.com/miyako/4d-windows-signing).

See [DESIGN.md](DESIGN.md) for the full technical specification: device URIs,
job schema, dialect coverage, delivery states, error catalogue, limits and the
planned protocol-2 extensions (monitored agent and profile registry). Those
protocol-2 sections are design only; this release implements protocol 1.

## Installation

Install through the 4D **Dependency manager** with GitHub dependency
`miyako/POS` and the published tag, for example `0.1.0`:

```json
{
  "version": 2100,
  "dependencies": {
    "POS": {"github": "miyako/POS", "tag": "21.0.1"}
  }
}
```

Or download `POS.zip` from the
[releases page](https://github.com/miyako/POS/releases), unpack it and copy
`POS.4dbase` into the host project's `Components/` folder. The component
payload is identical in the ZIP and the signed DMG; use the ZIP for the
Dependency manager or manual install.

Requirements:

| Surface | Requirement |
| --- | --- |
| 4D | Project compatibility version 2060; built and tested with 4D 20.7 LTS tool4d |
| macOS | macOS 12+; `posdev` is a universal binary (x86_64 + arm64) |
| Windows | Windows x64; `posdev.exe` |
| Host architecture | Use target `macOS-universal` on macOS and `Windows-x64` on Windows |
| Serial devices | Through the virtual COM/cu port; COM10+ and `/dev/cu.*` are supported |
| ePOS | Printer must be reachable over HTTP/HTTPS and configured with a device id |

Windows ARM64 is not a verified target: the CLI is x64, and 4D Windows ARM64
compilation is not tested. Run it under x64 emulation at your own risk.

## Quick start

```4d
var $target; $uri : Text
$target:="macOS-universal"
If (Is Windows)
	$target:="Windows-x64"
End if
$uri:="tcp://192.168.1.50:9100?driver=escpos&encoding=cp858"

var $receipt : cs.POSDevices.Receipt
$receipt:=cs.POSDevices.Receipt.new()
$receipt.line("MY SHOP"; New object("align"; "center"; "double"; True))
$receipt.row("Coffee"; "4.50").row("TOTAL"; "4.50"; New object("bold"; True))
$receipt.qr("https://example.com/r/1001").feed(2).cut("partial").openDrawer()

var $printer : cs.POSDevices.ReceiptPrinter
$printer:=cs.POSDevices.ReceiptPrinter.new($target; $uri)
$result:=$printer.printReceipt($receipt)

Case of
	: ($result.ok)
		// delivered
	: ($result.delivery="not_sent")
		// the job was never sent: safe to retry
	Else
		// "unknown": ask the cashier to check before printing again
End case
```

Class contracts and examples:
[ReceiptPrinter, CashDrawer, Receipt](component/POS/Documentation/Classes/ReceiptPrinter.md).

### 4D API summary

| Class | Methods |
| --- | --- |
| `ReceiptPrinter` | `new(target; uri)`, `printReceipt(receipt)`, `preview(receipt; outFile)`, `status()`, `ports()`, `capabilities()` |
| `CashDrawer` | `new(target; uri)`, `open(pin; pulseMs)`, `status()` |
| `Receipt` | `line(text; options)`, `row(left; right; options)`, `qr(value; options)`, `image(path; options)`, `feed(lines)`, `cut(mode)`, `openDrawer(pin; ms)`, `toObject()` — chainable |

Every call returns an object with `ok`; failures include
`error{code,message}` and `delivery`. Calls are synchronous with a timeout
(default 15 s, CLI `--timeout-ms`). Run them from a worker process, not the UI
process.

Branch on `delivery` before retrying:

- `not_sent` — the device was never written; retry is safe.
- `sent` — bytes were written, but the device gives no confirmation.
- `processed` — the device confirmed the job.
- `unknown` — bytes may have been sent; inspect the paper before reprinting.

## Device URIs

```
tcp://192.168.1.50:9100?driver=escpos
serial://COM3?driver=starprnt&baud=38400
serial:///dev/cu.usbserial-10?driver=escpos&encoding=shiftjis
epos://192.168.1.60?devid=local_printer
file:///tmp/receipt.bin?driver=stargraphic
```

| Parameter | Default | Notes |
| --- | --- | --- |
| `driver` | required | `escpos`, `starprnt`, `starline`, `stargraphic`, `apg`; ePOS selects `epos` |
| `encoding` | `cp437` | `cp437`, `cp858`, `shiftjis`, `utf8`; unrepresentable characters fail before I/O |
| `columns` | `48` | Text columns for `row` layout |
| `dots` | `576` | Print-head width; wider images are rejected |
| `openLevel` | unset | `high` or `low`; drawer status is only reported when this is set |
| `baud` | `9600` | Serial baud (`apg` defaults to 9600) |
| `data` / `parity` | `8` / `n` | `apg`: `7` / `o` |
| `devid` | `local_printer` | ePOS device id |

`file` is a dry-run/test transport: it writes the exact encoded bytes to a new
file and refuses to overwrite. `render` never opens a transport. Serial and
TCP are the production transports. Raw TCP printer ports are unauthenticated
and belong on a trusted LAN segment or VLAN.

Drawer status polarity (`openLevel`) is wiring-dependent and never guessed:
leave it unset unless you know the wiring; the CLI then reports `drawerOpen` as
absent rather than inventing a state.

## CLI contract (protocol 1)

```
posdev --version
posdev <ports|capabilities|status|print|render|drawer-open|drawer-status>
       [--device URI] [--job FILE] [--out FILE] [--pin 1|2] [--pulse-ms N] [--timeout-ms N]
```

- Success: one UTF-8 JSON line on stdout, `{"protocol":1,...}`, exit `0`.
- Failure: one JSON line on stderr, `{"protocol":1,"error":{code,message,delivery}}`;
  exit `2` for invalid requests and `3` for device errors.
| Invocation | Output |
| --- | --- |
| `posdev --version` | `{"protocol":1,"version":"21.0.1"}` |

- The version tracks the component version.
- The job document travels in a `--job` file, never in argv.

Example job (what `Receipt` builds):

```json
{
  "schema": 1,
  "ops": [
    {"op": "text", "value": "MY SHOP", "align": "center", "bold": true, "double": true},
    {"op": "row", "left": "Coffee", "right": "4.50"},
    {"op": "qr", "value": "https://example.com/r/1001", "size": 6, "align": "center"},
    {"op": "image", "path": "/tmp/logo.png"},
    {"op": "feed", "lines": 2},
    {"op": "cut", "mode": "partial"},
    {"op": "drawer", "pin": 1, "ms": 100}
  ]
}
```

Full error catalogue, per-field limits and dialect coverage are in
[DESIGN.md](DESIGN.md#4-cli-contract-protocol-1).

## Notes and limitations

- Protocol 1 is synchronous and blocking. A future protocol 2 (monitored
  agent, profile registry) is specified in DESIGN.md but not implemented.
- Text controls other than LF are stripped; encodings that cannot represent a
  character fail the request before I/O.
- Style state is reset at job end, so a receipt cannot leak bold, size,
  alignment or kanji mode into the next job.
- USB printers are addressed through their virtual COM port. There is no
  runtime download, PATH fallback or shell execution.
- Raw TCP has no authentication. The component does not provide an
  authorization policy; who may open the drawer, and audit logging, are host
  responsibilities.
- Max job file size is 1 MiB.

## Development

Repository layout:

```text
cli/                      Go implementation of posdev (protocol 1)
component/POS/            4D component project and class documentation
DESIGN.md                 technical specification
tests/                    Python, CLI contract and real 4D host tests
scripts/                  build, compile, package, acceptance and release helpers
assets/                   component logo (PNG + PNG-in-SVG)
```

Common commands (run from the repository root):

```sh
python3 -m unittest discover -s tests -v
python3 scripts/generate_icons.py --check
python3 scripts/build_cli.py --target macos-arm64
python3 scripts/ci_config.py download-tool4d
python3 scripts/test_4d.py --tool4d .tools/tool4d.app/Contents/MacOS/tool4d
python3 scripts/compile_component.py --tool4d .tools/tool4d.app/Contents/MacOS/tool4d
python3 scripts/package_component.py --repository miyako/POS --tag 21.0.1 --unpack-test
```

Local orchestration of the full unsigned pipeline (Go cross-builds on macOS):

```sh
python3 scripts/accept_local.py --root . --repository miyako/POS \
  --tool4d .tools/tool4d.app/Contents/MacOS/tool4d --cross
```

`build/acceptance.json` records the per-check status. Local runs are
`result:"partial"`, `release_ready:false`; native Intel/Windows 4D loading is
not verified locally. The release pipeline (CI, Bump version, Build, and the
Windows signing canary) is described in
[AGENTS.md](AGENTS.md#release-entry-points-handoff-and-bounded-waiting).

Before running workflow tests, install the pinned validator dependency and
check the inherited contract:

```sh
python3 -m pip install -r tooling/requirements-workflow.txt
python3 scripts/workflow_contract.py --root .
```

`workflow-contract.json` selects the supported `cli-universal-v1` profile.

### Versioning

Component versions and release tags are prefix-free SemVer, e.g. `0.1.0` — not
`v0.1.0`. The **Bump version** workflow updates the synchronized version
surfaces (package metadata, CLI version, class docs and host contracts) in a
source-only commit; **Build** derives the version and publishes the matching
tag. The official
[Follow 4D version guide](https://blog.4d.com/follow-4d-version-a-smarter-way-to-manage-your-dependencies/)
describes a separate host-aligned scheme, e.g. `20.2.3` or `20R3.2`, which this
component does not use.

### Release and signing

Releases are published by the **Build** workflow on `main`; the signed and
notarized version policy lives in `release-policy.json`. Apple signing uses the
six repository secrets `APPLE_DEVELOPER_ID_CERTIFICATE`,
`APPLE_DEVELOPER_ID_CERTIFICATE_PASSWORD`, `KEYCHAIN_PASSWORD`,
`NOTARYTOOL_APPLE_ID`, `NOTARYTOOL_PASSWORD` and `NOTARYTOOL_TEAM_ID`;
`FOURD_ENABLED=true` must be a repository variable. Windows signing uses the
central `miyako/4d-windows-signing` service and requires the repository's
allowlist entry there.

The secret names and user-run setup helper are documented in
[AGENTS.md](AGENTS.md#user-owned-credential-setup-and-reuse): credentials are
prepared and uploaded from the user's terminal with
`scripts/set-release-secrets.sh`, never from source files or logs.

## License

MIT — see [LICENSE](LICENSE). 4D and tool4d are separately licensed vendor
tools and are not bundled. Redistribution notices for the Go runtime live in
`component/POS/Resources/licenses/`.
