# 13 — Port Plan

## 1. What the BSP is

This repository is a board-support package on open-dso-core, like open-sds1000cml. open-dso-core
brings the product: engine, UI, rendering, measurements, decoders, web, SCPI core, supervisor.
open-sds1000cml brings the board code of the closest board. The DL+ BSP takes from it what this
spec set marks "as CML+", and owns the differences.

| Area | Source | DL+ work |
|---|---|---|
| Takeover, agent, stick, boot anchor (`ota/`) | open-sds1000cml | the entry point of spec 01 §2.2 (`otactl launch`), the identity gate of spec 01 §2.3 |
| GPMC bus, `/dev/mem` planes, fd inheritance | open-sds1000cml | none |
| FPGA loader (CS3 `0x07`) | open-sds1000cml | none |
| FPGA images | open-sds1000cml `fpga/` RTL | a DL+ top level: two converter pairs, no SRAM, the DL+ clocking (spec 12) |
| Acquisition: arm, halt, drain, frame handoff | open-sds1000cml | 2 FIFOs, DL+ record lengths and step table, encode clock selection and the one-channel mode (spec 03, spec 02 §2.4) |
| Interleave calibration | open-sds1000cml | 2/4 lanes |
| Front end (SPI, DACs) | open-sds1000cml | relay bit 7 in the one-channel mode (spec 06 §5) |
| Front panel, LEDs | open-sds1000cml | the confirmed matrix map (spec 08) |
| LCD, backlight, buzzer | open-sds1000cml | none |
| Calibration file | open-sds1000cml | lane table read (spec 10 §2), model configuration (spec 10 §3) |
| Features that need the SRAM (gap-free roll stream, SOUND, BUS stream, deep record) | — | refused on the DL+ with the reason |

Code shared by both Siglent boards moves to a place both BSPs import rather than being copied; where
that place is (open-dso-core or a shared board module) is the owner's decision when the first DL+
code is written.

## 2. Build order

1. **Contact.** A unit takes our agent through the entry point of spec 01 §2 and stays in coexist
   mode; bring-up checks B1–B3 (spec 14).
2. **First light on the vendor bitstream.** Our app runs with the vendor DL+ bitstream left loaded
   and drives it through the register dialect of spec 02: edge trigger, both channels, the timebase
   ladder, the front end, the panel. This proves everything above the FPGA without any FPGA work and
   answers checks B4–B7.
3. **Our image.** A DL+ `general` image from our RTL with the spec 12 ball map, then the other
   images that fit without the SRAM.
4. **Parity.** The CML+ regression set, minus the SRAM features, on a DL+.

Steps 2–4 need a unit on a bench we can reach; step 1 can be done by a unit owner with the stick.
