# 08 — Front Panel

As CML spec 08: the key interrupt arrives as SIGIO on the inherited `/dev/fpga_key`; the matrix is
read from CS1 `0x67`, `0x66`, `0x65`, `0x64`, `0x69` (in that order) with `0x68` written `100`; the
LEDs are driven through CS3 (`0x0b` = 0, `0x0a` = high byte, `0x09` = low byte, `0x0b` = 1). The
vendor DL+ application's keyboard and LED code and tables are the CML+ ones.

The DL+ has the CML+ key and knob set (five softkeys, the two V/div and position knob pairs, the
time/div and horizontal position knobs, the trigger level knob, the universal knob). Its panel is
laid out differently, so the `selector:bit` map of CML spec 08 §6 is **taken as is but unconfirmed**:
bring-up check B6 presses every key and turns every knob once and records the matrix bit that
changes.

An image of our own keeps the panel scan of the vendor bitstream: the same selectors, the same
decode. The panel balls are in spec 12 §7.

**Workspaces and screen.** What the keys and knobs do, the workspaces, the settings sheets and the key
names are CML spec 08 §7, the screen is CML spec 07: the firmware uses the same UI model and renderer.
What the DL+ has no hardware for is said where it would be found and never replaced by something else:
the views BUS Stream and Sound, which need the external SRAM, state the reason in their place, and BUS
decodes packets from the captured records.
