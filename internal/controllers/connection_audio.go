package controllers

// Este archivo implementa la asociación de las conexiones con sus canales de audio.

import (
	"amerimon/internal/config"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

// ConnectionAudio representa el estado de audio de una conexión específica.
type ConnectionAudio struct {
	Available    bool   `json:"available"`
	Muted        *bool  `json:"muted"`
	ConnectionID string `json:"connection_id,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

// audioChannel representa un canal de audio con su nombre y ID únicos.
type audioChannel struct {
	name, id string
}

type audioConnectionTarget struct {
	host, port, local, remote string
}

// audioState almacena el estado de audio confirmado para cada canal de audio único, protegiendo el acceso concurrente mediante un mutex.
var audioState = struct {
	sync.Mutex
	confirmed map[string]bool
	targets   map[audioConnectionTarget]audioChannel
}{confirmed: make(map[string]bool), targets: make(map[audioConnectionTarget]audioChannel)}

func audioServerHost(host string) string {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return "loopback"
	}
	if ip != nil {
		return ip.String()
	}
	return host
}

func audioConnectionKey(host, port, id string) string {
	return net.JoinHostPort(audioServerHost(host), strings.TrimSpace(port)) + ":" + id
}

func mutedConnectionNodes(instance allmonInstance, channels *string) map[string]bool {
	audioState.Lock()
	defer audioState.Unlock()
	muted := make(map[string]bool)
	for target, channel := range audioState.targets {
		if audioServerHost(target.host) != audioServerHost(instance.Host) || target.port != instance.Port || target.local != instance.Node {
			continue
		}
		key := audioConnectionKey(target.host, target.port, channel.id)
		if channels != nil {
			found := false
			for _, line := range config.ParseAMIOutputToLines(*channels) {
				fields := strings.Split(line, "!")
				if fields[0] != channel.name {
					continue
				}
				for _, value := range fields[1:] {
					if value == channel.id {
						found = true
						break
					}
				}
			}
			if !found {
				delete(audioState.targets, target)
				delete(audioState.confirmed, key)
				continue
			}
		}
		if audioState.confirmed[key] {
			muted[target.remote] = true
		}
	}
	return muted
}

var safeAudioChannel = regexp.MustCompile(`^(IAX2|echolink|tlb)/[A-Za-z0-9_.:@/;-]+$`)
var errAudioUnsupported = errors.New("MuteAudio no está disponible; habilita res_mutestream y los permisos AMI necesarios en Asterisk")

// audioCommand ejecuta un comando AMI de audio en la instancia especificada y devuelve la respuesta o un error.
func audioCommand(instance allmonInstance, command string) (string, error) {
	return config.ExecuteAMICommand(instance.Host, instance.Port, instance.User, instance.Secret, command, 5*time.Second)
}

// supportsConnectionAudio verifica si la instancia especificada admite comandos de audio para conexiones.
func supportsConnectionAudio(instance allmonInstance) error {
	response, err := config.ExecuteAMIAudioAction(instance.Host, instance.Port, instance.User, instance.Secret, "", nil)
	if err != nil {
		return fmt.Errorf("no se pudo consultar el soporte de audio: %w", err)
	}
	for _, line := range strings.Split(response, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "MuteAudio:") {
			return nil
		}
	}
	return errAudioUnsupported
}

// findConnectionAudioChannel busca el canal de audio asociado a una conexión específica en la instancia y devuelve sus detalles si se encuentra un canal único y seguro.
func findConnectionAudioChannel(instance allmonInstance, remote string, channels string) (audioChannel, error) {
	var matches []audioChannel
	for _, line := range config.ParseAMIOutputToLines(channels) {
		fields := strings.Split(line, "!")
		if len(fields) < 8 || !safeAudioChannel.MatchString(fields[0]) || fields[5] != "Rpt" {
			continue
		}
		iaxrpt := strings.HasPrefix(fields[0], "IAX2/") && !isNumericNode(remote) &&
			fields[6] == instance.Node+",X"
		if !iaxrpt && fields[2] != remote && !(fields[2] == instance.Node && fields[7] == remote) {
			continue
		}
		detail, err := audioCommand(instance, "core show channel "+fields[0])
		if err != nil {
			return audioChannel{}, err
		}
		values := make(map[string]string)
		for _, line := range config.ParseAMIOutputToLines(detail) {
			if strings.TrimSpace(line) == "-- Streams --" {
				break
			}
			key, value, found := strings.Cut(strings.TrimSpace(line), ":")
			if found {
				key = strings.TrimSpace(key)
				if _, exists := values[key]; !exists {
					values[key] = strings.TrimSpace(value)
				}
			}
		}
		outgoing := values["Extension"] == remote && values["Connected Line ID"] == instance.Node
		incoming := values["Extension"] == instance.Node && values["Caller ID"] == remote
		iaxrpt = iaxrpt && values["Application"] == "Rpt" &&
			values["Data"] == fields[6] && values["Caller ID Name"] == remote
		if values["Name"] == fields[0] && values["UniqueID"] != "" && (outgoing || incoming || iaxrpt) {
			matches = append(matches, audioChannel{name: fields[0], id: values["UniqueID"]})
		}
	}
	if len(matches) != 1 {
		return audioChannel{}, fmt.Errorf("no se identificó un canal único y seguro para el nodo %s del servidor %s", remote, instance.Node)
	}
	return matches[0], nil
}

// addConnectionAudioStates agrega el estado de audio a cada nodo de la lista, verificando el soporte de audio y buscando los canales de audio asociados.
func addConnectionAudioStates(nodes []AllStarLinkNode, instance allmonInstance) string {
	err := supportsConnectionAudio(instance)
	support := "available"
	if errors.Is(err, errAudioUnsupported) {
		support = "unavailable"
	} else if err != nil {
		support = "unknown"
	}
	eligible := false
	for _, node := range nodes {
		if node.NodoLocal == instance.Node && !strings.EqualFold(node.Protocolo, "sip") && !strings.EqualFold(node.Categoria, "sip") {
			eligible = true
			break
		}
	}
	if !eligible {
		if err != nil {
			log.Printf("audio: soporte no disponible local=%s: %v", instance.Node, err)
		}
		return support
	}
	channels := ""
	if err == nil {
		channels, err = audioCommand(instance, "core show channels concise")
	}
	for i := range nodes {
		node := &nodes[i]
		if node.NodoLocal != instance.Node || strings.EqualFold(node.Protocolo, "sip") || strings.EqualFold(node.Categoria, "sip") {
			continue
		}
		state := &ConnectionAudio{}
		node.Audio = state
		if err != nil {
			state.Reason = err.Error()
			continue
		}
		channel, channelErr := findConnectionAudioChannel(instance, node.Nodo, channels)
		if channelErr != nil {
			state.Reason = channelErr.Error()
			continue
		}
		state.Available = true
		state.ConnectionID = channel.id
		audioState.Lock()
		value, known := audioState.confirmed[audioConnectionKey(instance.Host, instance.Port, channel.id)]
		audioState.Unlock()
		if known {
			state.Muted = &value
		}
	}
	if err != nil {
		log.Printf("audio: soporte no disponible local=%s: %v", instance.Node, err)
	}
	return support
}

// SetConnectionAudio maneja la solicitud para establecer el estado de audio de una conexión específica, verificando permisos y actualizando el estado de audio.
func SetConnectionAudio(c echo.Context) error {
	var request struct {
		LocalNode    string `json:"local_node"`
		RemoteNode   string `json:"remote_node"`
		ConnectionID string `json:"connection_id"`
		Muted        *bool  `json:"muted"`
	}
	if err := c.Bind(&request); err != nil || request.Muted == nil || !isNumericNode(request.LocalNode) ||
		!isValidRemoteNodeID(request.RemoteNode) || allStarLinkNodeCategory(request.RemoteNode) == "sip" || request.ConnectionID == "" {
		return c.JSON(http.StatusBadRequest, echo.Map{"status": "error", "message": "Solicitud de audio inválida."})
	}
	primary, err := newPrimaryNodeControl().primary()
	if err != nil {
		return primaryNodeError("No se pudo identificar el servidor principal", err)
	}
	var instance allmonInstance
	if request.LocalNode == primary {
		instance, err = resolveAudioPrimaryInstance(primary)
	} else {
		var configured bool
		instance, configured, err = findAllmonInstance(request.LocalNode)
		if err == nil && !configured {
			var instances []allmonInstance
			instances, err = reconcileLocalAllmonInstances(nil)
			for _, candidate := range instances {
				if candidate.Node == request.LocalNode {
					instance = candidate
					break
				}
			}
		}
	}
	if err != nil {
		log.Printf("audio: no se pudo resolver el servidor local=%s: %v", request.LocalNode, err)
		return c.JSON(http.StatusServiceUnavailable, echo.Map{"status": "error", "message": "No se pudo resolver el servidor de audio."})
	}
	if instance.Node == "" {
		return c.JSON(http.StatusNotFound, echo.Map{"status": "error", "message": "El servidor de audio no está configurado."})
	}
	started := time.Now()
	fail := func(err error) error {
		log.Printf("audio: operación falló local=%s remoto=%s: %v", request.LocalNode, request.RemoteNode, err)
		recordAsteriskOperation(c.Request().Context(), "mute_audio", request.LocalNode, request.RemoteNode, "", false, "MuteAudio Direction=in", "error", err.Error(), started)
		return c.JSON(http.StatusBadGateway, echo.Map{"status": "error", "message": err.Error()})
	}
	if err := supportsConnectionAudio(instance); err != nil {
		return fail(err)
	}
	xstat, err := config.ExecuteAMIRptStatus(instance.Host, instance.Port, instance.User, instance.Secret, request.LocalNode, "XStat", 5*time.Second)
	if err != nil {
		return fail(err)
	}
	if !hasEstablishedRPTConnection(xstat, request.RemoteNode) {
		return c.JSON(http.StatusConflict, echo.Map{"status": "error", "message": "El nodo ya no tiene un enlace establecido. Actualiza el monitor."})
	}
	channels, err := audioCommand(instance, "core show channels concise")
	if err != nil {
		return fail(err)
	}
	channel, err := findConnectionAudioChannel(instance, request.RemoteNode, channels)
	if err != nil {
		return fail(err)
	}
	if channel.id != request.ConnectionID {
		return c.JSON(http.StatusConflict, echo.Map{"status": "error", "message": "La conexión cambió. Actualiza el monitor antes de modificar el audio."})
	}
	audioState.Lock()
	defer audioState.Unlock()
	key := audioConnectionKey(instance.Host, instance.Port, channel.id)
	target := audioConnectionTarget{instance.Host, instance.Port, instance.Node, request.RemoteNode}
	if _, err := config.ExecuteAMIAudioAction(instance.Host, instance.Port, instance.User, instance.Secret, channel.name, request.Muted); err != nil {
		delete(audioState.confirmed, key)
		delete(audioState.targets, target)
		markAllStarLinkConnectionsChanged(request.LocalNode)
		return fail(err)
	}
	audioState.confirmed[key] = *request.Muted
	audioState.targets[target] = channel
	markAllStarLinkConnectionsChanged(request.LocalNode)
	recordAsteriskOperation(c.Request().Context(), "mute_audio", request.LocalNode, request.RemoteNode, "", false, "MuteAudio Direction=in", "success", fmt.Sprintf("muted=%t", *request.Muted), started)
	return c.JSON(http.StatusOK, echo.Map{"status": "success", "data": ConnectionAudio{
		Available: true, Muted: request.Muted, ConnectionID: channel.id,
	}})
}
