// ENGMODEL-OWNER-UNIT: FU-APP-SRAMCAPTURE

package sramcapture

import (
	"context"
	"testing"
)

// peakBus is an image that keeps peak pairs on asking: register 79 marks it,
// register 28 reads the decimation register 18 asked for, bit 5 its peak
// pairs (register 18 bit 6).
type peakBus struct {
	*fakeBus
	mark uint16
}

// TRLC-LINKS: REQ-SDS-010
func (b peakBus) Read(p uint8, s uint16) (uint16, error) {
	if p == 1 {
		switch r := b.staged[18]; s {
		case 79:
			return b.mark, nil
		case 28:
			return r&0x1f | r>>1&0x20, nil
		case 29:
			if r&0x1f != 0 {
				return 16, nil
			}
			return 8, nil
		}
	}
	return b.fakeBus.Read(p, s)
}

// The DL+ general image keeps peak pairs on asking (register 79 0x5044): it
// says so; a decimated record asked for them sets register 18's bit 6 beside
// the decimation (never at the full rate), and the record read back says it
// holds them (register 28 bit 5) at the decimation asked for.
// TRLC-LINKS: REQ-SDS-010
func TestPeakDetect(t *testing.T) {
	f := frozenBus()
	f.revision = 10
	c := client(t, f)
	if peak, err := c.PeakDetect(); err != nil || peak {
		t.Fatalf("an image without the mark keeps peak pairs: %v %v", peak, err)
	}
	c.bus = peakBus{f, 0x5044}
	if peak, err := c.PeakDetect(); err != nil || !peak {
		t.Fatalf("peak detect %v %v", peak, err)
	}
	for _, tc := range []struct {
		log        uint8
		peak, pick bool
		want       uint16
	}{{8, true, false, 8 | 1<<6}, {8, false, true, 8 | 1<<5}, {8, false, false, 8}, {0, true, false, 0}} {
		f.flags = 4 | 16 | 32 | 64
		if err := c.Arm(context.Background(), Config{Normal: true, PostWords: 16, DecimationLog2: tc.log, Peak: tc.peak, Pick: tc.pick}); err != nil {
			t.Fatal(err)
		}
		if f.staged[18] != tc.want {
			t.Fatalf("log %d peak %v: register 18 = %x, want %x", tc.log, tc.peak, f.staged[18], tc.want)
		}
		f.staged[15], f.staged[19] = SampleRateMHz, 2 // the converters' rate, locked
		m, err := c.Status()
		if err != nil {
			t.Fatal(err)
		}
		if m.PeakPairs != (tc.peak && tc.log != 0) || m.Decimation != 1<<tc.log {
			t.Fatalf("log %d peak %v: record peak pairs %v decimation %d", tc.log, tc.peak, m.PeakPairs, m.Decimation)
		}
	}
}
