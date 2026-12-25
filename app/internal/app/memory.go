// ENGMODEL-OWNER-UNIT: FU-APP-APP

package app

// memoryUse is one line of the scope's memory table: what is held, and the
// most it takes.
type memoryUse struct {
	what  string
	bytes int
}

// deepestRecord is the samples a channel of the longest record (max_depth of
// profile.yaml), which the FPGA's own memory limits.
const deepestRecord = 16 << 10

// memoryTable is what the program holds when all of it is in use at once,
// while a page, a picture and a SCPI program are served. Records are short
// here, so they need no memories of their own: a dozen in the readers' hands
// are little beside the rest. The other lines are what
// TestTheScopeLivesInItsMemory measures, rounded up. What the collector has not
// freed yet comes on top, within appMemoryLimit.
var memoryTable = []memoryUse{
	{"the records: 12 of 2 channels, code and precision word", 12 * 2 * deepestRecord * 3},
	{"the program at rest: tables, screen", 7 << 20},
	{"a bus search, or a super-resolution", 12 << 20},
	{"a picture drawn for a page or a program", 3 << 20},
	{"the pages' and programs' replies on their way", 2 << 20},
}

// gcPercent is the garbage the heap may gather before a collection, in percent
// of what is live: the worst sum with it stays within appMemoryLimit. The
// runtime's own 100 lets the heap double for nothing.
const gcPercent = 50

// worstMemory is the table's sum.
// TRLC-LINKS: REQ-SDS-164
func worstMemory() (sum int) {
	for _, u := range memoryTable {
		sum += u.bytes
	}
	return sum
}
