package main

import (
	"database/sql"
	"errors"
	"fmt"
)

// Estas dos funciones tocan la base entera, no los datos de un usuario, por eso no filtran por
// usuario_id y no cuelgan de un repositorio con uid. Son lo único de respaldo.go que ejecuta SQL.

// copiarBase escribe en destino una copia completa y coherente de la base (VACUUM INTO falla si el
// archivo ya existe, así que nunca pisa nada).
func copiarBase(db *sql.DB, destino string) error {
	_, err := db.Exec("VACUUM INTO ?", destino)
	return err
}

// verificarRespaldo abre la copia en solo lectura y le pide a SQLite que revise su integridad.
func verificarRespaldo(ruta string) (err error) {
	db, err := sql.Open("sqlite", "file:"+ruta+"?mode=ro")
	if err != nil {
		return err
	}
	defer func() {
		if errC := db.Close(); errC != nil && err == nil {
			err = errC
		}
	}()
	var resultado string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&resultado); err != nil {
		return err
	}
	if resultado != "ok" {
		return fmt.Errorf("integrity_check: %s", resultado)
	}
	var tablas int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'movimientos'").Scan(&tablas); err != nil {
		return err
	}
	if tablas == 0 {
		return errors.New("la copia no contiene la tabla movimientos")
	}
	return nil
}
