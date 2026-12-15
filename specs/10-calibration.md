# 10 — Calibration and Model Configuration

## 1. `calibration.dat`

Same file, path, size and format as CML spec 10: `firmdata0/calibration.dat`, **0xac0 bytes**, a
`u32` checksum word followed by the scrambled payload, the per-section `0x0000dcba` guards, the same
loader. `tools/sds_calfile.py decode` of open-sds1000cml reads a DL+ file unchanged.

The firmware reads it, never writes it.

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

Bandwidth comes from the board:

1. Read the board CPLD version, CS3 `0x0f`.
2. If it is above `0x62`, the bandwidth is the licensed one (a file in `firmdata0`); the DL+
   candidates are 25, 50, 100 and 200 MHz.
3. Otherwise read the strap code, CS3 `0x00`: `0` 100 MHz, `1` 60 MHz, `2` 40 MHz, `3` 25 MHz,
   `4` 150 MHz, `5` 200 MHz, `7` 70 MHz.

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
