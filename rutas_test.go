package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// rutasEsperadas es el contrato HTTP de la app: si una ruta desaparece o cambia de método,
// esta lista lo detecta. Al añadir una ruta nueva, se añade aquí.
var rutasEsperadas = []struct{ metodo, ruta string }{
	{"GET", "/api/config"}, {"PUT", "/api/config"}, {"POST", "/api/config/token"},
	{"GET", "/api/cuentas"}, {"POST", "/api/cuentas"}, {"PUT", "/api/cuentas/1"}, {"DELETE", "/api/cuentas/1"},
	{"GET", "/api/categorias"}, {"POST", "/api/categorias"}, {"PUT", "/api/categorias/1"}, {"DELETE", "/api/categorias/1"},
	{"GET", "/api/palabras"}, {"POST", "/api/palabras"}, {"DELETE", "/api/palabras/1"},
	{"GET", "/api/movimientos"}, {"POST", "/api/movimientos"}, {"PUT", "/api/movimientos/1"}, {"DELETE", "/api/movimientos/1"},
	{"GET", "/api/sugerencias"}, {"POST", "/api/apple-pay"},
	{"GET", "/api/resumen"}, {"GET", "/api/exportar.csv"},
	{"GET", "/healthz"}, {"GET", "/"},
}

func TestTodasLasRutasEstanRegistradas(t *testing.T) {
	h := nuevoServidor(nuevaBD(t))
	for _, r := range rutasEsperadas {
		req := httptest.NewRequest(r.metodo, r.ruta, strings.NewReader("{}"))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		cuerpo := strings.TrimSpace(rec.Body.String())
		// El mux responde 404 "404 page not found" o 405 cuando la ruta o el método no existen;
		// cualquier otra respuesta (aunque sea un error de validación) viene de un manejador nuestro.
		if rec.Code == 405 || (rec.Code == 404 && cuerpo == "404 page not found") {
			t.Errorf("%s %s no está registrada (%d %q)", r.metodo, r.ruta, rec.Code, cuerpo)
		}
	}
}

func TestRutaDesconocidaDaNoEncontrado(t *testing.T) {
	h := nuevoServidor(nuevaBD(t))
	for _, r := range []struct{ metodo, ruta string }{
		{"GET", "/api/no-existe"}, {"PATCH", "/api/cuentas"}, {"POST", "/healthz"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(r.metodo, r.ruta, nil))
		if rec.Code != 404 && rec.Code != 405 {
			t.Errorf("%s %s debía dar 404 o 405, dio %d", r.metodo, r.ruta, rec.Code)
		}
	}
}

func TestLasRutasQueModificanPasanPorLaProteccionDeOrigen(t *testing.T) {
	h := nuevoServidor(nuevaBD(t))
	for _, r := range rutasEsperadas {
		if r.metodo == "GET" || r.ruta == "/api/apple-pay" {
			continue
		}
		req := httptest.NewRequest(r.metodo, r.ruta, strings.NewReader("{}"))
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Errorf("%s %s desde otro sitio debía dar 403, dio %d", r.metodo, r.ruta, rec.Code)
		}
	}
}
