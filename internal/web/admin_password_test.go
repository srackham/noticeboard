package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginFormAsksOnlyForPassword(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)
	body := serve(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Body.String()

	if !strings.Contains(body, `<label for="password">Password</label>`) ||
		!strings.Contains(body, `id="password" name="password" type="password"`) {
		t.Errorf("login form missing password field:\n%s", body)
	}
	if strings.Contains(body, `name="username"`) {
		t.Errorf("login form should not ask for a username:\n%s", body)
	}
}

func TestHintShowsSetAdminCommand(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)
	body := serve(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Body.String()
	if !strings.Contains(body, "noticeboard set admin") {
		t.Errorf("hint does not name the set admin command:\n%s", body)
	}
	if strings.Contains(body, "USERNAME") {
		t.Errorf("hint still mentions a username:\n%s", body)
	}
}
