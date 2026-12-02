package controllers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"amerimon/internal/config"
	"amerimon/internal/db"

	"github.com/labstack/echo/v4"
)

func TestLookupEchoLink(t *testing.T) {
	var posted string
	form := `<form><input name="call" type="text"></form>`
	status := http.StatusOK
	response := `<table><tr><th>Callsign</th><th>Node Number</th></tr>
		<tr><td>HC1LNM</td><td>626066</td></tr><tr><td>*TEST*</td><td>16813</td></tr></table>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(form))
			return
		}
		posted = r.FormValue("call")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	defer server.Close()

	entries, err := lookupEchoLink(context.Background(), server.Client(), server.URL, "3016813")
	if err != nil || posted != "16813" || len(entries) != 2 || entries[1].Nodo != "3016813" || entries[1].Callsign != "*TEST*" {
		t.Fatalf("lookup = %+v, posted %q, err %v", entries, posted, err)
	}
	for _, query := range []string{"HC1LNM", "*TEST*", "16813"} {
		if _, err := lookupEchoLink(context.Background(), server.Client(), server.URL, query); err != nil || posted != query {
			t.Fatalf("query %q was posted as %q: %v", query, posted, err)
		}
	}
	response = "<p>We found no match in our system for TEST.</p>"
	entries, err = lookupEchoLink(context.Background(), server.Client(), server.URL, "TEST")
	if err != nil || len(entries) != 0 || entries == nil {
		t.Fatalf("no match = %+v, %v", entries, err)
	}
	for _, invalid := range []string{
		"<html>unexpected page</html>",
		"<table><tr><th>Callsign</th><th>Node Number</th></tr><tr><td>TEST</td><td>bad</td></tr></table>",
	} {
		response = invalid
		if _, err := lookupEchoLink(context.Background(), server.Client(), server.URL, "TEST"); err == nil {
			t.Fatalf("accepted invalid page: %s", invalid)
		}
	}
	form = "<html>missing form</html>"
	if _, err := lookupEchoLink(context.Background(), server.Client(), server.URL, "TEST"); err == nil {
		t.Fatal("accepted missing search form")
	}
	form = `<form><input name="call" type="text"></form>`
	status = http.StatusServiceUnavailable
	if _, err := lookupEchoLink(context.Background(), server.Client(), server.URL, "TEST"); err == nil {
		t.Fatal("accepted unsuccessful HTTP response")
	}
}

func TestFavoritoPublicLookupFallbackAndPersistedName(t *testing.T) {
	dir := t.TempDir()
	previous := config.App
	t.Cleanup(func() { config.App = previous })
	config.App.Sources.AstDBPath = filepath.Join(dir, "astdb.txt")
	if err := os.WriteFile(config.App.Sources.AstDBPath, []byte("700001|LOCAL|AllStar|Quito\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	config.App.DB, config.App.DBPath = database, filepath.Join(dir, "test.db")
	config.App.AMI.Host, config.App.AMI.Port = mockConnectionAMI(t, func(map[string]string) string {
		return "Response: Follows\r\nOutput: 0 modules loaded\r\n--END COMMAND--\r\n\r\n"
	})
	config.App.AMI.User, config.App.AMI.Secret = "test", "test"

	calls := 0
	lookup := func(_ context.Context, q string) ([]AstDBEntry, error) {
		calls++
		if q != "OFFLINE" {
			t.Fatalf("unexpected query %q", q)
		}
		return []AstDBEntry{{Nodo: "3016813", Callsign: "OFFLINE-L", Descripcion: "EchoLink"}}, nil
	}
	e := echo.New()
	for _, query := range []string{"LOCAL", "OFFLINE"} {
		rec := httptest.NewRecorder()
		if err := buscarAstdbFavorito(e.NewContext(httptest.NewRequest(http.MethodGet, "/?q="+query, nil), rec), lookup); err != nil {
			t.Fatal(err)
		}
		if query == "OFFLINE" && !strings.Contains(rec.Body.String(), `"nodo":"3016813"`) {
			t.Fatalf("missing fallback result: %s", rec.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("lookup called %d times", calls)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"numero":"3016813","descripcion":"","echolink_callsign":"OFFLINE-L"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	if err := CreateFavorito(e.NewContext(req, rec)); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	if err := ListFavoritos(e.NewContext(httptest.NewRequest(http.MethodGet, "/", nil), rec)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.Body.String(), `"descripcion_astdb":"OFFLINE-L EchoLink"`) {
		t.Fatalf("callsign was not retained: %s", rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"numero":"700001","descripcion":"","echolink_callsign":"OFFLINE-L"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	err = CreateFavorito(e.NewContext(req, httptest.NewRecorder()))
	var validationErr *echo.HTTPError
	if !errors.As(err, &validationErr) || validationErr.Code != http.StatusBadRequest {
		t.Fatalf("invalid callsign destination accepted: %v", err)
	}

	rec = httptest.NewRecorder()
	err = buscarAstdbFavorito(e.NewContext(httptest.NewRequest(http.MethodGet, "/?q=OFFLINE", nil), rec),
		func(context.Context, string) ([]AstDBEntry, error) { return nil, errors.New("unavailable") })
	var httpErr *echo.HTTPError
	if !errors.As(err, &httpErr) || httpErr.Code != http.StatusBadGateway {
		t.Fatalf("lookup failure = %v, want 502", err)
	}
}
