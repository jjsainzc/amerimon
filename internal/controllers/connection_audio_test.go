package controllers

// Este archivo contiene pruebas para la asociación de las conexiones con sus canales de audio.

import (
	"amerimon/internal/config"
	"amerimon/internal/db"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

func TestAudioSupportWithoutConnections(t *testing.T) {
	for _, scenario := range []struct {
		name, response, want string
	}{
		{"available", "Response: Success\r\nMuteAudio: available\r\n\r\n", "available"},
		{"unavailable", "Response: Success\r\nPing: Ping\r\n\r\n", "unavailable"},
		{"query failure", "Response: Error\r\nMessage: Permission denied\r\n\r\n", "unknown"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			host, port := mockConnectionAMI(t, func(fields map[string]string) string {
				if fields["Action"] != "ListCommands" {
					t.Errorf("unexpected AMI action: %v", fields)
				}
				return scenario.response
			})
			if got := addConnectionAudioStates(nil, allmonInstance{Node: "56502", Host: host, Port: port, User: "test", Secret: "test"}); got != scenario.want {
				t.Fatalf("audio support = %q, want %q", got, scenario.want)
			}
		})
	}
}

func TestMutedConnectionDoesNotUpdateLastActivity(t *testing.T) {
	setupReceiveActivityTest(t)
	host, port := mockConnectionAMI(t, func(fields map[string]string) string {
		switch fields["Command"] {
		case "XStat":
			return "Response: Success\r\nConn: 700001 192.0.2.1 0 OUT 00:01 ESTABLISHED\r\nConn: 700002 192.0.2.2 0 OUT 00:01 ESTABLISHED\r\n\r\n"
		case "SawStat":
			return "Response: Success\r\nConn: 700001 1 0 0\r\nConn: 700002 1 0 0\r\n\r\n"
		case "core show channels concise":
			return "Response: Follows\r\nOutput: IAX2/test-1!default!700001!1!Up!Rpt!data!!!!!!!!muted-history\r\n--END COMMAND--\r\n\r\n"
		}
		t.Errorf("unexpected activity query: %v", fields)
		return "Response: Error\r\nMessage: unexpected command\r\n\r\n"
	})
	dir := t.TempDir()
	config.App.AMI.Host, config.App.AMI.Port = host, port
	config.App.AMI.User, config.App.AMI.Secret = "test", "test"
	config.App.AMI.RPTConfigPath = filepath.Join(dir, "rpt.conf")
	config.App.Sources.AllmonINIPath = filepath.Join(dir, "allmon.ini")
	config.App.Sources.PrivateNodesPath = filepath.Join(dir, "private.txt")
	config.App.Sources.AstDBPath = ""
	if err := os.WriteFile(config.App.AMI.RPTConfigPath, []byte("[56502]\n[nodes]\n56502 = radio@127.0.0.1/56502,NONE\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.App.Sources.AllmonINIPath, []byte(fmt.Sprintf(
		"[56502]\nsystem=Nodes\nhost=%s\nport=%s\nuser=test\npasswd=test\n", host, port)), 0o600); err != nil {
		t.Fatal(err)
	}
	target := audioConnectionTarget{host, port, "56502", "700001"}
	key := audioConnectionKey(host, port, "muted-history")
	audioState.Lock()
	previousTargets, previousConfirmed := audioState.targets, audioState.confirmed
	audioState.targets = map[audioConnectionTarget]audioChannel{target: {name: "IAX2/test-1", id: "muted-history"}}
	audioState.confirmed = map[string]bool{key: true}
	audioState.Unlock()
	t.Cleanup(func() {
		audioState.Lock()
		audioState.targets, audioState.confirmed = previousTargets, previousConfirmed
		audioState.Unlock()
	})
	for _, muted := range []bool{true, false} {
		audioState.Lock()
		audioState.confirmed[key] = muted
		audioState.Unlock()
		pollAllStarLinkNodeActivity(make(map[string]AstDBEntry))
		var mutedCount, otherCount int
		if err := config.App.DB.QueryRow(
			"SELECT COUNT(*) FROM allstarlink_node_activity WHERE local_node = '56502' AND remote_node = '700001'",
		).Scan(&mutedCount); err != nil {
			t.Fatal(err)
		}
		if err := config.App.DB.QueryRow(
			"SELECT COUNT(*) FROM allstarlink_node_activity WHERE local_node = '56502' AND remote_node = '700002'",
		).Scan(&otherCount); err != nil {
			t.Fatal(err)
		}
		expected := 1
		if muted {
			expected = 0
		}
		if mutedCount != expected || otherCount != 1 {
			t.Fatalf("muted=%t: activity counts muted=%d other=%d", muted, mutedCount, otherCount)
		}
	}
}

func TestConnectionAudioSafeTarget(t *testing.T) {
	for _, scenario := range []string{
		"mute", "unmute", "missing-allmon", "primary-alias", "unsupported", "ambiguous", "stale", "remote-server", "rejected", "disconnected", "wrong-local",
		"iaxrpt-mute", "iaxrpt-unmute", "iaxrpt-ambiguous", "iaxrpt-stale", "iaxrpt-wrong-local", "iaxrpt-wrong-detail", "iaxrpt-wrong-mode", "iaxrpt-wrong-caller", "iaxrpt-pjsip",
	} {
		t.Run(scenario, func(t *testing.T) {
			var mu sync.Mutex
			var actions []map[string]string
			iaxrpt := strings.HasPrefix(scenario, "iaxrpt-")
			remote := "61630"
			if iaxrpt {
				remote = "HC1LNM"
			}

			host, port := mockConnectionAMI(t, func(fields map[string]string) string {
				mu.Lock()
				actions = append(actions, fields)
				mu.Unlock()
				switch fields["Action"] {
				case "ListCommands":
					if scenario == "unsupported" {
						return "Response: Success\r\nPing: Ping\r\n\r\n"
					}
					return "Response: Success\r\nMuteAudio: Mute audio (Priv: system,all)\r\n\r\n"
				case "RptStatus":
					if scenario == "disconnected" {
						return "Response: Success\r\nLinkedNodes:\r\n\r\n"
					}
					return fmt.Sprintf("Response: Success\r\nConn: %s 192.0.2.1 0 OUT 00:01 ESTABLISHED\r\n\r\n", remote)
				case "MuteAudio":
					if scenario == "rejected" {
						return "Response: Error\r\nMessage: Permission denied\r\n\r\n"
					}
					return "Response: Success\r\nMessage: Success\r\n\r\n"
				}
				output := "IAX2/test-1!!61630!1!Up!Rpt!Remote Rx!!!!3!100!!connection-1\n"
				if iaxrpt {
					output = "IAX2/test-1!allstar-public!s!34!Up!Rpt!616262,X!0!!!3!100!!connection-1\n"
					if scenario == "iaxrpt-wrong-local" {
						output = strings.ReplaceAll(output, "616262,X", "56502,X")
					}
					if scenario == "iaxrpt-wrong-mode" {
						output = strings.ReplaceAll(output, "616262,X", "616262,P")
					}
					if scenario == "iaxrpt-pjsip" {
						output = strings.ReplaceAll(output, "IAX2/test-1", "PJSIP/test-1")
					}
				}
				if fields["Command"] == "core show channels concise" {
					if scenario == "ambiguous" {
						output += "IAX2/test-2!!61630!1!Up!Rpt!Remote Rx!!!!3!100!!connection-2\n"
					}
					if scenario == "iaxrpt-ambiguous" {
						output += "IAX2/test-2!allstar-public!s!34!Up!Rpt!616262,X!0!!!3!100!!connection-2\n"
					}
				} else {
					name := strings.TrimPrefix(fields["Command"], "core show channel ")
					output = fmt.Sprintf("Name: %s\nUniqueID: connection-1\nExtension: 61630\nConnected Line ID: 616262\n -- Streams --\nName: audio-0\nType: audio\nState: sendrecv\n", name)
					if iaxrpt {
						caller := remote
						if scenario == "iaxrpt-wrong-caller" {
							caller = "OTHER"
						}
						output = fmt.Sprintf("Name: %s\nUniqueID: connection-1\nCaller ID: 0\nCaller ID Name: %s\nExtension: s\nApplication: Rpt\nData: 616262,X\n -- Streams --\nName: audio-0\n", name, caller)
						if scenario == "iaxrpt-wrong-detail" {
							output = strings.ReplaceAll(output, "616262,X", "56502,X")
						}
					}
					if scenario == "wrong-local" {
						output = strings.ReplaceAll(output, "616262", "56502")
					}
				}
				return "Response: Follows\r\nOutput: " + strings.ReplaceAll(output, "\n", "\r\nOutput: ") + "\r\n--END COMMAND--\r\n\r\n"
			})
			dir := t.TempDir()
			database, err := db.Open(filepath.Join(dir, "audio.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			previous := config.App
			defer func() { config.App = previous }()
			config.App.DB = database
			config.App.AMI.Host, config.App.AMI.Port = host, port
			config.App.AMI.User, config.App.AMI.Secret = "test", "test"
			config.App.AMI.RPTConfigPath = filepath.Join(dir, "rpt.conf")
			config.App.Sources.AllmonINIPath = filepath.Join(dir, "allmon.ini")
			config.App.Sources.PrivateNodesPath = filepath.Join(dir, "private.txt")
			if err := os.WriteFile(config.App.AMI.RPTConfigPath, []byte("[616262]\n[nodes]\n616262 = radio@127.0.0.1/616262,NONE\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if scenario != "missing-allmon" {
				allmonHost := host
				if scenario == "primary-alias" {
					allmonHost = "localhost."
				}
				if err := os.WriteFile(config.App.Sources.AllmonINIPath, []byte(fmt.Sprintf("[616262]\nsystem=Nodes\nhost=%s\nport=%s\nuser=test\npasswd=test\n", allmonHost, port)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			local, id := "616262", "connection-1"
			if scenario == "remote-server" {
				local = "56502"
			}
			if scenario == "stale" || scenario == "iaxrpt-stale" {
				id = "old-connection"
			}
			if iaxrpt {
				nodes := []AllStarLinkNode{
					{NodoLocal: "616262", Nodo: remote, Protocolo: "iax"},
					{NodoLocal: "616262", Nodo: "1001", Protocolo: "sip"},
				}
				addConnectionAudioStates(nodes, allmonInstance{Node: "616262", Host: host, Port: port, User: "test", Secret: "test"})
				available := scenario == "iaxrpt-mute" || scenario == "iaxrpt-unmute" || scenario == "iaxrpt-stale"
				if nodes[0].Audio == nil || nodes[0].Audio.Available != available ||
					(available && nodes[0].Audio.ConnectionID != "connection-1") {
					t.Fatalf("unexpected IAXRpt audio availability: %+v", nodes[0].Audio)
				}
				if nodes[1].Audio != nil {
					t.Fatalf("SIP audio should not be available: %+v", nodes[1].Audio)
				}
			}
			muted := scenario != "unmute" && scenario != "iaxrpt-unmute"
			request := httptest.NewRequest(http.MethodPost, "/asterisk/connections/audio", strings.NewReader(fmt.Sprintf(
				`{"local_node":%q,"remote_node":%q,"connection_id":%q,"muted":%t}`, local, remote, id, muted)))
			request.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			recorder := httptest.NewRecorder()
			beforeRevision := currentAllStarLinkConnectionRevisions()[local]
			if err := SetConnectionAudio(echo.New().NewContext(request, recorder)); err != nil {
				t.Fatal(err)
			}
			success := scenario == "mute" || scenario == "unmute" || scenario == "missing-allmon" || scenario == "primary-alias" || scenario == "iaxrpt-mute" || scenario == "iaxrpt-unmute"
			if (recorder.Code == http.StatusOK) != success {
				t.Fatalf("unexpected response: %d %s", recorder.Code, recorder.Body.String())
			}
			if success || scenario == "rejected" {
				revisions := currentAllStarLinkReceiveActivity(time.Now())["connection_revisions"].(map[string]uint64)
				if revisions[local] != beforeRevision+1 {
					t.Fatalf("audio change did not publish revision: %v", revisions)
				}
			}
			if success {
				nodes := []AllStarLinkNode{{NodoLocal: "616262", Nodo: remote, Protocolo: "iax"}}
				listHost := host
				if scenario == "primary-alias" {
					listHost = "localhost."
				}
				addConnectionAudioStates(nodes, allmonInstance{Node: "616262", Host: listHost, Port: port, User: "test", Secret: "test"})
				if nodes[0].Audio == nil || nodes[0].Audio.Muted == nil ||
					*nodes[0].Audio.Muted != muted {
					t.Fatalf("refresh lost confirmed state: %+v", nodes[0].Audio)
				}
				if scenario == "primary-alias" {
					channels := "IAX2/test-1!!61630!1!Up!Rpt!Remote Rx!!!!3!100!!connection-1\n"
					if !mutedConnectionNodes(allmonInstance{Node: local, Host: listHost, Port: port}, &channels)[remote] {
						t.Fatal("live activity did not recognize the muted connection through an AMI alias")
					}
					listRecorder := httptest.NewRecorder()
					listContext := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/allstarlink/nodes?local_node=616262", nil), listRecorder)
					listContext.Set("claims", &CustomClaims{Role: "A"})
					if err := GetAllStarLinkNodes(listContext); err != nil {
						t.Fatal(err)
					}
					var listing struct {
						Data struct {
							Nodes []AllStarLinkNode `json:"resultados"`
						} `json:"data"`
					}
					if err := json.Unmarshal(listRecorder.Body.Bytes(), &listing); err != nil {
						t.Fatal(err)
					}
					if listRecorder.Code != http.StatusOK || len(listing.Data.Nodes) != 1 ||
						listing.Data.Nodes[0].Audio == nil || listing.Data.Nodes[0].Audio.Muted == nil ||
						!*listing.Data.Nodes[0].Audio.Muted {
						t.Fatalf("another browser did not receive the mute state: %s", listRecorder.Body.String())
					}
				}
			}
			mu.Lock()
			defer mu.Unlock()
			muteCount := 0
			for _, action := range actions {
				if action["Action"] != "MuteAudio" {
					continue
				}
				muteCount++
				state := "on"
				if !muted {
					state = "off"
				}
				if action["Direction"] != "in" || action["State"] != state || action["Channel"] != "IAX2/test-1" {
					t.Fatalf("unsafe mute target: %v", action)
				}
			}
			expected := 0
			if success || scenario == "rejected" {
				expected = 1
			}
			if muteCount != expected {
				t.Fatalf("MuteAudio count=%d expected=%d", muteCount, expected)
			}
		})
	}
}

func TestRemoteConnectionAudio(t *testing.T) {
	for _, scenario := range []string{"mute", "unmute", "unsupported", "stale", "disconnected", "ambiguous", "wrong-local", "unknown"} {
		t.Run(scenario, func(t *testing.T) {
			var mu sync.Mutex
			var actions []map[string]string
			primaryCalls := 0
			primaryHost, primaryPort := mockConnectionAMI(t, func(fields map[string]string) string {
				mu.Lock()
				primaryCalls++
				mu.Unlock()
				return "Response: Error\r\nMessage: unexpected primary request\r\n\r\n"
			})
			_, remotePort := mockConnectionAMI(t, func(fields map[string]string) string {
				mu.Lock()
				actions = append(actions, fields)
				mu.Unlock()
				switch fields["Action"] {
				case "ListCommands":
					if scenario == "unsupported" {
						return "Response: Success\r\nPing: Ping\r\n\r\n"
					}
					return "Response: Success\r\nMuteAudio: available\r\n\r\n"
				case "RptStatus":
					if scenario == "disconnected" {
						return "Response: Success\r\nLinkedNodes:\r\n\r\n"
					}
					return "Response: Success\r\nConn: 61630 192.0.2.1 0 OUT 00:01 ESTABLISHED\r\n\r\n"
				case "MuteAudio":
					return "Response: Success\r\nMessage: Success\r\n\r\n"
				}
				output := "IAX2/remote-1!!61630!1!Up!Rpt!Remote Rx!!!!3!100!!remote-connection\n"
				if fields["Command"] == "core show channels concise" {
					if scenario == "ambiguous" {
						output += "IAX2/remote-2!!61630!1!Up!Rpt!Remote Rx!!!!3!100!!other-connection\n"
					}
				} else {
					name := strings.TrimPrefix(fields["Command"], "core show channel ")
					local := "56502"
					if scenario == "wrong-local" {
						local = "616262"
					}
					output = fmt.Sprintf("Name: %s\nUniqueID: remote-connection\nExtension: 61630\nConnected Line ID: %s\n", name, local)
				}
				return "Response: Follows\r\nOutput: " + strings.ReplaceAll(output, "\n", "\r\nOutput: ") + "\r\n--END COMMAND--\r\n\r\n"
			})
			dir := t.TempDir()
			database, err := db.Open(filepath.Join(dir, "audio.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			previous := config.App
			defer func() { config.App = previous }()
			config.App.DB = database
			config.App.AMI.Host, config.App.AMI.Port = primaryHost, primaryPort
			config.App.AMI.User, config.App.AMI.Secret = "primary", "primary-secret"
			config.App.AMI.RPTConfigPath = filepath.Join(dir, "rpt.conf")
			config.App.Sources.AllmonINIPath = filepath.Join(dir, "allmon.ini")
			config.App.Sources.PrivateNodesPath = filepath.Join(dir, "private.txt")
			if err := os.WriteFile(config.App.AMI.RPTConfigPath, []byte("[616262]\n[nodes]\n616262 = radio@127.0.0.1/616262,NONE\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			allmon := fmt.Sprintf("[56502]\nsystem=Nodes\nhost=localhost.\nport=%s\nuser=remote\npasswd=remote-secret\n", remotePort)
			if err := os.WriteFile(config.App.Sources.AllmonINIPath, []byte(allmon), 0o600); err != nil {
				t.Fatal(err)
			}
			if scenario == "mute" || scenario == "unsupported" {
				recorder := httptest.NewRecorder()
				context := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/allstarlink/nodes?local_node=56502", nil), recorder)
				context.Set("claims", &CustomClaims{Role: "A"})
				if err := GetAllStarLinkNodes(context); err != nil {
					t.Fatal(err)
				}
				var response struct {
					Data struct {
						Nodes  []AllStarLinkNode       `json:"resultados"`
						Tables []AllStarLinkLocalTable `json:"tablas"`
					} `json:"data"`
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if recorder.Code != http.StatusOK || len(response.Data.Nodes) != 1 || response.Data.Nodes[0].Audio == nil ||
					response.Data.Nodes[0].Audio.Available != (scenario == "mute") {
					t.Fatalf("remote listing has incorrect audio availability: %d %s", recorder.Code, recorder.Body.String())
				}
				expectedSupport := "available"
				if scenario == "unsupported" {
					expectedSupport = "unavailable"
				}
				if len(response.Data.Tables) != 1 || response.Data.Tables[0].AudioSupport != expectedSupport {
					t.Fatalf("remote table has incorrect audio support: %s", recorder.Body.String())
				}
			}
			local, id := "56502", "remote-connection"
			if scenario == "unknown" {
				local = "99999"
			}
			if scenario == "stale" {
				id = "old-connection"
			}
			muted := scenario != "unmute"
			request := httptest.NewRequest(http.MethodPost, "/asterisk/connections/audio", strings.NewReader(fmt.Sprintf(
				`{"local_node":%q,"remote_node":"61630","connection_id":%q,"muted":%t}`, local, id, muted)))
			request.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			recorder := httptest.NewRecorder()
			if err := SetConnectionAudio(echo.New().NewContext(request, recorder)); err != nil {
				t.Fatal(err)
			}
			success := scenario == "mute" || scenario == "unmute"
			if (recorder.Code == http.StatusOK) != success {
				t.Fatalf("unexpected response: %d %s", recorder.Code, recorder.Body.String())
			}
			if success {
				nodes := []AllStarLinkNode{
					{NodoLocal: "56502", Nodo: "61630", Protocolo: "iax"},
					{NodoLocal: "56502", Nodo: "SIP-2601", Protocolo: "iax", Categoria: "sip"},
				}
				addConnectionAudioStates(nodes, allmonInstance{Node: "56502", Host: "localhost.", Port: remotePort, User: "remote", Secret: "remote-secret"})
				if nodes[0].Audio == nil || nodes[0].Audio.Muted == nil || *nodes[0].Audio.Muted != muted || nodes[1].Audio != nil {
					t.Fatalf("unexpected remote audio state: %+v", nodes)
				}
				var loggedLocal string
				if err := database.QueryRow("SELECT local_node FROM asterisk_operation_logs WHERE action = 'mute_audio' ORDER BY id DESC LIMIT 1").Scan(&loggedLocal); err != nil || loggedLocal != local {
					t.Fatalf("incorrect audit local=%q error=%v", loggedLocal, err)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if primaryCalls != 0 {
				t.Fatalf("remote operation contacted the primary server %d times", primaryCalls)
			}
			muteCount := 0
			for _, action := range actions {
				if action["Action"] == "RptStatus" && action["Node"] != "56502" {
					t.Fatalf("wrong RPT server: %v", action)
				}
				if action["Action"] == "MuteAudio" {
					muteCount++
					state := "on"
					if !muted {
						state = "off"
					}
					if action["Channel"] != "IAX2/remote-1" || action["Direction"] != "in" || action["State"] != state {
						t.Fatalf("wrong remote mute target: %v", action)
					}
				}
			}
			if (muteCount == 1) != success || muteCount > 1 {
				t.Fatalf("unexpected remote MuteAudio count: %d", muteCount)
			}
		})
	}
}
