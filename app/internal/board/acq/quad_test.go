// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	core "github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/prototrig"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// quadFrame is a two-trace frame of n samples.
func quadFrame(n int) *sample.Frame {
	return &sample.Frame{Traces: []sample.Trace{{Codes8: make([]uint8, n), Valid: n}, {Ch: 1, Codes8: make([]uint8, n), Valid: n}}}
}

// edgeOn is an edge trigger on channel ch.
func edgeOn(ch int) hal.TriggerSpec {
	return hal.TriggerSpec{Stages: []hal.TrigStage{{Node: hal.NodeEdge, Source: hal.Source{Kind: hal.Analog, Index: ch}}}}
}

// busOn is a trigger on bus proto, its first line on channel ch.
func busOn(proto, ch int) hal.TriggerSpec {
	return hal.TriggerSpec{Stages: []hal.TrigStage{{
		Node: hal.NodeProtocol, Source: hal.Source{Kind: hal.Analog, Index: ch},
		Proto: &prototrig.Bus{Request: prototrig.SerialParams{Proto: proto, ChA: ch, ChB: 1 - ch}},
	}}}
}

// quadBoard is a test board at 100 mV/div whose trigger reads channel ch
// (quadAnyTrigger: a free-running one).
func quadBoard(ch int) (*Board, *fakeMem) {
	b, m, _ := newTestBoard()
	b.SetFrontEnd(&vdivFE{vdiv: .1, probe: 1})
	b.trig.reads = ch
	return b, m
}

// One channel on at 50 ns/div or faster plans the one-channel mode: half
// the sample interval, twice the samples, four a word in the capture
// configuration; two channels, a slower timebase or the
// mode off plan the two-channel rate.
// TRLC-LINKS: REQ-SDS-293
func TestQuadPlan(t *testing.T) {
	b, m := quadBoard(quadAnyTrigger)
	two, err := b.Planner().Plan(hal.Request{Channels: []int{0, 1}, TimePerDivS: 50e-9})
	if err != nil {
		t.Fatal(err)
	}
	one, err := b.Planner().Plan(hal.Request{Channels: []int{1}, TimePerDivS: 50e-9, PretrigFrac: .5})
	if err != nil {
		t.Fatal(err)
	}
	if one.SampleS != two.SampleS/2 || one.Depth != 2*two.Depth || one.WinSamples != 2*two.WinSamples || !quadPlan(one) || quadPlan(two) {
		t.Fatalf("one channel at 50ns/div: %g s, %d samples (two channels: %g s, %d)", one.SampleS, one.Depth, two.SampleS, two.Depth)
	}
	if one.Depth != 4*int(sramcapture.Words) {
		t.Fatalf("the one-channel record is %d samples, want the whole memory's %d", one.Depth, 4*sramcapture.Words)
	}
	for _, r := range []hal.Request{
		{Channels: []int{0}, TimePerDivS: 100e-9},
	} {
		if p, err := b.Planner().Plan(r); err != nil || quadPlan(p) {
			t.Fatalf("%+v planned the one-channel mode: %+v %v", r, p, err)
		}
	}
	b.SetOneChannelMode(false)
	if p, _ := b.Planner().Plan(hal.Request{Channels: []int{0}, TimePerDivS: 50e-9}); quadPlan(p) || b.OneChannelMode() {
		t.Fatal("the mode off still plans it")
	}
	b.SetOneChannelMode(true)
	if err := b.Acquirer().Configure(one); err != nil {
		t.Fatal(err)
	}
	if err := b.Acquirer().Arm(); err != nil {
		t.Fatal(err)
	}
	c := m.armed[len(m.armed)-1]
	if !c.Quad || c.PreWords+c.PostWords != sramcapture.Words || c.PreWords != sramcapture.Words/2 {
		t.Fatalf("the one-channel arm: quad %v, %d + %d words", c.Quad, c.PreWords, c.PostWords)
	}
	if b.armedQuadCh() != 1 {
		t.Fatalf("armed on channel %d, want 1", b.armedQuadCh())
	}
}

// A one-channel record's raw words fill the shown trace with four samples
// each in order and the other with quadIdle; its envelope words give each
// bucket's minimum and maximum over the four cores.
// TRLC-LINKS: REQ-SDS-293, REQ-SDS-040
func TestQuadFrameWriter(t *testing.T) {
	m := sramcapture.Metadata{Quad: true, SamplesPerWord: 4}
	f := quadFrame(8)
	w := FrameWriter{F: f, M: m, Ch: 1}
	if _, err := w.Write([]byte{1, 2, 3, 4, 5, 6, 7, 8}); err != nil || w.N != 8 {
		t.Fatal(err, w.N)
	}
	for k := range 8 {
		if f.Codes8(1)[k] != uint8(k+1) || f.Codes8(0)[k] != quadIdle {
			t.Fatalf("sample %d: shown %d, idle %d", k, f.Codes8(1)[k], f.Codes8(0)[k])
		}
	}
	if _, err := w.Write([]byte{1, 2, 3, 4}); err == nil {
		t.Fatal("a payload beyond the frame was taken")
	}
	f = quadFrame(4)
	w = FrameWriter{F: f, M: m, Ch: 0, Envelope: true}
	if _, err := w.Write([]byte{10, 12, 200, 190, 30, 20, 90, 95}); err != nil || w.N != 4 {
		t.Fatal(err, w.N)
	}
	if p0, p1 := f.Codes8(0), f.Codes8(1); p0[0] != 10 || p0[1] != 200 || p0[2] != 30 || p0[3] != 90 ||
		p1[0] != 12 || p1[1] != 190 || p1[2] != 20 || p1[3] != 95 {
		t.Fatalf("envelope converters %v %v, want 10 200 30 90 and 12 190 20 95", p0, p1)
	}
}

// An envelope of the one-channel mode reads the signal's own extremes once
// the cores' offsets are measured: a converter's minima lose the lower
// offset of its two cores and its maxima the higher, and the shown trace
// takes the lower minimum and the higher maximum; the idle trace reads
// mid-scale. On either channel.
// TRLC-LINKS: REQ-SDS-293, REQ-SDS-016
func TestQuadEnvelopeMerge(t *testing.T) {
	const top, base = 200, 48
	off := [4]float64{3, -2, -4, 1} // converter 0: cores 0 and 2, converter 1: cores 1 and 3
	for _, ch := range []int{0, 1} {
		b, _, _ := newTestBoard()
		b.cond.quad = quadEstimator{off: off, ready: true}
		var payload []byte
		for range 4 {
			payload = append(payload, base-4, base-2, top+3, top+1)
		}
		f := quadFrame(8)
		w := FrameWriter{F: f, M: sramcapture.Metadata{Quad: true, SamplesPerWord: 4}, Ch: ch, Envelope: true}
		if _, err := w.Write(payload); err != nil {
			t.Fatal(err)
		}
		b.mergeQuadEnvelope(ch, f)
		c, q := f.Codes8(ch), f.Precision(ch)
		for k := 0; k < 8; k += 2 {
			if min(c[k], c[k+1]) != base || max(c[k], c[k+1]) != top || min(q[k], q[k+1]) != base<<8 || max(q[k], q[k+1]) != top<<8 {
				t.Fatalf("C%d pair %d: codes %d %d, words %d %d", ch+1, k/2, c[k], c[k+1], q[k], q[k+1])
			}
			if f.Codes8(1 - ch)[k] != quadIdle {
				t.Fatalf("C%d: idle trace %d", ch+1, f.Codes8(1 - ch)[k])
			}
		}
	}
}

// The estimator recovers the four cores' offsets from records of a slow
// signal with noise, to within a tenth of a code, and the conditioning
// removes them into the shown trace's precision words; another range
// starts afresh (one record then holds all its terms).
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func TestQuadOffsets(t *testing.T) {
	want := [4]float64{1, -.5, .25, -.75}
	rng := rand.New(rand.NewPCG(1, 2))
	record := func(phase float64) []uint8 {
		x := make([]uint8, 16384)
		for k := range x {
			v := 128 + 40*math.Sin(2*math.Pi*float64(k)/20000+phase) + want[k&3] + rng.NormFloat64()*.7
			x[k] = uint8(math.Round(math.Max(1, math.Min(254, v))))
		}
		return x
	}
	var q quadEstimator
	for i := range 40 {
		q.observe(0, 1, record(float64(i)))
	}
	if !q.ready {
		t.Fatal("no estimate after 40 records")
	}
	own := (want[0] + want[1]) / 2 // C1's own cores keep their level
	for p := range 4 {
		if math.Abs(q.off[p]-(want[p]-own)) > .1 {
			t.Fatalf("core %d offset %.3f, want %.3f (all %v)", p, q.off[p], want[p]-own, q.off)
		}
	}
	b, _, _ := newTestBoard()
	b.cond.quad = q
	b.cond.scale = [2]float64{1, 1}
	f := quadFrame(16384)
	raw := record(0)
	copy(f.Codes8(0), raw)
	b.conditionQuad(sample.Main, 0, f)
	if len(f.Precision(0)) != f.Len() || len(f.Precision(1)) != f.Len() {
		t.Fatal("no precision words")
	}
	var mean [4]float64
	for k, v := range f.Precision(0) {
		mean[k&3] += (float64(v)/256 - float64(raw[k])) / float64(f.Len()/4)
		if c := f.Codes8(0)[k]; c != uint8((v+128)>>8) {
			t.Fatalf("sample %d: code %d, the corrected word %d rounded is not it", k, c, v)
		}
	}
	for p := range 4 {
		if math.Abs(mean[p]+q.off[p]) > 1e-2 {
			t.Fatalf("core %d corrected by %.3f, want %.3f", p, mean[p], -q.off[p])
		}
	}
	q.observe(0, 2, record(0))
	if q.scale != 2 || q.n > 16384/4 {
		t.Fatalf("another range kept the past: scale %g, %g windows", q.scale, q.n)
	}
}

// The mode shows only the channel the trigger reads: an edge, pulse or
// video trigger on one channel reads it, a free-running one none, and a
// gate, pattern, protocol, a second channel or another source leave the
// mode off, but for a bus of one line and a zone on that channel. A trigger programmed onto the other channel after a one-channel
// plan configures that plan again at the two-channel rate; the trigger the
// state being committed asks for decides before it is programmed.
// TRLC-LINKS: REQ-SDS-293
func TestQuadFollowsTheTrigger(t *testing.T) {
	two := hal.TriggerSpec{Stages: []hal.TrigStage{edgeOn(0).Stages[0], edgeOn(1).Stages[0]}}
	gated := edgeOn(0)
	gated.Stages[0].Gate = &hal.Gate{}
	ext := edgeOn(0)
	ext.Stages[0].Source.Kind = hal.External
	zoned := edgeOn(1)
	zoned.Stages[0].Zones = []hal.Zone{{Source: hal.Source{Kind: hal.Analog, Index: 1}}}
	zonedOff := edgeOn(0)
	zonedOff.Stages[0].Zones = zoned.Stages[0].Zones
	for _, c := range []struct {
		name string
		s    hal.TriggerSpec
		want int
	}{
		{"edge C1", edgeOn(0), 0},
		{"edge C2", edgeOn(1), 1},
		{"pulse C2", hal.TriggerSpec{Stages: []hal.TrigStage{{Node: hal.NodePulse, Source: hal.Source{Kind: hal.Analog, Index: 1}}}}, 1},
		{"UART C2", busOn(core.SerUART, 1), 1},
		{"SPI", busOn(core.SerSPI, 0), -1},
		{"zone on its channel", zoned, 1},
		{"zone on the other", zonedOff, -1},
		{"free run", hal.TriggerSpec{FreeRun: true}, quadAnyTrigger},
		{"two channels", two, -1},
		{"gated", gated, -1},
		{"external", ext, -1},
		{"pattern", hal.TriggerSpec{Stages: []hal.TrigStage{{Node: hal.NodePattern}}}, -1},
	} {
		if got := triggerReads(c.s); got != c.want {
			t.Errorf("%s: reads %d, want %d", c.name, got, c.want)
		}
	}
	b, _ := quadBoard(0)
	r := hal.Request{Channels: []int{0}, TimePerDivS: 50e-9}
	one, err := b.Planner().Plan(r)
	if err != nil || !quadPlan(one) {
		t.Fatalf("C1 shown, trigger on C1: %+v %v", one, err)
	}
	if err := b.Acquirer().Configure(one); err != nil {
		t.Fatal(err)
	}
	b.trig.reads = 1
	b.keepQuadTrigger()
	if quadPlan(b.plan) || b.planned.quad || b.plan.SampleS != 2*one.SampleS || b.planned.perWord != 2 {
		t.Fatalf("a trigger on C2 kept the one-channel plan: %+v", b.plan)
	}
	if p, _ := b.Planner().Plan(r); quadPlan(p) {
		t.Fatal("the next plan ignores the trigger on C2")
	}
	// the state being committed asks for its trigger before it is programmed
	b.trig.reads = 0
	b.SetWantedTrigger(func() hal.TriggerSpec { return edgeOn(1) })
	if p, _ := b.Planner().Plan(r); quadPlan(p) {
		t.Fatal("C1 planned the one-channel mode with the wanted trigger on C2")
	}
	if p, _ := b.Planner().Plan(hal.Request{Channels: []int{1}, TimePerDivS: 50e-9}); !quadPlan(p) {
		t.Fatal("C2 did not plan the one-channel mode with the wanted trigger on it")
	}
	// ... unless the plan names the trigger committed with it: the wanted one
	// may have moved on since
	r.Trigger = new(edgeOn(0))
	p, _ := b.Planner().Plan(r)
	if !quadPlan(p) || p.IndexStep != quadIndexStep || p.Request.Trigger != nil {
		t.Fatalf("C1 with its committed trigger on it: %+v", p)
	}
	b.SetWantedTrigger(func() hal.TriggerSpec { return edgeOn(0) })
	r.Trigger = new(edgeOn(1))
	if p, _ := b.Planner().Plan(r); quadPlan(p) || p.IndexStep != 0 {
		t.Fatal("the mode was planned for a trigger not committed yet")
	}
}

// TestQuadOffsetsAtAnyStart: cores whose offsets are codes apart (a DL+
// tester's first run: 10 codes peak to peak on an open input) are measured
// on an open input and on a 10 MHz square at 2.5 ns a sample, relative to
// the shown channel's own two cores.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func TestQuadOffsetsAtAnyStart(t *testing.T) {
	want := [4]float64{-4.5, .5, 5.5, -1.5}
	for name, signal := range map[string]func(k int) float64{
		"open input": func(int) float64 { return 128 },
		"square":     func(k int) float64 { return 100 + 56*float64(k/20&1) },
	} {
		for ch := range 2 {
			t.Run(fmt.Sprintf("%s C%d", name, ch+1), func(t *testing.T) {
				rng := rand.New(rand.NewPCG(3, 4))
				var q quadEstimator
				for range 20 {
					x := make([]uint8, 16384)
					for k := range x {
						x[k] = uint8(math.Round(signal(k) + want[k&3] + rng.NormFloat64()*.7))
					}
					q.observe(ch, 1, x)
				}
				if !q.ready {
					t.Fatalf("no estimate after 20 records (%g windows)", q.n)
				}
				// the shown channel's own cores keep its level: E3.CH1 and
				// E4.CH1 are bytes 0 and 1 of a word, E3.CH2 and E4.CH2 2 and 3
				own := (want[2*ch] + want[2*ch+1]) / 2
				for p := range 4 {
					if math.Abs(q.off[p]-(want[p]-own)) > .1 {
						t.Fatalf("core %d offset %.3f, want %.3f (all %v)", p, q.off[p], want[p]-own, q.off)
					}
				}
			})
		}
	}
}

// TestPhaseKnown: the interleave calibration corrects only a record whose
// metadata places its samples on the cores, raw two-core words of a record
// the rate readback confirmed; any other record is left as read.
// TRLC-LINKS: REQ-SDS-074
func TestPhaseKnown(t *testing.T) {
	raw := sramcapture.Metadata{Interleaved: true, SamplesPerWord: 2, Decimation: 1}
	if !phaseKnown(raw) {
		t.Fatal("a raw interleaved record's phase is not known")
	}
	for name, m := range map[string]sramcapture.Metadata{
		"unconfirmed": {SamplesPerWord: 2, Decimation: 1},
		"one-channel": {Interleaved: true, Quad: true, SamplesPerWord: 4, Decimation: 1},
		"decimated":   {Interleaved: true, SamplesPerWord: 1, Decimation: 16, FractionBits: 8},
		"fraction":    {Interleaved: true, SamplesPerWord: 2, Decimation: 1, FractionBits: 8},
	} {
		if phaseKnown(m) {
			t.Errorf("%s record: phase taken as known", name)
		}
	}
	// an unconfirmed record neither feeds the live offsets nor is corrected
	b := &Board{}
	b.cond.cal = LiveInterleaveCalibration()
	rng := rand.New(rand.NewPCG(7, 7))
	for _, interleaved := range []bool{false, true} {
		m := raw
		m.Interleaved = interleaved
		f := RecordFrame(16000)
		f.SampleS = 2e-9
		for _, x := range [][]uint8{f.Codes8(0), f.Codes8(1)} {
			for i := range x {
				x[i] = uint8(100 + rng.IntN(56) + 6*(i&1))
			}
		}
		b.conditionMain(m, sample.Main, 0, f)
		if calibrated := f.Cond.Filter != ""; calibrated != interleaved {
			t.Errorf("interleaved=%v: filter %q", interleaved, f.Cond.Filter)
		}
		if !interleaved && b.cond.cal.live.weight != [2]float64{} {
			t.Errorf("an unconfirmed record fed the live offsets: %v", b.cond.cal.live.weight)
		}
	}
}

// vdivFE is a front end whose channels are set to one V/div and probe.
type vdivFE struct {
	frontEnd
	vdiv, probe float64
}

func (f *vdivFE) Get(int) hal.Channel {
	return hal.Channel{On: true, VoltsDiv: f.vdiv, Probe: f.probe}
}

// The one-channel mode runs in both ranges: the routing is measured in the
// attenuated range too (spec 03 section 1), so every V/div plans it.
// TRLC-LINKS: REQ-SDS-293
func TestQuadInBothRanges(t *testing.T) {
	b, _, _ := newTestBoard()
	fe := &vdivFE{}
	b.SetFrontEnd(fe)
	b.trig.reads = 0
	for _, vdiv := range []float64{.01, .2, .5, 2, 10} {
		fe.vdiv, fe.probe = vdiv, 1
		p, err := b.Planner().Plan(hal.Request{Channels: []int{0}, TimePerDivS: 50e-9})
		if err != nil {
			t.Fatal(err)
		}
		if !quadPlan(p) {
			t.Errorf("%g V/div: no one-channel mode", vdiv)
		}
	}
}

// The four cores' gains differ (by up to 2.5 % on the bench unit, as in
// the two-channel mode): fitted with the offsets, neither of a square
// wave's levels shows the cores apart after the correction.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func TestQuadGains(t *testing.T) {
	gain := [4]float64{.015, -.01, .005, -.01}
	off := [4]float64{.8, -.4, .2, -.6}
	rng := rand.New(rand.NewPCG(3, 4))
	level := func(k int) float64 {
		if (k/200)&1 == 0 {
			return 80
		}
		return 175
	}
	record := func(start int) []uint8 {
		x := make([]uint8, 16384)
		for k := range x {
			v := 128 + (level(k+start)-128)*(1+gain[k&3]) + off[k&3] + rng.NormFloat64()*.7
			x[k] = uint8(math.Round(math.Max(1, math.Min(254, v))))
		}
		return x
	}
	var q quadEstimator
	for i := range 40 {
		q.observe(0, 1, record(4*i))
	}
	if !q.ready {
		t.Fatal("no estimate after 40 records")
	}
	x := record(0)
	out := make([]uint16, len(x))
	q.apply(x, out)
	for lv, want := range [2]float64{80, 175} {
		var sum [4]float64
		var n [4]int
		for k, v := range out {
			if p := k % 400; p%200 < 10 || p%200 >= 190 || (p >= 200) != (lv == 1) {
				continue
			}
			sum[k&3] += float64(v) / 256
			n[k&3]++
		}
		ref := (sum[0]/float64(n[0]) + sum[1]/float64(n[1])) / 2 // C1's own cores
		for p := range 4 {
			if d := sum[p]/float64(n[p]) - ref; math.Abs(d) > .15 {
				t.Errorf("level %g: core %d %.2f codes from the own cores after the correction (slopes %v)", want, p, d, q.slope)
			}
		}
	}
}

// One channel shown at the two-channel rate says what reads the other: a
// bus trigger, a trigger on the other channel; nothing in the one-channel
// mode, with two channels, or on a decimated record.
// TRLC-LINKS: REQ-SDS-293
func TestRateNoteSaysWhatHoldsTheRate(t *testing.T) {
	bus := hal.TriggerSpec{Stages: []hal.TrigStage{{Node: hal.NodeProtocol, Source: hal.Source{Kind: hal.Analog}, Proto: &prototrig.Bus{Levels: [2]float64{.1, .1}, Request: prototrig.SerialParams{Proto: core.SerSPI, HaveThr: true, Addr: -1, RW: 2, ChB: 1, SPIClockHz: 2e5, MSB: true, Bytes: []int{0x48}}}}}}
	uart := hal.TriggerSpec{Stages: []hal.TrigStage{{Node: hal.NodeProtocol, Source: hal.Source{Kind: hal.Analog}, Proto: &prototrig.Bus{Levels: [2]float64{.1, .1}, Request: prototrig.SerialParams{Proto: core.SerUART, HaveThr: true, ChB: 1, Addr: -1, RW: 2, Baud: 115200, Bits: 8, Bytes: []int{0x55}}}}}}
	for _, c := range []struct {
		name  string
		chans []int
		tdiv  float64
		trig  hal.TriggerSpec
		want  string
	}{
		{"its own trigger", []int{0}, 50e-9, edgeOn(0), ""},
		{"free run", []int{0}, 50e-9, hal.TriggerSpec{Stages: edgeOn(0).Stages, FreeRun: true}, ""},
		{"trigger on the hidden channel", []int{0}, 50e-9, edgeOn(1), "trigger"},
		{"bus trigger of its one line", []int{0}, 50e-9, uart, ""},
		{"bus trigger", []int{0}, 50e-9, bus, "bus trigger"},
		{"both channels", []int{0, 1}, 50e-9, bus, ""},
		{"decimated", []int{0}, 5e-3, edgeOn(1), ""},
	} {
		b, _ := quadBoard(0)
		b.trig.caps.UART, b.trig.caps.SPI = true, true
		p, err := b.Planner().Plan(hal.Request{Channels: c.chans, TimePerDivS: c.tdiv})
		if err == nil {
			err = b.Acquirer().Configure(p)
		}
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if err := b.Trigger().Program(c.trig); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		noter, ok := b.Acquirer().(hal.RateNoter)
		if !ok {
			t.Fatalf("%s: the acquirer notes no rate", c.name)
		}
		if got := noter.RateNote(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Another V/div starts the one-channel mode's estimate over, and its first
// records are corrected with the offsets of the range before until it is made.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func TestQuadFollowsTheRange(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	b, _ := quadBoard(0)
	cpl, vdiv, off := hal.DC, .1, 0.
	b.SetFrontEnd(couplingFrontEnd{cpl: &cpl, vdiv: &vdiv, off: &off})
	arm := func() {
		t.Helper()
		if err := b.Acquirer().Arm(); err != nil {
			t.Fatal(err)
		}
		b.armedPlan = hal.Plan{Request: hal.Request{Channels: []int{0}}, AcqDecim: 1, SampleS: 1e-9}
	}
	// core 2, of the other path, reads delta codes off the others
	records := func(n int, delta float64) {
		for i := range n {
			f := quadFrame(16384)
			for k := range 16384 {
				v := 128 + 40*math.Sin(2*math.Pi*float64(k)/20000+float64(i)) + rng.NormFloat64()*.7
				if k&3 == 2 {
					v += delta
				}
				f.Codes8(0)[k] = uint8(math.Round(v))
			}
			b.conditionQuad(sample.Main, 0, f)
		}
	}
	arm()
	records(40, 4)
	q := &b.cond.quad
	if !q.ready || math.Abs(q.off[2]-4) > .3 {
		t.Fatalf("offsets %.2f (ready %v), want core 2 at +4", q.off, q.ready)
	}
	n := q.n
	vdiv = 1
	arm()
	records(1, -3)
	if q.n >= n || q.scale != 1 {
		t.Fatalf("the estimate of 0.1 V/div goes on at 1 V/div (range %g, weight %g after %g)", q.scale, q.n, n)
	}
	if !q.ready {
		t.Fatal("the first record at another range is left uncorrected")
	}
	records(39, -3)
	if math.Abs(q.off[2]+3) > .3 {
		t.Fatalf("offsets %.2f at the new range, want core 2 at -3: the old range's records count", q.off)
	}
}

// The one-channel mode measured on one channel corrects no other one: its records and
// its envelopes start with the default gain and no offset.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func TestQuadOfAnotherChannelStartsAfresh(t *testing.T) {
	for _, bucket := range []uint32{0, 4} {
		b, _ := quadBoard(1)
		b.armedPlan = hal.Plan{Request: hal.Request{Channels: []int{1}}, AcqDecim: 1, SampleS: 1e-9}
		b.cond.quad = quadEstimator{ch: 0, off: [4]float64{12, 12, 12, 12}, ready: true}
		f := quadFrame(1024)
		for path := range 2 {
			for k := range f.Codes8(path) {
				f.Codes8(path)[k] = 160
			}
		}
		if b.conditionQuad(sample.Main, bucket, f); b.cond.quad.ch != 1 || b.cond.quad.ready {
			t.Errorf("bucket %d: C1's estimate stands: channel %d, ready %v", bucket, b.cond.quad.ch, b.cond.quad.ready)
		}
		for k, v := range f.Precision(1) {
			if v != 160<<8 {
				t.Fatalf("bucket %d: sample %d of a flat line at code 160 reads %.2f", bucket, k, float64(v)/256)
			}
		}
	}
}

// A trigger that is refused leaves the capture as it was: the one-channel mode goes on
// at 1 GS/s with the trigger it had.
// TRLC-LINKS: REQ-SDS-011, REQ-SDS-293
func TestARefusedTriggerChangesNoCapture(t *testing.T) {
	b, _ := quadBoard(0)
	plan, err := b.Planner().Plan(hal.Request{Channels: []int{0}, TimePerDivS: 50e-9})
	if err != nil || !quadPlan(plan) {
		t.Fatalf("no one-channel plan: %+v, %v", plan, err)
	}
	if err := b.Acquirer().Configure(plan); err != nil {
		t.Fatal(err)
	}
	if err := b.Trigger().Program(edgeOn(0)); err != nil {
		t.Fatal(err)
	}
	reads, cfg := b.trig.reads, b.Staged()
	bad := edgeOn(1)
	bad.Stages[0].Node = hal.NodePulse // the general image has no qualifier
	if err := b.Trigger().Program(bad); err == nil {
		t.Fatal("taken")
	}
	if !quadPlan(b.plan) || b.trig.reads != reads || b.trig.bus || b.Staged() != cfg {
		t.Errorf("one channel %v, the trigger reads %d (was %d)", quadPlan(b.plan), b.trig.reads, reads)
	}
}

// One channel on: the other channel's path, codes away, does not move the level shown.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func TestTheOtherPathDoesNotMoveTheLevel(t *testing.T) {
	for ch := range 2 {
		x := make([]uint8, 16384)
		for k := range x {
			if x[k] = 128; k&3 >= 2 == (ch == 0) {
				x[k] = 138
			}
		}
		var q quadEstimator
		q.observe(ch, 1, x)
		if !q.ready {
			t.Fatal("not measured")
		}
		out := make([]uint16, len(x))
		q.apply(x, out)
		for k, v := range out {
			if v != 128<<8 {
				t.Fatalf("C%d: sample %d reads %.2f, the channel is at 128", ch+1, k, float64(v)/256)
			}
		}
	}
}

// A clipped sample stays at the rail whatever its core's offset: the clip is drawn flat
// and known as one.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func TestQuadClipStaysAtTheRail(t *testing.T) {
	x := make([]uint8, 16384)
	for k := range x {
		if x[k] = 128; k&3 >= 2 {
			x[k] = 138
		}
	}
	var q quadEstimator
	q.observe(0, 1, x)
	out := make([]uint16, 8)
	if q.apply([]uint8{255, 255, 255, 255, 0, 0, 0, 0}, out); slices.Max(out[:4]) != 255<<8 || slices.Min(out[:4]) != 255<<8 || slices.Max(out[4:]) != 0 {
		t.Errorf("the rails read %d", out)
	}
}

// In the one-channel mode the trigger reads a core of each signal path, which lie codes
// apart: once the records have taught how far, the re-arm band spans the two and the
// level is the deciding core's, so a flat line between them fires nothing, and a bus is
// read at its level as the one core reads it that the receiver takes.
// TRLC-LINKS: REQ-SDS-011, REQ-SDS-013, REQ-SDS-293
func TestTheTriggerKnowsThePathsOfTheOneChannelMode(t *testing.T) {
	for _, ch := range []int{0, 1} {
		b, _ := quadBoard(ch)
		b.trig.caps.UART, b.trig.caps.Qualifier = true, true
		b.SetConverterOffsets(&[2][lanes]float64{{1, -1}, {1, -1}})
		plan, err := b.Planner().Plan(hal.Request{Channels: []int{ch}, TimePerDivS: 50e-9})
		if err != nil || !quadPlan(plan) {
			t.Fatalf("no one-channel plan: %v", err)
		}
		if err := b.Acquirer().Configure(plan); err != nil {
			t.Fatal(err)
		}
		// the cores a trigger on ch reads: 0 and 10 codes from the record
		q := quadEstimator{ch: ch, ready: true}
		q.off[ch], q.off[ch+2] = 0, 10
		b.cond.quad = q
		src := hal.Source{Kind: hal.Analog, Index: ch}
		uart := prototrig.Bus{Request: prototrig.SerialParams{Proto: core.SerUART, HaveThr: true, ChA: ch, ChB: 1 - ch, Addr: -1, RW: 2, Baud: 115200, Bits: 8, Bytes: []int{0x55}}}
		zero := int(b.trigInputs().scale[ch].Word(0))
		for _, c := range []struct {
			name  string
			stage hal.TrigStage
			level int
		}{
			{"rising edge", hal.TrigStage{Node: hal.NodeEdge, Source: src, Levels: hal.Levels{Slope: hal.Rising}}, zero + 10},
			{"falling edge", hal.TrigStage{Node: hal.NodeEdge, Source: src, Levels: hal.Levels{Slope: hal.Falling}}, zero},
			{"pulse", hal.TrigStage{Node: hal.NodePulse, Source: src, Levels: hal.Levels{Slope: hal.Rising}, Qual: &hal.Qualifier{Op: hal.Longer, MinS: 1e-6}}, zero},
			{"UART", hal.TrigStage{Node: hal.NodeProtocol, Source: src, Proto: &uart}, zero + 10},
		} {
			if err := b.Trigger().Program(hal.TriggerSpec{Stages: []hal.TrigStage{c.stage}}); err != nil {
				t.Fatalf("C%d %s: %v", ch+1, c.name, err)
			}
			if cfg := b.Staged(); !cfg.Quad || int(cfg.TriggerLevel) != c.level || cfg.TriggerHysteresis < 12 {
				t.Errorf("C%d %s: one channel %v, level %d and band %d, want %d and at least 12", ch+1, c.name, cfg.Quad, cfg.TriggerLevel, cfg.TriggerHysteresis, c.level)
			}
		}
	}
}
