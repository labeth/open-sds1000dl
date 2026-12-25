// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"math"
	"testing"

	core "github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// The general image's UART receiver reads 8N1 where whole-tick bit times
// and a transmitter's 2 % keep the stop bit's sample inside it: every
// standard rate to 3 MBd and a bit of a whole ten or twenty ticks, not a bit
// of 6, 12.5 or 15.6 ticks, nor one shorter than four.
// TRLC-LINKS: REQ-SDS-013, REQ-SDS-229
func TestGeneralUARTReach(t *testing.T) {
	tick := sramcapture.ReceiverHz
	for _, baud := range []float64{300, 9600, 115200, 921600, 1e6, 2e6, 3e6, tick / 20, tick / 10} {
		if !generalUARTReach(baud, 10) {
			t.Fatalf("%.0f Bd out of the general receiver's reach", baud)
		}
	}
	for _, baud := range []float64{tick / 15.6, tick / 12.5, tick / 6, tick / 3, tick / 2, tick} {
		if generalUARTReach(baud, 10) {
			t.Fatalf("%.0f Bd within the general receiver's reach", baud)
		}
	}
}

// The receiver on the samples plans every data width and parity the
// decoder reads, a bit time in its own units, to a bit of two
// receiver clocks.
// TRLC-LINKS: REQ-SDS-229
func TestPlanHardwareSampleUART(t *testing.T) {
	p := core.SerialParams{Proto: core.SerUART, Baud: 20000000, Bits: 9, Parity: "odd", ChA: 1, Inverted: true, HaveThr: true, Threshold: 120, Bytes: []int{0x55, 0xaa}}
	if PlanHardwareUART(&p, false).Enabled {
		t.Fatal("20 MBd 9O1 planned on the level receiver")
	}
	c := PlanHardwareUART(&p, true)
	want := sramcapture.UARTTriggerConfig{Enabled: true, Channel: 1, Inverted: true, PeriodUnits: uint32(math.Round(sramcapture.SampleTickHz / 20e6)), Bits: 9, Parity: 2, Resync: true, Pattern: 0x55aa, Length: 2}
	if c != want {
		t.Fatalf("plan %+v, want %+v", c, want)
	}
	q := p
	q.Baud = int(sramcapture.ReceiverHz / 2 * 1.0023) // as detection measures the fastest rate
	if c := PlanHardwareUART(&q, true); c.PeriodUnits != 256 {
		t.Fatalf("the fastest rate, measured high: %+v", c)
	}
	for _, change := range []func(*core.SerialParams){
		func(p *core.SerialParams) { p.Baud = int(sramcapture.ReceiverHz / 2 * 1.12) },
		func(p *core.SerialParams) { p.Baud = 300 },
		func(p *core.SerialParams) { p.Bits = 4 },
		func(p *core.SerialParams) { p.Parity = "mark" },
		func(p *core.SerialParams) { p.Bits, p.Bytes = 7, []int{0x80} },
	} {
		q := p
		change(&q)
		if PlanHardwareUART(&q, true).Enabled {
			t.Fatalf("planned %+v", q)
		}
	}
}
