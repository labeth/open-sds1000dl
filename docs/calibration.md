# Calibrating your SDS1000DL+

The factory calibration of every scope is in the vendor's calibration file, and this firmware uses
all of it. You can add a calibration of your own on top of it, measured on your own scope: it
corrects each V/div step's **zero** (where 0 V sits), its **offset** (how far the position knob's
offset really moves the trace) and its **gain** (how many volts a division really is), and can
also store each channel's **probe response** (front end and probe together) for bandwidth
compensation on the super-resolution stack. The factory
file is never changed; yours is a separate file you can delete at any time.

On the SDS1102CML+ the project is developed on, the factory values were:

* **zero:** up to 3.7 ADC codes off (a code is 1/25 of a division), afterwards within 0.15;
* **offset:** 7–9 codes off at three divisions of offset on 2–200 mV/div, 2–3 codes off from
  500 mV/div, afterwards within 0.15;
* **gain:** up to 1.9 % off, afterwards as good as the meter you measured with.

This firmware runs the DL+'s converters at 125 MHz at every timebase; the factory calibration may have been made at another clock, which is one more reason to add your own. The file is `ota/user-cal-dl.json` on the stick; the CML+ firmware uses its own file, so one stick never mixes the two scopes' calibrations.

The numbers below are from the CML+ bench unit: the DL+ has the same front end, but no DL+ has been calibrated this way yet. Reports of your table are very welcome (an issue with the zero job's output).

## What you need

* The two probes that came with the scope (or any probes), **switched to 1x**. The jobs set the
  scope's probe menu to 1x themselves and put your settings back when they finish, but the switch
  on the probe itself is yours to set.
* For the gain: a steady DC voltage (a bench supply or a battery) and a multimeter better than
  0.1 % on DC (most 4½-digit meters are). The scope reads to about 0.05 % after averaging, so the
  meter sets how good the gain gets.
* For the probe response (optional, for super-resolution bandwidth compensation): a clean,
  fast-edged square wave of about 1 MHz with 50 % duty cycle, and the probe (with its ground
  connection) that you plan to use on that channel.
* A computer on the same network, with `curl` (Linux and macOS have it; on Windows type `curl.exe`
  in PowerShell, not `curl`). The scope's address is at the top of its screen; below it is written
  `<scope-ip>`.

## Before you start

1. **Back up what you have.** If the stick already holds `ota/user-cal-dl.json`, copy it somewhere safe (with
   the scope off), or save it over the network:
   `curl -s http://<scope-ip>:8080/api/usercal > my-calibration-backup.json`
2. **Let the scope warm up for 30 minutes** with this firmware running. A cold front end drifts
   while it warms; calibrate it at the temperature you will use it at.
3. Do nothing else with the scope while a job runs: don't turn the knobs, change settings or open
   the remote page's controls. The screen shows a progress bar and what is being measured.

## Step 1: zero and offset (about 16 minutes)

1. Clip each probe's **tip onto its own ground clip**, so both inputs see exactly 0 V. (A BNC
   shorting cap or a 50 Ω terminator on the input works too.) Don't leave an input open: an open
   input floats a little on its own bias current, enough to be a code or more off on the most
   sensitive steps.
2. Start it:

   ```
   curl -X POST http://<scope-ip>:8080/api/usercal/zero
   ```

   The command waits until the job is done and prints the result; the scope's screen shows the
   same table for a minute. It measures all 12 V/div steps, 2 mV/div to 10 V/div, both channels:
   at each, the zero with the offset at 0, and the offset at +3 and −3 divisions. Each reading is
   averaged over small offset steps across one code (32 at 0, 16 at ±3 divisions), so it resolves
   well below a code.
3. Read the table. For each step and channel it shows the error before (factory) and after (new),
   in ADC codes:

   ```
               zero CH1     zero CH2     offset 3 div CH1 offset 3 div CH2
   2 mV/div    0.68 > 0.09   3.71 > 0.08    +6.80 > 0.08      +9.21 > 0.15
   5 mV/div    0.01 > 0.01k  1.46 > 0.03    +8.00 > 0.03      +8.86 > 0.04
   ```

   *new* is the measurement's own uncertainty. A **k** means the factory value was already within
   it and was kept.

If it stops with "is the input shorted to ground? Nothing was changed", an input did not read
close to 0 V or was noisy: check the clips and run it again. A stopped job changes nothing.

Running the zero job again replaces the zeros and offsets from before and keeps the gain points.

## Step 2: gain points (a minute or two each)

A gain point is a DC voltage you have measured with your meter, read by the scope at every V/div
step where it covers between 1.5 and 3.8 divisions. Each step's gain is fitted through all its
points, so more points make it better, and a point at about three divisions is the best one.

1. Connect both probes to the source: tips on +, ground clips on −. Connect the meter to the same
   two points, at the probe tips, and set the source to a voltage from the table below.
2. Read the meter and give the scope what it shows, in volts (here 1.493 V, measured on a bench
   supply):

   ```
   curl -X POST 'http://<scope-ip>:8080/api/usercal/point?ch=both&volts=1.493&comment=bench+supply'
   ```

   `ch=1` or `ch=2` measures one channel only. The comment is kept with the point in the file.
3. The result shows, for each step the voltage covered, what the factory calibration read, its
   error in %, and the step's gain factor now. Then set the next voltage and repeat.

Voltages that put about three divisions on each step:

| V/div    | aim for | accepted (1.5–3.8 div) |
|----------|---------|------------------------|
| 10 V     | 30 V    | 15–38 V                |
| 5 V      | 15 V    | 7.5–19 V               |
| 2 V      | 6 V     | 3–7.6 V                |
| 1 V      | 3 V     | 1.5–3.8 V              |
| 500 mV   | 1.5 V   | 0.75–1.9 V             |
| 200 mV   | 600 mV  | 300–760 mV             |
| 100 mV   | 300 mV  | 150–380 mV             |
| 50 mV    | 150 mV  | 75–190 mV              |
| 20 mV    | 60 mV   | 30–76 mV               |
| 10 mV    | 30 mV   | 15–38 mV               |

A voltage that falls in two rows (3.3 V: 1 V/div and 2 V/div) is a point on both. On the bench these
eight voltages from a bench supply covered 50 mV/div to 10 V/div: 0.157, 0.298, 0.601, 1.493, 3.298,
5.987, 15.03 and 30.07 V. Below 75 mV most supplies are not steady enough; a resistor divider from a
battery, measured at the probe tips, gives the small steps: from a 1.5 V cell, 1 kΩ over 22 Ω makes
about 32 mV (10 mV/div) and 1 kΩ over 47 Ω about 67 mV (20 mV/div). The 2 and
5 mV/div steps use the 10 mV/div step's analog path.

A point is refused if the source is not steady DC, if no step fits the voltage, or if it reads
more than 20 % off the factory reading (usually a probe switched to 10x or a mistyped voltage).

## Step 3: probe response (a few seconds per channel, optional)

The web page's super-resolution stack can compensate the analog roll-off and probe peaking of a
channel, flattening its response up toward the converter Nyquist limit. It only runs when a
measured response table is stored for that channel; without one the compensation row stays hidden.

### What to connect

* A **clean, fast-edged square wave of about 1 MHz** (0.5 to 5 MHz works best; 0.4 to 6 MHz is
  accepted) with **50 % duty cycle** (the procedure rejects a wave whose 2nd or 4th harmonic is
  above 5 % of the fundamental).
* Set the probe switch (for example 10x or 1x) and the scope's probe menu to the attenuation you
  will actually use, and adjust V/div and offset so the square spans **at least 2 divisions**
  peak-to-peak (4–6 divisions gives the best high-frequency signal-to-noise ratio) and **does not
  clip** at the top or bottom of the screen.
* Use a **short ground connection** — a probe ground spring, or the exact ground lead you will
  measure with.

> **Source quality matters:** the harmonic-comb fit assumes the source's odd harmonics fall as
> 1/*m* (a clean, flat-top, fast-edged square). A ringing, slow-edged or poorly terminated source
> is measured as part of the chain, and its defects will then be inverted onto every compensated
> stack.

### Running it

Start the measurement for channel 1 (`ch=2` for channel 2; `comment` is optional and stored with
the table):

```
curl -X POST 'http://<scope-ip>:8080/api/usercal/response?ch=1&comment=10x+spring'
```

You can also start it from the web page's Super-Res card, which calls the same address and reloads
the scope's capabilities when it finishes.

While it runs, the procedure temporarily turns the chosen channel **on** and the other channel
**off** (so all converter cores sample that channel at full rate), sets acquisition mode to
**Normal**, trigger to **Edge** rising on that channel in **Auto** mode, and timebase to
**5 µs/div**. Your V/div, offset, coupling and probe setting are kept as you set them. It takes
60 full-rate raw records, measures the odd harmonics against the inter-harmonic noise floor,
resamples the magnitude response onto a 4 MHz grid from 0 Hz up to where harmonics stay above the
floor (at most 200 MHz, bounded by the converter Nyquist), and finds the first −3 dB frequency.
When it finishes — or if it stops with a refusal (silent, clipped, under 2 divisions, not 50 %
duty, out-of-range frequency, or fewer than 8 points) — all changed settings are restored and a
refused job changes nothing.

### What it stores and what it belongs to

The result is saved in `ota/user-cal-dl.json` under `response` (`ch`, `probe`, `df_hz`, `h`,
`f3_hz`, `source_hz` and `comment`), keeping your zeros, offset scales, gain points and the other
channel's response. Running it again for the same channel replaces only that channel's entry.

The new table takes effect immediately without a restart: `GET /api/caps` publishes every stored
channel under `vertical.chain` and the lowest positive −3 dB frequency as `vertical.chain_f3_hz`
(advancing `caps_gen`), so open web pages pick it up on the next status poll.

Each stored table belongs to **that probe, its ground lead and that channel**. Switching 1x/10x,
swapping a ground spring for an alligator lead, changing probes or moving the probe to the other
channel changes the high-frequency response — re-measure before using bandwidth compensation with
the new setup.

### Removing a probe response

* **Remove only the probe response** (keeping zeros, offset scales and gain points): save the
  current calibration with `curl -s http://<scope-ip>:8080/api/usercal`, extract its `user_cal`
  object, delete the `"response"` field (or just the channel entry you want to drop), and upload
  it back with
  `curl -X PUT --data-binary @edited-cal.json http://<scope-ip>:8080/api/usercal`.
* **Remove the entire user calibration:** `curl -X DELETE http://<scope-ip>:8080/api/usercal`, or
  delete `ota/user-cal-dl.json` from the stick.

In both cases `GET /api/caps` drops the removed channel immediately without a restart.

## Check it

* `curl http://<scope-ip>:8080/api/usercal` shows what is in use: the zeros, the offset scales, the
  gain factors, every point with its comment, and any stored probe response tables.
* `curl http://<scope-ip>:8080/api/caps` publishes any stored probe responses under
  `vertical.chain` and their lowest −3 dB frequency as `vertical.chain_f3_hz` (both omitted when
  no response is stored).
* `curl http://<scope-ip>:8080/api/status` reports `"cal_source": "file + user-cal-dl.json"` while yours is in
  use (just `"file"` without it).
* Measure one of your voltages again with the Mean measurement at the step it was taken on: it
  should read what your meter says, within the meter's accuracy and about a tenth of a code.

## Undo, restore, start over

* **Go back to the factory calibration:** `curl -X DELETE http://<scope-ip>:8080/api/usercal`, or
  delete `ota/user-cal-dl.json` from the stick.
* **Restore a backup:** the backup's `user_cal` part is the file; copy it back to `ota/user-cal-dl.json` on
  the stick, or send it with `curl -X PUT --data-binary @my-calibration.json http://<scope-ip>:8080/api/usercal`.
  A file with anything wrong in it is refused whole and the factory calibration stays in use.
* **Start over:** delete it, then step 1, then step 2.

## When to calibrate again

* After the scope has moved to a very different room temperature, or every few months.
* When a release's notes say so. A change to the converters' clock would be one.

## What it does not fix

Between −3.5 and +3.5 divisions the remaining error is about half a code, and up to two codes at
the very top edge of the screen. It follows the ADC's code, the same at every V/div step: the
converters' own nonlinearity, which no zero, offset or gain can take out. Keep what you measure
inside the screen and away from its edges for the best accuracy.

The details (the file format, every route, how each value is measured) are in
[spec 10 §1.2](../specs/10-calibration.md).
