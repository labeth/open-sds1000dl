//go:build !dl125

// ENGMODEL-OWNER-UNIT: FU-APP-SRAMCAPTURE

package sramcapture

// EncodeHz is the converters' encode clock: 100 MHz, the bench build's (the
// DL+ image on the CML+ bench board's clock). Build with -tags dl125 for a
// DL+ unit's 125 MHz.
const EncodeHz = 100e6
