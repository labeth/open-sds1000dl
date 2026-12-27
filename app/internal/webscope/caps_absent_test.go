// ENGMODEL-OWNER-UNIT: FU-APP-WEB

package webscope

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/webserver"
	scope "github.com/labeth/open-sds1000dl/app"
	"github.com/labeth/open-sds1000dl/app/internal/board/acq"
)

// memoryAlone is a record memory nobody reads.
type memoryAlone struct{ acq.Memory }

// The scope's board with its record memory streams chunks to the roll, and has no
// stream and no stacking image: the page is told that neither the BUS stream nor the
// FPGA stack is there, with the reason, and a roll as a stream is refused.
// TRLC-LINKS: REQ-SDS-164
func TestCapsOfTheBoardWithItsMemory(t *testing.T) {
	p, err := scope.Profile(hal.Identity{Model: scope.Model})
	if err != nil {
		t.Fatal(err)
	}
	b := acq.New(acq.Config{Memory: memoryAlone{}})
	b.SetProfile(p)
	g := newGoldenEngine(goldenNative(31))
	fe := &fakeAnalog{idx: 8, set: true}
	h := webserver.New(New(g, fe, levelsFor(g, fe), nil, nil, WithBoard(b)).WithCaps()).Handler()
	do := func(method, path, body string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
		return rec.Body.String()
	}
	caps := do(http.MethodGet, "/api/caps", "")
	for _, f := range []string{"streamer", "fpga_stack"} {
		if _, after, ok := strings.Cut(caps, `"`+f+`":{`); !ok || !strings.HasPrefix(after, `"ok":false,"why":`) || !strings.Contains(strings.SplitN(after, "}", 2)[0], "SRAM") {
			t.Errorf("%s: %.120s", f, after)
		}
	}
	if got := do(http.MethodPost, "/api/set", `{"control":"rollstream","value":1}`); !strings.Contains(got, `"ok":false`) || !strings.Contains(got, "SRAM") {
		t.Errorf("roll as a stream: %s", got)
	}
	if got := do(http.MethodPost, "/api/set", `{"control":"rollstream","value":0}`); !strings.Contains(got, `"ok":true`) {
		t.Errorf("roll in captures: %s", got)
	}
}
