package main

import (
	"database/sql"
	"errors"
	"fmt"
)

// crearEsquema deja las tablas listas en una base nueva (y no toca las que ya existen). Las claves
// foráneas se activan por la dirección de conexión, salvo en memoria, donde hay que pedirlo.
func crearEsquema(db *sql.DB, enMemoria bool) error {
	if enMemoria {
		if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
			return err
		}
	}
	if _, err := db.Exec(esquema); err != nil {
		return err
	}
	return repoUsuarios{q: db}.AsegurarPrincipal()
}

// crearIndices crea los índices; va después de migrar porque dependen de columnas que una base
// vieja recibe en la migración.
func crearIndices(db *sql.DB) error {
	_, err := db.Exec(indices)
	return err
}

func (s *Store) tieneColumna(tabla, columna string) (bool, error) {
	rows, err := s.db.Query("SELECT name FROM pragma_table_info(?)", tabla)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return false, err
		}
		if n == columna {
			return true, nil
		}
	}
	return false, rows.Err()
}

// migraciones son los cambios de esquema en orden. La posición (empezando en 1) es la versión que
// queda guardada en PRAGMA user_version. Para cambiar el esquema se AÑADE un paso al final; nunca se
// reordena ni se edita uno ya publicado. Cada paso debe poder repetirse sin dañar datos, porque las
// bases creadas antes de existir el versionado empiezan en 0 y los recorren todos.
var migraciones = []func(*Store) error{
	(*Store).migrarColumnas,
	(*Store).migrarUsuarios,
	(*Store).migrarRellenos,
}

// versionEsquema es la versión a la que deja la base el último paso de migraciones.
func versionEsquema() int { return len(migraciones) }

// migrar aplica los pasos pendientes y guarda la versión después de cada uno.
func (s *Store) migrar() error {
	var v int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > versionEsquema() {
		return fmt.Errorf("la base tiene la versión %d y esta app solo conoce hasta la %d: actualiza la app", v, versionEsquema())
	}
	for i := v; i < versionEsquema(); i++ {
		if err := migraciones[i](s); err != nil {
			return fmt.Errorf("migración %d: %w", i+1, err)
		}
		// PRAGMA no admite parámetros; el número sale de un contador interno, no de datos externos.
		if _, err := s.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			return err
		}
	}
	return nil
}

// migrarColumnas añade las columnas nuevas a bases de datos creadas con una versión anterior.
func (s *Store) migrarColumnas() error {
	altas := []struct{ tabla, col, def string }{
		{"cuentas", "tipo", "TEXT NOT NULL DEFAULT 'cuenta'"},
		{"cuentas", "ultimos4", "TEXT NOT NULL DEFAULT ''"},
		{"cuentas", "archivada", "INTEGER NOT NULL DEFAULT 0"},
		{"cuentas", "categoria_defecto_id", "INTEGER"},
		{"categorias", "oculta", "INTEGER NOT NULL DEFAULT 0"},
		{"movimientos", "origen", "TEXT NOT NULL DEFAULT 'manual'"},
		{"movimientos", "comercio", "TEXT NOT NULL DEFAULT ''"},
		{"movimientos", "lugar", "TEXT NOT NULL DEFAULT ''"},
		{"movimientos", "medio", "TEXT NOT NULL DEFAULT ''"},
		{"movimientos", "texto_original", "TEXT NOT NULL DEFAULT ''"},
	}
	for _, a := range altas {
		ok, err := s.tieneColumna(a.tabla, a.col)
		if err != nil {
			return err
		}
		if !ok {
			if _, err := s.db.Exec("ALTER TABLE " + a.tabla + " ADD COLUMN " + a.col + " " + a.def); err != nil {
				return err
			}
		}
	}
	return nil
}

// migrarRellenos completa los datos nuevos en movimientos guardados por versiones anteriores.
func (s *Store) migrarRellenos() error {
	rellenos := []string{
		`UPDATE movimientos SET medio = CASE
		   WHEN (SELECT tipo FROM cuentas WHERE id = cuenta_id) = 'tarjeta' THEN 'tarjeta'
		   WHEN (SELECT nombre FROM cuentas WHERE id = cuenta_id) = 'Efectivo' THEN 'efectivo'
		   ELSE 'debito' END
		 WHERE medio = '' AND tipo = 'gasto'`,
		`UPDATE movimientos SET comercio = descripcion WHERE comercio = '' AND tipo = 'gasto'`,
		`UPDATE movimientos SET texto_original = descripcion WHERE texto_original = '' AND origen = 'apple-pay'`,
	}
	for _, q := range rellenos {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// tablasDeUsuario son las que pasan a tener usuario_id, con las columnas que ya existían.
var tablasDeUsuario = []struct{ tabla, columnas string }{
	{"cuentas", "id, nombre, saldo_inicial, tipo, ultimos4, archivada, categoria_defecto_id"},
	{"categorias", "id, nombre, tipo, oculta"},
	{"movimientos", "id, tipo, monto, descripcion, fecha, cuenta_id, categoria_id, origen, comercio, lugar, medio, texto_original"},
	{"reglas_comercio", "patron, comercio, lugar, categoria_id"},
	{"ajustes", "clave, valor"},
	{"palabras_clave", "id, palabra, completa, categoria_id"},
}

// migrarUsuarios convierte una base creada antes de existir usuario_id. SQLite no puede cambiar
// restricciones únicas con ALTER, así que las tablas se reconstruyen dentro de una transacción y
// todos los datos pasan al usuario principal. Si la base ya está al día, no hace nada.
func (s *Store) migrarUsuarios() (err error) {
	ok, err := s.tieneColumna("cuentas", "usuario_id")
	if err != nil || ok {
		return err
	}
	// Con las claves foráneas activas no se pueden soltar tablas referenciadas.
	if _, err := s.db.Exec("PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	defer func() {
		// Si no se pudieran reactivar, las claves foráneas quedarían apagadas sin que nadie lo note.
		if _, errFK := s.db.Exec("PRAGMA foreign_keys=ON"); errFK != nil && err == nil {
			err = fmt.Errorf("reactivar claves foráneas: %w", errFK)
		}
	}()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // tras Commit no hace nada
	if _, err := tx.Exec("DROP INDEX IF EXISTS idx_mov_fecha"); err != nil {
		return err
	}
	for _, t := range tablasDeUsuario {
		if _, err := tx.Exec("ALTER TABLE " + t.tabla + " RENAME TO " + t.tabla + "_v"); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(esquema); err != nil {
		return err
	}
	for _, t := range tablasDeUsuario {
		// Los nombres de tabla y columna salen de la lista constante tablasDeUsuario, nunca de datos externos.
		q := fmt.Sprintf("INSERT INTO %s(usuario_id, %s) SELECT ?, %s FROM %s_v", t.tabla, t.columnas, t.columnas, t.tabla) //nolint:gosec
		if _, err := tx.Exec(q, UsuarioPrincipal); err != nil {
			return fmt.Errorf("migrar %s: %w", t.tabla, err)
		}
	}
	for i := len(tablasDeUsuario) - 1; i >= 0; i-- {
		if _, err := tx.Exec("DROP TABLE " + tablasDeUsuario[i].tabla + "_v"); err != nil {
			return err
		}
	}
	rows, err := tx.Query("PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	roto := rows.Next()
	_ = rows.Close()
	if roto {
		return errors.New("migrar usuarios: quedaron referencias rotas; se deshizo el cambio")
	}
	return tx.Commit()
}
