package controllers

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"amerimon/internal/config"
)

func TestEchoLinkDirectoryScriptAndAtomicRefresh(t *testing.T) {
	dir := t.TempDir()
	html := filepath.Join(dir, "logins.html")
	content := `Current Logins<table><tr><th>Header</th></tr>
<tr><td>test-l</td><td>City &quot;North&quot; \ Desk &amp; More</td><td>On</td><td>12:34</td><td>016813</td></tr>
<TR><TD>*test*</TD><TD>Conference</TD><TD>Busy</TD><TD>12:35</TD><TD>123</TD></TR></table>`
	if err := os.WriteFile(html, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	curl := "#!/bin/sh\nwhile [ \"$#\" -gt 0 ]; do\nif [ \"$1\" = '-o' ]; then shift; cp \"$ECHOLINK_TEST_HTML\" \"$1\"; exit; fi\nshift\ndone\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "curl"), []byte(curl), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("ECHOLINK_TEST_HTML", html)
	script, err := filepath.Abs("../../scripts/get_echolink_data.sh")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "state", "echolink_nodes.json")
	if err := refreshEchoLinkDirectory(context.Background(), path, script); err != nil {
		t.Fatal(err)
	}
	entries, err := readEchoLinkDirectory(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries["16813"].Callsign != "TEST-L" ||
		entries["123"].Callsign != "*TEST*" ||
		entries["16813"].Nodo != "3016813" || entries["123"].Nodo != "3000123" ||
		entries["16813"].Ubicacion != `City "North" \ Desk & More` {
		t.Fatalf("unexpected directory: %+v", entries)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"upstream unavailable", "Current Logins<table><tr><th>No stations</th></tr></table>"} {
		if err := os.WriteFile(html, []byte(invalid), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := refreshEchoLinkDirectory(context.Background(), path, script); err == nil {
			t.Fatal("invalid download accepted")
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(original) {
			t.Fatal("failed download replaced the last valid directory")
		}
	}
	leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".echolink-download-*"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("download files were not cleaned: %v %v", leftovers, err)
	}
}

func TestEchoLinkDirectoryRejectsInvalidJSONWithoutReplacingCache(t *testing.T) {
	for _, invalid := range []string{"[]", "not-json", `[{"nodo":0,"indicativo":"TEST"}]`, `[{"nodo":1000000,"indicativo":"TEST"}]`} {
		t.Run(invalid, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "echolink_nodes.json")
			const original = `[{"nodo":16813,"indicativo":"TEST-L","ubicacion":"Quito"}]`
			if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			script := filepath.Join(dir, "download.sh")
			if err := os.WriteFile(script, []byte("printf '%s' '"+invalid+"' > \"$1\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := refreshEchoLinkDirectory(context.Background(), path, script); err == nil {
				t.Fatal("invalid directory accepted")
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != original {
				t.Fatal("invalid JSON replaced the previous directory")
			}
		})
	}
}

func TestEchoLinkDirectorySchedulerRefreshesAfterErrorsAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := make(chan struct{}, 10)
	done := startEchoLinkDirectoryScheduler(ctx, 10*time.Millisecond, func(context.Context) error {
		calls <- struct{}{}
		return errors.New("temporary download failure")
	})
	for range 2 {
		select {
		case <-calls:
		case <-time.After(time.Second):
			t.Fatal("scheduler did not retry after an error")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("scheduler did not stop")
	}
}

func TestFavoritosSupplementPartialNativeEchoLinkDirectory(t *testing.T) {
	dir := t.TempDir()
	previous := config.App
	t.Cleanup(func() { config.App = previous })
	config.App.DBPath = filepath.Join(dir, "amerimon.db")
	if err := os.WriteFile(echoLinkDirectoryPath(), []byte(`[
		{"nodo":259075,"indicativo":"JSON-COPY","ubicacion":"Quito"},
		{"nodo":369350,"indicativo":"*repdom*","ubicacion":"Republica Dominicana"},
		{"nodo":16813,"indicativo":"padded-l","ubicacion":"Quito"}
	]`), 0o600); err != nil {
		t.Fatal(err)
	}
	config.App.AMI.Host, config.App.AMI.Port = mockConnectionAMI(t, func(fields map[string]string) string {
		if fields["Command"] == "module show like chan_echolink.so" {
			return "Response: Follows\r\nOutput: chan_echolink.so Running\r\n--END COMMAND--\r\n\r\n"
		}
		return "Response: Follows\r\nOutput: 259075|*AMERINET*|192.0.2.1\r\nOutput: 948818|REPEATER-R|192.0.2.2\r\n--END COMMAND--\r\n\r\n"
	})
	config.App.AMI.User, config.App.AMI.Secret = "test", "test"
	entries := echoLinkFavoritos()
	if len(entries) != 4 {
		t.Fatalf("partial native directory was not supplemented: %+v", entries)
	}
	for node, callsign := range map[string]string{
		"3259075": "*AMERINET*", "3369350": "*REPDOM*",
		"3016813": "PADDED-L", "3948818": "REPEATER-R",
	} {
		if got := entries[node]; got.Nodo != node || got.Callsign != callsign {
			t.Fatalf("node %s: got %+v, want callsign %s", node, got, callsign)
		}
	}
}

func TestFavoritosFallbackToDownloadedEchoLinkDirectory(t *testing.T) {
	dir := t.TempDir()
	previous := config.App
	t.Cleanup(func() { config.App = previous })
	config.App.DBPath = filepath.Join(dir, "amerimon.db")
	config.App.Sources.AstDBPath = filepath.Join(dir, "astdb.txt")
	if err := os.WriteFile(config.App.Sources.AstDBPath, []byte("700001|OTHER|AllStar|Elsewhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(echoLinkDirectoryPath(), []byte(`[{"nodo":16813,"indicativo":"test-l","ubicacion":"Quito"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	host, port := mockConnectionAMI(t, func(fields map[string]string) string {
		if fields["Command"] == "module show like chan_echolink.so" {
			return "Response: Follows\r\nOutput: chan_echolink.so Running\r\n--END COMMAND--\r\n\r\n"
		}
		return "Response: Follows\r\nOutput: No such command 'echolink dbdump'\r\n--END COMMAND--\r\n\r\n"
	})
	config.App.AMI.Host, config.App.AMI.Port = host, port
	config.App.AMI.User, config.App.AMI.Secret = "test", "test"
	for _, query := range []string{"16813", "3016813", "test-l", "Quito"} {
		c, rec := nodeTestContext(http.MethodGet, nil)
		c.Request().URL.RawQuery = "q=" + query
		if err := BuscarAstdbFavorito(c); err != nil || !strings.Contains(rec.Body.String(), `"nodo":"3016813"`) {
			t.Fatalf("fallback search %s: %v %s", query, err, rec.Body.String())
		}
	}
}
