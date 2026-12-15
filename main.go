package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run arranca la aplicación y devuelve al terminar, para que los defer (cerrar la base) sí se ejecuten.
func run() error {
	ruta := os.Getenv("DB_PATH")
	if ruta == "" {
		ruta = "data/cuentas.db"
	}
	if err := os.MkdirAll(filepath.Dir(ruta), 0o750); err != nil { //nolint:gosec // DB_PATH la define el operador, no el usuario de la web
		return err
	}
	tarjetas, err := cargarTarjetas(os.Getenv("TARJETAS_FILE"))
	if err != nil {
		return err
	}
	s, err := Abrir(ruta, tarjetas)
	if err != nil {
		return err
	}
	defer func() {
		if err := s.Cerrar(); err != nil {
			log.Println("error al cerrar la base de datos:", err)
		}
	}()

	puerto := os.Getenv("PORT")
	if puerto == "" {
		puerto = "8080"
	}
	if err := s.PrepararToken(os.Getenv("API_TOKEN")); err != nil {
		return err
	}
	cfgRespaldo, err := leerConfigRespaldo(ruta, os.Getenv)
	if err != nil {
		return err
	}
	srv := nuevoServidorHTTP(":"+puerto, nuevoServidor(s))
	log.Printf("Escuchando en http://localhost%s (base de datos: %q)", srv.Addr, ruta) //nolint:gosec // valores de configuración del operador, citados con %q
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()
	esperarRespaldos := iniciarRespaldos(ctx, s, cfgRespaldo)
	errServir := servir(ctx, srv)
	// Pase lo que pase con el servidor, se cancela y se espera a que un respaldo en curso termine
	// antes de que el defer de arriba cierre la base.
	parar()
	esperarRespaldos()
	return errServir
}

// cargarTarjetas lee un archivo JSON opcional con tarjetas para importarlas la primera vez
// (por defecto config/tarjetas.json). Después las tarjetas se administran desde Configuración.
func cargarTarjetas(ruta string) ([]TarjetaConfig, error) {
	if ruta == "" {
		ruta = "config/tarjetas.json"
	}
	b, err := os.ReadFile(ruta) //nolint:gosec // la ruta la define el operador (variable TARJETAS_FILE), no el usuario de la web
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var t []TarjetaConfig
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("%s: %w", ruta, err)
	}
	for _, x := range t {
		if strings.TrimSpace(x.Nombre) == "" {
			return nil, fmt.Errorf("%s: cada tarjeta necesita un nombre", ruta)
		}
	}
	return t, nil
}
