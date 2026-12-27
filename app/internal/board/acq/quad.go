// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package acq

import (
	"fmt"
	"math"
	"slices"

	"github.com/labeth/open-dso-core/dsp"
	core "github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/prototrig"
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

// quadIndexStep is the samples of a one-channel record word, which the
// trigger's index names.
const quadIndexStep = 4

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
// trigger reading that channel alone (a trigger on the other channel reads
// the routed signal: on the CML+ board, C2 to both with the trigger on C1
// never triggered), the mode on. trig is the trigger committed with the plan,
// nil when none is: then the one wanted now decides (SetWantedTrigger).
// TRLC-LINKS: REQ-SDS-293
func (b *Board) quadFor(r hal.Request, trig *hal.TriggerSpec) bool {
	if b.quadOff.Load() || b.feDead.Load() || len(r.Channels) != 1 || !(r.TimePerDivS > 0) || r.TimePerDivS > QuadMaxTdiv*(1+1e-9) {
		return false
	}
	ch := r.Channels[0]
	if ch < 0 || ch > 1 {
		return false
	}
	reads := b.trig.reads
	switch {
	case trig != nil: // the one committed with this plan
		reads = triggerReads(*trig)
	case b.wantTrig != nil:
		reads = triggerReads(b.wantTrig())
	}
	return reads == ch || reads == quadAnyTrigger
}

// SetWantedTrigger attaches the trigger the instrument is asked for now, which
// a plan nobody commits (a look ahead) is made for; a committed plan names its
// own (hal.Request.Trigger). nil: the trigger programmed last.
// OWNER.
// TRLC-LINKS: REQ-SDS-293
func (b *Board) SetWantedTrigger(fn func() hal.TriggerSpec) { b.wantTrig = fn }

// triggerReads is the one channel trigger s reads, or -1 when it reads
// none or more than one, or one the mode cannot vouch for: a free-running
// trigger reads none, so any channel may be shown; otherwise every stage is
// an edge, pulse, slope, runt, timeout or video node, or a bus of one line,
// on one analog channel, with no gate, pattern or zone on another channel.
// The fabric reads samples ch and ch+2 of a word, a core of each path
// (dl_frontend.v), a bus the second alone: trigInputs takes their offsets into
// the levels and the band.
// TRLC-LINKS: REQ-SDS-293
func triggerReads(s hal.TriggerSpec) int {
	if s.FreeRun {
		return quadAnyTrigger
	}
	ch := -1
	stages := s.Stages
	if s.Reset != nil {
		stages = append(slices.Clip(stages), *s.Reset)
	}
	for i := range stages {
		on := stageReads(&stages[i])
		if on < 0 || ch >= 0 && on != ch {
			return -1
		}
		ch = on
	}
	return ch
}

// stageReads is the one channel stage g reads, -1 for none or more.
// TRLC-LINKS: REQ-SDS-293
func stageReads(g *hal.TrigStage) int {
	ch := g.Source.Index
	switch g.Node { //nolint:exhaustive // the other nodes read more than one line, or lines the mode cannot vouch for
	case hal.NodeEdge, hal.NodePulse, hal.NodeSlope, hal.NodeRunt, hal.NodeTimeout, hal.NodeVideo:
		if g.Proto != nil {
			return -1
		}
	case hal.NodeProtocol:
		bus, ok := busOf(g.Proto)
		if !ok || prototrig.TwoLine(bus.Request.Proto) {
			return -1
		}
		ch = bus.Request.ChA
	default:
		return -1
	}
	if g.Gate != nil || g.Pattern != nil || g.Source.Kind != hal.Analog || ch < 0 || ch > 1 ||
		slices.ContainsFunc(g.Zones, func(z hal.Zone) bool { return z.Source.Index != ch }) {
		return -1
	}
	return ch
}

// quadAnyTrigger is triggerReads' answer for a trigger that reads no
// channel.
const quadAnyTrigger = -2

// twoChannelPlan is one-channel plan p at the two-channel rate: the same
// time span in half the samples.
// TRLC-LINKS: REQ-SDS-293
func twoChannelPlan(p hal.Plan) hal.Plan {
	p.SampleS, p.Depth, p.WinSamples, p.Note = 2*p.SampleS, p.Depth/2, p.WinSamples/2, ""
	p.Request.Depth = min(p.Request.Depth, p.Depth)
	return p
}

// keepQuadTrigger falls back from a configured one-channel plan whose
// trigger, programmed after it, reads a channel the plan does not show (a
// plan made without SetWantedTrigger, or from another state): the plan is
// configured again at the two-channel rate, so the record is never
// triggered on the wrong signal, and the next plan sees the trigger.
// TRLC-LINKS: REQ-SDS-293
func (b *Board) keepQuadTrigger() {
	if !quadPlan(b.plan) {
		return
	}
	if r := b.trig.reads; r == quadAnyTrigger || r == b.plan.Request.Channels[0] {
		return
	}
	if err := (*acquirerFacet)(b).Configure(twoChannelPlan(b.plan)); err != nil {
		b.logf("acq: one-channel fallback: %v", err)
	}
}

// RateNote is what holds one channel in real time at the two-channel rate:
// the trigger, which reads both converter paths or the other channel's. "" with the mode on or turned off, two channels, or a record the
// mode has no rate for. OWNER.
// TRLC-LINKS: REQ-SDS-293
func (a *acquirerFacet) RateNote() string {
	b := (*Board)(a)
	r := b.plan.Request
	if len(r.Channels) != 1 || quadPlan(b.plan) || b.plan.AcqDecim != 1 || r.Mode == hal.RollMode || r.Mode == hal.Stream || r.TimePerDivS > QuadMaxTdiv*(1+1e-9) {
		return ""
	}
	switch reads := b.trig.reads; {
	case b.quadOff.Load(), reads == quadAnyTrigger, reads == r.Channels[0]:
		return "" // nothing reads the other channel
	case b.trig.bus:
		return "bus trigger"
	}
	return "trigger"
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
	if b.feDead.Load() && b.now().Sub(b.feTried) < feAgain {
		return
	}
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
// channel's own two cores (2ch and 2ch+1), which its offset DAC and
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

// quadEstimator is the one-channel mode's running core offsets, each a line
// in the level (the cores' gains differ by a few percent, as in the
// two-channel mode: interleave_live.go): forgetting-weighted sums of the
// windows' core offsets t, levels l, l² and l·t.
type quadEstimator struct {
	sum   [4]float64
	lsum  float64
	l2sum float64
	ltsum [4]float64
	n     float64
	ch    int
	scale float64
	off   [4]float64 // at code 128
	slope [4]float64 // codes a code
	tbl   [4][256]uint16
	ready bool
}

// observe adds frame codes x of channel ch at range scale (V/div) to the
// estimate, starting afresh on another channel or range. The offsets of the
// range before stand until the new one's are measured: they are nearer than
// none, which draws the cores as a comb.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func (q *quadEstimator) observe(ch int, scale float64, x []uint8) {
	if ch != q.ch || scale != q.scale {
		if ch == q.ch {
			q.sum, q.ltsum, q.lsum, q.l2sum, q.n, q.scale = [4]float64{}, [4]float64{}, 0, 0, 0, scale
		} else {
			*q = quadEstimator{ch: ch, scale: scale}
		}
	}
	// integer sums in eighths of a code: the scope's floating point is slow
	var sum [4]int
	var lsum, l2sum int64
	var ltsum [4]int64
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
			ltsum[p] += int64(total * t[p])
		}
		lsum += int64(total)
		l2sum += int64(total * total)
		n++
	}
	if n < quadMinWindows {
		return
	}
	q.n = q.n*quadKeep + float64(n)
	q.lsum = q.lsum*quadKeep + float64(lsum)/8
	q.l2sum = q.l2sum*quadKeep + float64(l2sum)/64
	for p := range 4 {
		q.sum[p] = q.sum[p]*quadKeep + float64(sum[p])/8
		q.ltsum[p] = q.ltsum[p]*quadKeep + float64(ltsum[p])/64
	}
	if q.n < quadReady {
		return
	}
	// each core's offset from the window mean, a line in the level; the
	// slope only once the levels spread (interleave_live.go's bounds)
	ml := q.lsum / q.n
	vl := q.l2sum/q.n - ml*ml
	for p := range 4 {
		mt := q.sum[p] / q.n
		q.slope[p] = 0
		if vl >= liveMinLevelVar/4 {
			q.slope[p] = max(-liveMaxSlope, min(liveMaxSlope, (q.ltsum[p]/q.n-ml*mt)/vl))
		}
		q.off[p] = mt + q.slope[p]*(128-ml)
	}
	// the shown channel's own cores (E3 and E4 on its path, bytes 0 and 1 of
	// a word for C1, 2 and 3 for C2: dl_frontend.v) keep their level and
	// scale: the other path's mean offset is not the shown channel's DC
	e3 := 2 * (ch & 1)
	own := (q.off[e3] + q.off[e3+1]) / 2
	ownSlope := (q.slope[e3] + q.slope[e3+1]) / 2
	for p := range 4 {
		q.off[p] -= own
		q.slope[p] -= ownSlope
		for v := range 256 {
			c := math.Round((float64(v) - q.off[p] - q.slope[p]*(float64(v)-128)) * 256)
			q.tbl[p][v] = uint16(math.Max(0, math.Min(0xffff, c)))
		}
		q.tbl[p][0], q.tbl[p][255] = 0, 255<<8 // clipped samples do not change (interleave_cal.go)
	}
	q.ready = true
}

// apply writes x's samples less their cores' offsets (at their levels) into
// Q8.8 words out.
// TRLC-LINKS: REQ-SDS-016, REQ-SDS-293
func (q *quadEstimator) apply(x []uint8, out []uint16) {
	for k, v := range x {
		out[k] = q.tbl[k&3][v]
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
	if c.quad.ch != ch { // what the other channel measured is not this one's
		c.quad = quadEstimator{ch: ch, scale: c.scale[ch]}
	}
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
