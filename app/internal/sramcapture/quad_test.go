// ENGMODEL-OWNER-UNIT: FU-APP-SRAMCAPTURE

package sramcapture

import (
	"context"
	"testing"
)

// countWrites counts the writes of one register through the fake bus.
type countWrites struct {
	*fakeBus
	sel, n int
}

func (c *countWrites) RawWrite(s, v uint16) error {
	if int(s) == c.sel {
		c.n++
	}
	return c.fakeBus.RawWrite(s, v)
}

// The one-channel mode: Arm sets register 15 bit 10 only when the rate
// register says the mode differs, a record of it reads as four samples a
// word at twice the rate, RestartEncode keeps it, and a decimated or
// counter capture in it is refused.
// TRLC-LINKS: REQ-SDS-293
func TestQuadMode(t *testing.T) {
	f := frozenBus()
	f.revision, f.flags, f.staged[15] = 10, 4, SampleRateMHz
	bus := &countWrites{fakeBus: f, sel: 15}
	c := &Capture{bus: bus}
	arm := func(quad bool) {
		t.Helper()
		f.flags = 4
		if err := c.Arm(context.Background(), Config{PreWords: Words / 2, PostWords: Words / 2, Normal: true, Quad: quad}); err != nil {
			t.Fatal(err)
		}
	}
	arm(false)
	if bus.n != 0 {
		t.Fatalf("a two-channel arm on a two-channel fabric wrote register 15 %d times", bus.n)
	}
	arm(true)
	if bus.n != 1 || f.encode != encodeAll|quadMode {
		t.Fatalf("the one-channel arm: %d writes, register 15 %#x", bus.n, f.encode)
	}
	arm(true)
	if bus.n != 1 {
		t.Fatal("a second one-channel arm rewrote register 15")
	}
	m, err := c.Status()
	if err != nil {
		t.Fatal(err)
	}
	if !m.Quad || m.SamplesPerWord != 4 || m.SampleRateHz != 2*SampleRateHz {
		t.Fatalf("a one-channel record: quad %v, %d samples a word at %g", m.Quad, m.SamplesPerWord, m.SampleRateHz)
	}
	if err := c.RestartEncode(); err != nil || f.encode != encodeAll|quadMode {
		t.Fatalf("restart: %v, register 15 %#x", err, f.encode)
	}
	arm(false)
	if f.encode != encodeAll {
		t.Fatalf("back to two channels: register 15 %#x", f.encode)
	}
	if m, err = c.Status(); err != nil || m.Quad || m.SamplesPerWord != 2 {
		t.Fatalf("a two-channel record: %+v %v", m, err)
	}
	for _, cfg := range []Config{
		{PreWords: 1, PostWords: 1, Normal: true, Quad: true, DecimationLog2: 4},
		{PreWords: 1, PostWords: 1, Normal: true, Quad: true, Source: Counter},
	} {
		if cfg.Check() == nil {
			t.Fatalf("%+v passed the check", cfg)
		}
	}
}
