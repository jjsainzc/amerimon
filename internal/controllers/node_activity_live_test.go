// Este archivo contiene pruebas para la actividad de recepción de nodos en tiempo real.

/**
 * @file node_activity_live_test.go
 * @brief Pruebas en vivo de la actividad de los nodos StarLink.
 */
package controllers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"amerimon/internal/config"
	"amerimon/internal/db"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
)

// setupReceiveActivityTest configura el entorno para probar la actividad de recepción.
// Inicializa una base de datos temporal, limpia los estados de recepción globales y asegura la limpieza después de la prueba.
func setupReceiveActivityTest(t *testing.T) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "activity.db"))
	if err != nil {
		t.Fatal(err)
	}
	previous := config.App
	config.App.DB = database
	allStarLinkReceiveStates.Lock()
	previousStates := allStarLinkReceiveStates.byNode
	allStarLinkReceiveStates.byNode = make(map[string]allStarLinkReceiveState)
	allStarLinkReceiveStates.Unlock()
	sipReceiveActivity.Lock()
	previousSIP := sipReceiveActivity.byServer
	sipReceiveActivity.byServer = make(map[sipActivityServer]map[string]sipTalkingChannel)
	sipReceiveActivity.Unlock()
	t.Cleanup(func() {
		config.App = previous
		database.Close()
		allStarLinkReceiveStates.Lock()
		allStarLinkReceiveStates.byNode = previousStates
		allStarLinkReceiveStates.Unlock()
		sipReceiveActivity.Lock()
		sipReceiveActivity.byServer = previousSIP
		sipReceiveActivity.Unlock()
	})
}

// TestRPTReceiveStateUsesCOSAndRXNotLastKeyTime verifica que el estado de recepción de RPT utilice COS y RX, y no el tiempo de la última clave.
func TestRPTReceiveStateUsesCOSAndRXNotLastKeyTime(t *testing.T) {
	for _, test := range []struct {
		name, raw string
		want      int
		wantError bool
	}{
		{"receiving before first unkey", "Conn: 700001 1 90 -1", 1, false},
		{"inactive despite recent key", "Conn: 700001 0 0 0", 0, false},
		{"never keyed", "Conn: 700001 0 -1 -1", 0, false},
		{"invalid rx", "Conn: 700001 2 0 0", 0, true},
		{"truncated", "Conn: 700001", 0, true},
		{"sip PTT is not voice", "Conn: SIP/phone-portal 1 0 -1", 0, false},
		{"sip idle", "Conn: SIP/phone-portal 0 0 0", 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			links, err := parseRPTReceivingLinks(test.raw, "616265", time.Now().UTC())
			if (err != nil) != test.wantError || len(links) != test.want {
				t.Fatalf("links=%v error=%v", links, err)
			}
		})
	}
	for _, value := range []string{"YES", "NO"} {
		cos, err := parseRPTCOS("Response: Success\r\nSignalOnInput: " + value + "\r\n")
		if err != nil || cos != (value == "YES") {
			t.Fatalf("COS %s: %v %v", value, cos, err)
		}
	}
	if _, err := parseRPTCOS("Response: Success"); err == nil {
		t.Fatal("missing COS must report an error")
	}
	_, connections, err := parseRPTReceiveState("Conn: IAXRPT 0 0 0", "616265", time.Now().UTC())
	if err != nil || len(connections) != 1 || connections[0] != "IAXRPT" {
		t.Fatalf("inactive IAXRpt connection missing from snapshot: %v, %v", connections, err)
	}
	links, connections, err := parseRPTReceiveState(
		"Conn: SIP/phone-portal 1 0 -1\nConn: IAXRPT 0 0 0", "616265", time.Now().UTC())
	if err != nil || len(links) != 0 ||
		len(connections) != 1 || connections[0] != "IAXRPT" {
		t.Fatalf("SIP RX lost or mixed into RPT connections: links=%v connections=%v error=%v", links, connections, err)
	}
}

func TestReceiveActivityDetectsSIPCallChanges(t *testing.T) {
	setupReceiveActivityTest(t)
	var active, failed atomic.Bool
	host, port := mockConnectionAMI(t, func(fields map[string]string) string {
		switch fields["Command"] {
		case "NodeStat":
			return "Response: Success\r\nSignalOnInput: NO\r\n\r\n"
		case "SawStat":
			return "Response: Success\r\nConn: 700001 0 0 0\r\n\r\n"
		case "core show channels concise":
			if failed.Load() {
				return "Response: Error\r\nMessage: simulated failure\r\n\r\n"
			}
			output := "PJSIP/registered-only-00000001!default!616265!1!Ringing!App!data"
			if active.Load() {
				output += "\r\nOutput: PJSIP/phone-portal-00000002!default!616265!1!Up!App!data"
				output += "\r\nOutput: PJSIP/phone-portal-00000003!default!616265!1!Up!App!data"
			}
			return "Response: Follows\r\nOutput: " + output + "\r\nOutput: --END COMMAND--\r\n\r\n"
		}
		return "Response: Error\r\nMessage: unexpected action\r\n\r\n"
	})
	instance := allmonInstance{Node: "616265", Host: host, Port: port, User: "test", Secret: "test"}
	for _, connected := range []bool{false, true, false} {
		active.Store(connected)
		pollAllStarLinkReceiveState(instance)
		snapshot := currentAllStarLinkReceiveActivity(time.Now().UTC())
		endpoints := snapshot["sip_connections"].(map[string][]string)["616265"]
		if endpoints == nil || (connected && (len(endpoints) != 1 || endpoints[0] != "phone-portal")) ||
			(!connected && len(endpoints) != 0) {
			t.Fatalf("incorrect SIP snapshot for connected=%v: %v", connected, endpoints)
		}
	}
	failed.Store(true)
	pollAllStarLinkReceiveState(instance)
	snapshot := currentAllStarLinkReceiveActivity(time.Now().UTC())
	if _, exists := snapshot["sip_connections"].(map[string][]string)["616265"]; exists {
		t.Fatal("failed SIP query must not publish an empty/disconnected snapshot")
	}
}

func TestReceiveActivityExcludesMutedConnectionUntilUnmuteOrReconnect(t *testing.T) {
	setupReceiveActivityTest(t)
	instance := allmonInstance{Node: "56502", Host: "mute-test", Port: "5038"}
	target := audioConnectionTarget{instance.Host, instance.Port, instance.Node, "700001"}
	channel := audioChannel{name: "IAX2/test-1", id: "mute-connection"}
	key := audioConnectionKey(instance.Host, instance.Port, channel.id)
	audioState.Lock()
	previousTargets, previousConfirmed := audioState.targets, audioState.confirmed
	audioState.targets = map[audioConnectionTarget]audioChannel{target: channel}
	audioState.confirmed = map[string]bool{key: true}
	audioState.Unlock()
	t.Cleanup(func() {
		audioState.Lock()
		audioState.targets, audioState.confirmed = previousTargets, previousConfirmed
		audioState.Unlock()
	})
	now := time.Now().UTC()
	allStarLinkReceiveStates.Lock()
	allStarLinkReceiveStates.byNode["56502"] = allStarLinkReceiveState{
		Server:     sipActivityServer{host: instance.Host, port: instance.Port},
		ObservedAt: now,
		Links: []AllStarLinkNodeActivity{
			{LocalNode: "56502", RemoteNode: "700001", UltimaActividad: now},
			{LocalNode: "56502", RemoteNode: "700002", UltimaActividad: now},
		},
		Connections: []string{"700001", "700002"},
	}
	allStarLinkReceiveStates.Unlock()
	snapshot := currentAllStarLinkReceiveActivity(now)
	activities := snapshot["data"].([]AllStarLinkNodeActivity)
	if len(activities) != 1 || activities[0].RemoteNode != "700002" ||
		len(snapshot["connections"].(map[string][]string)["56502"]) != 2 {
		t.Fatalf("mute did not suppress only activity: %v", snapshot)
	}
	if mutedConnectionNodes(allmonInstance{Node: "59201", Host: instance.Host, Port: instance.Port}, nil)["700001"] {
		t.Fatal("mute leaked to another local node")
	}
	audioState.Lock()
	audioState.confirmed[key] = false
	audioState.Unlock()
	if len(currentAllStarLinkReceiveActivity(now)["data"].([]AllStarLinkNodeActivity)) != 2 {
		t.Fatal("unmute did not restore activity")
	}
	audioState.Lock()
	audioState.confirmed[key] = true
	audioState.Unlock()
	channels := "IAX2/test-1!default!700001!1!Up!Rpt!data!!!!!!!!mute-connection\n"
	if !mutedConnectionNodes(instance, &channels)["700001"] {
		t.Fatal("mute lost for the same channel")
	}
	channels = "IAX2/test-1!default!700001!1!Up!Rpt!data!!!!!!!!new-connection\n"
	if mutedConnectionNodes(instance, &channels)["700001"] ||
		len(currentAllStarLinkReceiveActivity(now)["data"].([]AllStarLinkNodeActivity)) != 2 {
		t.Fatal("reconnected channel inherited mute")
	}
}

// TestGetAllStarLinkNodeActivityReportsCOSAndClearsOnUnkey verifica que la actividad de los nodos StarLink reporte COS y se limpie al desactivar la clave.
func TestGetAllStarLinkNodeActivityReportsCOSAndClearsOnUnkey(t *testing.T) {
	setupReceiveActivityTest(t)
	var keyed atomic.Bool
	keyed.Store(true)
	host, port := mockConnectionAMI(t, func(fields map[string]string) string {
		if fields["Command"] == "NodeStat" {
			if keyed.Load() {
				return "Response: Success\r\nSignalOnInput: YES\r\n\r\n"
			}
			return "Response: Success\r\nSignalOnInput: NO\r\n\r\n"
		}
		if fields["Command"] == "SawStat" {
			if keyed.Load() {
				return "Response: Success\r\nConn: 700001 1 90 -1\r\nConn: 56502 0 0 0\r\nConn: SIP/phone-portal 1 0 -1\r\n\r\n"
			}
			return "Response: Success\r\nConn: 700001 0 0 0\r\nConn: SIP/phone-portal 0 0 0\r\n\r\n"
		}
		if fields["Command"] == "core show channels concise" {
			if keyed.Load() {
				return "Response: Follows\r\nOutput: PJSIP/phone-portal-00000001!default!616265!1!Up!App!data\r\nOutput: --END COMMAND--\r\n\r\n"
			}
			return "Response: Follows\r\nOutput: --END COMMAND--\r\n\r\n"
		}
		return "Response: Error\r\nMessage: unexpected action\r\n\r\n"
	})
	instance := allmonInstance{Node: "616265", Host: host, Port: port, User: "test", Secret: "test"}
	for _, active := range []bool{true, false} {
		keyed.Store(active)
		pollAllStarLinkReceiveState(instance)
		event := "ChannelTalkingStop"
		if active {
			event = "ChannelTalkingStart"
		}
		updateSIPTalkingEvent(sipActivityServer{host, port, "test", "test"}, map[string]string{
			"Event": event, "Channel": "PJSIP/phone-portal-00000001", "Uniqueid": "call1", "Exten": "616265",
		})
		recorder := httptest.NewRecorder()
		context := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/activity?recent=true", nil), recorder)
		if err := GetAllStarLinkNodeActivity(context); err != nil {
			t.Fatal(err)
		}
		var response struct {
			Status         string                    `json:"status"`
			Data           []AllStarLinkNodeActivity `json:"data"`
			Servers        []string                  `json:"server_nodes"`
			Connections    map[string][]string       `json:"connections"`
			SIPConnections map[string][]string       `json:"sip_connections"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != http.StatusOK || response.Status != "success" {
			t.Fatalf("unexpected response: %s", recorder.Body.String())
		}
		if active {
			if len(response.Data) != 2 || response.Data[0].RemoteNode != "700001" ||
				response.Data[1].RemoteNode != "SIP/phone-portal" ||
				len(response.Servers) != 1 || response.Servers[0] != "616265" ||
				len(response.Connections["616265"]) != 2 {
				t.Fatalf("COS/RX not reported: %s", recorder.Body.String())
			}
		} else if len(response.Data) != 0 || len(response.Servers) != 0 ||
			len(response.Connections["616265"]) != 1 {
			t.Fatalf("COS/RX still active after unkey: %s", recorder.Body.String())
		}
		endpoints := response.SIPConnections["616265"]
		if endpoints == nil || (active && (len(endpoints) != 1 || endpoints[0] != "phone-portal")) ||
			(!active && len(endpoints) != 0) {
			t.Fatalf("incorrect HTTP SIP snapshot: %s", recorder.Body.String())
		}
	}
}

// TestStreamAllStarLinkNodeActivityPublishesAndClearsReceiveState verifica que la transmisión de la actividad de los nodos StarLink publique y limpie el estado de recepción.
func TestStreamAllStarLinkNodeActivityPublishesAndClearsReceiveState(t *testing.T) {
	setupReceiveActivityTest(t)
	now := time.Now().UTC()
	amiServer := sipActivityServer{host: "test", port: "5038"}
	allStarLinkReceiveStates.Lock()
	allStarLinkReceiveStates.byNode["616265"] = allStarLinkReceiveState{
		Server:     amiServer,
		ObservedAt: now, COS: true,
		Links: []AllStarLinkNodeActivity{
			{LocalNode: "616265", RemoteNode: "700001", UltimaActividad: now},
		},
		Connections:    []string{"700001"},
		SIPConnections: []string{"phone-portal"},
	}
	allStarLinkReceiveStates.byNode["56502"] = allStarLinkReceiveState{
		ObservedAt: now.Add(-30 * time.Second), COS: true,
		Links: []AllStarLinkNodeActivity{{LocalNode: "56502", RemoteNode: "700001", UltimaActividad: now}},
	}
	allStarLinkReceiveStates.Unlock()
	updateSIPTalkingEvent(amiServer, map[string]string{
		"Event": "ChannelTalkingStart", "Channel": "PJSIP/phone-portal-00000001", "Uniqueid": "call1", "Exten": "616265",
	})
	e := echo.New()
	e.GET("/activity/live", StreamAllStarLinkNodeActivity)
	server := httptest.NewServer(e)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+"/activity/live",
		http.Header{"Origin": []string{server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Data           []AllStarLinkNodeActivity `json:"data"`
		Servers        []string                  `json:"server_nodes"`
		Connections    map[string][]string       `json:"connections"`
		SIPConnections map[string][]string       `json:"sip_connections"`
	}
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data) != 2 || response.Data[1].RemoteNode != "SIP/phone-portal" ||
		len(response.Servers) != 1 || response.Servers[0] != "616265" ||
		len(response.Connections["616265"]) != 1 || response.Connections["616265"][0] != "700001" {
		t.Fatalf("incorrect receive snapshot: %+v", response)
	}
	if endpoints := response.SIPConnections["616265"]; len(endpoints) != 1 || endpoints[0] != "phone-portal" {
		t.Fatalf("SIP connections missing from WebSocket snapshot: %+v", response)
	}
	allStarLinkReceiveStates.Lock()
	allStarLinkReceiveStates.byNode["616265"] = allStarLinkReceiveState{
		Server: amiServer, ObservedAt: time.Now().UTC(), SIPConnections: []string{},
	}
	allStarLinkReceiveStates.Unlock()
	if err := conn.SetReadDeadline(time.Now().Add(750 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data) != 0 || len(response.Servers) != 0 {
		t.Fatalf("receive snapshot did not turn off: %+v", response)
	}
	if endpoints := response.SIPConnections["616265"]; endpoints == nil || len(endpoints) != 0 {
		t.Fatalf("SIP disconnect missing from WebSocket snapshot: %+v", response)
	}
}

// TestReceiveActivityPollingAndPublishingIntervals verifica que los intervalos de sondeo y publicación de la actividad de recepción no excedan los 250 ms.
func TestReceiveActivityPollingAndPublishingIntervals(t *testing.T) {
	if liveActivityPollInterval > 250*time.Millisecond || liveActivityPublishInterval > 250*time.Millisecond {
		t.Fatal("COS/RX polling and publishing must not each add more than 250ms")
	}
}
