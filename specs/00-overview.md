# 00 — Overview

## 1. The instrument

The SDS1000DL+ family are two-channel oscilloscopes with a 7-inch 800×480 LCD, the same front-panel
key and knob set as the SDS1000CML+, a USB host port, a USB-TMC device port and LAN. The firmware
replaces the vendor application at runtime, as on the CML+ (CML spec 01 §2); it never writes the
vendor partitions.

| Model | Bandwidth |
|---|---|
| SDS1022DL+ | 25 MHz |
| SDS1052DL+ | 50 MHz |
| SDS1102DL+ | 100 MHz |
| SDS1202DL+ | 200 MHz |

All models share one acquisition board; the model and bandwidth come from data in the factory
partition and from straps read through the FPGA (spec 10 §3).

## 2. Hardware

The compute side is the CML+'s: a TI AM335x (Cortex-A8), 128 MB RAM, NAND flash, Linux 3.2, and a
Cyclone IV E FPGA on the AM335x GPMC bus, loaded by the ARM at every boot. The acquisition side
differs.

| Property | SDS1000CML+ | SDS1000DL+ |
|---|---|---|
| SoC, RAM, NAND layout | AM335x, 128 MB | same |
| Kernel | 3.2, 2022 build | 3.2, 2015 build (vendor 6.02.01.08–.09); the 2022 build with vendor 6.02.01.13 |
| Kernel devices | `/dev/Gpmc`, `/dev/fpga_key`, `spidev1.0/1.1`, `/dev/fb0`, `/dev/watchdog` | same (same major/minor numbers) |
| LCD | 800×480 RGB565, `da8xx-fb` | same; identical driver modules |
| Backlight | GPIO7 | same |
| FPGA | EP4CE10F17C8 | same device; same balls for GPMC, panel, clocks, trigger; three extra balls (spec 12) |
| Converters | 5 dual converters (10 cores) at 100 MS/s | **2 dual converters (4 cores)**, on two of the CML+ converter positions |
| Converter clock | 100 MHz, fixed | **125 MHz at ≤ 1 µs/div, 100 MHz otherwise**, switched at run time (spec 03 §3) |
| Sample rate | 500 MS/s per channel | **250 MS/s per channel; 500 MS/s with one channel on at ≤ 50 ns/div** (spec 03 §1) |
| FPGA sample FIFOs drained by the ARM | 5 (`0x30`–`0x34`) | **2** (`0x30`, `0x31`) |
| Record | 40960 / 20480 points (one / two channels) | **16384 points per channel; 32768 in the one-channel 500 MS/s mode** |
| External SRAM | yes | **not connected in the vendor FPGA design** (spec 12 §5) |
| Phase control of the encode clocks | fixed phases | **run-time phase stepping of the second encode clock** (spec 02 §2.4) |
| Front-end SPI (relays, gain DAC) | spec 06 | same bit layouts |
| Offset and trigger-level DACs (CS3) | spec 02 | same selectors |
| Front-panel matrix and LEDs | spec 08 | same selectors and decode |
| `calibration.dat` | 0xac0 bytes, spec 10 | same format |
| USB `startup.sh` hook | in the vendor app | **only in vendor 6.02.01.10R2 and later** (spec 01 §2) |
| Digital bandwidth filter | 70 MHz coefficient set | 25 MHz coefficient set |

## 3. Input channels

Two channels, C1 and C2, with the CML+ V/div ladder (10 mV/div – 10 V/div), coupling and offset
range; an EXT trigger input; the ~1 kHz, ~3 V probe-compensation output. There is no waveform
generator.

## 4. Firmware scope

The same as the CML+ (CML spec 00 §4): the firmware owns acquisition, display, front panel, host
interface and calibration use, through open-dso-core. What this repository adds is the board layer:
the DL+ FPGA image or the DL+ register dialect (spec 13), the converter and FIFO arrangement, the
sample-rate and record tables, and the entry point.

## 5. Glossary

As CML spec 00 §6, plus:

| Term | Meaning |
|---|---|
| Vendor version | `6.02.01.NN`: the DL+ application version. `.08` and `.09` have no USB hook; `.10R2`, `.11`, `.13` have it. |
| Encode PLL | the FPGA PLL that makes the two converter encode clocks. Its input clock is switched at run time and its second output's phase is stepped at run time. The vendor app's register functions call it `pll2`. |
