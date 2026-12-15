# 01 — System Architecture

As CML spec 01 (single process, single owner of the GPMC bus, fd inheritance, health and
supervision), with the platform facts and the entry points below.

---

## 1. Platform

| Item | Value |
|---|---|
| Kernel command line | `console=ttyO0,115200n8 root=ubi0:rootfs ro ubi.mtd=7,2048 rootfstype=ubifs` |
| Root file system | UBIFS on `mtd7`, **read-only** |
| `/tmp` | on the read-only root: not writable. Use `/dev` (tmpfs) or the USB stick. |
| User data | `ubi1_0` at `/usr/bin/siglent/usr` (read-write) |
| USB stick | `/dev/sda1`, vfat, mounted by the vendor app at `/usr/bin/siglent/usr/media/U-disk0` |
| Vendor app | `/usr/bin/siglent/SDS1000_arm.app`, started by `rcS` as `./*.app &` from `/usr/bin/siglent` |
| Other services from `rcS` | `telnetd` (port 23, root login with a password), `portmap` (111); the vendor app serves VXI-11 |

NAND partitions (`/proc/mtd`):

| mtd | Name | Size | Firmware may write |
|---|---|---|---|
| 0–3 | SPL and three backups | 128 KiB each | never |
| 4 | U-Boot | 1.9 MiB | never |
| 5 | U-Boot Env | 128 KiB | never |
| 6 | Manufacturedata | 3 MiB | never |
| 7 | rootfs | 43 MiB | never |
| 8 | kerneldata | 6 MiB | never |
| 9 | firmdata0 (calibration, model configuration) | 50 MiB | never |
| 10 | firmdata1 | 50 MiB | never |
| 11 | datafs (user data volume) | 101 MiB | only its own files under `/usr/bin/siglent/usr` |

`/dev/keyboard.dat` (tmpfs) holds the vendor app's key journal, as on the CML+.

## 2. Getting control: the entry points

The CML+ firmware is started by a vendor hook that runs `startup.sh` from the USB stick root. The
hook runs as root from inside the vendor app, so the shell and everything it starts inherit the
app's open `/dev/Gpmc` and `/dev/fpga_key` descriptors (CML spec 01 §2.3). The DL+ has this hook
only from vendor version `6.02.01.10R2`.

### 2.1 Vendor 6.02.01.10R2 and later: the USB hook

The vendor app's USB poll thread, when the number of `/dev/sd*` nodes rises and the stick has been
mounted, checks for `/usr/bin/siglent/usr/media/U-disk0/startup.sh` and runs it with `system()`.
It does this **once per app lifetime**: at boot with the stick in, or at the first hotplug after
boot. A second insertion runs nothing until the next power cycle.

The hook blocks the vendor app's USB thread until the script returns. `startup.sh` must start its
long-running work in the background and return.

The stick layout, the boot anchor and the agent are the CML+'s (CML `ota/`), unchanged.

### 2.2 Vendor 6.02.01.08 and .09: no hook

These versions have no USB hook. Two entry points need no change to the unit:

1. **The vendor shell command over SCPI.** The vendor app accepts `SHELLCMD "<command>"` over
   VXI-11 (TCP, portmap 111) and USB-TMC, and runs the command with `system()` as root. The command
   inherits the app's descriptors exactly as the USB hook does. The host sends, once per boot:

   ```
   SHELLCMD "/usr/bin/siglent/usr/media/U-disk0/startup.sh &"
   ```

   The trailing `&` is required: the call blocks the vendor app's SCPI thread until the command
   returns. `otactl` gets a `launch` command that sends this over its existing VXI-11 client.
   (unconfirmed on `.09`: present in `.08`, removed in `.10R2`.)
2. **telnet** with the root password, then run `startup.sh` by hand. The shell is not a child of the
   vendor app and inherits **nothing**: the agent stays in coexist mode and takeover refuses. Use it
   for diagnostics only.

Updating the unit's vendor firmware to `.10R2` or later (the vendor's own USB update) gives it the
hook of §2.1. It also replaces the kernel in `.13`. That is the owner's choice per unit, never
something the firmware does.

### 2.3 Identity gate

A CML+ stick on a DL+ must not take it over, and a DL+ stick must not take over a CML+. The agent
reads the FPGA version (CS1 `0x12`) on its inherited descriptor after it has stopped the vendor
app and **before it kills it**, and takes over only when the whole 16-bit word is the value its app
supports. The CML+ agent already does this (it requires `0x0052`), so a CML+ stick refuses a DL+
and leaves the vendor app alive (in STOP).

No override skips the identity check. The CML+ agent's takeover `force` option (for a vendor app
that no longer answers) skips the idle check and, with it, the version comparison; a DL+ agent
keeps the two separate, and a CML+ stick is never forced on a unit whose type is unknown.

| Board | Vendor bitstream version, CS1 `0x12` |
|---|---|
| CML+ | `0x0052` |
| DL+ | low byte `0x31`, high byte unknown (unconfirmed; read the whole word in bring-up check B1) |

## 3. Bus discipline, supervision

As CML spec 01 §3–§4. The watchdog is the same device (`/dev/watchdog`, 10:130), unheld while the
vendor app runs.

## 4. Other GPIO and peripherals

| Item | Use | Firmware |
|---|---|---|
| GPIO7 | LCD backlight | as CML+ |
| GPIO113 | pass/fail output: `0` = fail, `1` = pass/idle (`rcS` drives it high at boot) | leave high |
| GPIO112 | board LED (`leds-gpio`) | unused |
| GPIO115 | `/dev/fpga_key` interrupt line | through `/dev/fpga_key` only |
| `ehrpwm.0` | buzzer, 10 kHz at 50 % duty | as CML+ |
| I2C1 | PMIC `tps65910` (0x2d), board CPLD register (0x35), LED driver `tlc59108` (0x40), EEPROMs (0x50, 0x51) | never written |
