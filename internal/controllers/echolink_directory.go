package controllers

// Paquete que maneja el directorio de nodos EchoLink, incluyendo la lectura, actualización y programación de descargas periódicas.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"amerimon/internal/config"
)

// echoLinkDirectoryPath devuelve la ruta del archivo JSON que contiene el directorio de nodos EchoLink.
func echoLinkDirectoryPath() string {
	if config.App.DBPath != "" {
		return filepath.Join(filepath.Dir(config.App.DBPath), "echolink_nodes.json")
	}
	return "/var/lib/amerimon/echolink_nodes.json"
}

// readEchoLinkDirectory lee el archivo JSON del directorio EchoLink y devuelve un mapa de entradas válidas, validando su contenido.
func readEchoLinkDirectory(path string) (map[string]AstDBEntry, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const maxBytes = 16 * 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes || !utf8.Valid(data) {
		return nil, errors.New("tamaño o codificación inválidos en el directorio EchoLink")
	}
	var rows []struct {
		Node     json.Number `json:"nodo"`
		Callsign string      `json:"indicativo"`
		Location string      `json:"ubicacion"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("JSON EchoLink inválido: %w", err)
	}
	if len(rows) == 0 {
		return nil, errors.New("directorio EchoLink vacío")
	}
	entries := make(map[string]AstDBEntry, len(rows))
	for _, row := range rows {
		destination, err := echoLinkDestination(row.Node.String())
		callsign := strings.ToUpper(strings.TrimSpace(row.Callsign))
		if err != nil || len(row.Node.String()) > 6 || callsign == "" || len(callsign) > 64 ||
			strings.ContainsAny(callsign+row.Location, "\r\n\x00") {
			return nil, errors.New("entrada inválida en el directorio EchoLink")
		}
		number := strings.TrimLeft(row.Node.String(), "0")
		entries[number] = AstDBEntry{
			Nodo: destination, Callsign: callsign, Descripcion: "EchoLink", Ubicacion: strings.TrimSpace(row.Location),
		}
	}
	return entries, nil
}

// refreshEchoLinkDirectory publica solo descargas válidas, sin reemplazar el último archivo útil ante errores.
func refreshEchoLinkDirectory(ctx context.Context, path, script string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(path), ".echolink-download-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	download := filepath.Join(dir, "echolink_nodes.json")
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "bash", script, download)
	// La cancelación debe detener también curl y awk, no solo el shell que los lanzó.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = time.Second
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("descargar directorio EchoLink: %w: %s", err, strings.TrimSpace(string(output)))
	}
	entries, err := readEchoLinkDirectory(download)
	if err != nil {
		return err
	}
	if err := os.Rename(download, path); err != nil {
		return err
	}
	log.Printf("echolink: directorio actualizado con %d estaciones", len(entries))
	return nil
}

// echoLinkDirectoryScript devuelve la ruta del script que descarga los datos del directorio EchoLink, buscando en ubicaciones predeterminadas.
func echoLinkDirectoryScript() (string, error) {
	for _, path := range []string{"/usr/lib/amerimon/get_echolink_data.sh", "scripts/get_echolink_data.sh"} {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "", errors.New("no se encontró get_echolink_data.sh")
}

// StartEchoLinkDirectoryScheduler inicia un programador que actualiza periódicamente el directorio de nodos EchoLink, manejando errores y reintentos.
func StartEchoLinkDirectoryScheduler(ctx context.Context) <-chan struct{} {
	return startEchoLinkDirectoryScheduler(ctx, 15*time.Minute, func(ctx context.Context) error {
		path := echoLinkDirectoryPath()
		if err := backfillEchoLinkFavoritoNames(ctx, path); err != nil && !errors.Is(err, os.ErrNotExist) && ctx.Err() == nil {
			log.Printf("favoritos: no se pudieron completar los nombres EchoLink guardados: %v", err)
		}
		script, err := echoLinkDirectoryScript()
		if err != nil {
			return err
		}
		if err := refreshEchoLinkDirectory(ctx, path, script); err != nil {
			return err
		}
		if err := backfillEchoLinkFavoritoNames(ctx, path); err != nil {
			return fmt.Errorf("completar nombres de favoritos EchoLink: %w", err)
		}
		return nil
	})
}

// startEchoLinkDirectoryScheduler inicia un programador interno que ejecuta la función de actualización proporcionada a intervalos regulares, manejando el contexto de cancelación y los errores.
func startEchoLinkDirectoryScheduler(ctx context.Context, interval time.Duration, refresh func(context.Context) error) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			if err := refresh(ctx); err != nil && ctx.Err() == nil {
				log.Printf("echolink: no se pudo completar la actualización: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return done
}
