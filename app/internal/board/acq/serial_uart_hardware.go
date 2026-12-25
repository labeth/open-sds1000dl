// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"math"

	"github.com/labeth/open-dso-core/decode"
	core "github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// PlanHardwareUART plans the image's UART receiver: on the line levels
// (sramcapture.ReceiverHz), 8N1 within generalUARTReach; or on the samples (sample), 5 to 9
// data bits with no, even or odd parity, a bit of two receiver clocks
// (31.25 MBd) to about two milliseconds, every edge in a frame re-timing the bits after it.
// TRLC-LINKS: REQ-SDS-013, REQ-SDS-229
func PlanHardwareUART(p *core.SerialParams, sample bool) sramcapture.UARTTriggerConfig {
	// Hardware must not silently substitute the edge-trigger level for the
	// decoder's automatic threshold. Auto slicing remains a software request.
	if !p.HaveThr || p.Proto != core.SerUART || p.Baud <= 0 || len(p.Bytes) > 4 || p.ChA < 0 || p.ChA > 1 ||
		math.IsNaN(p.Threshold) || math.IsInf(p.Threshold, 0) || p.Threshold < 0 || p.Threshold > 255 {
		return sramcapture.UARTTriggerConfig{}
	}
	bits := p.Bits
	if bits == 0 {
		bits = 8
	}
	var par uint8
	switch p.Parity {
	case "", core.ParityNone:
	case "even":
		par = 1
	case "odd":
		par = 2
	default:
		return sramcapture.UARTTriggerConfig{}
	}
	c := sramcapture.UARTTriggerConfig{Enabled: true, Channel: uint8(p.ChA), Inverted: p.Inverted, Length: uint8(len(p.Bytes))} //nolint:gosec // G115: the checks above bound each field
	if sample {
		per := int(math.Round(sramcapture.SampleTickHz / float64(p.Baud)))
		if per < sramcapture.MinSamplePeriod && 50*per >= 49*sramcapture.MinSamplePeriod {
			// a rate measured up to 2 % past the fastest: the receiver re-times
			// on every edge
			per = sramcapture.MinSamplePeriod
		}
		if per < sramcapture.MinSamplePeriod || per > 0xffffff || bits < 5 || bits > 9 {
			return sramcapture.UARTTriggerConfig{}
		}
		c.PeriodUnits, c.Bits, c.Parity, c.Resync = uint32(per), uint8(bits), par, true
	} else {
		if bits != 8 || par != 0 || !generalUARTReach(float64(p.Baud), 10) {
			return sramcapture.UARTTriggerConfig{}
		}
		c.BitTicks = uint32(math.Round(sramcapture.ReceiverHz / float64(p.Baud)))
	}
	for _, b := range p.Bytes {
		if b < 0 || b > 255 || b >= 1<<bits {
			return sramcapture.UARTTriggerConfig{}
		}
		c.Pattern = c.Pattern<<8 | uint32(b)
	}
	return c
}

// generalUARTReach reports whether the general image's UART receiver reads
// a frame of frameBits at baud from a transmitter within 2 % of it: the
// receiver counts whole receiver ticks (sramcapture.ReceiverHz) a bit from
// a start edge seen to a tick and never re-times, so its sampling point
// drifts by the bit's rounding and the transmitter's error over the frame.
// The drift to the stop bit's centre, and a tick each for the start edge and
// the line's slicing, must stay inside half a bit: 8N1 to 3 MBd, and faster
// rates whose bit is close to a whole number of ticks.
// TRLC-LINKS: REQ-SDS-013, REQ-SDS-229
func generalUARTReach(baud, frameBits float64) bool {
	if !(baud > 0) {
		return false
	}
	bit := sramcapture.ReceiverHz / baud
	ticks := math.Round(bit)
	return ticks >= 4 && ticks <= 0xffffff && (frameBits-0.5)*(math.Abs(ticks-bit)+0.02*bit)+2 <= bit/2
}

// SampleUARTMatchLagS is how long after the matched frame's stop-bit
// centre the FPGA's trigger lands with the UART receiver on the samples:
// the receiver's latency (decode.SampleUARTLatency receiver clocks)
// and the trigger path's eight acquisition words.
const SampleUARTMatchLagS = (decode.SampleUARTLatency*sramcapture.ReceiverNs + 8*sramcapture.RawWordNs) * 1e-9

// generalI2CReachHz is the fastest I2C clock the general image's receiver
// takes: it samples SCL and SDA together, 16 ns apart, which holds
// fast-mode plus (1 MHz, data set up 50 ns before SCL rises: three samples) but not
// high-speed mode's 10 ns; a measured clock past it (with margin for the
// measurement) runs on the fast image's receiver on the samples.
const generalI2CReachHz = 1_500_000
