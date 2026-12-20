package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAdminOnlyWrites(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		method, path, role string
		want               int
	}{
		{http.MethodGet, "/api/admin/services", RoleViewer, http.StatusOK},
		{http.MethodPost, "/api/admin/services", RoleViewer, http.StatusForbidden},
		{http.MethodDelete, "/api/admin/services", RoleViewer, http.StatusForbidden},
		{http.MethodPost, "/api/admin/services", RoleAdmin, http.StatusOK},
		{http.MethodPut, "/api/admin/me/password", RoleViewer, http.StatusOK},
		{http.MethodPost, "/api/admin/services", "", http.StatusForbidden},
	}
	for _, tc := range cases {
		r := gin.New()
		role := tc.role
		r.Use(func(c *gin.Context) {
			if role != "" {
				c.Set("admin_role", role)
			}
			c.Next()
		}, AdminOnlyWrites())
		ok := func(c *gin.Context) { c.Status(http.StatusOK) }
		r.Handle(tc.method, "/api/admin/services", ok)
		r.Handle(tc.method, "/api/admin/me/password", ok)

		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want {
			t.Errorf("%s %s as %q: got %d, want %d", tc.method, tc.path, tc.role, w.Code, tc.want)
		}
	}
}

func TestValidRole(t *testing.T) {
	if !ValidRole(RoleAdmin) || !ValidRole(RoleViewer) || ValidRole("owner") {
		t.Fatal("ValidRole accepts the wrong roles")
	}
}
