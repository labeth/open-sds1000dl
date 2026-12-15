// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"math"
	"math/rand"
	"testing"

	core "github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// TRLC-LINKS: REQ-SDS-016
func TestInterleaveCalibrationRotationAndGuards(t *testing.T) {
	c := InterleaveCalibration{Vdiv: [2]float64{2, 2}, Offset: [2][lanes]float64{{3, -3}, {-2, 2}}}
	for r := range lanes {
		n := 50000
		a := make([]uint8, n)
		b := make([]uint8, n)
		q1 := make([]uint16, n)
		q2 := make([]uint16, n)
		for i := range a {
			base := 100 + (i/lanes)%50
			a[i] = uint8(base + int(c.Offset[0][(i+r)%lanes]))
			b[i] = uint8(base + int(c.Offset[1][(i+r)%lanes]))
		}
		if !c.Apply(a, b, q1, q2, [2]float64{2, 2}, sramcapture.SampleS) {
			t.Fatalf("rotation %d rejected", r)
		}
		for i := range a {
			want := uint16(100+(i/lanes)%50) * 256
			if q1[i] != want || q2[i] != want {
				t.Fatalf("r%d i%d got %d/%d want%d", r, i, q1[i], q2[i], want)
			}
		}
	}
	n := 50000
	build := func(kind string) ([]uint8, []uint8) {
		a := make([]uint8, n)
		b := make([]uint8, n)
		for i := range a {
			a[i] = uint8(128 + int(c.Offset[0][i%lanes]))
			b[i] = uint8(128 + int(c.Offset[1][i%lanes]))
			hf := 20 * math.Cos(float64(i%lanes)*2*math.Pi/lanes)
			switch kind {
			case "highfrequency":
				a[i] = uint8(float64(a[i]) + hf)
			case "bothhighfrequency":
				a[i] = uint8(float64(a[i]) + hf)
				b[i] = uint8(float64(b[i]) + hf)
			case "ambiguous":
				a[i], b[i] = 128, 128
			}
		}
		if kind == "clipping" {
			a[123] = 255
		}
		return a, b
	}
	// Offsets do not depend on V/div; one clean channel fixes the rotation for
	// both; a clipped sample is left alone.
	for _, kind := range []string{"scale", "highfrequency", "clipping"} {
		a, b := build(kind)
		q1, q2 := make([]uint16, n), make([]uint16, n)
		if !c.Apply(a, b, q1, q2, [2]float64{1, 2}, sramcapture.SampleS) {
			t.Fatalf("%s rejected", kind)
		}
		if b[7] != 128 {
			t.Fatalf("%s: channel 2 sample 7 = %d, want 128", kind, b[7])
		}
		if kind == "clipping" && (a[123] != 255 || q1[123] != 255<<8) {
			t.Fatalf("clipped sample changed to %d/%d", a[123], q1[123])
		}
	}
	// No channel matches the fingerprint: leave the record untouched.
	for _, kind := range []string{"bothhighfrequency", "ambiguous"} {
		a, b := build(kind)
		q1, q2 := make([]uint16, n), make([]uint16, n)
		before := append([]uint8(nil), a...)
		if c.Apply(a, b, q1, q2, [2]float64{2, 2}, sramcapture.SampleS) {
			t.Fatalf("%s accepted", kind)
		}
		for i := range a {
			if a[i] != before[i] || q1[i] != 0 {
				t.Fatal("bypass modified data")
			}
		}
	}
}

// TRLC-LINKS: REQ-SDS-016
func TestDefaultInterleaveCalibration(t *testing.T) {
	c, err := DefaultInterleaveCalibration()
	if err != nil {
		t.Fatal(err)
	}
	// measured live, so zero until the records have been seen
	if !c.Live() || c.Measured() || c.Offset != ([2][lanes]float64{}) {
		t.Fatalf("offsets %v (live %v, measured %v), want live and none measured yet", c.Offset, c.Live(), c.Measured())
	}
}

// TRLC-LINKS: REQ-SDS-016
func TestVerifiedInterleaveRanges(t *testing.T) {
	c := InterleaveCalibration{Vdiv: [2]float64{2, 2}, VerifiedVdiv: [2][]float64{{1, 5, 10}, {1, 5, 10}}}
	for _, scale := range [][2]float64{{1, 2}, {2, 1}, {5, 10}, {10, 1}} {
		if !c.supportsScale(scale) {
			t.Fatal(scale)
		}
	}
	if c.supportsScale([2]float64{.5, 2}) {
		t.Fatal("unmeasured range accepted")
	}
}

// TRLC-LINKS: REQ-SDS-016
func TestInterleaveGainOnlyAtMeasuredScale(t *testing.T) {
	c := InterleaveCalibration{Vdiv: [2]float64{2, 2}, VerifiedVdiv: [2][]float64{{1}, {1}}, Offset: [2][lanes]float64{{3, -3}, {-2, 2}}, GainVdiv: [2]float64{1, 1}, Gain: [2][lanes]float64{{1.02, .98}, {.99, 1.01}}, GainOffset: [2][lanes]float64{{.1, -.1}, {-.1, .1}}}
	for _, scale := range [][2]float64{{1, 1}, {2, 2}, {1, 2}} {
		for rotation := range lanes {
			a, b := make([]uint8, 5000), make([]uint8, 5000)
			q1, q2 := make([]uint16, 5000), make([]uint16, 5000)
			for ch, x := range [][]uint8{a, b} {
				for i := range x {
					x[i] = uint8(100 + (i/lanes)%50 + int(c.Offset[ch][(i+rotation)%lanes]))
				}
			}
			if !c.Apply(a, b, q1, q2, scale, sramcapture.SampleS) {
				t.Fatal("calibration rejected")
			}
			for ch, q := range [][]uint16{q1, q2} {
				for i, v := range q {
					phase := (i + rotation) % lanes
					want := float64(100 + (i/lanes)%50)
					if scale[ch] == 1 {
						want = 128 + (want-128-c.GainOffset[ch][phase])/c.Gain[ch][phase]
					}
					if v != uint16(math.Round(want*256)) {
						t.Fatalf("scale %v ch%d phase%d: got %d want %g", scale, ch, phase, v, want*256)
					}
				}
			}
		}
	}
}

// TRLC-LINKS: REQ-SDS-016
func TestApertureCorrectionAgainstKnownSampleTimes(t *testing.T) {
	delays := [lanes]float64{.05 * sramcapture.SampleNs, -.05 * sramcapture.SampleNs}
	// the same cycles a sample as 1, 5, 25, 31.25 and 50 MHz at 500 MS/s
	for _, cyc := range []float64{.002, .01, .05, .0625, .1} {
		hz := cyc * sramcapture.SampleRateHz
		for rotation := range lanes {
			q := make([]uint16, 4000)
			codes := make([]uint8, len(q))
			truth := make([]float64, len(q))
			before := 0.0
			for i := range q {
				truth[i] = 128 + 40*math.Sin(2*math.Pi*hz*float64(i)*sramcapture.SampleS)
				v := 128 + 40*math.Sin(2*math.Pi*hz*(float64(i)*sramcapture.SampleS-delays[(i+rotation)%lanes]*1e-9))
				q[i] = uint16(math.Round(v * 256))
				codes[i] = core.RoundQ8(q[i])
				if i >= 2 && i < len(q)-2 {
					before += math.Pow(float64(q[i])/256-truth[i], 2)
				}
			}
			first, last := q[0], q[len(q)-1]
			correctAperture(q, codes, delays, rotation)
			after := 0.0
			for i := 2; i < len(q)-2; i++ {
				after += math.Pow(float64(q[i])/256-truth[i], 2)
				if codes[i] != core.RoundQ8(q[i]) {
					t.Fatal("preview differs")
				}
			}
			if after >= before*.05 {
				t.Fatalf("%g Hz rotation %d: before %g after %g", hz, rotation, before, after)
			}
			if q[0] != first || q[len(q)-1] != last {
				t.Fatal("boundary changed")
			}
		}
	}
}

// Envelope extremes lose the converter offsets: minima the lowest, maxima
// the highest; rails stay.
// TRLC-LINKS: REQ-SDS-016
func TestDebiasEnvelope(t *testing.T) {
	c := &InterleaveCalibration{}
	c.Offset[0] = [lanes]float64{-4.5, 6.5}
	sig := []uint8{122, 216, 0, 255}
	q := make([]uint16, len(sig))
	c.DebiasEnvelope(0, sig, q, false)
	want := []float64{126.5, 209.5, 0, 255}
	for i, w := range want {
		if got := float64(q[i]) / 256; math.Abs(got-w) > 1.0/256 {
			t.Fatalf("entry %d: %v, want %v", i, got, w)
		}
	}
}

// correctAperture gives the per-sample float formula's samples and codes.
// TRLC-LINKS: REQ-SDS-016
func TestCorrectApertureIsTheFormula(t *testing.T) {
	r := rand.New(rand.NewSource(16))
	for k := range 200 {
		n := 5 + r.Intn(3000)
		q := make([]uint16, n)
		for i := range q {
			q[i] = uint16(r.Intn(65536))
			if k%3 == 0 {
				q[i] = uint16(min(65535, 30000+i*40%9000+r.Intn(300)))
			}
		}
		var delays [lanes]float64
		for i := range delays {
			delays[i] = r.Float64()*0.8 - 0.4
		}
		rotation := r.Intn(lanes)
		want, wantCodes := append([]uint16(nil), q...), make([]uint8, n)
		prev2, prev1 := float64(want[0]), float64(want[1])
		for i := 2; i < n-2; i++ {
			current := float64(want[i])
			derivative := (prev2 - 8*prev1 + 8*float64(want[i+1]) - float64(want[i+2])) / 12
			corrected := math.Round(current + delays[(i+rotation)%lanes]/sramcapture.SampleNs*derivative)
			want[i] = uint16(math.Max(0, math.Min(65535, corrected)))
			wantCodes[i] = core.RoundQ8(want[i])
			prev2, prev1 = prev1, current
		}
		codes := make([]uint8, n)
		correctAperture(q, codes, delays, rotation)
		for i := range q {
			if q[i] != want[i] || codes[i] != wantCodes[i] {
				t.Fatalf("case %d sample %d: %d/%d, want %d/%d", k, i, q[i], codes[i], want[i], wantCodes[i])
			}
		}
	}
}

// TRLC-LINKS: REQ-SDS-016
func BenchmarkCorrectAperture(b *testing.B) {
	q := make([]uint16, 65536)
	for i := range q {
		q[i] = uint16(30000 + i*97%5000)
	}
	codes := make([]uint8, len(q))
	delays := [lanes]float64{0.1, -0.1}
	for b.Loop() {
		correctAperture(q, codes, delays, 2)
	}
}
