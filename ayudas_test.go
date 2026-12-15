package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// respuestaHTTP es una respuesta ya leída por completo y con el cuerpo cerrado.
type respuestaHTTP struct {
	StatusCode int
	Header     http.Header
	Cuerpo     []byte
}

func (r respuestaHTTP) json(t *testing.T, destino any) {
	t.Helper()
	if err := json.Unmarshal(r.Cuerpo, destino); err != nil {
		t.Fatalf("la respuesta no es JSON válido (%d): %q", r.StatusCode, r.Cuerpo)
	}
}

// llamar hace una petición HTTP de prueba, lee el cuerpo y lo cierra.
func llamar(t *testing.T, metodo, url, cuerpo string, cabeceras map[string]string) respuestaHTTP {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), metodo, url, strings.NewReader(cuerpo))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range cabeceras {
		req.Header.Set(k, v)
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return respuestaHTTP{StatusCode: r.StatusCode, Header: r.Header, Cuerpo: b}
}

// sqlOpenParaPrueba abre una base SQLite cualquiera (sin el esquema de la app).
func sqlOpenParaPrueba(ruta string) (*sql.DB, error) { return sql.Open("sqlite", "file:"+ruta) }

func writeFile(ruta string) error { return os.WriteFile(ruta, []byte("x"), 0o600) }
