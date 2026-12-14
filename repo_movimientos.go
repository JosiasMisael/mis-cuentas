package main

import (
	"database/sql"
	"errors"
)

// repoMovimientos guarda y consulta los movimientos de un solo usuario.
type repoMovimientos struct {
	q   ejecutor
	uid int64
}

func (s *Store) movimientos() repoMovimientos { return repoMovimientos{q: s.db, uid: s.uid} }

// filaMovimiento es un movimiento tal como se guarda (el monto en centavos).
type filaMovimiento struct {
	Tipo          string
	Centavos      int64
	Descripcion   string
	Fecha         string
	CuentaID      int64
	CategoriaID   int64
	Origen        string // vacío = "manual"
	Ref           string // referencia externa para no duplicar importaciones
	Comercio      string
	Lugar         string
	Medio         string
	TextoOriginal string
}

// Insertar guarda un movimiento y devuelve su id.
func (r repoMovimientos) Insertar(f filaMovimiento) (int64, error) {
	if f.Origen == "" {
		f.Origen = "manual"
	}
	res, err := r.q.Exec(
		`INSERT INTO movimientos(usuario_id,tipo,monto,descripcion,fecha,cuenta_id,categoria_id,origen,origen_ref,comercio,lugar,medio,texto_original)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.uid, f.Tipo, f.Centavos, f.Descripcion, f.Fecha, f.CuentaID, f.CategoriaID, f.Origen, f.Ref, f.Comercio, f.Lugar, f.Medio, f.TextoOriginal)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// IDPorReferencia devuelve el id del movimiento ya registrado con ese origen y referencia.
func (r repoMovimientos) IDPorReferencia(origen, ref string) (int64, bool, error) {
	var id int64
	err := r.q.QueryRow("SELECT id FROM movimientos WHERE usuario_id = ? AND origen = ? AND origen_ref = ?", r.uid, origen, ref).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// Listar devuelve los movimientos del mes (AAAA-MM), de una cuenta si cuentaID > 0, los más nuevos primero.
func (r repoMovimientos) Listar(mes string, cuentaID int64) ([]Movimiento, error) {
	rows, err := r.q.Query(`
		SELECT m.id, m.tipo, m.monto, m.descripcion, m.fecha, m.cuenta_id, c.nombre, m.categoria_id, g.nombre, m.origen, m.comercio, m.lugar, m.medio
		FROM movimientos m
		JOIN cuentas c ON c.id = m.cuenta_id
		JOIN categorias g ON g.id = m.categoria_id
		WHERE m.usuario_id = ? AND substr(m.fecha,1,7) = ? AND (? = 0 OR m.cuenta_id = ?)
		ORDER BY m.fecha DESC, m.id DESC`, r.uid, mes, cuentaID, cuentaID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Movimiento{}
	for rows.Next() {
		var m Movimiento
		var monto int64
		if err := rows.Scan(&m.ID, &m.Tipo, &monto, &m.Descripcion, &m.Fecha, &m.CuentaID, &m.Cuenta, &m.CategoriaID, &m.Categoria, &m.Origen, &m.Comercio, &m.Lugar, &m.Medio); err != nil {
			return nil, err
		}
		m.Monto = deCentavos(monto)
		out = append(out, m)
	}
	return out, rows.Err()
}

// datosEditables es lo que hace falta para corregir un movimiento.
type datosEditables struct {
	Tipo          string
	CategoriaID   int64
	Comercio      string
	Lugar         string
	TextoOriginal string
	Descripcion   string
}

// Editables devuelve los datos corregibles de un movimiento; ErrNoExiste si no es de este usuario.
func (r repoMovimientos) Editables(id int64) (datosEditables, error) {
	var d datosEditables
	err := r.q.QueryRow("SELECT tipo, categoria_id, comercio, lugar, texto_original, descripcion FROM movimientos WHERE id=? AND usuario_id=?", id, r.uid).
		Scan(&d.Tipo, &d.CategoriaID, &d.Comercio, &d.Lugar, &d.TextoOriginal, &d.Descripcion)
	if errors.Is(err, sql.ErrNoRows) {
		return datosEditables{}, ErrNoExiste
	}
	return d, err
}

// Reclasificar cambia categoría, comercio y lugar de un movimiento.
func (r repoMovimientos) Reclasificar(id, categoriaID int64, comercio, lugar string) error {
	_, err := r.q.Exec("UPDATE movimientos SET categoria_id=?, comercio=?, lugar=? WHERE id=? AND usuario_id=?", categoriaID, comercio, lugar, id, r.uid)
	return err
}

// Eliminar borra un movimiento; ErrNoExiste si no era de este usuario.
func (r repoMovimientos) Eliminar(id int64) error {
	res, err := r.q.Exec("DELETE FROM movimientos WHERE id=? AND usuario_id=?", id, r.uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoExiste
	}
	return nil
}

// ContarDeCuenta cuenta los movimientos de una cuenta o tarjeta.
func (r repoMovimientos) ContarDeCuenta(cuentaID int64) (int, error) {
	var n int
	err := r.q.QueryRow("SELECT COUNT(*) FROM movimientos WHERE cuenta_id = ? AND usuario_id = ?", cuentaID, r.uid).Scan(&n)
	return n, err
}

// TotalesDelMes devuelve, en centavos, lo ingresado y lo gastado en el mes.
func (r repoMovimientos) TotalesDelMes(mes string) (ingresos, gastos int64, err error) {
	err = r.q.QueryRow(`
		SELECT COALESCE(SUM(CASE WHEN tipo='ingreso' THEN monto END),0),
		       COALESCE(SUM(CASE WHEN tipo='gasto' THEN monto END),0)
		FROM movimientos WHERE usuario_id = ? AND substr(fecha,1,7) = ?`, r.uid, mes).Scan(&ingresos, &gastos)
	return
}

// AcumuladoDeCuentas devuelve, en centavos, el saldo inicial de las cuentas y todo lo ingresado y
// gastado en ellas desde siempre (las tarjetas no cuentan: lo gastado con tarjeta no sale del saldo).
func (r repoMovimientos) AcumuladoDeCuentas() (inicial, ingresos, gastos int64, err error) {
	err = r.q.QueryRow(`
		SELECT (SELECT COALESCE(SUM(saldo_inicial),0) FROM cuentas WHERE tipo = 'cuenta' AND usuario_id = ?),
		       COALESCE(SUM(CASE WHEN c.tipo = 'cuenta' AND m.tipo = 'ingreso' THEN m.monto END),0),
		       COALESCE(SUM(CASE WHEN c.tipo = 'cuenta' AND m.tipo = 'gasto' THEN m.monto END),0)
		FROM movimientos m JOIN cuentas c ON c.id = m.cuenta_id WHERE m.usuario_id = ?`, r.uid, r.uid).Scan(&inicial, &ingresos, &gastos)
	return
}

// GastoEnTarjetas devuelve, en centavos, lo gastado con tarjetas en el mes.
func (r repoMovimientos) GastoEnTarjetas(mes string) (int64, error) {
	var n int64
	err := r.q.QueryRow(`
		SELECT COALESCE(SUM(m.monto),0) FROM movimientos m JOIN cuentas c ON c.id = m.cuenta_id
		WHERE m.usuario_id = ? AND c.tipo = 'tarjeta' AND m.tipo = 'gasto' AND substr(m.fecha,1,7) = ?`, r.uid, mes).Scan(&n)
	return n, err
}

// GastoPorCategoria devuelve lo gastado en el mes por categoría, de mayor a menor.
func (r repoMovimientos) GastoPorCategoria(mes string) ([]GastoCategoria, error) {
	rows, err := r.q.Query(`
		SELECT g.nombre, SUM(m.monto) FROM movimientos m
		JOIN categorias g ON g.id = m.categoria_id
		WHERE m.usuario_id = ? AND m.tipo='gasto' AND substr(m.fecha,1,7) = ?
		GROUP BY g.id ORDER BY SUM(m.monto) DESC`, r.uid, mes)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []GastoCategoria{}
	for rows.Next() {
		var gc GastoCategoria
		var t int64
		if err := rows.Scan(&gc.Categoria, &t); err != nil {
			return nil, err
		}
		gc.Total = deCentavos(t)
		out = append(out, gc)
	}
	return out, rows.Err()
}

// ComerciosConocidos devuelve cada comercio ya usado en un gasto, con la categoría y el lugar de su uso más reciente.
func (r repoMovimientos) ComerciosConocidos() ([]ComercioConocido, error) {
	rows, err := r.q.Query(`
		SELECT m.comercio, m.categoria_id, m.lugar FROM movimientos m
		WHERE m.usuario_id = ? AND m.tipo = 'gasto' AND m.comercio != ''
		  AND m.id = (SELECT MAX(x.id) FROM movimientos x WHERE x.usuario_id = m.usuario_id AND x.tipo = 'gasto' AND x.comercio = m.comercio)
		ORDER BY m.comercio COLLATE NOCASE`, r.uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []ComercioConocido{}
	for rows.Next() {
		var c ComercioConocido
		if err := rows.Scan(&c.Nombre, &c.CategoriaID, &c.Lugar); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// LugaresConocidos devuelve los lugares ya usados, sin repetir.
func (r repoMovimientos) LugaresConocidos() ([]string, error) {
	rows, err := r.q.Query("SELECT DISTINCT lugar FROM movimientos WHERE usuario_id = ? AND lugar != '' ORDER BY lugar COLLATE NOCASE", r.uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Contar devuelve cuántos movimientos tiene el usuario.
func (r repoMovimientos) Contar() (int, error) {
	var n int
	err := r.q.QueryRow("SELECT COUNT(*) FROM movimientos WHERE usuario_id = ?", r.uid).Scan(&n)
	return n, err
}
