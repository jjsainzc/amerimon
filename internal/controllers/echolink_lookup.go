package controllers

// Paquete controllers maneja la búsqueda y validación de nodos EchoLink a través de la interfaz web de EchoLink.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// Constantes y variables para la búsqueda de nodos EchoLink a través de la interfaz web.
const echoLinkLookupURL = "https://www.echolink.org/validation/node_lookup.jsp"
const echoLinkLookupMaxBytes = 1024 * 1024

// Cliente HTTP utilizado para realizar las solicitudes a la interfaz web de EchoLink.
var echoLinkLookupClient = &http.Client{
	Timeout: 12 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.Host != "www.echolink.org" {
			return errors.New("redirección EchoLink no permitida")
		}
		return nil
	},
}

// echoLinkLookup realiza una búsqueda de nodos EchoLink utilizando la interfaz web y devuelve las entradas encontradas.
func echoLinkLookup(ctx context.Context, query string) ([]AstDBEntry, error) {
	return lookupEchoLink(ctx, echoLinkLookupClient, echoLinkLookupURL, query)
}

// lookupEchoLink realiza la búsqueda de nodos EchoLink en la URL proporcionada utilizando el cliente HTTP dado y devuelve las entradas encontradas.
func lookupEchoLink(ctx context.Context, client *http.Client, address, query string) ([]AstDBEntry, error) {
	getPage := func(method string, body io.Reader) (*html.Node, error) {
		req, err := http.NewRequestWithContext(ctx, method, address, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0")
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("EchoLink respondió HTTP %d", resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, echoLinkLookupMaxBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > echoLinkLookupMaxBytes {
			return nil, errors.New("respuesta EchoLink demasiado grande")
		}
		return html.Parse(strings.NewReader(string(data)))
	}

	page, err := getPage(http.MethodGet, nil)
	if err != nil {
		return nil, err
	}
	var field string
	walkHTML(page, func(node *html.Node) {
		if field != "" || node.Type != html.ElementNode || node.Data != "input" {
			return
		}
		var inputType, name string
		for _, attr := range node.Attr {
			if attr.Key == "type" {
				inputType = attr.Val
			} else if attr.Key == "name" {
				name = attr.Val
			}
		}
		if strings.EqualFold(inputType, "text") && name != "" {
			field = name
		}
	})
	if field == "" {
		return nil, errors.New("formulario de búsqueda EchoLink inválido")
	}
	if number, ok := echoLinkDirectoryNumber(query); ok {
		query = number
	}
	page, err = getPage(http.MethodPost, strings.NewReader(url.Values{field: {query}}.Encode()))
	if err != nil {
		return nil, err
	}
	entries := make([]AstDBEntry, 0)
	foundTable, invalidRows, noMatch := false, false, false
	walkHTML(page, func(node *html.Node) {
		if node.Type != html.ElementNode {
			return
		}
		if node.Data == "p" && strings.Contains(strings.ToLower(htmlText(node)), "we found no match in our system for") {
			noMatch = true
		}
		if node.Data != "table" {
			return
		}
		var rows [][]string
		walkHTML(node, func(row *html.Node) {
			if row.Type != html.ElementNode || row.Data != "tr" {
				return
			}
			var cells []string
			for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type == html.ElementNode && (cell.Data == "td" || cell.Data == "th") {
					cells = append(cells, strings.TrimSpace(htmlText(cell)))
				}
			}
			rows = append(rows, cells)
		})
		if len(rows) == 0 || len(rows[0]) != 2 || !strings.EqualFold(rows[0][0], "Callsign") || !strings.EqualFold(rows[0][1], "Node Number") {
			return
		}
		foundTable = true
		for _, row := range rows[1:] {
			if len(row) != 2 || row[0] == "" || len(row[0]) > 64 || strings.ContainsAny(row[0], "\r\n\x00") || len(row[1]) > 6 {
				invalidRows = true
				continue
			}
			destination, err := echoLinkDestination(row[1])
			if err != nil {
				invalidRows = true
				continue
			}
			entries = append(entries, AstDBEntry{Nodo: destination, Callsign: strings.ToUpper(row[0]), Descripcion: "EchoLink"})
		}
	})
	if invalidRows || (!foundTable && !noMatch) || (foundTable && len(entries) == 0) {
		return nil, errors.New("respuesta de búsqueda EchoLink inválida")
	}
	return entries, nil
}

// walkHTML recorre el árbol HTML de manera recursiva, aplicando la función visit a cada nodo.
func walkHTML(node *html.Node, visit func(*html.Node)) {
	visit(node)
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		walkHTML(child, visit)
	}
}

// htmlText extrae y devuelve todo el texto contenido dentro de un nodo HTML, concatenando los nodos de texto hijos.
func htmlText(node *html.Node) string {
	var text strings.Builder
	walkHTML(node, func(child *html.Node) {
		if child.Type == html.TextNode {
			text.WriteString(child.Data)
		}
	})
	return text.String()
}
