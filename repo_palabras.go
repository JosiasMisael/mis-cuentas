package main

// repoPalabras guarda las palabras clave que asocian texto de comercio con una categoría.
type repoPalabras struct {
	q   ejecutor
	uid int64
}

func (s *Store) palabras() repoPalabras { return repoPalabras{q: s.db, uid: s.uid} }

// Listar devuelve las palabras con el nombre de su categoría, ordenadas por categoría y palabra.
func (r repoPalabras) Listar() ([]PalabraClave, error) {
	rows, err := r.q.Query(`SELECT p.id, p.palabra, p.completa, p.categoria_id, g.nombre
		FROM palabras_clave p JOIN categorias g ON g.id = p.categoria_id WHERE p.usuario_id = ? ORDER BY g.nombre COLLATE NOCASE, p.palabra`, r.uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []PalabraClave{}
	for rows.Next() {
		var p PalabraClave
		var completa int
		if err := rows.Scan(&p.ID, &p.Palabra, &completa, &p.CategoriaID, &p.Categoria); err != nil {
			return nil, err
		}
		p.Completa = completa != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// Crear guarda una palabra. Una palabra repetida devuelve el error único de SQLite.
func (r repoPalabras) Crear(palabra string, completa bool, categoriaID int64) (int64, error) {
	c := 0
	if completa {
		c = 1
	}
	res, err := r.q.Exec("INSERT INTO palabras_clave(usuario_id, palabra, completa, categoria_id) VALUES(?,?,?,?)", r.uid, palabra, c, categoriaID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CrearEnCategoriaNombrada guarda la palabra en la categoría de gasto con ese nombre, si existe y
// la palabra no estaba. Sirve para sembrar las palabras iniciales.
func (r repoPalabras) CrearEnCategoriaNombrada(palabra string, completa bool, categoria string) error {
	c := 0
	if completa {
		c = 1
	}
	_, err := r.q.Exec(`INSERT OR IGNORE INTO palabras_clave(usuario_id, palabra, completa, categoria_id)
		SELECT ?, ?, ?, id FROM categorias WHERE usuario_id = ? AND nombre = ? AND tipo = 'gasto'`, r.uid, palabra, c, r.uid, categoria)
	return err
}

// Eliminar borra una palabra; ErrNoExiste si no era de este usuario.
func (r repoPalabras) Eliminar(id int64) error {
	res, err := r.q.Exec("DELETE FROM palabras_clave WHERE id = ? AND usuario_id = ?", id, r.uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoExiste
	}
	return nil
}
