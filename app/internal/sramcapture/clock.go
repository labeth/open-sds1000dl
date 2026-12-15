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
	// ReceiverHz is the clock the general image's UART, I2C and SPI receivers
	// count in: half the encode clock (two raw words a tick).
	ReceiverHz = EncodeHz / 2
	// Lanes is the converter cores interleaved on one channel.
	Lanes = 2
	// Converters is the dual converters, each one core of C1 and one of C2;
	// a Snapshot holds them in its first 2·Converters bytes.
	Converters = 2
)
