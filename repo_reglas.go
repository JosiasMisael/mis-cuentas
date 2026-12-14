package main

import (
	"database/sql"
	"errors"
)

// repoReglas guarda las correcciones que el usuario hizo y que se recuerdan para próximas compras.
type repoReglas struct {
	q   ejecutor
	uid int64
}

func (s *Store) reglas() repoReglas { return repoReglas{q: s.db, uid: s.uid} }

// regla es una corrección guardada para un texto de comercio ya normalizado.
type regla struct {
	Comercio    string
	Lugar       string
	CategoriaID int64
}

// Buscar devuelve la regla de ese patrón, si existe.
func (r repoReglas) Buscar(patron string) (regla, bool, error) {
	var g regla
	err := r.q.QueryRow("SELECT comercio, lugar, categoria_id FROM reglas_comercio WHERE usuario_id = ? AND patron = ?", r.uid, patron).Scan(&g.Comercio, &g.Lugar, &g.CategoriaID)
	if errors.Is(err, sql.ErrNoRows) {
		return regla{}, false, nil
	}
	return g, err == nil, err
}

// Guardar crea la regla del patrón o reemplaza la que ya había.
func (r repoReglas) Guardar(patron string, g regla) error {
	_, err := r.q.Exec(`
		INSERT INTO reglas_comercio(usuario_id, patron, comercio, lugar, categoria_id) VALUES(?,?,?,?,?)
		ON CONFLICT(usuario_id, patron) DO UPDATE SET comercio=excluded.comercio, lugar=excluded.lugar, categoria_id=excluded.categoria_id`,
		r.uid, patron, g.Comercio, g.Lugar, g.CategoriaID)
	return err
}
