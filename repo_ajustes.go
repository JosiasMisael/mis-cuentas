package main

import (
	"database/sql"
	"errors"
)

// repoAjustes guarda los ajustes (clave y valor) de un solo usuario.
type repoAjustes struct {
	q   ejecutor
	uid int64
}

func (s *Store) ajustes() repoAjustes { return repoAjustes{q: s.db, uid: s.uid} }

// Obtener devuelve el valor de la clave, o "" si no existe.
func (r repoAjustes) Obtener(clave string) (string, error) {
	var v string
	err := r.q.QueryRow("SELECT valor FROM ajustes WHERE usuario_id = ? AND clave = ?", r.uid, clave).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// Guardar crea la clave o reemplaza su valor.
func (r repoAjustes) Guardar(clave, valor string) error {
	_, err := r.q.Exec(`INSERT INTO ajustes(usuario_id, clave, valor) VALUES(?, ?, ?)
		ON CONFLICT(usuario_id, clave) DO UPDATE SET valor = excluded.valor`, r.uid, clave, valor)
	return err
}
