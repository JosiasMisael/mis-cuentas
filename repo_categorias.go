package main

import (
	"database/sql"
	"errors"
)

// repoCategorias guarda y consulta categorías de un solo usuario.
type repoCategorias struct {
	q   ejecutor
	uid int64
}

func (s *Store) categorias() repoCategorias { return repoCategorias{q: s.db, uid: s.uid} }

// Listar devuelve todas las categorías del usuario, de ingreso primero y luego por id.
func (r repoCategorias) Listar() ([]Categoria, error) {
	rows, err := r.q.Query("SELECT id, nombre, tipo, oculta FROM categorias WHERE usuario_id = ? ORDER BY tipo DESC, id", r.uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Categoria{}
	for rows.Next() {
		var c Categoria
		var oculta int
		if err := rows.Scan(&c.ID, &c.Nombre, &c.Tipo, &oculta); err != nil {
			return nil, err
		}
		c.Oculta = oculta != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// HayAlguna indica si el usuario ya tiene categorías (para no sembrar dos veces).
func (r repoCategorias) HayAlguna() (bool, error) {
	var n int
	err := r.q.QueryRow("SELECT COUNT(*) FROM categorias WHERE usuario_id = ?", r.uid).Scan(&n)
	return n > 0, err
}

// Crear inserta una categoría y devuelve su id. Un nombre repetido devuelve el error único de SQLite.
func (r repoCategorias) Crear(nombre, tipo string) (int64, error) {
	res, err := r.q.Exec("INSERT INTO categorias(usuario_id, nombre, tipo) VALUES(?, ?, ?)", r.uid, nombre, tipo)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Obtener devuelve nombre, tipo y si está oculta; ErrNoExiste si no es de este usuario.
func (r repoCategorias) Obtener(id int64) (nombre, tipo string, oculta bool, err error) {
	var o int
	err = r.q.QueryRow("SELECT nombre, tipo, oculta FROM categorias WHERE id = ? AND usuario_id = ?", id, r.uid).Scan(&nombre, &tipo, &o)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, ErrNoExiste
	}
	return nombre, tipo, o != 0, err
}

// Actualizar cambia nombre y visibilidad.
func (r repoCategorias) Actualizar(id int64, nombre string, oculta bool) error {
	o := 0
	if oculta {
		o = 1
	}
	_, err := r.q.Exec("UPDATE categorias SET nombre = ?, oculta = ? WHERE id = ? AND usuario_id = ?", nombre, o, id, r.uid)
	return err
}

// NombreDeGasto devuelve el nombre si existe una categoría de gasto con ese id.
func (r repoCategorias) NombreDeGasto(id int64) (string, bool, error) {
	var nombre string
	err := r.q.QueryRow("SELECT nombre FROM categorias WHERE id = ? AND tipo = 'gasto' AND usuario_id = ?", id, r.uid).Scan(&nombre)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return nombre, err == nil, err
}

// ExisteDeTipo indica si hay una categoría con ese id y ese tipo.
func (r repoCategorias) ExisteDeTipo(id int64, tipo string) (bool, error) {
	var n int
	err := r.q.QueryRow("SELECT COUNT(*) FROM categorias WHERE id = ? AND tipo = ? AND usuario_id = ?", id, tipo, r.uid).Scan(&n)
	return n > 0, err
}

// Reserva devuelve la categoría de gasto para cuando no hay pista: "Otros gastos" si existe.
func (r repoCategorias) Reserva() (int64, string, error) {
	var id int64
	var nombre string
	err := r.q.QueryRow("SELECT id, nombre FROM categorias WHERE usuario_id = ? AND tipo = 'gasto' ORDER BY (nombre = 'Otros gastos') DESC, id DESC LIMIT 1", r.uid).Scan(&id, &nombre)
	return id, nombre, err
}

// Usos cuenta los movimientos y reglas que usan la categoría.
func (r repoCategorias) Usos(id int64) (int, error) {
	var n int
	err := r.q.QueryRow(`SELECT (SELECT COUNT(*) FROM movimientos WHERE categoria_id = ? AND usuario_id = ?)
		+ (SELECT COUNT(*) FROM reglas_comercio WHERE categoria_id = ? AND usuario_id = ?)`, id, r.uid, id, r.uid).Scan(&n)
	return n, err
}

// OtrasDelTipo cuenta las demás categorías del mismo tipo.
func (r repoCategorias) OtrasDelTipo(id int64, tipo string) (int, error) {
	var n int
	err := r.q.QueryRow("SELECT COUNT(*) FROM categorias WHERE tipo = ? AND id != ? AND usuario_id = ?", tipo, id, r.uid).Scan(&n)
	return n, err
}

// Eliminar borra la categoría junto con lo que depende de ella sin tener movimientos: sus palabras
// clave y la referencia como categoría por defecto de una tarjeta. Conviene llamarla dentro de una transacción.
func (r repoCategorias) Eliminar(id int64) error {
	for _, q := range []string{
		"DELETE FROM palabras_clave WHERE categoria_id = ? AND usuario_id = ?",
		"UPDATE cuentas SET categoria_defecto_id = NULL WHERE categoria_defecto_id = ? AND usuario_id = ?",
		"DELETE FROM categorias WHERE id = ? AND usuario_id = ?",
	} {
		if _, err := r.q.Exec(q, id, r.uid); err != nil {
			return err
		}
	}
	return nil
}
