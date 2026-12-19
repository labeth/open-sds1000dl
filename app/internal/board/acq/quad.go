// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"fmt"
	"math"

	core "github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// The one-channel 500 MS/s mode (spec 03 section 1): with one channel on,
// in real time at QuadMaxTdiv or faster, the relay word routes that
// channel to the other channel's converters too (spec 06 section 5) and E4's
// encode clock moves to 90 degrees (Config.Quad), so the four cores sample
// it a quarter period apart: twice the rate and twice the samples of a
// channel. The core order and the routing are confirmed in bring-up check
// B4, whose first part reads the converters with both channels on.
// SetOneChannelMode turns the mode off (a test, or a board that fails B4).

// QuadMaxTdiv is the slowest timebase of the one-channel mode, s/div.
const QuadMaxTdiv = 50e-9

// QuadMaxVdivV is the largest input-referred V/div of the one-channel mode:
// the top of the sensitive range. In the attenuated range (500 mV/div and
// up) the routing lowers the level about 25x on both paths (spec 06
// section 3), so the mode stays off there until the relay pattern for that
// range is known.
const QuadMaxVdivV = 0.2

// quadSetter is a front end with the one-channel mode's relay routing
// (*analog.FrontEnd).
type quadSetter interface {
	SetQuad(on bool, ch int)
}

// SetOneChannelMode turns the one-channel 500 MS/s mode on (the default)
// or off; off, one channel samples at the two-channel rate. ANY.
// TRLC-LINKS: REQ-SDS-293
func (b *Board) SetOneChannelMode(on bool) { b.quadOff.Store(!on) }

// OneChannelMode reports whether the one-channel mode may be planned. ANY.
// TRLC-LINKS: REQ-SDS-293
func (b *Board) OneChannelMode() bool { return !b.quadOff.Load() }

// quadFor reports whether request r runs in the one-channel mode: one
// channel, real time, at QuadMaxTdiv or faster, in the sensitive range
// (QuadMaxVdivV), the mode on.
// TRLC-LINKS: REQ-SDS-293
func (b *Board) quadFor(r hal.Request) bool {
	if b.quadOff.Load() || len(r.Channels) != 1 || r.ETS || !(r.TimePerDivS > 0) || r.TimePerDivS > QuadMaxTdiv*(1+1e-9) {
		return false
	}
	return b.quadRange(r.Channels[0])
}

// quadRange reports whether channel ch's setting, as the next Arm leaves
// it, is in the sensitive range the routing is known to work in. A board
// without a front end, or one that states no V/div (a test), has no range
// to keep it out.
// TRLC-LINKS: REQ-SDS-293
func (b *Board) quadRange(ch int) bool {
	if b.frontEnd == nil {
		return true
	}
	if ch < 0 || ch > 1 {
		return false
	}
	c := b.frontEnd.pending(ch)
	if !(c.VoltsDiv > 0) {
		return true
	}
	p := c.Probe
	if !(p > 0) {
		p = 1
	}
	return c.VoltsDiv/p <= QuadMaxVdivV*(1+1e-9)
}

// quadPlan reports whether plan p is the one-channel mode's: a full-rate
// plan of one channel at half the two-channel sample interval.
// TRLC-LINKS: REQ-SDS-293
func quadPlan(p hal.Plan) bool {
	return p.AcqDecim == 1 && len(p.Request.Channels) == 1 && p.Request.Channels[0] >= 0 && p.Request.Channels[0] <= 1 &&
		p.SampleS > 0 && p.SampleS < .75*sramcapture.SampleS
}

// quadFrontEnd sets the front end's one-channel routing for the capture
// that follows (on channel ch, or off); the front end writes it with its
// next words when it changed.
// TRLC-LINKS: REQ-SDS-293
func (b *Board) quadFrontEnd(on bool, ch int) {
	if q, ok := b.frontEnd.FrontEnd.(quadSetter); ok {
		q.SetQuad(on, ch)
	}
}

// armedQuadCh is the channel of the armed plan's one-channel mode (0 when
// it is off: a record says itself whether it is one, Metadata.Quad).
// TRLC-LINKS: REQ-SDS-293
func (b *Board) armedQuadCh() int {
	if quadPlan(b.armedPlan) {
		return b.armedPlan.Request.Channels[0]
	}
	return 0
}

// The four cores' offsets in the one-channel mode, measured from its own
// records as the two-channel live calibration measures two (interleave_live):
// at a sample whose neighbours (other cores) agree within a code, the doubled
// term 2x[k] - x[k-1] - x[k+1] is 2(d[p] - (d[p-1] + d[p+1])/2) plus noise,
// p = k mod 4 the sample's core (a frame starts on a word: sample 0 is core
// E3.CH1). The four mean terms E[p] fix the offsets up to their mean, which
// the shown channel's own offset DAC sets: d = C+ E, C+ the pseudo-inverse of
// the circulant (1, -1/2, 0, -1/2), circulant again with first column
// quadInverse. The offsets of the other channel's path, at the shown
// channel's settings, are not the two-channel calibration's, so the mode
// measures its own; a change of channel or range starts afresh.
const (
	// quadMinTerms is the flat terms a frame needs to count, quadReady the
	// terms before the estimate is used.
	quadMinTerms = 256
	quadReady    = 4096
	// quadKeep is the share of the past each counted frame keeps.
	quadKeep = .9
	// quadMaxOffset bounds a believed offset, codes.
	quadMaxOffset = 12
)

// quadInverse is the first column of the pseudo-inverse above.
var quadInverse = [4]float64{.625, -.125, -.375, -.125}

// quadEstimator is the one-channel mode's running core offsets.
type quadEstimator struct {
	sum, n [4]float64
	ch     int
	scale  float64
	off    [4]float64
	ready  bool
}

// observe adds frame codes x of channel ch at range scale (V/div) to the
// estimate, starting afresh on another channel or range.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func (q *quadEstimator) observe(ch int, scale float64, x []uint8) {
	if ch != q.ch || scale != q.scale {
		*q = quadEstimator{ch: ch, scale: scale}
	}
	var sum, n [4]float64
	terms := 0
	for k := 1; k+1 < len(x) && k < liveScan; k++ {
		a, c := int(x[k-1]), int(x[k+1])
		if a-c > 1 || c-a > 1 || a == 0 || a == 255 || c == 0 || c == 255 {
			continue
		}
		t := 2*int(x[k]) - a - c
		if t > liveOutlier || t < -liveOutlier {
			continue
		}
		sum[k&3] += float64(t)
		n[k&3]++
		terms++
	}
	if terms < quadMinTerms || n[0] == 0 || n[1] == 0 || n[2] == 0 || n[3] == 0 {
		return
	}
	total := 0.
	for p := range 4 {
		q.sum[p] = q.sum[p]*quadKeep + sum[p]
		q.n[p] = q.n[p]*quadKeep + n[p]
		total += q.n[p]
	}
	if total < quadReady {
		return
	}
	var e [4]float64
	for p := range 4 {
		e[p] = q.sum[p] / q.n[p] / 2
	}
	for p := range 4 {
		d := 0.
		for r := range 4 {
			d += quadInverse[(p-r+4)&3] * e[r]
		}
		q.off[p] = math.Max(-quadMaxOffset, math.Min(quadMaxOffset, d))
	}
	q.ready = true
}

// apply writes x's samples less their cores' offsets into Q8.8 words q.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func (q *quadEstimator) apply(x []uint8, out []uint16) {
	var d [4]float64
	for p := range 4 {
		d[p] = math.Round(q.off[p] * 256)
	}
	for k, v := range x {
		out[k] = uint16(math.Max(0, math.Min(0xffff, float64(v)*256-d[k&3])))
	}
}

// conditionQuad conditions a frame of the one-channel mode: an envelope's
// shown trace put in time order, a full-rate window's cores corrected into
// precision words (the screen's window measures them first), the idle
// trace's precision words mid-scale beside.
// TRLC-LINKS: REQ-SDS-010, REQ-SDS-016, REQ-SDS-293
func (b *Board) conditionQuad(role sample.Role, bucket uint32, f *sample.Frame) {
	c := &b.cond
	ch := b.armedQuadCh()
	n := f.Len()
	if bucket != 0 {
		f.Traces[0].Precision, f.Traces[1].Precision = nil, nil
		OrderEnvelopeHead(f.Codes8(ch)[:n], nil)
		OrderEnvelope(f.Codes8(ch)[:n], nil)
		f.Flags.Set(sample.Ordered, true)
		if role == sample.Main {
			f.Content = sample.PeakPairs
			f.Cond.Filter = fmt.Sprintf("peak-detect display readout, %d words per bucket; one channel on four cores", bucket)
		}
		return
	}
	if role == sample.Main {
		c.quad.observe(ch, c.scale[ch], f.Codes8(ch)[:n])
	}
	if !c.quad.ready {
		f.Traces[0].Precision, f.Traces[1].Precision = nil, nil
		f.Cond.Filter = "one channel on four cores; measuring their offsets"
		return
	}
	shown := core.QBuffer(f.Precision(ch), n)
	idle := core.QBuffer(f.Precision(1-ch), n)
	c.quad.apply(f.Codes8(ch)[:n], shown)
	for k := range idle {
		idle[k] = quadIdle << 8
	}
	f.Traces[ch].Precision, f.Traces[1-ch].Precision = shown, idle
	f.Cond.Filter = "one channel on four cores, their offsets measured live"
}
