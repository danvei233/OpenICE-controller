package bundle

import (
	"archive/zip"
	"strings"
	"testing"

	"openice/sdk"
)

func TestWebPageRegistration(t *testing.T) {
	valid := func() sdk.Manifest {
		return sdk.Manifest{
			Functions: []sdk.Function{{Name: "echo"}},
			WebPages: []sdk.WebPage{
				{ID: "home", Title: "Home", Default: true, Entry: "remoteEntry.js", Module: "./Home", Calls: []string{"echo"}},
				{ID: "history", Title: "History", Entry: "history.mjs", Module: "./History"},
			},
			Sidebar: []sdk.SidebarEntry{{Page: "history", Label: "Recent activity"}},
		}
	}
	m := valid()
	if err := checkPresentation(m); err != nil {
		t.Fatal(err)
	}
	files := map[string]*zip.File{"ui/remoteEntry.js": {FileHeader: zip.FileHeader{UncompressedSize64: 10}}}
	if err := presentationEntries(m, files); err == nil || !strings.Contains(err.Error(), "history.mjs") {
		t.Fatalf("expected error for the second missing entry, got %v", err)
	}
	files["ui/history.mjs"] = &zip.File{FileHeader: zip.FileHeader{UncompressedSize64: 10}}
	if err := presentationEntries(m, files); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		edit func(*sdk.Manifest)
	}{
		{"dangling sidebar target", func(m *sdk.Manifest) { m.Sidebar[0].Page = "missing" }},
		{"duplicate sidebar target", func(m *sdk.Manifest) { m.Sidebar = append(m.Sidebar, m.Sidebar[0]) }},
		{"duplicate page", func(m *sdk.Manifest) { m.WebPages[1].ID = "home" }},
		{"duplicate default", func(m *sdk.Manifest) { m.WebPages[1].Default = true }},
		{"invalid page ID", func(m *sdk.Manifest) { m.WebPages[1].ID = "../x" }},
		{"unknown page function", func(m *sdk.Manifest) { m.WebPages[1].Calls = []string{"unknown"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := valid()
			tc.edit(&m)
			if err := checkPresentation(m); err == nil {
				t.Fatal("invalid page registration accepted")
			}
		})
	}
}
