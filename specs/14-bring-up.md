# 14 — Bring-up

The checks that turn the unconfirmed facts of this spec set into confirmed ones, in the order a
first session on a unit runs them. Each check is passive or reversible: nothing writes flash, a
power cycle restores the vendor state. Checks B1–B3 need only the vendor firmware and our stick;
B4–B8 need our app in control (spec 13 step 2).

| # | Check | How | Confirms |
|---|---|---|---|
| B0 | The entry point | Send `SHELLCMD` with a harmless command that lists `/proc/self/fd` to a file on the stick (spec 01 §2.2) | `SHELLCMD` exists on the unit's vendor version, and its child inherits `/dev/Gpmc` and `/dev/fpga_key` |
| B1 | FPGA identity | Agent in coexist mode reads the whole CS1 `0x12` word on the inherited descriptor | the vendor DL+ version value of spec 01 §2.3 |
| B2 | Front-panel input | Agent logs SIGIO and the matrix words while the owner presses keys (vendor app still running) | `/dev/fpga_key` and the matrix selectors of spec 08 |
| B3 | Calibration and model | Agent copies `calibration.dat` and the model configuration to the stick | spec 10 §1, §3 against a second unit |
| B4 | Converters | Our app, vendor bitstream: 1 kHz probe signal on C1, then C2, then both; read `0x30`/`0x31` raw with both channels on, then in the one-channel mode (relay bit 7 of spec 06 §5, C1 phase shift of spec 02 §2.4) at ≤ 50 ns/div | the core-to-channel wiring, port order and packing, the one-channel 500 MS/s path, code polarity (spec 02 §2.5, spec 03 §1, spec 12 §4) |
| B5 | Clocks | Our app measures a known frequency (the 1 kHz output, a generator) at each step of the ladder, with the encode PLL on each input clock | the 125 MHz and 100 MHz encode clocks and the divisor table (spec 03 §3, spec 12 §3) |
| B6 | Panel map | Press every key, turn every knob once | the `selector:bit` map (spec 08) |
| B7 | Lane offsets | Grounded inputs, each V/div step | how the calibration lane rows map to the four cores (spec 10 §2) |
| B8 | Unknown balls | JTAG boundary-scan sample of `F16`, `K6`, `L6` in run and stop, or tracing on the board | what they connect to (spec 12 §8) |

A failed check stops the sequence at that point; the next step is decided from what it showed.
