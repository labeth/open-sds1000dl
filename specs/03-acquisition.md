# 03 — Acquisition

The acquisition engine, the frame handoff, the timebase ladder (33 steps, 1 ns/div – 50 s/div),
the band routing, roll and the display record are as CML specs 03 and 04. This spec gives what
the DL+ board changes underneath them. The converter wiring, clocks and balls are in spec 12.

---

## 1. Converters and FIFOs

| | CML+ | DL+ |
|---|---|---|
| Converter cores | 10, five per channel | **4**, two per channel |
| Encode clock | 100 MHz | **125 MHz** in the fast bands, **100 MHz** otherwise (§3) |
| Per-channel rate | 500 MS/s | **250 MS/s** (two cores, 180° apart, at 125 MHz) |
| FPGA FIFOs read by the ARM | 5 | **2** |
| Per-core offset tables in `calibration.dat` | 10 lanes per offset position | 8 values × 2 channels (spec 10 §2) |

**The one-channel 500 MS/s mode.** With one channel on, in real-time sampling at ≤ 50 ns/div, the
vendor app feeds that channel to all four cores:

- the relay word routes the channel's input to both converter inputs (spec 06 §5);
- the second encode clock moves from 180° to 90° (spec 02 §2.4).

The four cores then sample a quarter period apart: 2 ns at 125 MHz, 500 MS/s; 2.5 ns at the
100 MHz the release builds take (the build tag `dl125` takes 125 MHz). The first DL+ that ran
the firmware (a unit that names itself SDS1202F+) measured a 10.29 MHz square as 10.3 MHz at
2.5 ns a sample, as its factory app did: its encode clock is 100 MHz. Outside that mode
each channel has its own two cores. The mode runs in both ranges: the shared front end gives both
channel bytes the shown channel's range, and on the SDS1000CML+ bench (its spec 06 §3) that routing
carried the full level at 0.5, 1 and 2 V/div as in the sensitive range (an early reading 25× low
came from a 0.33 V signal and a marginal trigger level). The core order and the sample packing in this mode are
confirmed in bring-up check B4. The mode runs only with the trigger on the shown channel, or free
running: under the routing a trigger on the other channel reads the routed signal (on the CML+
board, C2 to both with the trigger on C1 never triggered), so with the trigger there the channel
samples at the two-channel rate, as on the CML+.

In the mode the four cores' offsets are measured live from the records and taken off the samples:
over two words where each core's two samples agree within a code, each core's mean less the
window's mean. Each core is compared only with itself, so the estimate starts at any offsets (that
first DL+ showed 10 codes peak to peak on an open input, which an estimate comparing a core with
its neighbours, two other cores, never measured; the DL+ app on the CML+ bench board showed the
same, 6.8 codes peak to peak between the four phases, and 0.5 with this estimate). The offsets are
taken relative to the shown channel's own two cores, which its offset DAC sets;
the codes the screen, the measurements and SCPI read are the corrected samples rounded, as a
two-channel record's. An envelope (peak-detect) read of a mode record takes each converter's
extremes less the lower or higher offset of its two cores, as the CML+'s two-channel envelope
does, before the shown trace takes the lower minimum and the higher maximum.

The cores differ in gain as well as offset: on the CML+ bench board at 125 MHz C1's two cores were
1.73 codes apart at mid-scale with 1.93 % different gains, C2's 0.83 codes and 0.90 %; at 100 MHz the
gains differed alike. An offset alone leaves the difference changing with the level, ±0.7 codes
across a 3.3 V square, which the screen showed as a zigzag on the square's top. So both modes fit
each core's difference as a line in the level, from windows where the cores agree: in two-channel
records the two cores of a channel, offset at mid-scale and slope (the gain difference), once the
records have spread over at least 32 codes; in the one-channel mode each core against the window's
mean the same way. Each core's correction is a table of 256 codes, built when the estimate changes
and logged (`acq: converter cores apart: C1 +1.85 codes at mid-scale, gain -1.73 %; …`).

The corrected samples carry a fraction of a code (the precision words); the LCD and web traces are
drawn from them, not from the rounded codes, as a rounded code would bring the ±0.7-code zigzag back
(one code is about two pixels). With both, the 50 ns screen of the bench board's 3.3 V square is flat
on both levels.

## 2. Record length

| Mode | CML+ | DL+ |
|---|---|---|
| One-channel 500 MS/s mode (§1) | — | **32768 points** |
| Every other mode, per channel | 20480 points | **16384 points** |

The vendor DL+ application has no deep-memory setting (§4). Frame buffers, the display record and
every per-record table take their size from the board's record length; nothing in the core assumes
20480.

## 3. Sample clock per timebase step

The vendor DL+ app's sample clocks: the class and divisor written to `0x19`/`0x1a`/`0x1b` are
**CML spec 02 §4.4's table, with one change: 10 µs/div uses divisor `2`** (CML+: `1`). The write
order is CML spec 04 §1's. Our images keep 125 MHz throughout (below).

| tdiv | Class (`0x19`) | Encode clock | Rate per channel |
|---|---|---|---|
| ≤ 200 ns | `0x20` | 125 MHz | 250 MS/s (500 MS/s in the one-channel mode) |
| 500 ns, 1 µs | `0x01` | 125 MHz | 250 MS/s |
| 2, 5 µs | `0x80`, divisor 1 | 100 MHz | 100 MS/s |
| 10 µs | `0x80`, divisor 2 | 100 MHz | 50 MS/s |
| ≥ 20 µs | `0x80`, CML+ divisor | 100 MHz | 100 MS/s ÷ divisor |

Class `0x80` counts 10 ns, as on the CML+. The encode clock is selected before the divisor is
written, with the clock-selection sequence of spec 02 §2.4: the fast clock in real-time sampling
at ≤ 1 µs/div, the reference clock at ≥ 2 µs/div. The two frequencies are derived from the vendor
rate tables and the PLL configuration, and are confirmed in bring-up check B5.

**Our images run the converters at 125 MHz at every timebase** (the default build; `make app
ENCODE=100`, the `bench100` tag, builds the bench's 100 MHz). Decimated records do not need the
vendor's switch to its 100 MHz reference: every count in words keeps its meaning, a word being
8 ns, and the decimated intervals are 8 ns × 2^n. On the SDS1102CML+ bench board, whose E3 and E4
are the same AD9288 positions, a 200 kHz square's half period reads 2499.9 ns from 1 µs/div to
50 ns/div, and the pattern on C1 keeps its 5, 10 and 20 µs at 10 µs, 100 µs and 1 ms/div.

A first 125 MHz image latched each pair's two cores at once, half a period after the pair's edge
(4 ns): 0.26 % of the samples, all of the CH2 cores and all on edges, read wrong (`114, 2, 138`),
the CH2 outputs changing at that instant. The 125 MHz images latch each core on the inverse of
its own leg (`dl_frontend.v`, SPLIT_CAPTURE), and register 15 bits 11 and 12 take the CH2 capture
half a period after the CH1 one (`fpga/common/sim/tb_adc_dual_split.v`: the one alignment that
keeps both modes in order for every output delay from half a period to a period). On the bench
board: no wrong sample in 70,000 with both channels or one, and with one channel no rising edge
steps back. Faster clocks (local test images; the fabric meets timing to 231 MHz): at 140 MHz C2's
two-channel records have no stray samples but one-channel records do (0.2 %); at 150 MHz C1's two
cores disagree by up to 1.6 V on a flat input (every other sample: the screen reads it as a
149 MHz signal), at 160 MHz 12 % of the one-channel samples are wrong, at 175 MHz only the
top three bits change and at 200 MHz the converters return one code: these AD9288s (rated
100 MS/s) leave no margin above 125 MHz on this board. The SDS1000CML+ cannot run its converters faster: at 1 GS/s its record already takes
a 32-bit word every 4 ns, the SRAM's 250 MHz maximum.

## 4. No deep memory

The vendor DL+ application never takes the long-memory path, and the vendor DL+ FPGA design leaves
the SRAM interface unconnected (spec 12 §5). So:

- the deep-record capture of CML spec 04 §4 is limited to the FPGA's on-chip memory (the records of
  §2);
- the features that stream through the SRAM on the CML+ (gap-free roll, SOUND, the BUS stream) are
  unavailable on the DL+ and are refused with that reason, never emulated;
- the roll band reads the two roll ports, C1 `0x41` and C2 `0x40` on the vendor bitstream.

## 5. Equivalent-time sampling

The equivalent-time band of CML spec 04 §7 places each sample from a software measurement of its
sub-sample phase. It needs no clock-phase control and runs on the DL+ unchanged, with two inputs
from this board:

- `Ts` is the DL+ sample interval: 4 ns, or 2 ns in the one-channel mode;
- the column count is computed from the DL+ record (`0x8000` in place of `0xA000`).

The vendor DL+ app does equivalent time differently: at ≤ 50 ns/div it runs the encode on the
100 MHz reference clock and shifts the second encode clock by 180° on alternate sub-acquisitions
(spec 02 §2.4). The firmware does not need this.

## 6. Digital bandwidth filter

The FPGA filter coefficients (`0x42`/`0x43`) are loaded from a 25 MHz coefficient set on the DL+
(70 MHz on the CML+). The bandwidth-limit feature loads the DL+ set.
