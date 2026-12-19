//go:build withpacketbitstream

// ENGMODEL-OWNER-UNIT: FU-APP-FPGALOAD
package fpgaload

import _ "embed"

//go:embed packet.rbf
var packetRBF []byte

// Packet is the packet protocol image (ADR-PROTOCOL-PACKET-IMAGE): the
// capture protocol over the on-chip record with ARINC 429, CAN and FlexRay
// triggers, the sequence trigger and decimation by picking.
// TRLC-LINKS: REQ-SDS-005, REQ-SDS-013
func Packet() []byte { return packetRBF }
