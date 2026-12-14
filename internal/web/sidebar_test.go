package web

import (
	"strings"
	"testing"
)

// TestAdminSidebarToggleMarkup checks that the pages with the menu carry the
// toggle link, with its caption and the menu id it controls, under the title.
func TestAdminSidebarToggleMarkup(t *testing.T) {
	h, _ := newTestServer(t)
	for _, path := range []string{"/settings", "/tables/clocks"} {
		body := get(t, h, path).Body.String()
		for _, want := range []string{
			`id="admin-sidebar"`,
			`class="sidebar-toggle"`,
			`aria-controls="admin-sidebar"`,
			`aria-expanded="true"`,
			`>Show/hide sidebar menu</a>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %q", path, want)
			}
		}
		if title, toggle := strings.Index(body, "<h1"), strings.Index(body, `data-sidebar-toggle`); title < 0 || toggle < 0 || title > toggle {
			t.Errorf("%s: toggle is not under the h1 title", path)
		}
	}
}
