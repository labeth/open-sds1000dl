// ENGMODEL-OWNER-UNIT: FU-APP-FPGALOAD

package fpgaload

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
)

// The qualifier images whose video trigger counts the sync widths for the
// sds1000cml's 250 MHz: at this scope's clock a line sync of 4.7 us is
// taken for a pulse half as long and ignored, so it never fires. An image
// built from the sources of now has another sum and is not among them.
var videoBroken = map[string]bool{
	"37af966c2483a2ec5a4a681890b50052b660fcf68fc5adbb44209f5ad33c728d": true, // qualify.rbf, 100 MHz
	"2a05718e0d4105a5d36f362064b711d04e1ab2132e195fddafb5cab0abf55d9a": true, // qualify125.rbf
}

// videoFault is why image's video trigger does not fire, "" when it does.
// TRLC-LINKS: REQ-SDS-011
func videoFault(image []byte) string {
	sum := sha256.Sum256(image)
	if videoBroken[hex.EncodeToString(sum[:])] {
		return "this firmware's FPGA image measures the sync pulses wrong and never fires: it needs a newer image"
	}
	return ""
}

// VideoFault is why the embedded qualifier image's video trigger does not
// fire, "" when it does (or there is no image).
// TRLC-LINKS: REQ-SDS-011
var VideoFault = sync.OnceValue(func() string { return videoFault(Qualify()) })
