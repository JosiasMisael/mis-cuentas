package main

// repoUsuarios es el único repositorio que no filtra por usuario: la tabla usuarios es la que los define.
type repoUsuarios struct{ q ejecutor }

// Crear inserta un usuario y devuelve su id.
func (r repoUsuarios) Crear(nombre string) (int64, error) {
	res, err := r.q.Exec("INSERT INTO usuarios(nombre) VALUES(?)", nombre)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// AsegurarPrincipal crea el usuario principal si todavía no existe.
func (r repoUsuarios) AsegurarPrincipal() error {
	_, err := r.q.Exec("INSERT OR IGNORE INTO usuarios(id, nombre) VALUES(?, 'Principal')", UsuarioPrincipal)
	return err
}
