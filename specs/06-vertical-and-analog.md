# 06 — Vertical and Analog Front End

As CML spec 06. The vendor DL+ application drives the front end with the CML+ code, byte for byte:
the same SPI transports, the same relay word, the same gain-DAC bytes, the same offset and
trigger-level DACs on CS3. The differences are in the calibration values, and in the relay-word bit
that the one-channel 500 MS/s mode uses (§5).

---

## 1. Transports

| Device | Carries | Format |
|---|---|---|
| `/dev/spidev1.0` | relay word (coupling, DC filter, attenuator, trigger coupling) | 24 bits, SPI mode 3 |
| `/dev/spidev1.1` | gain DAC, both channels | 8-bit transfers, mode 3, two bytes per write: **C2 first, then C1** |
| CS3 `0x10`/`0x30`, `0x11`/`0x31` | offset DAC C1, C2 | low byte, then high byte (self-latches) |
| CS3 `0x14`/`0x34`, `0x15`/`0x35`, `0x16`/`0x36` | trigger-level DACs | as CML spec 05 |
| CS3 `0x12`/`0x13`, `0x32`/`0x33` | per-channel auxiliary DAC constants | as CML+ |

## 2. Gain DAC value

The gain byte for channel *c* at V/div step *v* is the **low byte** of the calibration record's
gain-DAC field: `gainDAC & 0xff` (spec 10 §2). Some DL+ records carry a high byte; it is never sent.

## 3. One V/div change

The order of CML spec 06 applies unchanged:

1. If the channel is the trigger source, recommit the trigger level (CS3, CML spec 05).
2. Front end: for each channel, write its auxiliary DAC constants (CS3 `0x12`/`0x13` or
   `0x32`/`0x33`); write the gain bytes (spidev1.1); write the 24-bit relay word (spidev1.0).
3. Wait for the relays to settle (as CML+).
4. Write the gain bytes again, then the offset DAC (CS3 low, high).

The offset code is `zero + (position − 230) × gain`, sign per invert, from the channel's
calibration record, as CML spec 06 §5.

## 4. Ladder, coupling, offset range

As CML spec 06 §3–§6: 12 V/div steps per channel, 10 mV/div – 10 V/div, the attenuator engaged
from step 7, the same coupling bits and offset range.

## 5. Relay bit 7: input routing in the one-channel mode

CML spec 06 §3 gives bit 7 of each channel byte as fixed: 0 in the C1 byte, 1 in the C2 byte. The
vendor app (shared with the CML+) changes it by channel mode:

| Mode | C1 byte bit 7 | C2 byte bit 7 |
|---|---|---|
| both channels, and every mode outside the one-channel 500 MS/s mode | 0 | 1 |
| one-channel 500 MS/s mode, C1 (vendor channel mode 0) | **1** | 1 |
| one-channel 500 MS/s mode, C2 (vendor channel mode 1) | 0 | **0** |

The DL+ firmware writes these values for the one-channel mode of spec 03 §1. They route the one
channel's input to the other channel's converter cores, which is what lets four cores sample one
channel. Bring-up check B4 confirms the routing before the firmware depends on it.
