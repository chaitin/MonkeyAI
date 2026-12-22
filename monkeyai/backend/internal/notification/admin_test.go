package notification

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestAdminListRejectsInvalidRecipient(t *testing.T) {
	router := chi.NewRouter()
	new(Service).RegisterAdmin(router)
	const id = "00000000-0000-4000-8000-000000000001"
	for _, value := range []string{"invalid", id + "," + id, id + "&recipient_id=" + id} {
		req := httptest.NewRequest(http.MethodGet, "/notifications/list?recipient_id="+value, nil)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest {
			t.Errorf("recipient_id=%s: got HTTP %d", value, res.Code)
		}
	}
}
