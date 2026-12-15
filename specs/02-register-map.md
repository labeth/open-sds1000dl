# 02 — Register Map of the Vendor Bitstream

The register map an FPGA image presents is the image's own choice (spec 12). This spec gives the
map of the **vendor DL+ bitstream** against the vendor CML+ bitstream (CML spec 02). It is needed:

- to read the vendor bitstream's identity before takeover (spec 01 §2.3);
- for a first-light build that keeps the vendor bitstream loaded (spec 13 §2, step 1);
- as the reference the DL+ images' converter and clock logic is checked against.

Addressing, register width, the ioctl and mmap paths are as CML spec 01 §1 and CML spec 02 §1:
CS1 at `0x20200000 + sel·2` (physical `0x01000000`), CS3 at `0x20100000 + sel·2` (physical
`0x03000000`), every register 16-bit.

---

## 1. CS3 (config, DACs, LEDs)

**Identical to the CML+.** Configuration port `0x07` (spec 12 §2), LED latch `0x09`/`0x0a`/`0x0b`,
board CPLD version `0x0f`, offset DACs `0x10`/`0x30` (C1) and `0x11`/`0x31` (C2), trigger-level and
auxiliary DACs `0x12`–`0x16` / `0x32`–`0x36`, bandwidth strap `0x00`, board id `0x03`, flash
address-line select `0x06`, USB chip id `0x17`. Value formats as CML spec 02 §6.

## 2. CS1 (acquisition, trigger, panel)

### 2.1 Same selector and meaning as the CML+

`0x00` (time trigger), `0x03` (video line, low), `0x07` (pulse value, low), `0x09` (pulse/slope/
video set), `0x0c` (frequency-measure done), `0x11` (expand width), `0x12` (version), `0x16`
(holdoff enable), `0x17`/`0x18` (long-stop pre-trigger), `0x19`/`0x1a`/`0x1b` (sample divisor),
`0x1c` (trigger width), `0x21` (arm/halt, FIFO control: `0xC0` before a FIFO reset as on the
CML+), `0x22` (trigger source and mode), `0x23` (peak detect), `0x24`/`0x25` (long-stop
post-trigger), `0x27`–`0x2a` (holdoff timer), `0x2c`–`0x2e` (frequency counter), `0x35` (run word,
storage mode), `0x36` (pick compensation), `0x37` (scan FIFO reset), `0x38` (FIFO/expand status),
`0x39` (trigger status), `0x3a`/`0x3b` (expand width / position latch), `0x3c`/`0x3d` (long-run
pre-trigger), `0x3e` (long-run post-trigger, low), `0x41` (roll/long-memory port, C1), `0x42`/
`0x43` (filter coefficients), `0x44` (reset head), `0x46` (fill counter), `0x49`–`0x4f` (auto
frequency/peak), `0x64`–`0x69` (panel matrix).

### 2.2 Moved

The CML+ bitstream keeps a group of high bytes at `0x53`–`0x59`; the DL+ bitstream puts each at a
different selector.

| Function | CML+ | DL+ |
|---|---|---|
| Video even/odd field | `0x53` | `0x02` |
| Video line, high | `0x54` | `0x04` |
| Pulse value, high | `0x55` | `0x08` |
| Expand easy-hunting width | `0x56` | `0x10` |
| FIFO reset / write pointer | `0x57` | `0x20` |
| Long-run post-trigger, high | `0x58` | `0x3f` |
| Roll/long-memory port, C2 | `0x59` | `0x40` |

### 2.3 Absent on the DL+

| CML+ | Function |
|---|---|
| `0x50` | noise reject |
| `0x32`–`0x34` as sample ports | the third to fifth FIFOs (§2.5) |

### 2.4 New on the DL+: converter clock

These registers drive the encode PLL's run-time ports (spec 12 §3): input-clock switchover, reset,
lock, and dynamic phase stepping.

| Sel | Bit | W/R | Meaning |
|---|---|---|---|
| `0x0e` | 0 | W | encode PLL reset: write 1, then 0 |
| `0x0e` | 2 | W | converter clock toggle, as CML+; the DL+ app only ever writes it to normal |
| `0x0e` | 3 | W | input-clock switch: write 0, then 1; each rising edge switches to the other input |
| `0x0e` | 8 | R | active input clock: 1 = the fast clock (125 MHz), 0 = the reference (100 MHz) (frequencies: spec 12 §3) |
| `0x0e` | 11 | R | encode PLL locked |
| `0x01` | 2:0 | W | phase-step counter select, ALTPLL numbering: `3` = output C1, the second encode clock |
| `0x01` | 3 | W | direction: 1 = later, 0 = earlier |
| `0x01` | 5 | W | step: write 1, then 0, for one step |
| `0x01` | 4 | R | step done |
| `0x45` | 0 | W | sample dual-port RAM reset: write 0, then 1 |

A write to `0x01` is read-modify-write: bits 7:4 kept, bits 15:8 cleared, bits 3:0 set as above.

**Selecting the clock** (vendor order). While bit 8 is not the wanted input:
1. pulse `0x0e` bit 3 (0, 1);
2. pulse `0x0e` bit 0 (1, 0);
3. wait until `0x0e` bit 11 reads 1;
4. pulse `0x45` bit 0 (0, 1).

A reset returns the PLL's outputs to their configured phases (0° and 180°).

**Phase stepping.** For each step:
1. write `0x01` with the counter select and direction;
2. pulse bit 5;
3. wait until bit 4 reads 1.

One step is 1/8 of the PLL's VCO period. The VCO runs at 10 × the encode clock (spec 12 §3), so
**80 steps are one encode period**.

| When (vendor app) | Shift of C1 |
|---|---|
| Real-time, one channel on, ≤ 50 ns/div (the 500 MS/s mode, spec 03 §1) | after the clock selection and reset: **20 steps earlier** (90°: the 180° encode moves to 90°) |
| Equivalent-time, ≤ 50 ns/div | `phase_times` steps (default **40**, 180°) later, then back, on alternate sub-acquisitions |

### 2.5 Sample ports

| Sel | CML+ | DL+ |
|---|---|---|
| `0x30` | FIFO 1 of 5 | FIFO 1 of 2 |
| `0x31` | FIFO 2 of 5 | FIFO 2 of 2; also the single port read in equivalent-time mode |
| `0x32`–`0x34` | FIFOs 3–5 | not sample ports |

With both channels on, each word packs C1 in the high byte and C2 in the low byte, as on the CML+.
The read order of the two ports, how a record's samples interleave across them, and the packing in
the one-channel 500 MS/s mode are confirmed in bring-up check B4.

### 2.6 Version

CS1 `0x12`. The vendor DL+ bitstream reports **`0x31`** in the low byte (unconfirmed: bring-up check
B1). The vendor app reads the byte as 2 + 6 bits on the DL+ (4 + 4 on the CML+).
