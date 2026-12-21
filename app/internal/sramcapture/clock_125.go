//go:build !bench100

// ENGMODEL-OWNER-UNIT: FU-APP-SRAMCAPTURE

package sramcapture

// EncodeHz is the converters' encode clock: 125 MHz, the DL+'s fast clock,
// at every timebase (the images clock the converters from one PLL output;
// the vendor app switches to its 100 MHz reference from 2 us/div, which
// decimated records do not need). Build with -tags bench100 for 100 MHz.
const EncodeHz = 125e6

// ch2Late takes, in both pairs, the CH2 capture half a period after the
// CH1 capture (register 15 bits 11 and 12): the 125 MHz images capture each
// core on its own leg (fpga SPLIT_CAPTURE), and with the converters' output
// delay between half a period and a period that capture holds the word's
// CH2 sample (fpga common/sim/tb_adc_dual_split.v).
const ch2Late = 3 << 11
