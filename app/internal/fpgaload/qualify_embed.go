//go:build withqualifybitstream

// ENGMODEL-OWNER-UNIT: FU-APP-FPGALOAD
package fpgaload

import _ "embed"

//go:embed qualify.rbf
var qualifyRBF []byte

// Qualify is the qualifier image (ADR-HARDWARE-QUALIFIERS): the capture
// protocol over the on-chip record with decimation by picking, envelope
// recall, the pulse, slope, video and zone triggers decided in the FPGA and
// the symbol trigger; no protocol triggers.
// TRLC-LINKS: REQ-SDS-005, REQ-SDS-011
func Qualify() []byte { return qualifyRBF }
