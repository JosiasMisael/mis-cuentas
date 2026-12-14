package main

import (
	"context"
	"net/http"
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
