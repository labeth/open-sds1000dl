# Specifications

Implementable specs for open firmware on the Siglent SDS1000DL+ oscilloscopes. The firmware is a
board-support package on [open-dso-core](https://github.com/labeth/open-dso-core), like
[open-sds1000cml](https://github.com/labeth/open-sds1000cml), whose board is the DL+'s closest
relative. These specs are written as **differences from the open-sds1000cml specs**: where a spec
here says a subject is "as CML spec NN", the CML text applies unchanged and is not repeated.

**Rules for these documents:** concise, complete, implementable. State what *is* and what the
implementation *must do*. No history, no changelog. Register names, addresses, value formats,
ordering and timing are given explicitly.

**Status.** Everything here comes from reading the vendor application and bitstream, and from a
passive diagnostics capture of one unit. Nothing has been confirmed by our firmware running on a
DL+. A fact marked **(unconfirmed)** is a reading that a first hardware session must check before
code depends on it; [`14-bring-up.md`](14-bring-up.md) lists those checks in order.

## Reading order

| # | Spec | Covers |
|---|------|--------|
| 00 | [`00-overview.md`](00-overview.md) | The instrument, the models, the hardware, what differs from the CML+ in one table. |
| 01 | [`01-system-architecture.md`](01-system-architecture.md) | Platform, partitions, devices, and how the firmware gets control of a unit (the entry points). |
| 02 | [`02-register-map.md`](02-register-map.md) | The vendor bitstream's GPMC register map against the CML+ one: same, moved, absent, new. |
| 03 | [`03-acquisition.md`](03-acquisition.md) | Converters, FIFOs, record lengths, sample rates, equivalent time; the CML+ acquisition and timebase specs (03, 04) as they apply here. |
| 06 | [`06-vertical-and-analog.md`](06-vertical-and-analog.md) | The SPI front end, offset and trigger DACs. |
| 08 | [`08-front-panel.md`](08-front-panel.md) | Keys, knobs, LEDs. |
| 10 | [`10-calibration.md`](10-calibration.md) | `calibration.dat`, the model configuration file, bandwidth selection. |
| 12 | [`12-fpga-board-interface.md`](12-fpga-board-interface.md) | The FPGA's connection to the board: device, configuration, clocks, converters, every connected ball. |
| 13 | [`13-port-plan.md`](13-port-plan.md) | What the BSP reuses from open-sds1000cml, what it replaces, and the build order. |
| 14 | [`14-bring-up.md`](14-bring-up.md) | The first-contact sequence on a unit and every check that turns an unconfirmed fact into a confirmed one. |

Specs 04, 05, 07, 09 and 11 of open-sds1000cml have no counterpart here: 05, 07, 09 and 11 apply
unchanged, and the DL+ changes to 04 (rates, record lengths, equivalent time) are in 03; the trigger
registers that moved are in 02.
