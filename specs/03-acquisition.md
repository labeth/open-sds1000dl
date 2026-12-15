# 03 — Acquisition

The acquisition engine, the frame handoff, the timebase ladder (33 steps, 1 ns/div – 50 s/div),
the band routing, roll and the display record are as CML specs 03 and 04. This spec gives what
the DL+ board changes underneath them. The converter wiring, clocks and balls are in spec 12.

---

## 1. Converters and FIFOs

| | CML+ | DL+ |
|---|---|---|
| Converter cores | 10, five per channel | **4**, two per channel; with one channel on, all four serve it (unconfirmed: bring-up check B4) |
| Per-channel rate, two channels on | 500 MS/s | **250 MS/s** |
| Rate, one channel on | 500 MS/s | **500 MS/s** |
| FPGA FIFOs read by the ARM | 5 | **2** |
| Per-core offset tables in `calibration.dat` | 10 lanes per offset position | 8 values × 2 channels (spec 10 §2) |

Per-core offset and gain mismatch is corrected the CML+ way (the interleave calibration of
open-sds1000cml), with 2 or 4 lanes instead of 5 or 10.

## 2. Record length

| | CML+ | DL+ |
|---|---|---|
| Record, one channel on | 40960 points | **32768 points** |
| Record, two channels on | 20480 points | **16384 points** |

Frame buffers, the display record and every per-record table size from the board's record length;
nothing in the core assumes 20480.

## 3. Sample rate per timebase step

The vendor DL+ application's real-time sample rate for each step of the ladder (MS/s), two
channels on:

| tdiv | 1 ns – 1 µs | 2, 5 µs | 10 µs | 20 µs | 50 µs | 100 µs | then |
|---|---|---|---|---|---|---|---|
| CML+ | 500 (≤ 200 ns), 250 (500 ns, 1 µs) | 100 | 100 | 25 | 12.5 | 5 | ÷ 2, 2.5, 2 per step as CML+ |
| DL+ | **250** | 100 | **50** | 25 | 12.5 | 5 | same as CML+ |

With one channel on, the DL+ runs **500 MS/s up to 100 ns/div** and 250 MS/s at 200 ns – 1 µs/div.

The divisor written to `0x19`/`0x1a`/`0x1b` counts periods of the converter clock. On the CML+ that
is 10 ns (100 MHz); on the DL+ the period follows from the PLL configuration in spec 12 §3 and the
DL+ step table is built from it (unconfirmed: bring-up check B5).

## 4. No deep memory

The vendor DL+ application never takes the long-memory path, and the vendor DL+ FPGA design leaves
the SRAM interface unconnected (spec 12 §5). So:

- the deep-record capture of CML spec 04 §4 is limited to the FPGA's on-chip memory (the records of
  §2);
- the features that stream through the SRAM on the CML+ (gap-free roll, SOUND, the BUS stream) are
  unavailable on the DL+ and are refused with that reason, never emulated;
- the roll band reads the two roll ports, C1 `0x41` and C2 `0x40` on the vendor bitstream.

## 5. Equivalent-time sampling

On the CML+ the second equivalent-time phase comes from toggling the converter clock. On the DL+ the
converter clock comes from a second PLL with a dynamic phase shifter; the vendor app shifts it by
**180°** (20 phase steps, spec 02 §2.4) and reads the single port `0x31`. The equivalent-time band
of CML spec 04 §7 keeps its structure; the phase source is the phase shifter.

The DL+ equivalent-time rates (MS/s equivalent) are the CML+ ones: 50000 at 1–5 ns/div, 25000 at
10 ns, 10000 at 25 ns, 5000 at 50 ns.

## 6. Digital bandwidth filter

The FPGA filter coefficients (`0x42`/`0x43`) are loaded from a 25 MHz coefficient set on the DL+
(70 MHz on the CML+). The bandwidth-limit feature loads the DL+ set.
