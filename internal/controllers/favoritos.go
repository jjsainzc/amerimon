package controllers

// Este archivo implementa la consulta, búsqueda y administración de nodos favoritos.

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"amerimon/internal/config"

	"github.com/labstack/echo/v4"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Mismo formato que acepta el campo "nodo remoto" de la conexión.
var reFavoritoNumero = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,31}$`)

type favorito struct {
	ID               int64  `json:"id"`
	Numero           string `json:"numero"`
	Descripcion      string `json:"descripcion"`
	DescripcionDB    string `json:"descripcion_astdb,omitempty"`
	EchoLinkCallsign string `json:"echolink_callsign,omitempty"`
}

// astdbTexto arma "indicativo descripción ubicación", igual que la información del monitor.
func astdbTexto(e AstDBEntry) string {
	parts := make([]string, 0, 3)
	for _, p := range []string{e.Callsign, e.Descripcion, e.Ubicacion} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " ")
}

// astdbEntries carga el archivo AstDB configurado y devuelve nil si la ruta falta o no puede leerse.
func astdbEntries() map[string]AstDBEntry {
	path := strings.TrimSpace(config.App.Sources.AstDBPath)
	if path == "" {
		return nil
	}
	entries, err := readAstDBEntries(path)
	if err != nil {
		return nil
	}
	return entries
}

func readEchoLinkFavoritos(command func(string) (string, error)) (map[string]AstDBEntry, error) {
	entries := make(map[string]AstDBEntry)
	control := echoLinkConfigControl{primary: primaryNodeControl{ami: command}}
	_, running, err := control.moduleState()
	if err != nil {
		return nil, fmt.Errorf("consultar el módulo EchoLink: %w", err)
	}
	if !running {
		return entries, nil
	}
	raw, err := command("echolink dbdump")
	if err != nil {
		return nil, fmt.Errorf("consultar el directorio EchoLink: %w", err)
	}
	lines := config.ParseAMIOutputToLines(raw)
	hasOutput := false
	for _, line := range lines {
		if strings.TrimSpace(line) == "Output:" {
			continue
		}
		hasOutput = true
		fields := strings.Split(line, "|")
		if len(fields) != 3 {
			continue
		}
		number := strings.TrimSpace(fields[0])
		callsign := strings.TrimSpace(fields[1])
		ip := strings.TrimSpace(fields[2])
		if !isNumericNode(number) || callsign == "" || net.ParseIP(ip) == nil {
			continue
		}
		node, err := echoLinkDestination(number)
		if err != nil {
			continue
		}
		entries[node] = AstDBEntry{Nodo: node, Callsign: callsign, Descripcion: "EchoLink", Ubicacion: ip}
	}
	if len(entries) == 0 && hasOutput {
		return nil, fmt.Errorf("echolink dbdump no devolvió registros válidos")
	}
	return entries, nil
}

// echoLinkDestination convierte el número de EchoLink en el destino de siete dígitos de app_rpt.
func echoLinkDestination(number string) (string, error) {
	number = strings.TrimSpace(number)
	if len(number) == 7 && number[0] == '3' && isNumericNode(number) && number != "3000000" {
		return number, nil
	}
	if len(number) == 0 || len(number) > 6 || !isNumericNode(number) {
		return "", fmt.Errorf("Introduce un número EchoLink de 1 a 6 dígitos")
	}
	n, err := strconv.Atoi(number)
	if err != nil || n <= 0 {
		return "", fmt.Errorf("El número EchoLink debe ser mayor que cero")
	}
	return fmt.Sprintf("3%06d", n), nil
}

func echoLinkDirectoryNumber(destination string) (string, bool) {
	if len(destination) != 7 || destination[0] != '3' {
		return "", false
	}
	if _, err := echoLinkDestination(destination); err != nil {
		return "", false
	}
	return strings.TrimLeft(destination[1:], "0"), true
}

func echoLinkFavoritos() map[string]AstDBEntry {
	// La AMI global corresponde al servidor principal, no a los Allmon remotos.
	entries, err := readEchoLinkFavoritos(newPrimaryNodeControl().ami)
	if err != nil {
		log.Printf("favoritos: directorio EchoLink nativo no disponible; se consultará el JSON: %v", err)
	}
	cached, cacheErr := readEchoLinkDirectory(echoLinkDirectoryPath())
	if cacheErr != nil {
		log.Printf("favoritos: directorio EchoLink de respaldo no disponible: %v", cacheErr)
		return entries
	}
	if entries == nil {
		entries = make(map[string]AstDBEntry)
	}
	for _, entry := range cached {
		if _, exists := entries[entry.Nodo]; !exists {
			entries[entry.Nodo] = entry
		}
	}
	return entries
}

func favoritoEntries() map[string]AstDBEntry {
	entries := astdbEntries()
	if entries == nil {
		entries = make(map[string]AstDBEntry)
	}
	for node, entry := range echoLinkFavoritos() {
		if _, exists := entries[node]; !exists {
			entries[node] = entry
		}
	}
	return entries
}

func backfillEchoLinkFavoritoNames(ctx context.Context, path string) error {
	entries, err := readEchoLinkDirectory(path)
	if err != nil {
		return err
	}
	rows, err := config.App.DB.QueryContext(ctx,
		`SELECT id, numero FROM favoritos WHERE TRIM(descripcion) = '' AND TRIM(descripcion_echolink) = ''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var updates []favorito
	for rows.Next() {
		var f favorito
		if err := rows.Scan(&f.ID, &f.Numero); err != nil {
			return err
		}
		number, isEchoLink := echoLinkDirectoryNumber(f.Numero)
		if !isEchoLink {
			continue
		}
		if entry, ok := entries[number]; ok {
			f.DescripcionDB = astdbTexto(entry)
			updates = append(updates, f)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, f := range updates {
		if _, err := config.App.DB.ExecContext(ctx,
			`UPDATE favoritos SET descripcion_echolink = ? WHERE id = ? AND numero = ?
			 AND TRIM(descripcion) = '' AND TRIM(descripcion_echolink) = ''`,
			f.DescripcionDB, f.ID, f.Numero); err != nil {
			return err
		}
	}
	return nil
}

// leerFavorito enlaza, normaliza y valida el favorito solicitado; devuelve errores HTTP ante datos inválidos.
func leerFavorito(c echo.Context) (favorito, error) {
	var f favorito
	if err := c.Bind(&f); err != nil {
		return f, apiError(http.StatusBadRequest, "Solicitud inválida")
	}
	f.Numero, f.Descripcion = strings.TrimSpace(f.Numero), strings.TrimSpace(f.Descripcion)
	if !reFavoritoNumero.MatchString(f.Numero) {
		return f, apiError(http.StatusBadRequest, "El número del nodo no es válido")
	}
	if len(f.Descripcion) > 120 {
		return f, apiError(http.StatusBadRequest, "La descripción admite hasta 120 caracteres")
	}
	f.EchoLinkCallsign = strings.TrimSpace(f.EchoLinkCallsign)
	if f.EchoLinkCallsign != "" {
		if _, ok := echoLinkDirectoryNumber(f.Numero); !ok || len(f.EchoLinkCallsign) > 64 ||
			strings.IndexFunc(f.EchoLinkCallsign, unicode.IsControl) >= 0 {
			return f, apiError(http.StatusBadRequest, "El indicativo EchoLink no es válido")
		}
		f.EchoLinkCallsign = strings.ToUpper(f.EchoLinkCallsign)
	}
	return f, nil
}

// errFavorito traduce conflictos de unicidad a HTTP 409 y otros errores SQL a HTTP 500.
func errFavorito(err error) error {
	if se, ok := err.(*sqlite.Error); ok && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return apiError(http.StatusConflict, "Ese número ya está en favoritos")
	}
	return apiError(http.StatusInternalServerError, "Error de base de datos")
}

// ListFavoritos devuelve los nodos favoritos ordenados por descripción.
func ListFavoritos(c echo.Context) error {
	rows, err := config.App.DB.QueryContext(c.Request().Context(),
		`SELECT id, numero, descripcion, descripcion_echolink FROM favoritos ORDER BY descripcion COLLATE NOCASE, numero`)
	if err != nil {
		return errFavorito(err)
	}
	defer rows.Close()
	entries := favoritoEntries()
	items := []favorito{}
	var updates []favorito
	for rows.Next() {
		var f favorito
		if err := rows.Scan(&f.ID, &f.Numero, &f.Descripcion, &f.DescripcionDB); err != nil {
			return errFavorito(err)
		}
		if e, ok := entries[f.Numero]; ok {
			previous := f.DescripcionDB
			f.DescripcionDB = astdbTexto(e)
			if e.Descripcion == "EchoLink" && f.DescripcionDB != previous {
				updates = append(updates, f)
			}
		}
		items = append(items, f)
	}
	if err := rows.Err(); err != nil {
		return errFavorito(err)
	}
	// SQLite usa una sola conexión; liberar la lectura antes de guardar nombres.
	if err := rows.Close(); err != nil {
		return errFavorito(err)
	}
	for _, f := range updates {
		if _, err := config.App.DB.ExecContext(c.Request().Context(),
			`UPDATE favoritos SET descripcion_echolink = ? WHERE id = ? AND numero = ?`,
			f.DescripcionDB, f.ID, f.Numero); err != nil {
			return errFavorito(err)
		}
	}
	return c.JSON(http.StatusOK, items)
}

// BuscarAstdbFavorito busca destinos en AstDB y en el directorio EchoLink del principal.
func BuscarAstdbFavorito(c echo.Context) error {
	return buscarAstdbFavorito(c, echoLinkLookup)
}

func buscarAstdbFavorito(c echo.Context, lookup func(context.Context, string) ([]AstDBEntry, error)) error {
	query := strings.TrimSpace(c.QueryParam("q"))
	if query == "" || len(query) > 120 || strings.ContainsAny(query, "\r\n\x00") {
		return apiError(http.StatusBadRequest, "Introduce un texto válido para buscar")
	}
	path := strings.TrimSpace(config.App.Sources.AstDBPath)
	if path == "" {
		return apiError(http.StatusInternalServerError, "La ruta de astdb.txt no está configurada")
	}
	entries, err := readAstDBEntries(path)
	if err != nil {
		return apiError(http.StatusInternalServerError, "No se pudo leer el archivo astdb.txt")
	}
	for node, entry := range echoLinkFavoritos() {
		if _, exists := entries[node]; !exists {
			entries[node] = entry
		}
	}
	results := coincidenciasFavorito(entries, query)
	if len(results) == 0 {
		results, err = lookup(c.Request().Context(), query)
		if err != nil {
			log.Printf("favoritos: búsqueda pública EchoLink falló: %v", err)
			return apiError(http.StatusBadGateway, "No se pudo consultar la búsqueda pública de EchoLink")
		}
		sort.Slice(results, func(i, j int) bool { return results[i].Nodo < results[j].Nodo })
	}
	return c.JSON(http.StatusOK, results)
}

func buscarCoincidenciasAstDB(path, query string) ([]AstDBEntry, error) {
	entries, err := readAstDBEntries(path)
	if err != nil {
		return nil, err
	}
	return coincidenciasFavorito(entries, query), nil
}

func coincidenciasFavorito(entries map[string]AstDBEntry, query string) []AstDBEntry {
	needle := strings.ToLower(query)
	results := make([]AstDBEntry, 0)
	for _, entry := range entries {
		if strings.Contains(strings.ToLower(entry.Nodo), needle) ||
			strings.Contains(strings.ToLower(entry.Callsign), needle) ||
			strings.Contains(strings.ToLower(entry.Descripcion), needle) ||
			strings.Contains(strings.ToLower(entry.Ubicacion), needle) {
			results = append(results, entry)
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Nodo < results[j].Nodo })
	return results
}

// AstdbFavorito devuelve la descripción de AstDB o EchoLink para sugerirla al crear un favorito.
func AstdbFavorito(c echo.Context) error {
	numero := strings.TrimSpace(c.Param("numero"))
	if !reFavoritoNumero.MatchString(numero) {
		return apiError(http.StatusBadRequest, "El número del nodo no es válido")
	}
	desc := ""
	if e, ok := favoritoEntries()[numero]; ok {
		desc = astdbTexto(e)
	}
	return c.JSON(http.StatusOK, echo.Map{"status": "ok", "descripcion": desc})
}

// CreateFavorito valida y agrega un favorito, y devuelve el registro creado con su identificador.
func CreateFavorito(c echo.Context) error {
	f, err := leerFavorito(c)
	if err != nil {
		return err
	}
	autoDescription := ""
	if f.EchoLinkCallsign != "" {
		autoDescription = f.EchoLinkCallsign + " EchoLink"
	}
	res, err := config.App.DB.ExecContext(c.Request().Context(),
		`INSERT INTO favoritos (numero, descripcion, descripcion_echolink) VALUES (?, ?, ?)`, f.Numero, f.Descripcion, autoDescription)
	if err != nil {
		return errFavorito(err)
	}
	f.ID, _ = res.LastInsertId()
	return c.JSON(http.StatusCreated, f)
}

// UpdateFavorito valida y actualiza el favorito indicado, o devuelve 404 si no existe.
func UpdateFavorito(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return apiError(http.StatusBadRequest, "Id inválido")
	}
	f, err := leerFavorito(c)
	if err != nil {
		return err
	}
	autoDescription := ""
	if f.EchoLinkCallsign != "" {
		autoDescription = f.EchoLinkCallsign + " EchoLink"
	}
	res, err := config.App.DB.ExecContext(c.Request().Context(),
		`UPDATE favoritos SET numero = ?, descripcion = ?,
		 descripcion_echolink = CASE WHEN numero = ? AND descripcion_echolink != '' THEN descripcion_echolink
		   WHEN ? != '' THEN ? ELSE '' END WHERE id = ?`,
		f.Numero, f.Descripcion, f.Numero, autoDescription, autoDescription, id)
	if err != nil {
		return errFavorito(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apiError(http.StatusNotFound, "Favorito no encontrado")
	}
	f.ID = id
	return c.JSON(http.StatusOK, f)
}

// DeleteFavorito elimina el favorito indicado y devuelve 404 si no existe.
func DeleteFavorito(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return apiError(http.StatusBadRequest, "Id inválido")
	}
	res, err := config.App.DB.ExecContext(c.Request().Context(), `DELETE FROM favoritos WHERE id = ?`, id)
	if err != nil {
		return errFavorito(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apiError(http.StatusNotFound, "Favorito no encontrado")
	}
	return c.NoContent(http.StatusNoContent)
}
