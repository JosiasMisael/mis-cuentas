package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestServidorTieneTiemposMaximos(t *testing.T) {
	srv := nuevoServidorHTTP(":0", http.NotFoundHandler())
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Errorf("faltan tiempos máximos: %+v", srv)
	}
}

func TestServirTerminaAlCancelarElContexto(t *testing.T) {
	srv := nuevoServidorHTTP("127.0.0.1:0", http.NotFoundHandler())
	ctx, cancelar := context.WithCancel(context.Background())
	hecho := make(chan error, 1)
	go func() { hecho <- servir(ctx, srv) }()
	time.Sleep(100 * time.Millisecond) // deja que empiece a escuchar
	cancelar()
	select {
	case err := <-hecho:
		if err != nil {
			t.Errorf("el cierre ordenado no debe dar error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("servir no terminó tras cancelar el contexto")
	}
}

func TestServirDevuelveElErrorDeArranque(t *testing.T) {
	srv := nuevoServidorHTTP("direccion-invalida", http.NotFoundHandler())
	if err := servir(context.Background(), srv); err == nil {
		t.Error("una dirección inválida debe devolver error")
	}
}

func TestSalud(t *testing.T) {
	s := nuevaBD(t)
	srv := httptest.NewServer(nuevoServidor(s))
	defer srv.Close()

	r := llamar(t, "GET", srv.URL+"/healthz", "", nil)
	if r.StatusCode != 200 || !strings.Contains(string(r.Cuerpo), `"ok"`) {
		t.Fatalf("con la base viva: %d %s", r.StatusCode, r.Cuerpo)
	}
	// Con la base cerrada la app no puede trabajar: debe avisarlo con 503, sin exponer detalles.
	if err := s.Cerrar(); err != nil {
		t.Fatal(err)
	}
	r = llamar(t, "GET", srv.URL+"/healthz", "", nil)
	if r.StatusCode != 503 || strings.Contains(string(r.Cuerpo), "closed") {
		t.Fatalf("con la base cerrada: %d %s", r.StatusCode, r.Cuerpo)
	}
}

func TestPingRespetaElContexto(t *testing.T) {
	s := nuevaBD(t)
	if err := s.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	cancelado, cancelar := context.WithCancel(context.Background())
	cancelar()
	if err := s.Ping(cancelado); err == nil {
		t.Error("con el contexto cancelado, Ping debe fallar")
	}
}
