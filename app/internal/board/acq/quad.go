// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"fmt"
	"math"

	"github.com/labeth/open-dso-core/dsp"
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
// channel, real time, at QuadMaxTdiv or faster, in either range (the
// routing is measured in both on the CML+ board, spec 03 section 1), the
// mode on.
// TRLC-LINKS: REQ-SDS-293
func (b *Board) quadFor(r hal.Request) bool {
	if b.quadOff.Load() || len(r.Channels) != 1 || r.ETS || !(r.TimePerDivS > 0) || r.TimePerDivS > QuadMaxTdiv*(1+1e-9) {
		return false
	}
	return r.Channels[0] == 0 || r.Channels[0] == 1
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
// records: a frame starts on a word, so sample k is core k mod 4 (sample 0
// core E3.CH1). Over two words where each core's two samples agree within
// a code (the input flat there, whatever the cores' offsets), each core's
// mean less the eight samples' mean is its offset less the four offsets'
// mean, plus noise; the offsets are then taken relative to the shown
// channel's own two cores (cores ch and ch+2), which its offset DAC and
// the two-channel calibration set: the other path's mean is no DC of it.
// Comparing a core only with itself, the estimate starts at any offsets:
// a sample's neighbours are two other cores, which a few codes apart are
// never flat together (the tester's first DL+ run, 10 codes peak to peak,
// never measured). A tone coherent with the encode clock at a quarter or
// half the rate is periodic in the cores, so the estimate takes it for
// offsets: the mode's limit, as a spur of the clock is not a signal. The
// offsets of the other channel's path, at the shown channel's settings,
// are not the two-channel calibration's, so the mode measures its own; a
// change of channel or range starts afresh.
const (
	// quadMinWindows is the flat two-word windows a frame needs to count,
	// quadReady the windows before the estimate is used.
	quadMinWindows = 64
	quadReady      = 1024
	// quadKeep is the share of the past each counted frame keeps.
	quadKeep = .9
	// quadMaxOffset bounds a believed offset, codes: a window with a core
	// further from the mean is a glitch.
	quadMaxOffset = 24
)

// quadEstimator is the one-channel mode's running core offsets.
type quadEstimator struct {
	sum   [4]float64
	n     float64
	ch    int
	scale float64
	off   [4]float64
	ready bool
}

// observe adds frame codes x of channel ch at range scale (V/div) to the
// estimate, starting afresh on another channel or range.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func (q *quadEstimator) observe(ch int, scale float64, x []uint8) {
	if ch != q.ch || scale != q.scale {
		*q = quadEstimator{ch: ch, scale: scale}
	}
	// integer sums in eighths of a code: the scope's floating point is slow
	var sum [4]int
	n := 0
windows:
	for k := 0; k+8 <= len(x) && k < liveScan; k += 4 {
		w := x[k : k+8 : k+8]
		total := 0
		for p := range 4 {
			a, c := int(w[p]), int(w[p+4])
			if a-c > 1 || c-a > 1 || a == 0 || a == 255 || c == 0 || c == 255 {
				continue windows
			}
			total += a + c
		}
		var t [4]int
		for p := range 4 {
			t[p] = 4*(int(w[p])+int(w[p+4])) - total // 8(core mean - window mean)
			if t[p] > 8*quadMaxOffset || t[p] < -8*quadMaxOffset {
				continue windows
			}
		}
		for p := range 4 {
			sum[p] += t[p]
		}
		n++
	}
	if n < quadMinWindows {
		return
	}
	q.n = q.n*quadKeep + float64(n)
	for p := range 4 {
		q.sum[p] = q.sum[p]*quadKeep + float64(sum[p])/8
	}
	if q.n < quadReady {
		return
	}
	for p := range 4 {
		q.off[p] = q.sum[p] / q.n
	}
	// the shown channel's own cores (its bytes of a two-channel word, cores
	// ch and ch+2) keep their level: the other path's mean offset is not
	// the shown channel's DC
	own := (q.off[ch&1] + q.off[ch&1+2]) / 2
	for p := range 4 {
		q.off[p] -= own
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

// mergeQuadEnvelope merges an envelope frame f of the one-channel mode on
// channel ch, whose traces hold each converter's (min, max) pairs
// (writeQuad): once the cores' offsets are measured, a converter's minima
// lose the lower offset of its two cores (positions p and p+2 of a word)
// and its maxima the higher, as a two-channel envelope loses its
// converters'; the shown trace takes the lower minimum and the higher
// maximum, its precision words with it, in time order; the other trace
// reads quadIdle.
// TRLC-LINKS: REQ-SDS-010, REQ-SDS-016, REQ-SDS-293
func (b *Board) mergeQuadEnvelope(ch int, f *sample.Frame) {
	c := &b.cond
	ch &= 1
	n := f.Len()
	p := [2][]uint8{f.Codes8(0)[:n], f.Codes8(1)[:n]}
	var off [2][2]int // a converter's lowest and highest core offset, Q8.8
	if c.quad.ready {
		for path := range 2 {
			lo, hi := min(c.quad.off[path], c.quad.off[path+2]), max(c.quad.off[path], c.quad.off[path+2])
			off[path] = [2]int{int(math.Round(lo * 256)), int(math.Round(hi * 256))}
		}
	}
	shown := core.QBuffer(f.Precision(ch), n)
	idle := core.QBuffer(f.Precision(1-ch), n)
	at := func(path, k int) uint16 {
		return uint16(DebiasQ(int(p[path][k])<<8, off[path][k&1])) //nolint:gosec // G115: DebiasQ keeps a Q8.8 code in 0..255*256
	}
	for k := 0; k+1 < n; k += 2 {
		shown[k], shown[k+1] = min(at(0, k), at(1, k)), max(at(0, k+1), at(1, k+1))
	}
	if n&1 == 1 {
		shown[n-1] = at(ch, n-1)
	}
	dsp.RoundQ8(p[ch], shown)
	for k := range idle {
		idle[k] = quadIdle << 8
		p[1-ch][k] = quadIdle
	}
	f.Traces[ch].Precision, f.Traces[1-ch].Precision = shown, idle
	OrderEnvelopeHead(p[ch], shown)
	OrderEnvelope(p[ch], shown)
	f.Flags.Set(sample.Ordered, true)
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
		b.mergeQuadEnvelope(ch, f)
		if role == sample.Main {
			f.Content = sample.PeakPairs
			f.Cond.Filter = fmt.Sprintf("peak-detect display readout, %d words per bucket; one channel on four cores", bucket)
			if c.quad.ready {
				f.Cond.Filter += "; core offsets removed from the extremes"
			}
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
	// the codes the screen, measurements and readout take are the
	// corrected words rounded, as a two-channel record's calibration
	// leaves them
	dsp.RoundQ8(f.Codes8(ch)[:n], shown)
	for k := range idle {
		idle[k] = quadIdle << 8
	}
	f.Traces[ch].Precision, f.Traces[1-ch].Precision = shown, idle
	f.Cond.Filter = "one channel on four cores, their offsets measured live"
}
