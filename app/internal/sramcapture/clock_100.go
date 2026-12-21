//go:build bench100

// ENGMODEL-OWNER-UNIT: FU-APP-SRAMCAPTURE

package sramcapture

// EncodeHz is the converters' encode clock in the bench100 build: 100 MHz,
// the CML+ bench board's own rate (the default builds take 125 MHz, the
// DL+'s fast clock: clock_125.go).
const EncodeHz = 100e6

// ch2Late is 0: the 100 MHz images capture each pair at once and take no
// CH2 alignment (register 15 bits 11 and 12).
const ch2Late = 0
