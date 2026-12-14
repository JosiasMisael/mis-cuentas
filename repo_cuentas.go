package main

import (
	"database/sql"
	"errors"
)

// repoCuentas guarda y consulta cuentas y tarjetas de un solo usuario.
type repoCuentas struct {
	q   ejecutor
	uid int64
}

func (s *Store) cuentas() repoCuentas { return repoCuentas{q: s.db, uid: s.uid} }

// filaCuenta son los datos editables de una cuenta tal como están guardados.
type filaCuenta struct {
	Nombre             string
	Ultimos4           string
	Tipo               string
	Archivada          bool
	CategoriaDefectoID sql.NullInt64
}

// Listar devuelve cuentas y tarjetas con su saldo y lo gastado en el mes (AAAA-MM).
func (r repoCuentas) Listar(mes string, todas bool) ([]Cuenta, error) {
	incluir := 0
	if todas {
		incluir = 1
	}
	rows, err := r.q.Query(`
		SELECT c.id, c.nombre, c.tipo, c.ultimos4, c.archivada, COALESCE(c.categoria_defecto_id, 0),
		  c.saldo_inicial + COALESCE(SUM(CASE m.tipo WHEN 'ingreso' THEN m.monto ELSE -m.monto END), 0),
		  COALESCE(SUM(CASE WHEN m.tipo = 'gasto' AND substr(m.fecha,1,7) = ? THEN m.monto END), 0)
		FROM cuentas c LEFT JOIN movimientos m ON m.cuenta_id = c.id
		WHERE c.usuario_id = ? AND (? = 1 OR c.archivada = 0)
		GROUP BY c.id ORDER BY (c.tipo = 'tarjeta'), c.id`, mes, r.uid, incluir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Cuenta{}
	for rows.Next() {
		var c Cuenta
		var saldo, gasto int64
		var archivada int
		if err := rows.Scan(&c.ID, &c.Nombre, &c.Tipo, &c.Ultimos4, &archivada, &c.CategoriaDefectoID, &saldo, &gasto); err != nil {
			return nil, err
		}
		c.Archivada = archivada != 0
		c.Saldo, c.GastoMes = deCentavos(saldo), deCentavos(gasto)
		out = append(out, c)
	}
	return out, rows.Err()
}

// TarjetasActivas devuelve las tarjetas no archivadas, para reconocer cuál se usó en una compra.
func (r repoCuentas) TarjetasActivas() ([]Cuenta, error) {
	rows, err := r.q.Query("SELECT id, nombre, tipo, ultimos4, COALESCE(categoria_defecto_id, 0) FROM cuentas WHERE usuario_id = ? AND tipo = 'tarjeta' AND archivada = 0", r.uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Cuenta
	for rows.Next() {
		var c Cuenta
		if err := rows.Scan(&c.ID, &c.Nombre, &c.Tipo, &c.Ultimos4, &c.CategoriaDefectoID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Crear inserta una cuenta o tarjeta. def es nil o el id de la categoría por defecto.
func (r repoCuentas) Crear(nombre, tipo, ultimos4 string, saldoCentavos int64, def any) (int64, error) {
	res, err := r.q.Exec("INSERT INTO cuentas(usuario_id, nombre, saldo_inicial, tipo, ultimos4, categoria_defecto_id) VALUES(?,?,?,?,?,?)",
		r.uid, nombre, saldoCentavos, tipo, ultimos4, def)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CrearSiFalta inserta una tarjeta (o cuenta) por nombre si aún no existe; no falla si ya está.
func (r repoCuentas) CrearSiFalta(nombre, tipo, ultimos4 string) error {
	_, err := r.q.Exec("INSERT OR IGNORE INTO cuentas(usuario_id, nombre, tipo, ultimos4) VALUES(?, ?, ?, ?)", r.uid, nombre, tipo, ultimos4)
	return err
}

// PorNombre devuelve id y nombre de la cuenta con ese nombre; ErrNoExiste si no hay.
func (r repoCuentas) PorNombre(nombre string) (Cuenta, error) {
	var c Cuenta
	err := r.q.QueryRow("SELECT id, nombre FROM cuentas WHERE usuario_id = ? AND nombre = ?", r.uid, nombre).Scan(&c.ID, &c.Nombre)
	if errors.Is(err, sql.ErrNoRows) {
		return Cuenta{}, ErrNoExiste
	}
	return c, err
}

// Obtener devuelve los datos guardados de una cuenta; ErrNoExiste si no es de este usuario.
func (r repoCuentas) Obtener(id int64) (filaCuenta, error) {
	var f filaCuenta
	var archivada int
	err := r.q.QueryRow("SELECT nombre, ultimos4, tipo, archivada, categoria_defecto_id FROM cuentas WHERE id = ? AND usuario_id = ?", id, r.uid).
		Scan(&f.Nombre, &f.Ultimos4, &f.Tipo, &archivada, &f.CategoriaDefectoID)
	if errors.Is(err, sql.ErrNoRows) {
		return filaCuenta{}, ErrNoExiste
	}
	f.Archivada = archivada != 0
	return f, err
}

// Actualizar guarda los datos editables. def es nil o el id de la categoría por defecto.
func (r repoCuentas) Actualizar(id int64, nombre, ultimos4 string, archivada bool, def any) error {
	a := 0
	if archivada {
		a = 1
	}
	_, err := r.q.Exec("UPDATE cuentas SET nombre = ?, ultimos4 = ?, archivada = ?, categoria_defecto_id = ? WHERE id = ? AND usuario_id = ?", nombre, ultimos4, a, def, id, r.uid)
	return err
}

// Eliminar borra la cuenta; ErrNoExiste si no era de este usuario.
func (r repoCuentas) Eliminar(id int64) error {
	res, err := r.q.Exec("DELETE FROM cuentas WHERE id = ? AND usuario_id = ?", id, r.uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoExiste
	}
	return nil
}

// ContarTarjetas cuenta las tarjetas del usuario, archivadas o no.
func (r repoCuentas) ContarTarjetas() (int, error) {
	var n int
	err := r.q.QueryRow("SELECT COUNT(*) FROM cuentas WHERE usuario_id = ? AND tipo = 'tarjeta'", r.uid).Scan(&n)
	return n, err
}

// AsignarCategoriaALasQueContienen pone la categoría de gasto con ese nombre como categoría por
// defecto de las tarjetas que no tienen una y cuyo nombre contiene el fragmento (sin importar mayúsculas).
func (r repoCuentas) AsignarCategoriaALasQueContienen(fragmento, categoria string) error {
	_, err := r.q.Exec(`UPDATE cuentas SET categoria_defecto_id = (SELECT id FROM categorias WHERE usuario_id = ? AND nombre = ? AND tipo = 'gasto')
		WHERE usuario_id = ? AND tipo = 'tarjeta' AND categoria_defecto_id IS NULL AND lower(nombre) LIKE ?`, r.uid, categoria, r.uid, "%"+fragmento+"%")
	return err
}
