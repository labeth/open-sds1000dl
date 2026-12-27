# open-sds app — the clean-room scope application (ARMv7 static).
# Deploy with: otactl -tcp <device>:5900 update-app dist/app-arm

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)
# Honor SOURCE_DATE_EPOCH (reproducible-builds.org): with it set, two builds of
# the same tree stamp the same Built and hash bit-identically.
# `date -d @sec` is GNU, `date -r sec` is BSD/macOS — try both.
ifdef SOURCE_DATE_EPOCH
BUILT ?= $(shell date -u -d "@$(SOURCE_DATE_EPOCH)" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -r "$(SOURCE_DATE_EPOCH)" +%Y-%m-%dT%H:%M:%SZ)
else
BUILT ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
endif
# -buildvcs=false on every build: the version and commit are stamped here, so a binary
# carries no VCS state and builds the same in a CI checkout, a worktree or a plain tree.
LDFLAGS := -s -w \
  -X github.com/labeth/open-sds1000dl/app/internal/buildinfo.Version=$(VERSION) \
  -X github.com/labeth/open-sds1000dl/app/internal/buildinfo.Commit=$(COMMIT) \
  -X github.com/labeth/open-sds1000dl/app/internal/buildinfo.Built=$(BUILT)

DIST := dist
# The converters' encode clock (sramcapture.EncodeHz): 125 MHz by default, the
# DL+'s fast clock at every timebase, with the images built for it
# (fpga/build.ts --encode=125 installs them as <name>125.rbf); ENCODE=100
# builds the bench's 100 MHz (the bench100 tag, the <name>.rbf images).
ENCODE ?= 125
ifeq ($(ENCODE),125)
CLOCK := 125
else ifeq ($(ENCODE),100)
CLOCK :=
else
$(error ENCODE must be 100 or 125)
endif
# The SDS1000DL+'s six FPGA images (fpga/bitstreams, built by fpga/build.ts),
# each embedded as internal/fpgaload/<name>.rbf. To try a new FPGA build,
# point one at it (PACKET_RBF=...): a test build, not a shipping one. Every
# image is required: the app has one way to run, with all its images. The
# CML+'s SRAM images (stacking, stream, bits) do not exist on this board.
RBF         ?= ../fpga/bitstreams/general$(CLOCK).rbf
PACKET_RBF  ?= ../fpga/bitstreams/packet$(CLOCK).rbf
LINE_RBF    ?= ../fpga/bitstreams/line$(CLOCK).rbf
FRAME_RBF   ?= ../fpga/bitstreams/frame$(CLOCK).rbf
QUALIFY_RBF ?= ../fpga/bitstreams/qualify$(CLOCK).rbf
FAST_RBF    ?= ../fpga/bitstreams/fast$(CLOCK).rbf
# embedded name : source
IMAGES := general:$(RBF) packet:$(PACKET_RBF) line:$(LINE_RBF) frame:$(FRAME_RBF) \
  qualify:$(QUALIFY_RBF) fast:$(FAST_RBF)
TAGS := $(foreach i,$(IMAGES),with$(firstword $(subst :, ,$(i)))bitstream)
ifeq ($(CLOCK),)
TAGS += bench100
endif

.PHONY: all app app-release test vet clean

all: app

# app: the ARMv7 static binary with every FPGA image embedded. It loads the
# general image at startup with LCD progress and verifies the record transport
# before acquiring. Refuses to build without an image or with one of the wrong
# size: an EP4CE10 image is 368011 bytes uncompressed, and from a quarter of
# that up compressed (fpgaload.validLen; the images ship compressed, which
# halves an image switch).
app:
	@for i in $(IMAGES); do n=$${i%%:*}; f=$${i#*:}; \
	  test -f "$$f" || { echo "app: missing $$f - build it with fpga/build.ts"; exit 1; }; \
	  s=$$(stat -c %s "$$f"); test "$$s" -eq 368011 || { test "$$s" -ge 92002 && test "$$s" -lt 368011; } || \
	    { echo "app: $$f is $$s bytes, not an EP4CE10 .rbf"; exit 1; }; \
	  cp "$$f" internal/fpgaload/$$n.rbf; done
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 \
	  go build -trimpath -buildvcs=false -tags "$(strip $(TAGS))" -ldflags "$(LDFLAGS)" -o $(DIST)/app-arm ./cmd/app
	@echo "app: $(DIST)/app-arm embeds $(foreach i,$(IMAGES),$(lastword $(subst :, ,$(i))))"

# app-release: the same build (the name the stick and release scripts use).
app-release: app

test:
	go test -timeout 60m ./...

vet:
	go vet ./...

clean:
	rm -rf $(DIST) $(foreach i,$(IMAGES),internal/fpgaload/$(firstword $(subst :, ,$(i))).rbf)
