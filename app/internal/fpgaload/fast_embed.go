//go:build withfastbitstream

// ENGMODEL-OWNER-UNIT: FU-APP-FPGALOAD
package fpgaload

import _ "embed"

//go:embed fast.rbf
var fastRBF []byte

// Fast is the image with SPI, UART and I2C decoded and triggered on the
// samples (ADR-SAMPLE-DOMAIN-SPI): the capture protocol over the on-chip
// record, envelope recall, decoded events and the sequence trigger.
// TRLC-LINKS: REQ-SDS-005, REQ-SDS-229
func Fast() []byte { return fastRBF }
