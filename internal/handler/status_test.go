package handler

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JeffResc/DisplayLoop/internal/db"
)

func TestStatusJSONWithoutScreens(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	app := &App{DB: database}
	rec := httptest.NewRecorder()
	app.HandleStatusJSON(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/status", http.NoBody))

	if got, want := strings.TrimSpace(rec.Body.String()), `{"screens":[]}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
