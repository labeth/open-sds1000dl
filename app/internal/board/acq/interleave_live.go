// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import "math"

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
)

// offsetEstimator is each channel's running core-offset difference
// (off0 - off1, codes): forgetting-weighted sums of record means.
type offsetEstimator struct {
	sum, weight [2]float64
	used        [2]float64 // the difference the tables were built with
	ready       [2]bool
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
	return e.sum[ch&1] / e.weight[ch&1], e.ready[ch&1]
}

// Observe feeds a full-rate record's raw codes (before any correction) to
// a live calibration's estimate; when a channel's estimate moves by more
// than liveRetable its offsets change and the correction tables are
// rebuilt. A fixed table ignores it. OWNER.
// TRLC-LINKS: REQ-SDS-016
func (c *InterleaveCalibration) Observe(c1, c2 []uint8) {
	e := c.live
	if e == nil {
		return
	}
	for ch, x := range [2][]uint8{c1, c2} {
		if len(x) > liveScan {
			x = x[:liveScan]
		}
		sum, sq, n := coreDiffTerms(x)
		if n < liveMinTerms || n < len(x)/liveMinFlat {
			continue
		}
		mean := float64(sum) / float64(n)
		if float64(sq)/float64(n)-mean*mean > liveMaxSpread || math.Abs(mean/2) > liveMaxOffset {
			continue
		}
		w := float64(min(n, liveRecordCap))
		keep := 1 - w/liveTau
		e.sum[ch] = e.sum[ch]*keep + w*mean/2
		e.weight[ch] = e.weight[ch]*keep + w
		if e.weight[ch] < liveReady {
			continue
		}
		d := e.sum[ch] / e.weight[ch]
		if !e.ready[ch] || math.Abs(d-e.used[ch]) > liveRetable {
			e.ready[ch], e.used[ch] = true, d
			c.Offset[ch] = [lanes]float64{d / 2, -d / 2}
			c.tableReady = false
		}
	}
}

// coreDiffTerms sums, over the samples whose two neighbours agree within a
// code, the doubled offset terms 2x[k] - x[k-1] - x[k+1], negated on odd
// (core 1) centres so each term reads 2(off0 - off1); sq is their squares
// and n their count. Clipped codes and outlying terms do not count. A
// turn is two centres, so there is no parity test per sample.
// TRLC-LINKS: REQ-SDS-016
//
//go:noinline
func coreDiffTerms(x []uint8) (sum, sq int64, n int) {
	if len(x) < 4 {
		return 0, 0, 0
	}
	var t diffTerms
	for i := 2; i+1 < len(x); i += 2 {
		a, b, c := int(x[i-1]), int(x[i]), int(x[i+1])
		if uint(a-1) >= 254 || uint(b-1) >= 254 || uint(c-1) >= 254 {
			continue
		}
		if uint(c-a+1) <= 2 { // centre b, core 0
			t.add(2*b - a - c)
		}
		if i+2 >= len(x) {
			continue
		}
		if d := int(x[i+2]); uint(d-1) < 254 && uint(d-b+1) <= 2 { // centre c, core 1
			t.add(b + d - 2*c)
		}
	}
	return t.sum, t.sq, t.n
}

// diffTerms accumulates the core offset terms that are not outliers.
type diffTerms struct {
	sum, sq int64
	n       int
}

// add counts r unless it is an outlier.
// TRLC-LINKS: REQ-SDS-016
func (t *diffTerms) add(r int) {
	if uint(r+liveOutlier) <= 2*liveOutlier {
		t.sum += int64(r)
		t.sq += int64(r * r)
		t.n++
	}
}
