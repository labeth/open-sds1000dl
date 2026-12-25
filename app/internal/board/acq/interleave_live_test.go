// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"math"
	"math/rand"
	"testing"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// liveOffsets are the test unit's core offsets: C1 (+0.6, -0.6), C2
// (-0.3, +0.3); the differences off0 - off1 are 1.2 and -0.6.
var liveOffsets = [2][lanes]float64{{.6, -.6}, {-.3, .3}}

// liveRecord is a record of n samples a channel of signal sig (codes, by
// sample index) plus Gaussian noise of sigma codes and each core's offset,
// quantised to codes.
func liveRecord(rng *rand.Rand, n int, sigma float64, sig func(ch, i int) float64) (c1, c2 []uint8) {
	out := [2][]uint8{make([]uint8, n), make([]uint8, n)}
	for ch := range 2 {
		for i := range n {
			v := sig(ch, i) + liveOffsets[ch][i&1] + sigma*rng.NormFloat64()
			out[ch][i] = uint8(min(255, max(0, math.Round(v))))
		}
	}
	return out[0], out[1]
}

// square is a 200-sample square wave between codes 80 and 170 (C2 a
// different phase and levels).
func square(ch, i int) float64 {
	if (i+37*ch)%200 < 100 {
		return 80 + 10*float64(ch)
	}
	return 170 - 15*float64(ch)
}

// The estimate converges on each channel's core-offset difference from a
// square wave with noise.
// TRLC-LINKS: REQ-SDS-016
func TestLiveOffsetConverges(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, sigma := range []float64{.7, 1.5} {
		c := LiveInterleaveCalibration()
		for range 40 {
			c1, c2 := liveRecord(rng, 20000, sigma, square)
			c.Observe(c1, c2)
		}
		for ch := range 2 {
			want := liveOffsets[ch][0] - liveOffsets[ch][1]
			d, ok := c.OffsetDifference(ch)
			if !ok || math.Abs(d-want) > .05 {
				t.Errorf("sigma %g C%d: difference %.3f (in use %v), want %.2f", sigma, ch+1, d, ok, want)
			}
			if s := c.Offset[ch][0] + c.Offset[ch][1]; math.Abs(s) > 1e-12 {
				t.Errorf("C%d offsets %v do not preserve DC", ch+1, c.Offset[ch])
			}
		}
	}
}

// Fast signals do not bias the estimate: random data and tones near Fs/2
// leave a settled estimate near the true difference, and alone they do not
// make one that is wrong.
// TRLC-LINKS: REQ-SDS-016
func TestLiveOffsetIgnoresFastSignals(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	random := func(int, int) float64 { return float64(rng.Intn(256)) }
	tone := func(amp float64) func(int, int) float64 {
		phase, eps := rng.Float64()*2*math.Pi, .002+.01*rng.Float64()
		return func(_, i int) float64 { return 128 + amp*math.Cos(math.Pi*(1-eps)*float64(i)+phase) }
	}
	fast := []struct {
		name string
		sig  func() func(int, int) float64
	}{
		{"random data", func() func(int, int) float64 { return random }},
		{"40-code tone near Fs/2", func() func(int, int) float64 { return tone(40) }},
		{"3-code tone near Fs/2", func() func(int, int) float64 { return tone(3) }},
	}
	for _, s := range fast {
		// alone: no estimate, or the right one
		c := LiveInterleaveCalibration()
		for range 200 {
			c1, c2 := liveRecord(rng, 20000, 1, s.sig())
			c.Observe(c1, c2)
		}
		for ch := range 2 {
			want := liveOffsets[ch][0] - liveOffsets[ch][1]
			if d, ok := c.OffsetDifference(ch); ok && math.Abs(d-want) > .1 {
				t.Errorf("%s alone C%d: difference %.3f in use, want %.2f or none", s.name, ch+1, d, want)
			}
		}
		// after a settled estimate: it stays
		c = LiveInterleaveCalibration()
		for range 40 {
			c1, c2 := liveRecord(rng, 20000, 1, square)
			c.Observe(c1, c2)
		}
		for range 200 {
			c1, c2 := liveRecord(rng, 20000, 1, s.sig())
			c.Observe(c1, c2)
		}
		for ch := range 2 {
			want := liveOffsets[ch][0] - liveOffsets[ch][1]
			if d, ok := c.OffsetDifference(ch); !ok || math.Abs(d-want) > .05 {
				t.Errorf("%s after settling C%d: difference %.3f (in use %v), want %.2f", s.name, ch+1, d, ok, want)
			}
		}
	}
}

// Apply corrects with the measured offsets in the fixed core order (even
// samples core 0, with no fingerprint, so a 0.6-code difference a fixed
// table's fingerprint could not tell apart still applies): on flat parts
// the corrected even and odd samples agree within 0.1 code, and the
// record's DC is kept. Before an estimate it leaves the record alone.
// TRLC-LINKS: REQ-SDS-016
func TestLiveOffsetApply(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	c := LiveInterleaveCalibration()
	n := 100000
	c1, c2 := liveRecord(rng, n, 1, square)
	q1, q2 := make([]uint16, n), make([]uint16, n)
	before := append([]uint8(nil), c1...)
	if c.Apply(c1, c2, q1, q2, [2]float64{1, 1}, sramcapture.SampleS) {
		t.Fatal("applied before any estimate")
	}
	for i := range c1 {
		if c1[i] != before[i] || q1[i] != 0 {
			t.Fatal("the unmeasured calibration changed the record")
		}
	}
	for range 40 {
		a, b := liveRecord(rng, 20000, 1, square)
		c.Observe(a, b)
	}
	raw := [2][]uint8{append([]uint8(nil), c1...), append([]uint8(nil), c2...)}
	if !c.Apply(c1, c2, q1, q2, [2]float64{1, 1}, sramcapture.SampleS) {
		t.Fatal("the measured calibration was not applied")
	}
	for ch, q := range [2][]uint16{q1, q2} {
		// flat parts: 10 samples clear of each edge
		var sum [lanes]float64
		var cnt [lanes]int
		for i, v := range q {
			if p := (i + 37*ch) % 100; p < 10 || p >= 90 {
				continue
			}
			sum[i&1] += float64(v) / 256
			cnt[i&1]++
		}
		rawEven, rawOdd := 0.0, 0.0
		for i, v := range raw[ch] {
			if p := (i + 37*ch) % 100; p >= 10 && p < 90 {
				if i&1 == 0 {
					rawEven += float64(v)
				} else {
					rawOdd += float64(v)
				}
			}
		}
		if d := sum[0]/float64(cnt[0]) - sum[1]/float64(cnt[1]); math.Abs(d) > .1 {
			t.Errorf("C%d: corrected even-odd %.3f codes (raw %.3f)", ch+1, d, rawEven/float64(cnt[0])-rawOdd/float64(cnt[1]))
		}
		qs, rs := 0.0, 0.0
		for i, v := range q {
			qs += float64(v) / 256
			rs += float64(raw[ch][i])
		}
		if d := (qs - rs) / float64(n); math.Abs(d) > .01 {
			t.Errorf("C%d: DC moved %.4f codes", ch+1, d)
		}
	}
	// the envelope's extremes lose the measured offsets
	if off := c.EnvelopeOffsets(0); off[0] >= 0 || off[1] <= 0 || off[0] != -off[1] {
		t.Errorf("C1 envelope offsets %v", off)
	}
}

// The tables follow the estimate: a moved difference rebuilds them, a
// change under liveRetable does not.
// TRLC-LINKS: REQ-SDS-016
func TestLiveOffsetRetable(t *testing.T) {
	rng := rand.New(rand.NewSource(4))
	c := LiveInterleaveCalibration()
	for range 40 {
		a, b := liveRecord(rng, 20000, 1, square)
		c.Observe(a, b)
	}
	n := 4000
	a, b := liveRecord(rng, n, 1, square)
	if !c.Apply(a, b, make([]uint16, n), make([]uint16, n), [2]float64{1, 1}, sramcapture.SampleS) || !c.tableReady {
		t.Fatal("not applied")
	}
	used := c.Offset
	c1, c2 := liveRecord(rng, 20000, 1, square)
	c.Observe(c1, c2)
	if !c.tableReady || c.Offset != used {
		t.Fatal("one more agreeing record rebuilt the tables")
	}
	saved := liveOffsets
	defer func() { liveOffsets = saved }()
	liveOffsets[0] = [lanes]float64{.2, -.2}
	for range 1000 {
		c1, c2 := liveRecord(rng, 20000, 1, square)
		c.Observe(c1, c2)
	}
	if d, _ := c.OffsetDifference(0); math.Abs(d-.4) > .05 || math.Abs(c.Offset[0][0]-c.Offset[0][1]-d) > liveRetable {
		t.Fatalf("drift not followed: difference %.3f, offsets %v", d, c.Offset[0])
	}
}

// A full-rate main window's filter names the live calibration's state.
// TRLC-LINKS: REQ-SDS-016
func TestLiveOffsetFilterText(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	b := &Board{}
	b.cond.cal = LiveInterleaveCalibration()
	md := sramcapture.Metadata{Length: 8192, SamplesPerWord: 2, Decimation: 1, SampleRateHz: 500e6, Interleaved: true}
	frame := func() string {
		f := RecordFrame(16000)
		f.SampleS = 2e-9
		c1, c2 := liveRecord(rng, 16000, 1, square)
		copy(f.Codes8(0), c1)
		copy(f.Codes8(1), c2)
		b.conditionMain(md, sample.Main, 0, f)
		return f.Cond.Filter
	}
	if got := frame(); got != "interleave calibration measuring converter offsets" {
		t.Fatalf("first frame: %q", got)
	}
	for range 10 {
		frame()
	}
	if got := frame(); got != "interleave calibration (converter offsets measured live)" {
		t.Fatalf("measured: %q", got)
	}
}

// gainRecord is a record of n samples a channel of square wave sig whose
// core 0 has gain 1+g and core 1 gain 1-g about code 128, and offsets
// off[ch][core], with Gaussian noise of sigma codes.
func gainRecord(rng *rand.Rand, n int, sigma float64, g [2]float64, off [2][lanes]float64, sig func(ch, i int) float64) (c1, c2 []uint8) {
	out := [2][]uint8{make([]uint8, n), make([]uint8, n)}
	for ch := range 2 {
		for i := range n {
			gain := 1 + g[ch]
			if i&1 == 1 {
				gain = 1 - g[ch]
			}
			v := 128 + (sig(ch, i)-128)*gain + off[ch][i&1] + sigma*rng.NormFloat64()
			out[ch][i] = uint8(min(255, max(0, math.Round(v))))
		}
	}
	return out[0], out[1]
}

// levelDiffs is each level's mean core 0 less core 1 in q (Q8.8), on the
// flat parts of square: [ch][low, high].
func levelDiffs(q [2][]uint16) (d [2][2]float64) {
	for ch := range 2 {
		var sum, cnt [2][2]float64
		for i, v := range q[ch] {
			p := (i + 37*ch) % 200
			if p%100 < 10 || p%100 >= 90 {
				continue
			}
			lv := 0
			if p >= 100 {
				lv = 1
			}
			sum[lv][i&1] += float64(v) / 256
			cnt[lv][i&1]++
		}
		for lv := range 2 {
			d[ch][lv] = sum[lv][0]/cnt[lv][0] - sum[lv][1]/cnt[lv][1]
		}
	}
	return d
}

// The cores' gain difference (the bench unit's C1: a code at each of a
// square wave's levels, in opposite directions) is fitted with the offset:
// after the correction neither level shows the cores apart, and the
// channel's scale is kept.
// TRLC-LINKS: REQ-SDS-016
func TestLiveGainDifference(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	g := [2]float64{.012, -.006}
	off := [2][lanes]float64{{.3, -.3}, {-.5, .5}}
	c := LiveInterleaveCalibration()
	for range 40 {
		a, b := gainRecord(rng, 20000, .8, g, off, square)
		c.Observe(a, b)
	}
	for ch := range 2 {
		s, ok := c.GainDifference(ch)
		if !ok || math.Abs(s-2*g[ch]) > .003 {
			t.Errorf("C%d gain difference %.4f (in use %v), want %.3f", ch+1, s, ok, 2*g[ch])
		}
	}
	n := 100000
	c1, c2 := gainRecord(rng, n, .8, g, off, square)
	var raw [2][]uint16
	for ch, x := range [2][]uint8{c1, c2} {
		raw[ch] = make([]uint16, n)
		for i, v := range x {
			raw[ch][i] = uint16(v) << 8
		}
	}
	before := levelDiffs(raw)
	q1, q2 := make([]uint16, n), make([]uint16, n)
	if !c.Apply(c1, c2, q1, q2, [2]float64{1, 1}, sramcapture.SampleS) {
		t.Fatal("the measured calibration was not applied")
	}
	after := levelDiffs([2][]uint16{q1, q2})
	for ch := range 2 {
		for lv := range 2 {
			if math.Abs(after[ch][lv]) > .12 {
				t.Errorf("C%d level %d: cores %.2f codes apart after the correction (%.2f before)", ch+1, lv, after[ch][lv], before[ch][lv])
			}
		}
	}
	if math.Abs(before[0][1]-before[0][0]) < 1.5 {
		t.Fatalf("the test signal's C1 levels differ by %.2f codes only: no gain to fit", before[0][1]-before[0][0])
	}
}

// A signal on one level shows the offset there and nothing of the gain:
// the slope stays 0 and the offset is the one at that level.
// TRLC-LINKS: REQ-SDS-016
func TestLiveGainNeedsLevels(t *testing.T) {
	rng := rand.New(rand.NewSource(6))
	flat := func(_, _ int) float64 { return 100 }
	c := LiveInterleaveCalibration()
	for range 40 {
		a, b := gainRecord(rng, 20000, .8, [2]float64{.02, .02}, [2][lanes]float64{{.4, -.4}, {.4, -.4}}, flat)
		c.Observe(a, b)
	}
	for ch := range 2 {
		s, ok := c.GainDifference(ch)
		d, _ := c.OffsetDifference(ch)
		// at code 100 the cores differ by .8 + .04·(100-128) = -.32
		if !ok || s != 0 || math.Abs(d+.32) > .06 {
			t.Errorf("C%d: slope %.4f, difference at 128 %.3f (in use %v), want 0 and -0.32", ch+1, s, d, ok)
		}
	}
}

// A trace held on one level long enough to forget the others keeps the
// gain difference fitted before (rather than falling to 0, which left a
// jump to the other side of the screen a code apart until the levels
// spread again), and the offset follows the level the records show.
// TRLC-LINKS: REQ-SDS-016
func TestLiveGainHeldOnAStillLevel(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	g := [2]float64{.012, -.006}
	off := [2][lanes]float64{{.3, -.3}, {-.5, .5}}
	c := LiveInterleaveCalibration()
	for range 40 {
		a, b := gainRecord(rng, 20000, .8, g, off, square)
		c.Observe(a, b)
	}
	flat := func(_, _ int) float64 { return 60 }
	for range 2000 {
		a, b := gainRecord(rng, 20000, .8, g, off, flat)
		c.Observe(a, b)
	}
	for ch := range 2 {
		s, ok := c.GainDifference(ch)
		if !ok || math.Abs(s-2*g[ch]) > .003 {
			t.Errorf("C%d after a still level: gain difference %.4f (in use %v), want %.3f", ch+1, s, ok, 2*g[ch])
		}
		// at code 60 the cores differ by 2·off + 2g·(60-128)
		d, _ := c.OffsetDifference(ch)
		at60 := d + s*(60-128)
		if want := 2*off[ch][0] + 2*g[ch]*(60-128); math.Abs(at60-want) > .08 {
			t.Errorf("C%d at code 60: cores %.3f apart, want %.3f", ch+1, at60, want)
		}
	}
}
