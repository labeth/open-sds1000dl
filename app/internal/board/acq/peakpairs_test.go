// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// pairMem is the DL+ general image: it decimates by picking and, asked to,
// into peak pairs (peak), its record's words (min, max) pairs from word
// lead, each a Q8.8 word, the maximum's C1 fraction marked
// (peakMaxMark).
type pairMem struct {
	*fakeMem
	peak bool
	lead uint32
}

func (m pairMem) PickDecimation() (bool, error) { return true, nil }
func (m pairMem) PeakDetect() (bool, error)     { return m.peak, nil }

// pairCodes is pair k's C1 and C2 minimum and maximum.
func pairCodes(k int) (lo1, hi1, lo2, hi2 uint8) {
	return uint8(40 + k%7), uint8(200 - k%5), uint8(10 + k%3), uint8(240 - k%4)
}

func (m pairMem) RecallForward(_ context.Context, offset, count uint32, dst io.Writer) (int64, error) {
	b := make([]byte, 4*count)
	for i := range count {
		w := offset + i
		k := (int(w) - int(m.lead)) >> 1 // pair k; word 0 before a lead of 1 ends pair -1
		lo1, hi1, lo2, hi2 := pairCodes(k)
		if (w-m.lead)&1 == 0 {
			b[4*i], b[4*i+1], b[4*i+2], b[4*i+3] = 0, lo1, 0, lo2
		} else {
			b[4*i], b[4*i+1], b[4*i+2], b[4*i+3] = peakMaxMark, hi1, 0, hi2
		}
	}
	n, err := dst.Write(b)
	return int64(n), err
}

func (m pairMem) RecallReadsOf(ctx context.Context, _ sramcapture.Metadata, reads ...sramcapture.RecordRead) error {
	for _, r := range reads {
		if r.Bucket != 0 {
			m.envelopes++
		}
		if _, err := m.RecallForward(ctx, r.Offset, r.Count, r.Dst); err != nil {
			return err
		}
	}
	return nil
}

// In Peak Detect at a decimating timebase, on an image that keeps peak pairs,
// the plan's records are the pairs alone and the capture asks the fabric for
// them, not for picked samples; Normal picks as before, the full rate needs
// neither, and an image without them refuses Peak Detect: it would record picked
// samples as a peak record.
// TRLC-LINKS: REQ-SDS-010
func TestPeakDetectPlansFabricPairs(t *testing.T) {
	for _, tc := range []struct {
		name       string
		peakImage  bool
		mode       hal.AcqMode
		tdiv       float64
		peak, pick bool
		content    sample.ContentSet
	}{
		{"peak detect, slow", true, hal.PeakDetect, 10e-3, true, false, sample.ContentSetOf(sample.PeakPairs)},
		{"normal, slow", true, hal.Normal, 10e-3, false, true, sample.ContentSetOf(sample.RawDecimated, sample.PeakPairs)},
		{"peak detect, full rate", true, hal.PeakDetect, 1e-6, false, false, sample.ContentSetOf(sample.RawFullRate, sample.PeakPairs)},
		{"peak detect, no fabric pairs", false, hal.PeakDetect, 10e-3, false, false, 0},
	} {
		m := &fakeMem{freezeAt: 1, caps: map[string]bool{}}
		b := New(Config{Memory: pairMem{fakeMem: m, peak: tc.peakImage}, Panel: &cs3Log{}})
		b.SetFrontEnd(frontEnd{})
		if c := b.ProbeImage(func(string, ...any) {}); c.PeakDetect != tc.peakImage {
			t.Fatalf("%s: probed peak detect %v", tc.name, c.PeakDetect)
		}
		plan, err := b.Planner().Plan(hal.Request{Mode: tc.mode, Channels: []int{0, 1}, TimePerDivS: tc.tdiv, PretrigFrac: .5})
		if tc.content == 0 {
			if err == nil || !strings.Contains(err.Error(), noPeakDetect) {
				t.Errorf("%s: %v, want it refused", tc.name, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if plan.Content != tc.content || plan.Pick != tc.pick {
			t.Fatalf("%s: content %v pick %v", tc.name, plan.Content, plan.Pick)
		}
		if err := b.Acquirer().Configure(plan); err != nil {
			t.Fatal(err)
		}
		if err := b.Acquirer().Arm(); err != nil {
			t.Fatal(err)
		}
		cfg := m.armed[len(m.armed)-1]
		if cfg.Peak != tc.peak || cfg.Pick != tc.pick || (cfg.DecimationLog2 != 0) != (tc.tdiv > 1e-3) {
			t.Fatalf("%s: armed peak %v pick %v decimation 2^%d", tc.name, cfg.Peak, cfg.Pick, cfg.DecimationLog2)
		}
	}
}

// A peak record is read as the fabric's pairs: refused as samples; a window
// of it, from either word, starts at its first whole pair and holds whole
// pairs, each the bucket's extremes in the trace's order, codes only, a
// word's interval apart, the trigger where it lies; the screen and the
// whole record (STOP) are windows of pairs too.
// TRLC-LINKS: REQ-SDS-010
func TestPeakRecordReadsAsPairs(t *testing.T) {
	m := &fakeMem{freezeAt: 1, caps: map[string]bool{}}
	pm := pairMem{fakeMem: m, peak: true, lead: 1}
	b := New(Config{Memory: pm, Panel: &cs3Log{}})
	b.SetFrontEnd(frontEnd{})
	b.ProbeImage(func(string, ...any) {})
	plan, err := b.Planner().Plan(hal.Request{Mode: hal.PeakDetect, Channels: []int{0, 1}, TimePerDivS: 10e-3, PretrigFrac: .5})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Acquirer().Configure(plan); err != nil {
		t.Fatal(err)
	}
	if err := b.Acquirer().Arm(); err != nil {
		t.Fatal(err)
	}
	log := m.armed[len(m.armed)-1].DecimationLog2
	m.meta = sramcapture.Metadata{
		Frozen: true, Ready: true, Triggered: true, Length: 8192, TriggerIndex: 4096, Revision: 10, RecordID: 3,
		SamplesPerWord: 1, FractionBits: 8, SampleBits: 16, Decimation: 1 << log,
		SampleRateHz: sramcapture.SampleRateHz / float64(uint32(1)<<log), PeakPairs: true,
	}
	st, err := b.Acquirer().Wait(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	read := func(w hal.Window) (*sample.Frame, error) {
		f := &sample.Frame{}
		return f, b.Readout().Read(context.Background(), hal.ReadRequest{Record: st.Record, Windows: []hal.Window{w}}, []*sample.Frame{f}, nil)
	}
	if _, err := read(hal.Window{Role: hal.Main, StartSample: -10, Span: 20, Want: sample.RawDecimated}); err == nil {
		t.Fatal("a peak record's words read as decimated samples")
	} else if _, ok := hal.AsRefusal(err); !ok {
		t.Fatalf("samples of a peak record: %v", err)
	}
	for _, start := range []int64{-10, -9} { // word 4086 a pair's maximum, 4087 a minimum
		f, err := read(hal.Window{Role: hal.Main, StartSample: start, Span: 21, Want: sample.PeakPairs})
		if err != nil {
			t.Fatal(err)
		}
		if f.Content != sample.PeakPairs || f.Len() != 20 || f.TriggerAt != 9 || f.SampleS != plan.SampleS || f.Traces[0].Precision != nil {
			t.Fatalf("from %d: content %v len %d trigger at %g sample %g (plan %g) precision %v", start, f.Content, f.Len(), f.TriggerAt, f.SampleS, plan.SampleS, f.Traces[0].Precision != nil)
		}
		first := (4087 - 1) / 2 // the first whole pair
		for j := range 10 {
			lo1, hi1, lo2, hi2 := pairCodes(first + j)
			c1, c2 := f.Traces[0].Codes8[2*j:2*j+2], f.Traces[1].Codes8[2*j:2*j+2]
			if min(c1[0], c1[1]) != lo1 || max(c1[0], c1[1]) != hi1 || min(c2[0], c2[1]) != lo2 || max(c2[0], c2[1]) != hi2 {
				t.Fatalf("from %d: pair %d C1 %v C2 %v, want %d..%d %d..%d", start, j, c1, c2, lo1, hi1, lo2, hi2)
			}
		}
	}
	sr, ok := b.Readout().(hal.ScreenReader)
	if !ok {
		t.Fatal("the board's readout places no screen window")
	}
	for _, req := range []hal.ScreenRequest{{PosFrac: .5}, {Record: true}} {
		w, err := sr.ScreenWindow(req)
		if err != nil || w.Want != sample.PeakPairs {
			t.Fatalf("screen %+v: window %+v %v", req, w, err)
		}
		f, err := read(w)
		if err != nil || f.Content != sample.PeakPairs || f.Len()%2 != 0 || f.Len() == 0 {
			t.Fatalf("screen %+v: content %v len %d %v", req, f.Content, f.Len(), err)
		}
	}
}
