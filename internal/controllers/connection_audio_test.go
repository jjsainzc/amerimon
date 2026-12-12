package controllers

// Este archivo contiene pruebas para la asociación de las conexiones con sus canales de audio.

import (
	"amerimon/internal/config"
	"amerimon/internal/db"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestConnectionAudioSafeTarget(t *testing.T) {
	for _, scenario := range []string{
		"mute", "unmute", "missing-allmon", "unsupported", "ambiguous", "stale", "remote-server", "rejected", "disconnected", "wrong-local",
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
				if err := os.WriteFile(config.App.Sources.AllmonINIPath, []byte(fmt.Sprintf("[616262]\nsystem=Nodes\nhost=%s\nport=%s\nuser=test\npasswd=test\n", host, port)), 0o600); err != nil {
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
			if err := SetConnectionAudio(echo.New().NewContext(request, recorder)); err != nil {
				t.Fatal(err)
			}
			success := scenario == "mute" || scenario == "unmute" || scenario == "missing-allmon" || scenario == "iaxrpt-mute" || scenario == "iaxrpt-unmute"
			if (recorder.Code == http.StatusOK) != success {
				t.Fatalf("unexpected response: %d %s", recorder.Code, recorder.Body.String())
			}
			if success {
				nodes := []AllStarLinkNode{{NodoLocal: "616262", Nodo: remote, Protocolo: "iax"}}
				addConnectionAudioStates(nodes, allmonInstance{Node: "616262", Host: host, Port: port, User: "test", Secret: "test"})
				if nodes[0].Audio == nil || nodes[0].Audio.Muted == nil ||
					*nodes[0].Audio.Muted != muted {
					t.Fatalf("refresh lost confirmed state: %+v", nodes[0].Audio)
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
