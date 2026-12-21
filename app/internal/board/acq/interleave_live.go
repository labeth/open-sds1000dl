// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"fmt"
	"math"
)

// The converter cores' offset difference measured from the board's own
// full-rate records. Offsets are per unit and drift with temperature, so a
// fixed table is wrong for most units; the record carries the measurement.
// The SDS1000DL+ word layout fixes the core order (byte 0 core E3 at t,
// byte 2 core E4 at t+T/2; bytes 1 and 3 likewise for C2), and records are
// read in whole words, so in a full-rate record even samples are always
// core 0 and odd samples core 1: there is no rotation to find.
//
// A sample whose two neighbours (the other core) agree within a code sits
// on a locally flat stretch; there x[k] - (x[k-1]+x[k+1])/2 is the cores'
// offset difference plus noise, and the gate looks only at the other
// core's samples, so it does not select on x[k]'s own noise. A record whose
// gated terms spread wide (a tone near Fs/2, which is indistinguishable
// from an offset sample by sample) or that has few flat stretches (fast or
// random data) does not update the estimate.
const (
	// liveScan bounds the samples a record contributes a channel: the
	// estimator's cost stays fixed however long the record.
	liveScan = 1 << 15
	// liveTau is the estimate's memory in terms: each term forgets 1/liveTau
	// of the past, so drift is followed in seconds of live records.
	liveTau = 1 << 21
	// liveRecordCap is a record's largest weight, 1/128 of the settled
	// estimate's: one odd record cannot swing it.
	liveRecordCap = liveTau / 128
	// liveReady is the weight before an estimate is used: a few records.
	liveReady = 1 << 16
	// liveMinTerms and liveMinFlat (a fraction, 1/liveMinFlat, of the
	// samples) are the flat terms a record needs to count.
	liveMinTerms = 512
	liveMinFlat  = 16
	// liveMaxSpread is the largest variance of the doubled terms a record
	// may have, in codes²: flat stretches with up to ~3 codes of noise pass,
	// a 3-code tone at Fs/2 (doubled terms ±12) does not.
	liveMaxSpread = 100
	// liveOutlier drops single doubled terms beyond it (a ringing edge
	// sample), far outside any noise the spread gate lets through.
	liveOutlier = 32
	// liveMaxOffset is the largest per-record difference believed, in codes.
	liveMaxOffset = 4
	// liveRetable is the change of the estimate, in codes, that rebuilds
	// the correction tables.
	liveRetable = .05
	// liveMinLevelVar is the spread of levels, in doubled codes² (a
	// standard deviation of 16 codes), the history needs before the cores'
	// gain difference is fitted: a record on one level shows the offset
	// difference there and nothing of the slope.
	liveMinLevelVar = 32 * 32
	// liveMaxSlope bounds the cores' gain difference believed, a fraction.
	liveMaxSlope = .05
)

// offsetEstimator is each channel's running core difference (off0 - off1,
// codes) as a line in the level: forgetting-weighted sums of record means
// of the doubled terms r, their doubled levels l, l² and l·r. The cores'
// gains differ by a few percent (1.5 to 2.5 % on the bench unit's C1, at
// 100 and at 125 MHz alike), so one offset leaves a square wave's two
// levels each a code off, in opposite directions.
type offsetEstimator struct {
	sum, weight [2]float64 // r, and the weight
	lsum, l2sum [2]float64 // l, l²
	lrsum       [2]float64 // l·r
	used        [2]float64 // the difference at code 128 the tables were built with
	usedSlope   [2]float64 // and the slope
	heldSlope   [2]float64 // the last slope fitted from levels spread enough
	ready       [2]bool
}

// fit is channel ch's core difference at code 128 and its slope (codes a
// code). While the history's levels spread too little (a trace held still
// forgets the others) the slope is the last one fitted from a spread, 0
// before any: the gain does not fall away, and the difference is still
// fitted at the level the records show.
// TRLC-LINKS: REQ-SDS-016
func (e *offsetEstimator) fit(ch int) (d128, slope float64) {
	d128, slope, _ = e.fitSpread(ch)
	return d128, slope
}

// fitSpread is fit and whether the levels spread enough to fit the slope.
// TRLC-LINKS: REQ-SDS-016
func (e *offsetEstimator) fitSpread(ch int) (d128, slope float64, spread bool) {
	w := e.weight[ch]
	mr, ml := e.sum[ch]/w, e.lsum[ch]/w
	slope = e.heldSlope[ch]
	if v := e.l2sum[ch]/w - ml*ml; v >= liveMinLevelVar {
		slope, spread = max(-liveMaxSlope, min(liveMaxSlope, (e.lrsum[ch]/w-ml*mr)/v)), true
	}
	// r and l are doubled: r(l) = 2(d128 + slope·(l/2 - 128))
	return (mr + slope*(256-ml)) / 2, slope, spread
}

// LiveInterleaveCalibration is an offset-only calibration whose offsets the
// board measures from its own full-rate records (Observe); until a channel
// has enough flat samples its offsets stay zero.
// TRLC-LINKS: REQ-SDS-016
func LiveInterleaveCalibration() *InterleaveCalibration {
	return &InterleaveCalibration{Vdiv: [2]float64{1, 1}, live: &offsetEstimator{}}
}

// Live reports whether the calibration measures its offsets from the
// records.
// TRLC-LINKS: REQ-SDS-016
func (c *InterleaveCalibration) Live() bool { return c.live != nil }

// Measured reports whether a live calibration has an offset estimate for
// either channel; a fixed table always has its offsets.
// TRLC-LINKS: REQ-SDS-016
func (c *InterleaveCalibration) Measured() bool {
	return c.live == nil || c.live.ready[0] || c.live.ready[1]
}

// OffsetDifference is channel ch's measured core-offset difference (off0 -
// off1, codes) and whether it is in use.
// TRLC-LINKS: REQ-SDS-016
func (c *InterleaveCalibration) OffsetDifference(ch int) (float64, bool) {
	if c.live == nil {
		return c.Offset[ch&1][0] - c.Offset[ch&1][1], true
	}
	e := c.live
	if e.weight[ch&1] == 0 {
		return 0, false
	}
	d, _ := e.fit(ch & 1)
	return d, e.ready[ch&1]
}

// GainDifference is channel ch's measured core gain difference (core 0's
// less core 1's, a fraction) and whether it is in use; a fixed table's is
// 0.
// TRLC-LINKS: REQ-SDS-016
func (c *InterleaveCalibration) GainDifference(ch int) (float64, bool) {
	if c.live == nil || c.live.weight[ch&1] == 0 {
		return 0, c.live == nil
	}
	_, s := c.live.fit(ch & 1)
	return s, c.live.ready[ch&1]
}

// Observe feeds a full-rate record's raw codes (before any correction) to
// a live calibration's estimate; when a channel's estimate moves by more
// than liveRetable its offsets change and the correction tables are
// rebuilt (retabled: true). A fixed table ignores it. OWNER.
// TRLC-LINKS: REQ-SDS-016
func (c *InterleaveCalibration) Observe(c1, c2 []uint8) (retabled bool) {
	e := c.live
	if e == nil {
		return false
	}
	for ch, x := range [2][]uint8{c1, c2} {
		if len(x) > liveScan {
			x = x[:liveScan]
		}
		t := coreDiffTerms(x)
		if t.n < liveMinTerms || t.n < len(x)/liveMinFlat {
			continue
		}
		n := float64(t.n)
		mean := float64(t.sum) / n
		// the spread about the record's own line in the level: a square
		// wave's two levels' differing offsets are not noise
		ml := float64(t.lsum) / n
		vr := float64(t.sq)/n - mean*mean
		if vl := float64(t.l2sum)/n - ml*ml; vl > 0 {
			cov := float64(t.lrsum)/n - ml*mean
			vr -= cov * cov / vl
		}
		if vr > liveMaxSpread || math.Abs(mean/2) > liveMaxOffset {
			continue
		}
		w := float64(min(t.n, liveRecordCap))
		keep := 1 - w/liveTau
		e.sum[ch] = e.sum[ch]*keep + w*mean
		e.lsum[ch] = e.lsum[ch]*keep + w*ml
		e.l2sum[ch] = e.l2sum[ch]*keep + w*float64(t.l2sum)/n
		e.lrsum[ch] = e.lrsum[ch]*keep + w*float64(t.lrsum)/n
		e.weight[ch] = e.weight[ch]*keep + w
		if e.weight[ch] < liveReady {
			continue
		}
		d, slope, spread := e.fitSpread(ch)
		if spread {
			e.heldSlope[ch] = slope
		}
		if !e.ready[ch] || math.Abs(d-e.used[ch]) > liveRetable || 128*math.Abs(slope-e.usedSlope[ch]) > liveRetable {
			e.ready[ch], e.used[ch], e.usedSlope[ch] = true, d, slope
			c.Offset[ch] = [lanes]float64{d / 2, -d / 2}
			c.slope[ch] = [lanes]float64{slope / 2, -slope / 2}
			c.tableReady = false
			retabled = true
		}
	}
	return retabled
}

// coreDiffTerms sums, over the samples whose two neighbours agree within a
// code, the doubled offset terms 2x[k] - x[k-1] - x[k+1], negated on odd
// (core 1) centres so each term reads 2(off0 - off1) at the doubled level
// x[k-1] + x[k+1]; with their squares, the levels, the levels' squares and
// the products, and their count. Clipped codes and outlying terms do not
// count. A turn is two centres, so there is no parity test per sample.
// TRLC-LINKS: REQ-SDS-016
//
//go:noinline
func coreDiffTerms(x []uint8) (t diffTerms) {
	if len(x) < 4 {
		return t
	}
	for i := 2; i+1 < len(x); i += 2 {
		a, b, c := int(x[i-1]), int(x[i]), int(x[i+1])
		if uint(a-1) >= 254 || uint(b-1) >= 254 || uint(c-1) >= 254 {
			continue
		}
		if uint(c-a+1) <= 2 { // centre b, core 0
			t.add(2*b-a-c, a+c)
		}
		if i+2 >= len(x) {
			continue
		}
		if d := int(x[i+2]); uint(d-1) < 254 && uint(d-b+1) <= 2 { // centre c, core 1
			t.add(b+d-2*c, b+d)
		}
	}
	return t
}

// diffTerms accumulates the core offset terms that are not outliers, with
// their levels.
type diffTerms struct {
	sum, sq            int64
	lsum, l2sum, lrsum int64
	n                  int
}

// add counts term r at doubled level l unless r is an outlier.
// TRLC-LINKS: REQ-SDS-016
func (t *diffTerms) add(r, l int) {
	if uint(r+liveOutlier) <= 2*liveOutlier {
		t.sum += int64(r)
		t.sq += int64(r * r)
		t.lsum += int64(l)
		t.l2sum += int64(l * l)
		t.lrsum += int64(l * r)
		t.n++
	}
}

// logCoreDifferences logs the live calibration's core differences, as the
// tables now correct them.
// TRLC-LINKS: REQ-SDS-016
func (b *Board) logCoreDifferences() {
	c := b.cond.cal
	var parts [2]string
	for ch := range 2 {
		d, _ := c.OffsetDifference(ch)
		g, _ := c.GainDifference(ch)
		parts[ch] = fmt.Sprintf("C%d %+.2f codes at mid-scale, gain %+.2f %%", ch+1, d, 100*g)
	}
	b.logf("acq: converter cores apart: %s; %s", parts[0], parts[1])
}
