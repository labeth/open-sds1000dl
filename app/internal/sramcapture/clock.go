// ENGMODEL-OWNER-UNIT: FU-APP-SRAMCAPTURE

package sramcapture

// The record's time base. Each channel has two converter cores, clocked
// half an encode period apart, and a raw record word holds two consecutive
// samples of each channel: one word per encode clock. Every per-record time
// in the board layer (timebase planning, decimation, roll and envelope
// pacing, the equivalent-time Ts, the sample rate shown, the interleave
// calibration) follows from EncodeHz (clock_*.go: chosen at build time).
const (
	// RawWordS is the time one raw record word spans: one encode clock.
	RawWordS = 1 / EncodeHz
	// SampleS is the full-rate sample interval on one channel.
	SampleS = RawWordS / 2
	// SampleRateHz is the full-rate sample rate on one channel.
	SampleRateHz = 2 * EncodeHz
	// SampleRateMHz is SampleRateHz as the fabric's rate register reports it.
	SampleRateMHz = SampleRateHz / 1e6
	// RawWordNs and SampleNs are the same intervals in whole nanoseconds.
	RawWordNs = 1e9 / EncodeHz
	SampleNs  = RawWordNs / 2
	// ReceiverHz is the clock every serial receiver, the symbol trigger and
	// the zones count in, in every image: half the encode clock (two raw
	// words a tick; top.v's halfclk). No setting reaches a register but
	// through it or RawWordNs (the edge trigger's and the qualifier's clock).
	ReceiverHz = EncodeHz / 2
	// ReceiverNs is one of its ticks in nanoseconds.
	ReceiverNs = 1e9 / ReceiverHz
	// SampleTickHz is the time unit of the fast image's receivers on the
	// samples: a receiver clock holds four samples of a channel and their
	// crossings are interpolated to 1/32 of a sample (sample_edges.v), so a
	// clock is 128 units (1/8 ns at 125 MHz; the CML+'s are 1/16 ns).
	SampleTickHz = 128 * ReceiverHz
	// ChannelPhaseNs is C2's sampling instant after C1's: none, both
	// channels are sampled at the same two instants (dl_frontend.v's word
	// layout; the CML+'s converters are 1.44 ns apart).
	ChannelPhaseNs = 0
	// Lanes is the converter cores interleaved on one channel.
	Lanes = 2
	// Converters is the dual converters, each one core of C1 and one of C2;
	// a Snapshot holds them in its first 2·Converters bytes.
	Converters = 2
)
