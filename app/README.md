# app — the scope application

The application that runs on the scope's ARM processor, module
`github.com/labeth/open-sds1000dl/app`. The OTA agent ([`../ota`](../ota/README.md)) starts it and
hands it the GPMC device, the health token's path and the stick's `ota/` directory (`SCOPE_GPMC`,
`OTA_HEALTH_PATH`, `OTA_DIR`; the contract is in the OTA README); it refuses to start without them.
It loads the FPGA image it embeds, owns acquisition over the GPMC bus, and serves the LCD, the front
panel, the web UI and phone remote (ports 80 and 8080) and SCPI over VXI-11. It has one way to run: no
alternative capture modes, environment switches or diagnostic pages (ADR-ONE-APP in the
[model](../model/)).

```sh
make app                   # dist/app-arm with the six ../fpga/bitstreams images embedded (the DL+'s 125 MHz encode clock and its <name>125.rbf images; ENCODE=100: the bench's 100 MHz)
make test                  # go test -timeout 60m ./...: unit, RTL (iverilog), browser (node + Playwright) and parity tests
GOARCH=386 go test ./...   # the device is 32-bit
```

`make app` refuses to build without every image. To try a new FPGA build, point `RBF=...` (or
`PACKET_RBF=...`, ...) at it (see the Makefile). The SDS1000DL+ has the general, packet, line, frame,
qualify and fast images: the CML+'s protocol triggers, hardware qualifiers and symbol trigger. The
features of the CML+'s external SRAM and its images (gap-free roll, SOUND, the BUS stream, FPGA
stacking) are refused with that reason. Browser and node tests skip without node and Playwright;
`CI_REQUIRE_BROWSER=1` turns the skips into failures, as in CI. Install a build on a scope with
`../tools/deploy.sh` or `otactl update-app dist/app-arm` ([OTA README](../ota/README.md)).

`cmd/app` only starts `internal/app`, which wires the parts together; the same binary started with
`--acquisition-worker` is the bus worker that owns the GPMC transfers. The other packages under
`internal/`:

| Package | Holds |
|---|---|
| `board/acq` | the acquisition HAL: planning (with the one-channel 500 MS/s mode at 50 ns/div or faster), SRAM readout, hardware triggers, image switching, roll, stacking, converter health and panel scanning |
| `board/streams` | FPGA-decoded and software-decoded streams, their history ring and the web client decode tap, served as sessions by the core acquisition loop |
| `board`, `scopeapi` | board settings and trigger-level conversion; the scope vocabulary and timebase ladder shared by the adapters |
| `bus`, `sramcapture`, `fpgaload`, `iface` | GPMC access and the bus worker (DMA), the SRAM record protocol, FPGA configuration and the fabric register interface |
| `analog`, `cal` | the vertical front end and per-unit calibration |
| `lcd`, `panel`, `settings` | display and front-panel adapters, board-specific persisted settings |
| `webscope`, `scpi` | board extensions for the shared web server and the CML SCPI dialect |
| `buildinfo` | version stamp |

The application is a board-support package on `open-dso-core`'s acquisition loop. The core owns
instrument state, acquisition scheduling, signal processing, decoders, the UI model, rendering,
web UI and SCPI transport. `internal/app` composes that loop with this board's HAL and adapters;
there is no separate CML acquisition engine.

`open-dso-core/webclient/e2e/` drives the web UI on a live scope.
`internal/bus/dcinv/` is the D-cache invalidate kernel module the EDMA drain loads
([README](internal/bus/dcinv/README.md)).
