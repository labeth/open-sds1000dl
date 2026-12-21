// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	_ "embed"
	"encoding/json"
	"errors"
	"math"

	"github.com/labeth/open-dso-core/dsp"
	core "github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// lanes is the converter cores interleaved on one channel.
const lanes = sramcapture.Lanes

// InterleaveCalibration contains measured offset, gain and aperture corrections.
// Revision 11 does not expose a converter-phase tag. Match the measured joint
// two-channel offset fingerprint to its cyclic rotation, or leave data alone.
// A mismatching input (including a strong Fs/lanes signal) must not be calibrated
// by estimating and subtracting its own phase averages.
// TRLC-LINKS: REQ-SDS-016
type InterleaveCalibration struct {
	Vdiv         [2]float64        `json:"vdiv"`
	VerifiedVdiv [2][]float64      `json:"verified_vdiv,omitempty"`
	Offset       [2][lanes]float64 `json:"offset"`
	Gain         [2][lanes]float64 `json:"gain,omitempty"`
	GainOffset   [2][lanes]float64 `json:"gain_offset,omitempty"`
	GainVdiv     [2]float64        `json:"gain_vdiv,omitempty"`
	TimingNs     [2][lanes]float64 `json:"timing_ns,omitempty"`
	TimingVdiv   [2]float64        `json:"timing_vdiv,omitempty"`
	table        [2][2][lanes][256]uint16
	tableReady   bool
	// live measures the offsets from the records (interleave_live.go); nil:
	// a fixed table, matched to each record by its fingerprint.
	live *offsetEstimator
	// slope is a live calibration's per-core gain correction about code
	// 128 (codes a code; the two cores' opposite, the channel's scale kept).
	slope [2][lanes]float64
}

// TRLC-LINKS: REQ-SDS-016
func parseInterleaveCalibration(b []byte) (*InterleaveCalibration, error) {
	var c InterleaveCalibration
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	for ch := range 2 {
		if c.Vdiv[ch] <= 0 || math.IsNaN(c.Vdiv[ch]) || math.IsInf(c.Vdiv[ch], 0) {
			return nil, errors.New("invalid calibration scale")
		}
		for _, scale := range c.VerifiedVdiv[ch] {
			if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
				return nil, errors.New("invalid verified calibration scale")
			}
		}
		if c.GainVdiv[ch] != 0 {
			if math.IsNaN(c.GainVdiv[ch]) || math.IsInf(c.GainVdiv[ch], 0) || c.GainVdiv[ch] <= 0 {
				return nil, errors.New("invalid gain calibration scale")
			}
			gainSum, offsetSum := 0.0, 0.0
			for phase, gain := range c.Gain[ch] {
				offset := c.GainOffset[ch][phase]
				if math.IsNaN(gain) || math.IsInf(gain, 0) || gain < .9 || gain > 1.1 || math.IsNaN(offset) || math.IsInf(offset, 0) || math.Abs(offset) > 2 {
					return nil, errors.New("invalid converter gain calibration")
				}
				gainSum += gain
				offsetSum += offset
			}
			if math.Abs(gainSum-lanes) > .001 || math.Abs(offsetSum) > .01 {
				return nil, errors.New("gain calibration must preserve nominal channel scale and centre")
			}
		}
		if c.TimingVdiv[ch] != 0 {
			if math.IsNaN(c.TimingVdiv[ch]) || math.IsInf(c.TimingVdiv[ch], 0) || c.TimingVdiv[ch] <= 0 || c.TimingVdiv[ch] != c.GainVdiv[ch] {
				return nil, errors.New("timing calibration requires matching gain scale")
			}
			sum := 0.0
			for _, delay := range c.TimingNs[ch] {
				if math.IsNaN(delay) || math.IsInf(delay, 0) || math.Abs(delay) > .5 {
					return nil, errors.New("invalid aperture correction")
				}
				sum += delay
			}
			if math.Abs(sum) > .001 {
				return nil, errors.New("aperture correction must preserve channel delay")
			}
		}
		sum := 0.0
		for _, v := range c.Offset[ch] {
			if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 32 {
				return nil, errors.New("invalid calibration offset")
			}
			sum += v
		}
		if math.Abs(sum) > 0.01 {
			return nil, errors.New("calibration must preserve channel DC")
		}
	}
	return &c, nil
}

// Apply corrects per-converter offsets (and, at their measured scales, gain
// and aperture) on a raw full-rate record. Converter offsets do not depend on
// V/div (measured identical at 1, 0.5 and 0.1 V/div), so the offset
// correction applies at every scale. The record's converter rotation is found
// from whichever channel matches its fingerprint best — one channel carrying a
// strong signal does not block the other — and clipped samples neither vote
// nor change. A live calibration's core order is the word layout's, so it
// takes rotation 0 without a fingerprint, once it has measured offsets.
// TRLC-LINKS: REQ-SDS-016
func (c *InterleaveCalibration) Apply(a, b []uint8, q1, q2 []uint16, scale [2]float64, sampleS float64) bool {
	if c == nil || len(a) < 2000 || len(a) != len(b) || len(q1) != len(a) || len(q2) != len(a) {
		return false
	}
	rotation := 0
	if c.live != nil {
		if !c.Measured() {
			return false
		}
	} else if r, ok := c.fingerprint(a, b); ok {
		rotation = r
	} else {
		return false
	}
	c.buildTables()
	for ch, x := range [][]uint8{a, b} {
		q := q1
		if ch == 1 {
			q = q2
		}
		mode := 0
		if c.GainVdiv[ch] > 0 && scale[ch] == c.GainVdiv[ch] {
			mode = 1
		}
		correctPhases(x, q[:len(x)], &c.table[ch][mode], rotation%lanes)
		if c.TimingVdiv[ch] > 0 && scale[ch] == c.TimingVdiv[ch] && sampleS == sramcapture.SampleS {
			correctAperture(q, x, c.TimingNs[ch], rotation)
		}
	}
	return true
}

// fingerprint is the record's converter rotation, from whichever channel
// matches the fixed table's offsets best; false: none matches clearly.
// TRLC-LINKS: REQ-SDS-016
func (c *InterleaveCalibration) fingerprint(a, b []uint8) (int, bool) {
	var means [2][lanes]float64
	var usable [2]bool
	for ch, x := range [][]uint8{a, b} {
		sums, count := phaseSums(x)
		usable[ch] = true
		avg := 0.0
		for i := range lanes {
			if count[i] < len(x)/10 {
				usable[ch] = false
				break
			}
			means[ch][i] = float64(sums[i]) / float64(count[i])
			avg += means[ch][i] / lanes
		}
		for i := range lanes {
			means[ch][i] -= avg
		}
	}
	rotation, found := 0, false
	bestFit := math.Inf(1)
	for ch := range 2 {
		if !usable[ch] {
			continue
		}
		best, second, r0 := math.Inf(1), math.Inf(1), 0
		for r := range lanes {
			score := 0.0
			for i := range lanes {
				d := means[ch][i] - c.Offset[ch][(i+r)%lanes]
				score += d * d / lanes
			}
			if score < best {
				second, best, r0 = best, score, r
			} else if score < second {
				second = score
			}
		}
		if best <= .5 && second-best >= 1 && best < bestFit {
			rotation, found, bestFit = r0, true, best
		}
	}
	return rotation, found
}

// buildTables readies the per-core correction tables from the offsets (and
// gains); a live calibration clears tableReady when its offsets move.
// TRLC-LINKS: REQ-SDS-016
func (c *InterleaveCalibration) buildTables() {
	if !c.tableReady {
		for ch := range 2 {
			for mode := range 2 {
				for phase := range lanes {
					for v := range 256 {
						corrected := float64(v) - c.Offset[ch][phase] - c.slope[ch][phase]*(float64(v)-128)
						if mode == 1 && c.GainVdiv[ch] > 0 {
							corrected = 128 + (corrected-128-c.GainOffset[ch][phase])/c.Gain[ch][phase]
						}
						corrected = math.Round(corrected * 256)
						if corrected < 0 {
							corrected = 0
						}
						if corrected > 65535 {
							corrected = 65535
						}
						c.table[ch][mode][phase][v] = uint16(corrected)
					}
					// Clipped samples neither vote nor change.
					c.table[ch][mode][phase][0] = 0
					c.table[ch][mode][phase][255] = 255 << 8
				}
			}
		}
		c.tableReady = true
	}
}

// phaseSums is each converter phase's sum and count of unclipped codes in
// x (phase i holds samples i, i+lanes, …). A turn is lanes samples, a phase
// each, so there is no phase counter (and no i%lanes: no divider on this
// ARM); a clipped code is added and taken back, which is rare.
// TRLC-LINKS: REQ-SDS-016
//
//go:noinline
func phaseSums(x []uint8) (sums [lanes]uint32, count [lanes]int) {
	var s0, s1 uint32
	var clip [lanes]int
	turns := 0
	for len(x) >= lanes {
		a, b := uint32(x[0]), uint32(x[1])
		s0, s1 = s0+a, s1+b
		if a-1 >= 254 || b-1 >= 254 {
			for k, v := range [lanes]uint32{a, b} {
				if v-1 >= 254 {
					clip[k]++
					sums[k] -= v
				}
			}
		}
		turns++
		x = x[lanes:]
	}
	sums[0] += s0
	sums[1] += s1
	for k := range count {
		count[k] = turns - clip[k]
	}
	for k, v := range x {
		if v != 0 && v != 255 {
			sums[k] += uint32(v)
			count[k]++
		}
	}
	return sums, count
}

// correctPhases looks each code of x up in its phase's table (phase rot
// first) into q, and rounds it back into x. A turn is lanes samples, a
// table each; the tables map clipped codes to themselves.
// TRLC-LINKS: REQ-SDS-016
//
//go:noinline
func correctPhases(x []uint8, q []uint16, tbl *[lanes][256]uint16, rot int) {
	var t [lanes]*[256]uint16
	for k := range t {
		t[k] = &tbl[rot]
		if rot++; rot == lanes {
			rot = 0
		}
	}
	t0, t1 := t[0], t[1]
	// the lookups first, then the codes rounded back in one vector pass
	// (dsp.RoundQ8): a code is read before it is overwritten
	n := min(len(x), len(q))
	xs, qs := x[:n], q[:n]
	for len(xs) >= lanes {
		qs[0], qs[1] = t0[xs[0]], t1[xs[1]]
		xs, qs = xs[lanes:], qs[lanes:]
	}
	for k := range xs {
		qs[k] = t[k][xs[k]]
	}
	dsp.RoundQ8(x[:n], q[:n])
}

// Five-point derivative shifts each converter to the common sample grid.
// Keep original neighbours while updating in place; preserve endpoint samples.
// Qualified for the raw full-rate path, not decimated/precision records.
// TRLC-LINKS: REQ-SDS-016
func correctAperture(q []uint16, codes []uint8, delayNs [lanes]float64, rotation int) {
	if len(q) < 5 {
		return
	}
	// The phase counted, not i%lanes (no divider on this ARM); the clamp by
	// branches; the codes rounded after, in one vector pass (dsp.RoundQ8).
	// The derivative is per sample: a delay is that many sample intervals.
	var step [lanes]float64
	for k, d := range delayNs {
		step[k] = d / sramcapture.SampleNs
	}
	ph := (2 + rotation) % lanes
	prev2, prev1 := float64(q[0]), float64(q[1])
	for i := 2; i < len(q)-2; i++ {
		current := float64(q[i])
		derivative := (prev2 - 8*prev1 + 8*float64(q[i+1]) - float64(q[i+2])) / 12
		corrected := math.Round(current + step[ph]*derivative)
		switch {
		case corrected <= 0:
			q[i] = 0
		case corrected >= 65535:
			q[i] = 65535
		default:
			q[i] = uint16(corrected)
		}
		prev2, prev1 = prev1, current
		if ph++; ph == lanes {
			ph = 0
		}
	}
	dsp.RoundQ8(codes[2:len(q)-2], q[2:len(q)-2])
}

// HasTiming reports whether the aperture correction applies to a record at
// scale sampled sampleS apart.
// TRLC-LINKS: REQ-SDS-016
func (c *InterleaveCalibration) HasTiming(scale [2]float64, sampleS float64) bool {
	return sampleS == sramcapture.SampleS && ((c.TimingVdiv[0] > 0 && c.TimingVdiv[0] == scale[0]) || (c.TimingVdiv[1] > 0 && c.TimingVdiv[1] == scale[1]))
}

// defaultInterleave is the built-in calibration's starting table: no
// offsets, gains or aperture corrections; the offsets are measured live.
//
//go:embed interleave_default.json
var defaultInterleave []byte

// DefaultInterleaveCalibration returns the built-in calibration: offsets
// measured live from the board's full-rate records (interleave_live.go),
// zero until measured, since the cores' offsets are per unit.
// TRLC-LINKS: REQ-SDS-016
func DefaultInterleaveCalibration() (*InterleaveCalibration, error) {
	c, err := parseInterleaveCalibration(defaultInterleave)
	if err != nil {
		return nil, err
	}
	c.live = &offsetEstimator{}
	return c, nil
}

// DebiasEnvelope removes the converter offsets from peak-detect extremes.
// Envelope buckets hold (min, max) pairs taken by the FPGA over raw samples of
// all the converters, so a bucket's maximum is the signal plus the highest
// converter offset and its minimum the signal plus the lowest: on CH1 a flat
// 3.28 V top reads 3.52 V and the base -0.24 V, a 0.48 V amplitude error at
// 1 V/div. Minima drop the lowest offset, maxima the
// highest; rail values stay. q receives the result in Q8.8 (fromQ: q already
// holds the samples), and sig its rounding.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-010
func (c *InterleaveCalibration) DebiasEnvelope(ch int, sig []uint8, q []uint16, fromQ bool) {
	off := c.EnvelopeOffsets(ch)
	q = q[:len(sig)]
	if fromQ { // the source chosen once, not per sample
		for i, x := range q {
			q[i] = uint16(DebiasQ(int(x), off[i&1])) //nolint:gosec // G115: DebiasQ keeps a Q8.8 code in 0..255*256
			sig[i] = core.RoundQ8(q[i])
		}
		return
	}
	for i, v := range sig {
		q[i] = uint16(DebiasQ(int(v)<<8, off[i&1])) //nolint:gosec // G115: DebiasQ keeps a Q8.8 code in 0..255*256
		sig[i] = core.RoundQ8(q[i])
	}
}

// EnvelopeOffsets are the lowest and highest converter offsets of channel ch
// in Q8.8, which an envelope bucket's minimum and maximum carry
// (DebiasEnvelope). Q8.8 integers, not float per sample: they run on every
// live envelope and every word of a software-decoded stream.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-010
func (c *InterleaveCalibration) EnvelopeOffsets(ch int) [2]int {
	lo, hi := c.Offset[ch&1][0], c.Offset[ch&1][0]
	for _, v := range c.Offset[ch&1] {
		lo, hi = min(lo, v), max(hi, v)
	}
	return [2]int{int(math.Round(lo * 256)), int(math.Round(hi * 256))}
}

// DebiasQ removes offset off from the Q8.8 extreme x; rails (within half a
// code) stay.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-010
func DebiasQ(x, off int) int {
	if x > 128 && x < 254*256+128 {
		x = min(max(x-off, 0), 255*256)
	}
	return x
}
