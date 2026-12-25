# open-sds1000dl

Open firmware for the Siglent **SDS1000DL+** two-channel oscilloscopes (SDS1022DL+ to SDS1202DL+),
built on [open-dso-core](https://github.com/labeth/open-dso-core) as a member of the
[open-dso](https://github.com/labeth/open-dso) family. Its closest relative is
[open-sds1000cml](https://github.com/labeth/open-sds1000cml): the DL+ board is the CML+ board with
two of its five converters, no external SRAM and a vendor application that has no USB start hook
before version 6.02.01.10R2.

**Stage: release candidates (v0.x prereleases) for testing on a DL+.** The board-support package is
ported from open-sds1000cml. **It has run on one DL+ so far** (v0.0.3: it starts, shows the screen,
takes the keys and captures); the newest prerelease is v0.0.6. The interface on the main branch is
newer than that release and has run in the simulator only. More testers with a DL+ are wanted. The
rest of what this page says works has been shown on the SDS1102CML+ bench, not on this
board; the DL+ differences are written down in [`specs/`](specs/) from the vendor DL+ application and are confirmed one by one by the bring-up
checks of [`specs/14-bring-up.md`](specs/14-bring-up.md). The build order is in
[`specs/13-port-plan.md`](specs/13-port-plan.md).

> ⚠️ **Use at your own risk.** This firmware takes over a mains-powered instrument and drives its
> relays, DACs and acquisition bus. It is for the SDS1000DL+ series only. There is no warranty (see
> [LICENSE](LICENSE) and [SAFETY.txt](SAFETY.txt)).

## What carries over from the CML+

Proven on the SDS1000CML+, and taken over unchanged or with the board differences of the specs:

- **Takeover without flashing:** an agent started from a USB stick inherits the vendor app's FPGA
  descriptors, stops it at an idle landing, and runs our app in its place; a power cycle without the
  stick brings back the vendor firmware. A/B app and agent slots with health rollback, updates over
  the network with `otactl` ([`ota/`](ota/README.md)).
- **The identity gate:** the agent takes over only the DL+ vendor bitstream (CS1 `0x12`, spec 01
  §2.3). A CML+ stick refuses a DL+ and a DL+ stick refuses a CML+; no override skips this.
- **The product:** the LCD and front panel, the web UI and phone remote, SCPI over VXI-11,
  measurements, math, FFT, protocol decode and triggers, from open-dso-core.
  Average, ERES and Precision can be chosen, but do not yet change the record.
- **The diagnostics stick:** a passive-then-active recorder of what the vendor firmware does, with
  board checks against the SDS1102CML+ reference.

**Calibrate your own scope:** on top of the factory calibration, the scope measures its own zeros,
offset slopes and gains; [docs/calibration.md](docs/calibration.md) says how, step by step.

**Absent on the DL+:** everything that needs the CML+'s external SRAM: the gap-free roll stream,
the BUS stream view, SOUND, the deep record and super-resolution stacked in the FPGA. The firmware
refuses these with the reason.

## Getting it started on a unit

The stick layout is the CML+'s: an MBR stick with one FAT32 partition, `startup.sh`, `ota/` and
`agent-slots/` at its root ([`ota/README.md`](ota/README.md#making-a-boot-stick)). How the vendor
app starts it depends on its version (spec 01 §2):

- **6.02.01.10R2 and later:** the vendor app runs `startup.sh` from the stick once per app lifetime,
  at boot with the stick in or at the first hotplug.
- **6.02.01.08 and .09:** no USB hook. With the stick in and the scope on the LAN, start it from a
  computer with `otactl launch <scope-ip>`, which sends the vendor app
  `SHELLCMD "/usr/bin/siglent/usr/media/U-disk0/startup.sh &"` over VXI-11, once per boot.

Recovery is always: take the stick out and power-cycle.

## Layout

| Path | What |
|---|---|
| [`specs/`](specs/) | the DL+ specifications, as differences from the open-sds1000cml specs |
| [`app/`](app/README.md) | the board-support package and application (Go, ARMv7) |
| [`fpga/`](fpga/README.md) | the FPGA images (Verilog, Cyclone IV EP4CE10) |
| [`ota/`](ota/README.md) | the on-device agent, `otactl`, the boot stick and the diagnostics stick |
| `tools/` | `deploy.sh`, `sds_calfile.py` (the calibration file), the sigrok oracle for the decoder cross-checks |
| [`docs/`](docs/) | how to calibrate your scope |
| [`demo/`](demo/) | the simulator demo's setup (`demo.json`) and the recorded captures it can replay |
| [`bench/`](bench/) | the wiring and signal sources of the test bench, for recorded sessions run on a real scope |
| [`model/`](model/) | the engineering model |

## Build and test

```sh
make test              # app and ota test suites
make -C app app        # the ARMv7 app
make -C ota dist       # agent + otactl, and the USB stick tree
```

## License

MIT, see [`LICENSE`](LICENSE).
