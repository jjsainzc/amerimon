package controllers

// Este archivo contiene pruebas para la consulta, búsqueda y administración de nodos favoritos.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amerimon/internal/config"
	"amerimon/internal/db"

	"github.com/labstack/echo/v4"
)

func TestBuscarCoincidenciasAstDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "astdb.txt")
	content := "700002|HC1LNM|Nodo secundario|Quito\n700001|HC1LNM|Nodo principal|Quito\n700003|OTRO|Sin coincidencia|Lima\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, query := range []string{"hc1lnm", "700001", "secundario"} {
		results, err := buscarCoincidenciasAstDB(path, query)
		if err != nil {
			t.Fatal(err)
		}
		if query == "hc1lnm" {
			if len(results) != 2 {
				t.Fatalf("got %d matches for callsign, want 2", len(results))
			}
			if !reflect.DeepEqual([]string{results[0].Nodo, results[1].Nodo}, []string{"700001", "700002"}) {
				t.Fatalf("got nodes %v, want sorted matches [700001 700002]", results)
			}
			continue
		}
		if len(results) != 1 {
			t.Fatalf("query %q: got %d matches, want 1", query, len(results))
		}
	}
}

func TestBuscarCoincidenciasAstDBReturnsReadError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-astdb.txt")
	if _, err := buscarCoincidenciasAstDB(path, "HC1LNM"); err == nil {
		t.Fatal("expected an error when AstDB cannot be read")
	}
}

func TestReadEchoLinkFavoritos(t *testing.T) {
	for _, test := range []struct {
		name        string
		module      string
		dump        string
		failing     string
		wantDump    bool
		wantError   bool
		wantEntries int
	}{
		{name: "module absent", module: "0 modules loaded"},
		{name: "module not running", module: "chan_echolink.so EchoLink 0 Not Running"},
		{name: "module query fails", failing: "module show like chan_echolink.so", wantError: true},
		{name: "empty directory", module: "chan_echolink.so EchoLink Running", wantDump: true},
		{name: "valid directory", module: "chan_echolink.so EchoLink Running", wantDump: true, wantEntries: 2,
			dump: "996546|W2LRC-R|165.227.99.201\r\nOutput: 12345|HC1LNM-L|192.0.2.1\r\n996546|W2LRC-R|165.227.99.201"},
		{name: "malformed directory", module: "chan_echolink.so EchoLink Running", wantDump: true, wantError: true,
			dump: "invalid|CALL|192.0.2.1\n123||192.0.2.1\n124|CALL|bad-ip\n125|CALL|192.0.2.1|extra"},
		{name: "dump fails", module: "chan_echolink.so EchoLink Running", wantDump: true,
			failing: "echolink dbdump", wantError: true},
		{name: "unknown CLI command", module: "chan_echolink.so EchoLink Running", wantDump: true,
			dump: "No such command 'echolink dbdump'", wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var commands []string
			entries, err := readEchoLinkFavoritos(func(command string) (string, error) {
				commands = append(commands, command)
				if command == test.failing {
					return "", errors.New("AMI unavailable")
				}
				if command == "module show like chan_echolink.so" {
					return "Response: Follows\r\nOutput: " + test.module + "\r\n--END COMMAND--\r\n", nil
				}
				return "Response: Follows\r\nOutput: " + test.dump + "\r\n--END COMMAND--\r\n", nil
			})
			if (err != nil) != test.wantError {
				t.Fatalf("error = %v, want error %v", err, test.wantError)
			}
			wantCommands := []string{"module show like chan_echolink.so"}
			if test.wantDump {
				wantCommands = append(wantCommands, "echolink dbdump")
			}
			if !reflect.DeepEqual(commands, wantCommands) {
				t.Fatalf("commands = %v, want %v", commands, wantCommands)
			}
			if len(entries) != test.wantEntries {
				t.Fatalf("entries = %v, want %d", entries, test.wantEntries)
			}
			if test.wantEntries > 0 {
				want := AstDBEntry{Nodo: "3996546", Callsign: "W2LRC-R", Descripcion: "EchoLink", Ubicacion: "165.227.99.201"}
				if entries[want.Nodo] != want {
					t.Fatalf("entry = %+v, want %+v", entries[want.Nodo], want)
				}
				if got := entries["3012345"]; got.Nodo != "3012345" || got.Callsign != "HC1LNM-L" {
					t.Fatalf("short EchoLink number was not padded: %+v", got)
				}
			}
		})
	}
}

func TestEchoLinkDirectoryNumber(t *testing.T) {
	for _, test := range []struct{ destination, want string }{
		{"3259075", "259075"}, {"3369350", "369350"}, {"3948818", "948818"},
		{"3016813", "16813"}, {"3000123", "123"}, {"3000001", "1"},
		{"16813", ""}, {"259075", ""}, {"700001", ""}, {"3000000", ""},
		{"9999999", ""}, {"3ABCDEF", ""}, {"", ""},
	} {
		t.Run(test.destination, func(t *testing.T) {
			got, ok := echoLinkDirectoryNumber(test.destination)
			if got != test.want || ok != (test.want != "") {
				t.Fatalf("echoLinkDirectoryNumber(%q) = %q, %v; want %q",
					test.destination, got, ok, test.want)
			}
		})
	}
}

func TestEchoLinkDestination(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{"16813", "3016813"}, {"3016813", "3016813"}, {"1", "3000001"},
		{"000123", "3000123"}, {"999999", "3999999"}, {" 16813 ", "3016813"},
		{"", ""}, {"0", ""}, {"3000000", ""}, {"1000000", ""}, {"-1", ""}, {"CALL", ""},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got, err := echoLinkDestination(tt.input)
			if got != tt.want || (err != nil) != (tt.want == "") {
				t.Fatalf("echoLinkDestination(%q) = %q, %v; want %q", tt.input, got, err, tt.want)
			}
		})
	}
}

func TestFavoritosEchoLinkSearchAndDescriptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "astdb.txt")
	if err := os.WriteFile(path, []byte("700001|W2LRC-R|AllStar|Quito\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	previous := config.App
	defer func() { config.App = previous }()
	config.App.DB = database
	config.App.Sources.AstDBPath = path
	host, port := mockConnectionAMI(t, func(fields map[string]string) string {
		switch fields["Command"] {
		case "module show like chan_echolink.so":
			return "Response: Follows\r\nOutput: chan_echolink.so EchoLink Running\r\n--END COMMAND--\r\n\r\n"
		case "echolink dbdump":
			return "Response: Follows\r\nOutput: 996546|W2LRC-R|165.227.99.201\r\n--END COMMAND--\r\n\r\n"
		default:
			return "Response: Error\r\nMessage: Unexpected command\r\n\r\n"
		}
	})
	config.App.AMI.Host, config.App.AMI.Port = host, port
	config.App.AMI.User, config.App.AMI.Secret = "test", "test"

	e := echo.New()
	for _, query := range []string{"w2lrc-r", "996546", "3996546", "EchoLink", "nothing"} {
		rec := httptest.NewRecorder()
		c := e.NewContext(httptest.NewRequest(http.MethodGet, "/?q="+query, nil), rec)
		if err := buscarAstdbFavorito(c, func(context.Context, string) ([]AstDBEntry, error) {
			return []AstDBEntry{}, nil
		}); err != nil {
			t.Fatal(err)
		}
		var entries []AstDBEntry
		if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
			t.Fatal(err)
		}
		wantCount := 1
		if query == "w2lrc-r" {
			wantCount = 2
		} else if query == "nothing" {
			wantCount = 0
			if strings.TrimSpace(rec.Body.String()) != "[]" {
				t.Fatalf("empty response = %s, want []", rec.Body.String())
			}
		}
		if len(entries) != wantCount || (wantCount > 0 && entries[0].Nodo != "3996546") {
			t.Fatalf("query %q: unexpected results %+v", query, entries)
		}
	}

	rec := httptest.NewRecorder()
	c := e.NewContext(httptest.NewRequest(http.MethodGet, "/", nil), rec)
	c.SetParamNames("numero")
	c.SetParamValues("3996546")
	if err := AstdbFavorito(c); err != nil {
		t.Fatal(err)
	}
	var suggestion struct {
		Descripcion string `json:"descripcion"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &suggestion); err != nil {
		t.Fatal(err)
	}
	if suggestion.Descripcion != "W2LRC-R EchoLink 165.227.99.201" {
		t.Fatalf("unexpected suggestion: %+v", suggestion)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"numero":"3996546","descripcion":""}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	if err := CreateFavorito(e.NewContext(req, rec)); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	if err := ListFavoritos(e.NewContext(httptest.NewRequest(http.MethodGet, "/", nil), rec)); err != nil {
		t.Fatal(err)
	}
	var items []favorito
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Numero != "3996546" || items[0].DescripcionDB != suggestion.Descripcion {
		t.Fatalf("unexpected saved favorite: %+v", items)
	}

	config.App.AMI.Host, config.App.AMI.Port = mockConnectionAMI(t, func(map[string]string) string {
		return "Response: Error\r\nMessage: EchoLink unavailable\r\n\r\n"
	})
	rec = httptest.NewRecorder()
	if err := BuscarAstdbFavorito(e.NewContext(httptest.NewRequest(http.MethodGet, "/?q=W2LRC", nil), rec)); err != nil {
		t.Fatal(err)
	}
	var entries []AstDBEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Nodo != "700001" {
		t.Fatalf("AstDB search must still work without EchoLink: %+v", entries)
	}
}

func TestFavoritosPreserveDownloadedEchoLinkNamesWithoutModule(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "amerimon.db")
	database, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { database.Close() }()
	previous := config.App
	defer func() { config.App = previous }()
	config.App.DB, config.App.DBPath = database, path
	config.App.Sources.AstDBPath = ""
	config.App.AMI.Host, config.App.AMI.Port = mockConnectionAMI(t, func(fields map[string]string) string {
		if fields["Command"] != "module show like chan_echolink.so" {
			t.Errorf("unexpected command while EchoLink is disabled: %q", fields["Command"])
		}
		return "Response: Follows\r\nOutput: chan_echolink.so EchoLink 0 Not Running\r\n--END COMMAND--\r\n\r\n"
	})
	config.App.AMI.User, config.App.AMI.Secret = "test", "test"
	if _, err := database.Exec(`INSERT INTO favoritos (numero, descripcion) VALUES
		('3259075', ''), ('3369350', 'Mi conferencia')`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(echoLinkDirectoryPath(), []byte(`[
		{"nodo":259075,"indicativo":"*conference*","ubicacion":"Quito"},
		{"nodo":369350,"indicativo":"test-r","ubicacion":"Lima"}
	]`), 0o600); err != nil {
		t.Fatal(err)
	}
	list := func(t *testing.T) map[string]favorito {
		t.Helper()
		c, rec := nodeTestContext(http.MethodGet, nil)
		if err := ListFavoritos(c); err != nil {
			t.Fatal(err)
		}
		var items []favorito
		if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
			t.Fatal(err)
		}
		result := make(map[string]favorito, len(items))
		for _, item := range items {
			result[item.Numero] = item
		}
		if len(result) != 2 {
			t.Fatalf("favorites lost: %+v", items)
		}
		return result
	}
	checkNames := func(t *testing.T) {
		t.Helper()
		items := list(t)
		if got := items["3259075"]; got.Descripcion != "" || got.DescripcionDB != "*CONFERENCE* EchoLink Quito" {
			t.Fatalf("missing automatic name: %+v", got)
		}
		if got := items["3369350"]; got.Descripcion != "Mi conferencia" || got.DescripcionDB != "TEST-R EchoLink Lima" {
			t.Fatalf("custom description overwritten or automatic name missing: %+v", got)
		}
	}
	checkNames(t)
	var saved string
	if err := database.QueryRow(`SELECT descripcion_echolink FROM favoritos WHERE numero = '3259075'`).Scan(&saved); err != nil ||
		saved != "*CONFERENCE* EchoLink Quito" {
		t.Fatalf("name not persisted: %q %v", saved, err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	database = reopened
	config.App.DB = database
	for _, test := range []struct {
		name string
		json string
	}{
		{"nodes no longer active", `[{"nodo":1,"indicativo":"OTHER","ubicacion":"Elsewhere"}]`},
		{"invalid directory", "not-json"},
		{"missing directory", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.json == "" {
				if err := os.Remove(echoLinkDirectoryPath()); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(echoLinkDirectoryPath(), []byte(test.json), 0o600); err != nil {
				t.Fatal(err)
			}
			checkNames(t)
		})
	}
}

func TestUpdateFavoritoClearsEchoLinkNameOnlyWhenNumberChanges(t *testing.T) {
	for _, test := range []struct {
		name, number, want string
	}{
		{"same node", "3259075", "*CONFERENCE* EchoLink Quito"},
		{"different node", "3546955", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			database, err := db.Open(filepath.Join(t.TempDir(), "amerimon.db"))
			if err != nil {
				t.Fatal(err)
			}

			defer database.Close()
			previous := config.App
			defer func() { config.App = previous }()
			config.App.DB = database
			if _, err := database.Exec(`INSERT INTO favoritos (id, numero, descripcion_echolink)
				VALUES (1, '3259075', '*CONFERENCE* EchoLink Quito')`); err != nil {
				t.Fatal(err)
			}
			body := `{"numero":"` + test.number + `","descripcion":"Mi nombre"}`
			req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			c := echo.New().NewContext(req, httptest.NewRecorder())
			c.SetParamNames("id")
			c.SetParamValues("1")
			if err := UpdateFavorito(c); err != nil {
				t.Fatal(err)
			}
			var description, cached string
			if err := database.QueryRow(`SELECT descripcion, descripcion_echolink FROM favoritos WHERE id = 1`).Scan(
				&description, &cached); err != nil || cached != test.want || description != "Mi nombre" {
				t.Fatalf("unexpected descriptions after editing: %q %q %v", description, cached, err)
			}
		})
	}
}

func TestBackfillEchoLinkFavoritoNamesCompletesOnlyUnnamedSavedNodes(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "amerimon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	previous := config.App
	defer func() { config.App = previous }()
	config.App.DB = database
	if _, err := database.Exec(`INSERT INTO favoritos (numero, descripcion, descripcion_echolink) VALUES
		('3259075', '', ''),
		('3369350', 'Mi conferencia', ''),
		('3546955', '', 'Nombre conservado'),
		('3626066', '', ''),
		('3016813', '', ''),
		('3000001', '', ''),
		('16813', '', ''),
		('700001', '', '')`); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "echolink_nodes.json")
	for _, callsign := range []string{"test-l", "changed-l"} {
		content := `[{"nodo":259075,"indicativo":"` + callsign + `","ubicacion":"Quito"},
			{"nodo":369350,"indicativo":"CUSTOM","ubicacion":"Lima"},
			{"nodo":546955,"indicativo":"OTHER","ubicacion":"Madrid"},
			{"nodo":16813,"indicativo":"padded-l","ubicacion":"Quito"},
			{"nodo":1,"indicativo":"first","ubicacion":"Test"}]`
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := backfillEchoLinkFavoritoNames(context.Background(), path); err != nil {
			t.Fatal(err)
		}
		for _, test := range []struct {
			number, description, cached string
		}{
			{"3259075", "", "TEST-L EchoLink Quito"},
			{"3369350", "Mi conferencia", ""},
			{"3546955", "", "Nombre conservado"},
			{"3626066", "", ""},
			{"3016813", "", "PADDED-L EchoLink Quito"},
			{"3000001", "", "FIRST EchoLink Test"},
			{"16813", "", ""},
			{"700001", "", ""},
		} {
			var description, cached string
			if err := database.QueryRow(`SELECT descripcion, descripcion_echolink FROM favoritos WHERE numero = ?`, test.number).
				Scan(&description, &cached); err != nil || description != test.description || cached != test.cached {
				t.Fatalf("favorite %s: got %q %q, want %q %q: %v",
					test.number, description, cached, test.description, test.cached, err)
			}
		}
	}
}
