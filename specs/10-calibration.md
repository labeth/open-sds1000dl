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
| ADC lane offsets | not applied: the firmware measures the cores' offsets live from its own records, and the factory FPGA's ten lanes do not map onto the open FPGA's cores (B7) |
| EXT trigger | not applied: the firmware offers no external trigger source |
| Pipeline delay, horizontal position and delay | not applied: the factory app measures them for its own FPGA (the file records its ID) and re-measures them when that changes; the open FPGA has its own pipeline |
| Bandwidth-option code | not applied: its derivation from serial and model is not known; the bandwidth comes from §3 |

The open-input zero trim (`analog/zero_default.json` in open-sds1000-board) is not from the file: it
corrects the difference between the factory offset law and this firmware's, measured on the
reference CML+. Its shape is the same on both channels, so it is mostly the law's, but a
DL+ has not been measured.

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
