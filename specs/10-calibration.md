# 10 — Calibration and Model Configuration

## 1. `calibration.dat`

Same file, path, size and format as CML spec 10: `firmdata0/calibration.dat`, **0xac0 bytes**, a
`u32` checksum word followed by the scrambled payload, the per-section `0x0000dcba` guards, the same
loader. `tools/sds_calfile.py decode` of open-sds1000cml reads a DL+ file unchanged.

The firmware reads it, never writes it.

### 1.1 What the firmware applies

Every section is parsed, and taken only with its guard present, as the factory app does
(`cal` in [open-sds1000-board](https://github.com/labeth/open-sds1000-board), which the SDS1000CML+ shares). What each one drives:

| Section | Use |
|---|---|
| Block A | gain DAC, offset-DAC zero and the DC diagnostic, per channel and range |
| Digital gain trims | multiply each channel's volts on its range (the factory FPGA multiplies the codes; the open FPGA has no gain register, so the trim is in the trace's scale, the web page's and SCPI's volts and the trigger marker). On the reference CML+ they cut the amplitude spread across 50–200 mV/div from 6–11 % to about 1 % |
| Block B | the trigger-level DAC: each channel's slope is 25 × the file's mean gain codes a volt, its 0 V code the file's mean zero less 439.4 (the shift between the factory app's zero and this comparator's, measured on the reference unit; the slope agreed within 0.2 %). A file more than 100 codes or 8 % from the measured fit `31437 − 911·V` is not taken |
| Serial number | `*IDN?` and the identity |
| ADC lane offsets | not applied: the firmware measures the cores' offsets and gains live from its own records (spec 03), and the factory FPGA's ten lanes do not map onto the open FPGA's cores (B7) |
| EXT trigger | not applied: the firmware offers no external trigger source |
| Pipeline delay, horizontal position and delay | not applied: the factory app measures them for its own FPGA (the file records its ID) and re-measures them when that changes; the open FPGA has its own pipeline |
| Bandwidth-option code | not applied: its derivation from serial and model is not known; the bandwidth comes from §3 |

The open-input zero trim (`analog/zero_default.json` in open-sds1000-board) is not from the file: it
corrects the difference between the factory offset law and this firmware's, measured on the
reference CML+. Its shape is the same on both channels, so it is mostly the law's, but a
DL+ has not been measured.

### 1.2 User calibration

The user's step-by-step guide is [docs/calibration.md](../docs/calibration.md); this section is the reference.

The user calibration (`analog.UserCal` and the `usercal` package in open-sds1000-board) is a
unit's own correction on top of the factory file, which stays untouched. It is `user-cal-dl.json`
(each scope's firmware its own: the SDS1000CML+'s `user-cal-cml.json`, the SDS1000DL+'s
`user-cal-dl.json`, so the two run on one unit, each at its own converter clock, never share one),
beside `scope-settings.json` in the stick's `ota/` directory, read at start after the factory file
and the built-in zero trim. It holds two optional tables, each by V/div step:

```json
{
  "comment": "measured 2026-12-21, inputs shorted; points from a metered supply",
  "zero": {"vdiv_v": [1, 2], "c1_v": [0.0951, 0.18], "c2_v": [0.0843, 0.16]},
  "gain": {"vdiv_v": [0.5], "c1": [1.012], "c2": [0.995]}
}
```

- **zero**: the input-referred volts an input shorted to ground (the probe's tip on its ground clip) sits at with offset 0 V and no trim. It is the
  zero trim's meaning, so a step named here replaces the built-in trim at that step, for both
  channels. Steps the file does not name keep the built-in trim.
- **gain**: a factor multiplying the file's digital gain trim on the analog range the step runs
  (2 and 5 mV/div share the 10 mV range's). Ranges the file does not name keep the factory trim.
- **offset_scale**: each channel's offset-DAC slope at a step, relative to the built-in one (100
  codes/V on the attenuated steps, 4800 on the sensitive ones, where the reference unit measured
  4350–5340 across the steps). It is kept at the factory gain: a gain factor at the step divides it.
  On the reference unit at 0.1 V/div an offset of 3 divisions put the trace about 8 codes off.
- **points**: the known voltages measured, as evidence: channel, step, true volts, what the factory
  calibration read and a comment. A step's gain factor is the fit through its points. Steps are not
  interpolated: each is its own analog range.
- **response**: each channel's measured magnitude response (`ch`, `probe`, `df_hz`, `h`, `f3_hz`,
  `source_hz`, `comment`), at most one entry per channel (1 or 2), on a uniform frequency grid
  from 0 Hz in `df_hz` steps (default 4 MHz). Published in `GET /api/caps` under `vertical.chain`
  with the lowest positive `f3_hz` as `vertical.chain_f3_hz` (both omitted when none is stored),
  and updated immediately on any calibration change without a restart.

A file with any fault is refused whole and the factory calibration alone applies (logged):

- a step off the ladder;
- a zero beyond the range's offset reach;
- a gain factor outside 0.8–1.25 (a 10x probe left at 1x, or the wrong range, gives 10, 2 or 2.5);
- lists of different lengths;
- a response with duplicate or invalid channel, `df_hz` outside 1–10 MHz, fewer than 8 or more
  than 64 points, or any magnitude outside 0.01–4.0.

The calibration source (`/api/status` `cal_source`) reads `file + user-cal-dl.json` while a user
calibration applies.

The web server carries it:

| Route | Does |
|---|---|
| `GET /api/usercal` | the user calibration in force (`null` without one) |
| `PUT /api/usercal` | a new one: checked, saved and applied |
| `DELETE /api/usercal` | removes it: the factory calibration alone |
| `POST /api/usercal/zero` | measures both channels' zeros at every step with **both inputs shorted to ground** (each probe's tip on its ground clip; an open input floats away on its bias current: on the reference unit 0.1–0.2 mV, 1–3 codes at 2 mV/div): DC, 1x, the offset dithered through 32 values evenly across ±1 ADC code, two records at each. An input with little noise sits on one code, which no number of records averages below; with each reading's applied offset taken off, the dither resolves it to a fraction of a code. An input reading further than half a division from 0 V or spreading more than 2 codes is not shorted: it stops, changing nothing. A reading within twice its standard error of 0 V keeps the trim in use; the others set the trim in use plus the reading. At each step it first reads with the offset at +3 and −3 divisions (16 dither points each): half their difference is how far an offset of 3 divisions misses, and the step's offset scale corrects the slope (kept within twice its error). The zero trim's DAC excursion goes through the slope, so the trim in use is divided by the new scale before the reading is added. A record whose codes spread more than 2.5 is read again, up to three times: on the reference unit about one record in a few hundred left without its converter-core correction. The settings are restored after. It takes about 16 minutes. |
| `GET /api/usercal/progress` | the procedure running: the event it is at and the share of its events done; after it, its result table |
| `POST /api/usercal/point?ch=1&volts=1.532&comment=AA+cell` | gain points from a DC voltage the user knows (a battery or a supply read on a meter, a reference): `ch` 1, 2 or `both` (the same source on both inputs). It is measured at every step where it lands 1.5 to 3.8 divisions from 0 V with the offset at 0 (a 1.5 V cell: 0.5 and 1 V/div), dithered as the zeros are; each step adds a point with what the factory calibration read, and its factor is the least-squares fit through all its points, so each voltage adds to the calibration. A reading spreading more than 3 codes (not steady DC) or 0.8 to 1.25 off the voltage stops it, changing nothing. Measure the zeros first. |
| `POST /api/usercal/response?ch=1&comment=10x+spring` | channel `ch` (1 or 2) magnitude response (front end, probe and ground lead together) from a clean fast-edged 50 % duty square wave of about 1 MHz (0.4–6 MHz accepted, at least 2 divisions, unclipped). Switches the other channel off for full single-channel rate, sets Normal acquisition, Edge rising trigger (Auto) and 5 µs/div, captures 60 full-rate raw records, fits the odd-harmonic comb onto a 4 MHz grid up to 200 MHz (bounded by Nyquist and SNR), saves and applies the entry, and restores all changed settings. |

The procedures drive the scope through its own web API (the settings rows, `/api/record.bin` and `/api/frame.bin?raw=1`),
as a script would. On the reference unit a zero 0.5 V higher moved the readings down 0.509 V and
0.498 V, and a gain factor of 1.05 scaled a square's swing by 1.050.

## 2. Differences in content

| Section | DL+ |
|---|---|
| Block A gain records (2 ch × 12 V/div) | Same layout. At steps 0, 1, 2 and 7 the gain-DAC field carries a non-zero high byte (`0x57`, `0x48`, `0x39`, `0x34`) inherited from the DL+ factory defaults; it has no hardware effect. The hardware gets **`gainDAC & 0xff`**, as on the CML+ (spec 06 §2). |
| ADC lane offsets | 8 offset positions × 2 channels used; the CML+'s 10-lane rows hold the DL+'s 2 (two channels on) or 4 (one channel on) cores in their first entries (unconfirmed: bring-up check B7). |
| Pipeline delay | may be absent (no guard); the factory app then keeps its boot defaults. The firmware does the same. |
| Everything else | as CML+ |

## 3. Model and bandwidth

`firmdata0/Siglent_CML.cfg` (fallback `usr/config_file`) is the model configuration: **0x170
bytes**, the same checksum and scramble as `calibration.dat`. Descrambled:

| Offset | Size | Meaning |
|---|---|---|
| `0x08` | string | brand; selects the product family (the vendor's own, OEM brands) |
| `0xa8` | 10 × 15 bytes | model names, indexed by the bandwidth index below |

The vendor app works with a **bandwidth index**:

| Index | 0 | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 |
|---|---|---|---|---|---|---|---|---|---|---|
| Bandwidth | 25 MHz | 40 MHz | 60 MHz | 100 MHz | 150 MHz | 200 MHz | 250 MHz | 300 MHz | 50 MHz | 70 MHz |

It picks the index from the board:

1. Read the board CPLD version, CS3 `0x0f`.
2. If it is above `0x62`, the bandwidth is the licensed one (a file in `firmdata0`). The candidates
   are indices 0, 8, 3, 5 (25, 50, 100, 200 MHz), tried in that order.
   If none matches, the index is 0 when the unit's serial number is valid and 5 when it is not.
3. Otherwise read the strap code, CS3 `0x00`, and map it:

| Strap | 0 | 1 | 2 | 3 | 4 | 5 | 7 | other |
|---|---|---|---|---|---|---|---|---|
| Index | 3 (100 MHz) | 2 (60 MHz) | 1 (40 MHz) | 0 (25 MHz) | 4 (150 MHz) | 5 (200 MHz) | 9 (70 MHz) | 3 |

No strap code gives 50 MHz: an SDS1052DL+ gets its bandwidth from the licence path.

The firmware shows the model name the vendor app would show, and uses the bandwidth only for the
bandwidth-limit filter choice and the identity it reports over SCPI (`*IDN?` gives the model string
from the configuration file).

## 4. RAM map of the vendor application

`sds_calfile.py mem2cal` builds a calibration file from the vendor app's memory. Its map for DL+
vendor **6.02.01.08**:

| Name | Address |
|---|---|
| `cal_table` | `0x32BE94` |
| `adc_lanes` | `0x3FD5F0` |
| `ext_trigger` | `0x2BBD0C` |
| `gain_trim` | `0x32C074` |
| `pipe_delay` | `0x32C874` |
| `horiz_a` / `horiz_b` | `0x32C1EC` / `0x32C2F4` |
| `hdelay_magic` | `0x329EC8` |
| `fpga_id` | `0x3FD3D5` |
| `hdelay_a` / `hdelay_b` | `0x4058E0` / `0x405964` |
| `serial` | `0x267A640` |
| `bw_code` | `0x426EB8` |

Other vendor versions place these differently; find them as for the CML+ versions (the loader's
address list in the binary).
