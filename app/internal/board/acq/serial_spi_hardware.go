// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"math"

	core "github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// unitsPerNs is the time units of the receivers on the samples in a
// nanosecond.
const unitsPerNs = sramcapture.SampleTickHz / 1e9

// phaseUnits is how far after the first line's crossing (on channel ch) the
// receiver on the samples takes the other line, in its time units: the
// channels' sampling phase, so the data is taken at the crossing itself, the
// middle of a bit whose data changes on the other edge.
// TRLC-LINKS: REQ-SDS-229
func phaseUnits(ch int) int {
	phase := int(math.Round(sramcapture.ChannelPhaseNs * unitsPerNs))
	if ch == 0 {
		return -phase
	}
	return phase
}

// sampleSPIGap is the idle gap, in receiver clocks, that frames an SPI bus
// clocked at rate on the samples: one and a half clock periods, and at least
// two receiver clocks more than one period (an edge's clock is quantised to
// a receiver clock).
// TRLC-LINKS: REQ-SDS-229
func sampleSPIGap(rate float64) int {
	period := sramcapture.ReceiverHz / rate
	return max(int(math.Round(1.5*period)), int(math.Ceil(period))+2)
}

// PlanHardwareSPI plans the image's SPI receiver: on the samples (sample) to
// a clock of ReceiverHz, on the line levels (sramcapture.ReceiverHz) to a clock of
// six receiver ticks.
// TRLC-LINKS: REQ-SDS-013, REQ-SDS-229
func PlanHardwareSPI(p *core.SerialParams, sample bool) sramcapture.SPITriggerConfig {
	if p.Proto != core.SerSPI || !p.HaveThr || p.SPIClockHz <= 0 || p.ChA < 0 || p.ChA > 1 || p.ChB != 1-p.ChA || len(p.Bytes) > 4 || math.IsNaN(p.Threshold) || math.IsInf(p.Threshold, 0) || p.Threshold < 0 || p.Threshold > 255 {
		return sramcapture.SPITriggerConfig{}
	}
	rate := float64(p.SPIClockHz)
	ticks := math.Round(1.5 * sramcapture.ReceiverHz / rate)
	if math.IsNaN(p.SPIDelayNs) || math.IsInf(p.SPIDelayNs, 0) {
		return sramcapture.SPITriggerConfig{}
	}
	if !sample && math.Abs(p.SPIDelayNs)+1e9/sramcapture.ReceiverHz >= 0.5e9/rate {
		// the level receiver reads the data at the edge to a tick: a delay
		// the eye does not hold around that needs the receiver on the samples
		return sramcapture.SPITriggerConfig{}
	}
	if sample {
		// One sampling edge a receiver clock.
		if rate > sramcapture.ReceiverHz {
			return sramcapture.SPITriggerConfig{}
		}
		ticks = float64(sampleSPIGap(rate))
	} else if ticks < 9 {
		return sramcapture.SPITriggerConfig{}
	}
	if ticks > 0xffffff {
		return sramcapture.SPITriggerConfig{}
	}
	c := sramcapture.SPITriggerConfig{Enabled: true, ClockChannel: uint8(p.ChA), Inverted: p.Inverted, CPOL: p.CPOL, CPHA: p.CPHA, MSB: p.MSB, GapTicks: uint32(ticks), Length: uint8(len(p.Bytes))} //nolint:gosec // G115: the checks above bound each field
	if sample {
		c.Delay = int8(spiDelayUnits(p.SPIDelayNs, p.ChA)) //nolint:gosec // G115: spiDelayUnits clamps to -128..127
	}
	for _, b := range p.Bytes {
		if b < 0 || b > 255 {
			return sramcapture.SPITriggerConfig{}
		}
		c.Pattern = c.Pattern<<8 | uint32(b)
	}
	return c
}

// spiDelayUnits is the receiver on the samples' data delay register for a
// delay of ns after the sampling edge with the clock on clockCh: the
// channels' phase and the delay, in SampleTickHz units, within the
// register's -128..127.
// TRLC-LINKS: REQ-SDS-229, REQ-SDS-230
func spiDelayUnits(ns float64, clockCh int) int {
	return max(-128, min(127, phaseUnits(clockCh)+int(math.Round(ns*unitsPerNs))))
}

// The software SPI decoder reads the data line where this receiver does.
// TRLC-LINKS: REQ-SDS-229
func init() { core.SPIDataDelayNs = SPIDelayFPGA }

// SPIDelayFPGA is the delay after the sampling edge the receiver on the
// samples reads SPI's data at for a delay of ns asked, with the clock on
// clockCh: its register holds -16 to 16 ns with the channels' phase.
// TRLC-LINKS: REQ-SDS-229, REQ-SDS-230
func SPIDelayFPGA(ns float64, clockCh int) float64 {
	return float64(spiDelayUnits(ns, clockCh)-phaseUnits(clockCh)) / unitsPerNs
}
