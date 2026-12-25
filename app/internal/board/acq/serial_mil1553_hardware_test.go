// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"math"
	"testing"

	core "github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// TRLC-LINKS: REQ-SDS-013, REQ-SDS-018
func TestPlanHardwareMIL1553(t *testing.T) {
	p := core.SerialParams{Proto: core.SerMIL1553, HaveThr: true, Threshold: 103, Baud: 1000000, ChA: 1, Inverted: true, Bytes: []int{0xa55a}}
	c := PlanHardwareMIL1553(&p)
	if !c.Enabled || c.BitTicks != uint32(math.Round(sramcapture.ReceiverHz/1e6)) || c.Pattern != 0xa55a || c.MatchAny || c.Channel != 1 || !c.Inverted {
		t.Fatalf("plan %+v", c)
	}
	for _, mutate := range []func(*core.SerialParams){func(p *core.SerialParams) { p.Baud = 0 }, func(p *core.SerialParams) { p.Baud = 20000000 }, func(p *core.SerialParams) { p.HaveThr = false }, func(p *core.SerialParams) { p.Bytes = []int{0x10000} }, func(p *core.SerialParams) { p.Bytes = []int{1, 2} }, func(p *core.SerialParams) { p.ChA = 2 }} {
		q := p
		mutate(&q)
		if PlanHardwareMIL1553(&q).Enabled {
			t.Fatalf("invalid plan %+v", q)
		}
	}
	p.Bytes = nil
	c = PlanHardwareMIL1553(&p)
	if !c.Enabled || !c.MatchAny {
		t.Fatalf("any word %+v", c)
	}
}
