# 12 — FPGA Board Interface

What an FPGA image needs to connect to the DL+ board. The DL+ board is the CML+ board (CML spec 12)
with three converters and the SRAM taken away and three balls added. Every ball not named here has
the CML+ function on the CML+ ball. The facts come from decoding the vendor DL+ bitstream's I/O and
PLL configuration and comparing it with the CML+ one.

All balls are 3.3-V LVTTL. Unused balls are reserved as inputs, tri-stated.

---

## 1. Device

As CML spec 12 §1: Cyclone IV E **`EP4CE10F17C8`** (the vendor DL+ design places logic in columns
only the EP4CE10 has), passive serial, 368,011-byte uncompressed `.rbf`. The vendor DL+ design uses
about 2,200 LUTs (the CML+ vendor design about 5,800).

## 2. Configuration

As CML spec 12 §2: the ARM loads the image through CS3 `0x07` at every boot; configuration is
volatile, a power cycle restores the vendor image. The firmware loads its own image the CML+ way.

## 3. Clocks

The dedicated clock inputs `M2`, `E1`, `M1` and the clock ball `C2` are enabled as on the CML+.
`M2` is the 100 MHz reference on the CML+. On the DL+ the rate tables imply the same 100 MHz
(confirmed in bring-up check B5).

Decoded from the bitstreams (PLL numbering is the device's, not the vendor app's):

| PLL | CML+ vendor design | DL+ vendor design |
|---|---|---|
| PLL1 | five outputs at the input frequency, phases 0, 4/5, 3/5, 1/5, 2/5 of a period (the five encode pairs) | **two outputs at the input frequency, C0 at 0° and C1 at 180°** (the two encode pairs); VCO = 10 × input |
| PLL2 | 1.25 × and 1.5 × the input frequency | 1.25 × the input frequency |

The DL+'s PLL1 is the **encode PLL** that spec 02 §2.4 drives:

- **Input switchover.** It has two input clocks and the app switches between them: the fast clock
  at ≤ 1 µs/div in real-time sampling, the reference otherwise. The vendor rate tables need
  **125 MHz** and **100 MHz**: PLL2's 1.25 × 100 MHz output, and `M2`.
- **Phase steps.** Output C1 is stepped at run time, 80 steps per encode period.
- **Reset after a switch.** The app resets the PLL after every switch and waits for lock.

The VCO stays within the device's range at both inputs (1000 and 1250 MHz). An image of ours that
uses the same switchover keeps every vendor register sequence valid. Which `M2`/`E1`/`M1` input
feeds each PLL is not decoded; bring-up check B5 measures the encode frequency in both clock
states before an image of ours drives the encode legs.

## 4. Converters

Two of the CML+'s five AD9288 positions are fitted (or used): **E3 and E4**, on the CML+ balls.

| pair | `enc_p` | `enc_n` | lanes |
|---|---|---|---|
| E3 | `K9` | `L10` | CH1 `R16 P15 P16 N15 N16 L15 L16 K15`, CH2 `T15 R14 T14 R13 T13 R12 T12 R11` (bit 0 first) |
| E4 | `L8` | `M7` | CH1 `R8 T8 P8 T9 R9 T10 R10 T11`, CH2 `L7 M9 N8 N9 P9 M10 M11 P11` (bit 0 first) |

As on the CML+ (CML spec 12 §4.1), each pair's two legs are complementary, so a converter's two
cores sample half an encode period apart. With E3 on C0 (0°) and E4 on C1 (180°), each input
channel gets two cores half a period apart. The 90° shift of C1 in the one-channel mode (spec 03
§1) spreads the four cores a quarter period apart. Which encode pair each PLL output drives, and
which core takes which input, are confirmed in bring-up check B4. Lane registering and code
inversion (`~code`) follow CML spec 12 §4.3. Each pair's lanes are registered on the inverse of
that pair's own encode clock, which moves with C1. The encode restart rule follows CML spec 12
§4.1.

**Not driven on the DL+:** the encode legs of E1 (`K8`, `M8`), E2 (`C14`, `D14`) and E5 (`K10`,
`L9`) and their 48 lane balls stay reserved. An image must not drive them.

## 5. No external SRAM

The vendor DL+ design leaves the whole SRAM interface reserved: the 32 `dq` balls, the enable,
direction and word-clock outputs `G1`, `K1`, `K2`, and `G2`. An image for the DL+ keeps them
reserved. Records live in on-chip memory (M9K: 46 × 9 kbit), which bounds the record of spec 03 §2.

The CML+ converter mode straps share SRAM `dq` balls (CML spec 12 §4.4); on the DL+ those balls are
reserved, so the straps rest at the board's pull level (bring-up check B4 confirms the converters
run in the expected mode).

## 6. ARM bus (GPMC)

As CML spec 12 §6: the 16 data balls, `nCS` `B4`, `nOE` `E6`, `nWE` `B10`, address `B1 A2 C3 D4 A3
B3 A4`.

## 7. Front panel

As CML spec 12 §7: `J2`, `F2`, `F1` outputs, `J1` input.

## 8. Other balls

| Ball | CML+ | DL+ |
|---|---|---|
| `A12` | trigger input | same |
| `B11`, `P6` | inputs | same |
| `D1` | output | same |
| `A11` | the 1 kHz probe-compensation square (CML spec 12 §8) | same; it feeds the probe-comp terminal |
| `D2` | as CML+ | same |
| `C1` | input | reserved |
| **`F16`** | E2 lane (input) | **output, function unknown** |
| **`K6`** | unused | **output, function unknown** |
| **`L6`** | unused | **input, function unknown** |

An image of ours leaves `F16`, `K6` and `L6` reserved until bring-up check B8 has found what they
connect to.
