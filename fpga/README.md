# FPGA images

Six images for the DL+ board's EP4CE10F17C8, built from the CML+ images'
decoders on the DL+ base below. The app loads `general` at power-on and
switches to another when a trigger needs it. Every trigger is decided in the
FPGA; the app only places the trigger point on the event.

| Image | Triggers |
|---|---|
| `general` | UART, I²C and SPI |
| `packet` | ARINC 429, CAN and FlexRay, the sequence trigger |
| `frame` | MIL-STD-1553, SENT and USB low speed, the sequence trigger |
| `line` | Manchester, the sequence trigger |
| `fast` | SPI, UART and I²C decoded on the samples, the sequence trigger |
| `qualify` | pulse, slope, video and zone qualifiers, the symbol trigger |

Every image decimates by picking every 2^n-th sample, with peak detect on
asking: a 16k record cannot average a slow screen without averaging its
signal away.

The DL+ board has two AD9288 converters (E3, E4) and no external SRAM
([`../specs/12-fpga-board-interface.md`](../specs/12-fpga-board-interface.md)).
The CML+'s images that need the SRAM (stream, bits, stacking) do not exist
here. The diagnostics stick's census images (`probe`, `probepull`) are the
CML+ probe in its DL+ build: they drive only pairs E3's and E4's encode legs
and never the SRAM's balls or `G2`.

## Acquisition

- **Clocks** (`common/dl_frontend.v`, `dl_pll`): one PLL from M2 (100 MHz).
  The core clock is the encode clock (100 MHz by default, 125 MHz with
  `--encode=125`: the app's default build takes the 125 MHz images), E3's pair runs on it at 0° and E4's on a 180° copy, or a
  90° one in the one-channel mode (`dl_encsel`, a global clock control block;
  the SDC declares the two copies logically exclusive); the half clock
  (protocol receivers, envelope recall, host-buffer writes) is half of it. Every count in words keeps its meaning; a word is 10 ns at 100 MHz
  and 8 ns at 125 MHz.
- **Front end** (`adc_dual`): each converter's lanes are registered in the IOE
  on the inverse of its pair's encode clock and inverted (`~code`); the 125 MHz
  images (`SPLIT_CAPTURE`) register each core's lanes on the inverse of its own
  leg, the CH2 cores' on the pair's base edge, register 15 bits 11 and 12
  choosing which of those captures a word's CH2 bytes take. One 32-bit
  word a clock, the CML+ general image's layout: bytes 0 and 2 C1, 1 and 3 C2,
  the earlier sample in the low byte. C1 is E3.CH1 then E4.CH1, C2 is E4.CH2
  then E3.CH2, both channels at the same two instants half an encode period
  apart (the module's comment has the capture pairing). Register 15 keeps the
  CML+ leg enables of pairs E3 and E4 (bits 4-7); reading it gives the rate a
  channel in MS/s. The snapshot (command 6) fills the CML+ bytes of E3 and E4.
- **One-channel 500 MS/s mode** (register 15 bit 10, spec 03 §1): E4 moves to
  90°, and with the relay word routing one channel to all four cores each word
  holds four of its samples a quarter period apart, earliest in the low byte
  (E3.CH1, E4.CH1, E3.CH2, E4.CH2); register 15 then reads twice the rate.
  `common/sim/tb_adc_dual.v` checks both layouts against modelled converters.
- **Record** (`common/onchip_transport.v`): the CML+ SRAM transport's
  commands, reads, flush, discard and position, against 2^13 words of M9K:
  16384 samples a channel. Addresses (registers 4-5, 8-11) wrap at 8192 and
  pre + post may total 8192 words; the host protocol is otherwise the CML+
  general image's. A write lands at its own pulse's address at any spacing,
  so the origin is the arm position + 2, decimated or not.
- **M9K budget** (46): the base takes 43, the record 32, sequence trigger 3,
  decoded-event queue 4 (256 events), host buffer 4 (1024 words, register
  26); the host side of the event transport holds one event in registers
  (register 75 counts at most 1). The protocol images' scratch takes up to 2
  more (frame 45, line 44); the qualifier image, with its zone and symbol
  tables in place of the protocol baseline, takes all 46.

## Two-line buses

SPI's and I2C's receivers, in the general image, slice each line
at its own level: register 7 holds the first line's (SPI's clock, I2C's SCL)
and the hysteresis, register 59 the second's (SPI's data, I2C's SDA; bits
7:0, banded by register 7's hysteresis). The channels may sit at any offset
and V/div; with one level the second line's swing could lie wholly on one
side of it and nothing would match. The engine plans each from the threshold
learned on its own channel.

## Source layout

| Path | Contents |
|---|---|
| `common/` | acquisition top (`top.v`, features selected by defines, `DL_BOARD` for this board), the record and its on-chip transport, the DL+ clocks and front end, front-panel scan, GPMC slave; the CML+ SRAM transport, interleave and PLLs stay for their testbenches |
| `trigger/` | decoded-event queue and transport, sequence trigger, sample timeline, envelope recall, and the Quartus project (`project.qsf` with the DL+ balls, `project.sdc`) |
| `images/general/` | the UART, I²C and SPI triggers |
| `images/packet/`, `images/line/`, `images/fast/`, `images/qualify/` | the other images' triggers (frame takes its files from packet and line) |
| `images/probe/` | the diagnostics stick's census image (`DL_BOARD`: pairs E3 and E4) |
| `images/stream/`, `images/stacking/` | the CML+'s SRAM images' sources, kept for their testbenches; not built here |
| `*/sim/` | testbenches for the sources beside them |
| `comp_square.tcl` | the 1 kHz probe-compensation square on A11, added after the fit |
| `bitstreams/` | the installed images and `images.json` (seed and sha256 of each) |

## Build

```sh
node --experimental-strip-types fpga/build.ts [--image=general|packet|frame|line|fast|qualify] [--encode=100|125] [--seed=N] [--prepare-only] [--install]
```

Builds into `fpga/out/<image>/` (`<image>125/` at 125 MHz) with Quartus 21.1
Lite (`QUARTUS_BIN`, default `~/intelFPGA_lite/21.1/quartus/bin`). A build
publishes only if timing passes. Each build writes `image.json` beside its
`bench.rbf` (seed, sha256, worst internal slack, the inputs' hashes).
`--install` copies a passing build into `bitstreams/` and updates
`images.json`. One Quartus flow runs at a time (a lock in `/tmp`). The image
ships compressed.

After the fit, `comp_square.tcl` adds the 1 kHz probe-compensation square on
ball A11 to the acquisition images as an edit of the fitted netlist (46 cells in
free places). The images are nearly full and meet 250 MHz on
few placements; the edit leaves theirs as it is, where the same counter in
`common/top.v` would draw a new one. The build then times the image again and
simulates the added cells from the final netlist with iverilog, and publishes
only an exact 1 kHz at 50 %. The installed 100 MHz images, which no release ships,
predate it.

## Simulate

`fpga/sim.sh` runs the self-checking testbenches under `*/sim` and
`images/*/sim` with iverilog. Testbenches a Go test names (driven by fixtures
from the app's Go reference models, and the images' top levels) run in the
app's `go test` instead (internal/board/acq, internal/board/streams,
internal/sramcapture); the top-level simulations (`*TopRTL`) take minutes each
and run in CI's rtl-sim lane.
