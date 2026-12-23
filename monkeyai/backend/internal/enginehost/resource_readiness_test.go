package enginehost

import (
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestMissingResourcesDoNotIssueOrRenewCredentials(t *testing.T) {
	s := NewService(nil).WithLicense(installationLicense(true)).WithResourceReadiness(func() bool { return false })
	r := chi.NewRouter()
	s.RegisterAdmin(r)
	for _, path := range []string{"/engine-host-enrollments", "/engine-hosts/" + testAdmin + "/enrollment"} {
		if w := call(r, http.MethodPost, path, nil); w.Code != http.StatusConflict {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
}
