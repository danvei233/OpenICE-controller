package runtime

import (
	"openice/internal/bundle"
	"openice/sdk"
	"testing"
)

func TestCatalogAvailability(t *testing.T) {
	manifest := sdk.Manifest{Package: "com.test.demo", Routes: []sdk.Route{{Method: "GET", Path: "/info"}}, Functions: []sdk.Function{{Name: "info"}}}
	for _, tc := range []struct {
		status         string
		off, route, fn bool
	}{{"disabled", false, false, false}, {"running", false, true, true}, {"running", true, false, true}, {"blocked", false, false, false}} {
		m := &Manager{items: map[string]*entry{"com.test.demo": {status: tc.status, off: map[string]bool{"GET /info": tc.off}, archive: bundle.Archive{Manifest: manifest}}}}
		r := m.Routes()[0]
		f := m.Functions()[0]
		if r.Enabled == tc.off || r.Available != tc.route || f.Available != tc.fn || r.Path != "/p/com.test.demo/info" {
			t.Fatal(tc, r, f)
		}
	}
}
