package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRechazaPeticionesDeOtroOrigen(t *testing.T) {
	srv := httptest.NewServer(nuevoServidor(nuevaBD(t)))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	pedir := func(metodo, ruta string, cab map[string]string) int {
		req, _ := http.NewRequest(metodo, srv.URL+ruta, strings.NewReader(`{}`))
		for k, v := range cab {
			req.Header.Set(k, v)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}

	casos := []struct {
		nombre string
		cab    map[string]string
		quiere bool // true = debe llegar a la aplicación
	}{
		{"sin cabeceras (curl)", nil, true},
		{"mismo origen", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://" + host}, true},
		{"otro sitio (Sec-Fetch-Site)", map[string]string{"Sec-Fetch-Site": "cross-site"}, false},
		{"otro subdominio", map[string]string{"Sec-Fetch-Site": "same-site"}, false},
		{"Origin ajeno", map[string]string{"Origin": "https://malo.example"}, false},
		{"Origin null", map[string]string{"Origin": "null"}, false},
	}
	for _, c := range casos {
		got := pedir("POST", "/api/config/token", c.cab)
		if c.quiere && got != http.StatusOK {
			t.Errorf("%s: esperaba 200, obtuve %d", c.nombre, got)
		}
		if !c.quiere && got != http.StatusForbidden {
			t.Errorf("%s: esperaba 403, obtuve %d", c.nombre, got)
		}
	}
	// Leer sigue permitido desde cualquier origen, y Apple Pay se protege con su clave, no con el origen.
	if got := pedir("GET", "/api/config", map[string]string{"Sec-Fetch-Site": "cross-site"}); got != http.StatusOK {
		t.Errorf("GET: esperaba 200, obtuve %d", got)
	}
	if got := pedir("POST", "/api/apple-pay", map[string]string{"Origin": "https://malo.example"}); got != http.StatusUnauthorized {
		t.Errorf("apple-pay sin clave: esperaba 401, obtuve %d", got)
	}
	if got := pedir("DELETE", "/api/movimientos/1", map[string]string{"Origin": "https://malo.example"}); got != http.StatusForbidden {
		t.Errorf("DELETE ajeno: esperaba 403, obtuve %d", got)
	}
}
