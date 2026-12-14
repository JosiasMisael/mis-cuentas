package main

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// ErrInvalido envuelve los errores de validación (se responden con HTTP 400).
var ErrInvalido = errors.New("datos inválidos")
var ErrNoExiste = errors.New("no existe")

func invalido(f string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalido, fmt.Sprintf(f, a...))
}

type Cuenta struct {
	ID       int64   `json:"id"`
	Nombre   string  `json:"nombre"`
	Tipo     string  `json:"tipo"` // "cuenta" (efectivo, banco) o "tarjeta"
	Ultimos4 string  `json:"ultimos4"`
	Saldo    float64 `json:"saldo"`
	GastoMes float64 `json:"gasto_mes"`
}

type Categoria struct {
	ID     int64  `json:"id"`
	Nombre string `json:"nombre"`
	Tipo   string `json:"tipo"`
}

type Movimiento struct {
	ID          int64   `json:"id"`
	Tipo        string  `json:"tipo"`
	Monto       float64 `json:"monto"`
	Descripcion string  `json:"descripcion"`
	Fecha       string  `json:"fecha"`
	CuentaID    int64   `json:"cuenta_id"`
	Cuenta      string  `json:"cuenta"`
	CategoriaID int64   `json:"categoria_id"`
	Categoria   string  `json:"categoria"`
	Origen      string  `json:"origen"` // "manual" o "apple-pay"
}

type NuevoMovimiento struct {
	Tipo        string  `json:"tipo"`
	Monto       float64 `json:"monto"`
	Descripcion string  `json:"descripcion"`
	Fecha       string  `json:"fecha"`
	CuentaID    int64   `json:"cuenta_id"`
	CategoriaID int64   `json:"categoria_id"`
}

type GastoCategoria struct {
	Categoria string  `json:"categoria"`
	Total     float64 `json:"total"`
}

type Resumen struct {
	Mes           string           `json:"mes"`
	Ingresos      float64          `json:"ingresos"`
	Gastos        float64          `json:"gastos"`
	SaldoMes      float64          `json:"saldo_mes"`
	SaldoTotal    float64          `json:"saldo_total"` // solo cuentas (efectivo, banco), sin tarjetas
	GastosTarjeta float64          `json:"gastos_tarjetas"`
	PorCategoria  []GastoCategoria `json:"por_categoria"`
}

// Store encapsula el acceso a la base de datos SQLite.
type Store struct{ db *sql.DB }

const esquema = `
CREATE TABLE IF NOT EXISTS cuentas (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  nombre TEXT NOT NULL UNIQUE,
  saldo_inicial INTEGER NOT NULL DEFAULT 0,
  tipo TEXT NOT NULL DEFAULT 'cuenta' CHECK (tipo IN ('cuenta','tarjeta')),
  ultimos4 TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS categorias (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  nombre TEXT NOT NULL,
  tipo TEXT NOT NULL CHECK (tipo IN ('ingreso','gasto')),
  UNIQUE (nombre, tipo)
);
CREATE TABLE IF NOT EXISTS movimientos (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  tipo TEXT NOT NULL CHECK (tipo IN ('ingreso','gasto')),
  monto INTEGER NOT NULL CHECK (monto > 0),
  descripcion TEXT NOT NULL,
  fecha TEXT NOT NULL,
  cuenta_id INTEGER NOT NULL REFERENCES cuentas(id),
  categoria_id INTEGER NOT NULL REFERENCES categorias(id),
  origen TEXT NOT NULL DEFAULT 'manual'
);
CREATE INDEX IF NOT EXISTS idx_mov_fecha ON movimientos(fecha);
`

// Abrir abre (o crea) la base de datos y deja listo el esquema, los datos iniciales y las tarjetas indicadas.
func Abrir(ruta string, tarjetas []TarjetaConfig) (*Store, error) {
	dsn := ruta
	if ruta != ":memory:" {
		dsn = "file:" + ruta + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: una sola conexión evita bloqueos
	if ruta == ":memory:" {
		if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
			return nil, err
		}
	}
	if _, err := db.Exec(esquema); err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrar(); err != nil {
		return nil, err
	}
	if err := s.sembrar(); err != nil {
		return nil, err
	}
	return s, s.asegurarTarjetas(tarjetas)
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

// migrar añade las columnas nuevas a bases de datos creadas con una versión anterior.
func (s *Store) migrar() error {
	altas := []struct{ tabla, col, def string }{
		{"cuentas", "tipo", "TEXT NOT NULL DEFAULT 'cuenta'"},
		{"cuentas", "ultimos4", "TEXT NOT NULL DEFAULT ''"},
		{"movimientos", "origen", "TEXT NOT NULL DEFAULT 'manual'"},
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

// TarjetaConfig describe una tarjeta a registrar al iniciar (se lee de un archivo JSON, ver main.go).
type TarjetaConfig struct {
	Nombre   string `json:"nombre"`
	Ultimos4 string `json:"ultimos4"`
}

func (s *Store) asegurarTarjetas(tarjetas []TarjetaConfig) error {
	for _, t := range tarjetas {
		if _, err := s.db.Exec("INSERT OR IGNORE INTO cuentas(nombre, tipo, ultimos4) VALUES(?, 'tarjeta', ?)", t.Nombre, t.Ultimos4); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Cerrar() error { return s.db.Close() }

func (s *Store) sembrar() error {
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM categorias").Scan(&n); err != nil || n > 0 {
		return err
	}
	for _, nombre := range []string{"Alimentación", "Transporte", "Vivienda", "Servicios", "Salud", "Educación", "Ocio", "Otros gastos"} {
		if _, err := s.db.Exec("INSERT INTO categorias(nombre,tipo) VALUES(?, 'gasto')", nombre); err != nil {
			return err
		}
	}
	for _, nombre := range []string{"Salario", "Ventas", "Otros ingresos"} {
		if _, err := s.db.Exec("INSERT INTO categorias(nombre,tipo) VALUES(?, 'ingreso')", nombre); err != nil {
			return err
		}
	}
	for _, nombre := range []string{"Efectivo", "Banco"} {
		if _, err := s.db.Exec("INSERT INTO cuentas(nombre) VALUES(?)", nombre); err != nil {
			return err
		}
	}
	return nil
}

func aCentavos(v float64) int64  { return int64(math.Round(v * 100)) }
func deCentavos(c int64) float64 { return float64(c) / 100 }

// Cuentas devuelve cuentas y tarjetas. GastoMes es lo gastado en el mes indicado (AAAA-MM).
func (s *Store) Cuentas(mes string) ([]Cuenta, error) {
	if err := validarMes(mes); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`
		SELECT c.id, c.nombre, c.tipo, c.ultimos4,
		  c.saldo_inicial + COALESCE(SUM(CASE m.tipo WHEN 'ingreso' THEN m.monto ELSE -m.monto END), 0),
		  COALESCE(SUM(CASE WHEN m.tipo = 'gasto' AND substr(m.fecha,1,7) = ? THEN m.monto END), 0)
		FROM cuentas c LEFT JOIN movimientos m ON m.cuenta_id = c.id
		GROUP BY c.id ORDER BY (c.tipo = 'tarjeta'), c.id`, mes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Cuenta{}
	for rows.Next() {
		var c Cuenta
		var saldo, gasto int64
		if err := rows.Scan(&c.ID, &c.Nombre, &c.Tipo, &c.Ultimos4, &saldo, &gasto); err != nil {
			return nil, err
		}
		c.Saldo, c.GastoMes = deCentavos(saldo), deCentavos(gasto)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) CrearCuenta(nombre string, saldoInicial float64) (Cuenta, error) {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return Cuenta{}, invalido("el nombre de la cuenta no puede estar vacío")
	}
	res, err := s.db.Exec("INSERT INTO cuentas(nombre, saldo_inicial) VALUES(?, ?)", nombre, aCentavos(saldoInicial))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Cuenta{}, invalido("ya existe una cuenta llamada %q", nombre)
		}
		return Cuenta{}, err
	}
	id, _ := res.LastInsertId()
	return Cuenta{ID: id, Nombre: nombre, Tipo: "cuenta", Saldo: saldoInicial}, nil
}

func (s *Store) Categorias() ([]Categoria, error) {
	rows, err := s.db.Query("SELECT id, nombre, tipo FROM categorias ORDER BY tipo DESC, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Categoria{}
	for rows.Next() {
		var c Categoria
		if err := rows.Scan(&c.ID, &c.Nombre, &c.Tipo); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) AgregarMovimiento(n NuevoMovimiento) (int64, error) {
	n.Descripcion = strings.TrimSpace(n.Descripcion)
	if n.Tipo != "ingreso" && n.Tipo != "gasto" {
		return 0, invalido("el tipo debe ser 'ingreso' o 'gasto'")
	}
	if n.Monto <= 0 || math.IsNaN(n.Monto) || math.IsInf(n.Monto, 0) {
		return 0, invalido("el monto debe ser mayor que cero")
	}
	if n.Descripcion == "" {
		return 0, invalido("la descripción no puede estar vacía")
	}
	if n.Fecha == "" {
		n.Fecha = time.Now().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", n.Fecha); err != nil {
		return 0, invalido("la fecha debe tener formato AAAA-MM-DD")
	}
	var existe int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM cuentas WHERE id=?", n.CuentaID).Scan(&existe); err != nil {
		return 0, err
	}
	if existe == 0 {
		return 0, invalido("la cuenta no existe")
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM categorias WHERE id=? AND tipo=?", n.CategoriaID, n.Tipo).Scan(&existe); err != nil {
		return 0, err
	}
	if existe == 0 {
		return 0, invalido("la categoría no existe o no corresponde al tipo %q", n.Tipo)
	}
	res, err := s.db.Exec(
		"INSERT INTO movimientos(tipo,monto,descripcion,fecha,cuenta_id,categoria_id) VALUES(?,?,?,?,?,?)",
		n.Tipo, aCentavos(n.Monto), n.Descripcion, n.Fecha, n.CuentaID, n.CategoriaID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Movimientos lista los del mes (AAAA-MM), opcionalmente de una sola cuenta (cuentaID > 0).
func (s *Store) Movimientos(mes string, cuentaID int64) ([]Movimiento, error) {
	if err := validarMes(mes); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`
		SELECT m.id, m.tipo, m.monto, m.descripcion, m.fecha, m.cuenta_id, c.nombre, m.categoria_id, g.nombre, m.origen
		FROM movimientos m
		JOIN cuentas c ON c.id = m.cuenta_id
		JOIN categorias g ON g.id = m.categoria_id
		WHERE substr(m.fecha,1,7) = ? AND (? = 0 OR m.cuenta_id = ?)
		ORDER BY m.fecha DESC, m.id DESC`, mes, cuentaID, cuentaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Movimiento{}
	for rows.Next() {
		var m Movimiento
		var monto int64
		if err := rows.Scan(&m.ID, &m.Tipo, &monto, &m.Descripcion, &m.Fecha, &m.CuentaID, &m.Cuenta, &m.CategoriaID, &m.Categoria, &m.Origen); err != nil {
			return nil, err
		}
		m.Monto = deCentavos(monto)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) EliminarMovimiento(id int64) error {
	res, err := s.db.Exec("DELETE FROM movimientos WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoExiste
	}
	return nil
}

func validarMes(mes string) error {
	if _, err := time.Parse("2006-01", mes); err != nil {
		return invalido("el mes debe tener formato AAAA-MM")
	}
	return nil
}

func (s *Store) Resumen(mes string) (Resumen, error) {
	if err := validarMes(mes); err != nil {
		return Resumen{}, err
	}
	r := Resumen{Mes: mes, PorCategoria: []GastoCategoria{}}
	var ing, gas int64
	err := s.db.QueryRow(`
		SELECT COALESCE(SUM(CASE WHEN tipo='ingreso' THEN monto END),0),
		       COALESCE(SUM(CASE WHEN tipo='gasto' THEN monto END),0)
		FROM movimientos WHERE substr(fecha,1,7) = ?`, mes).Scan(&ing, &gas)
	if err != nil {
		return r, err
	}
	var inicial, ingT, gasT, gasTarj int64
	err = s.db.QueryRow(`
		SELECT (SELECT COALESCE(SUM(saldo_inicial),0) FROM cuentas WHERE tipo = 'cuenta'),
		       COALESCE(SUM(CASE WHEN c.tipo = 'cuenta' AND m.tipo = 'ingreso' THEN m.monto END),0),
		       COALESCE(SUM(CASE WHEN c.tipo = 'cuenta' AND m.tipo = 'gasto' THEN m.monto END),0)
		FROM movimientos m JOIN cuentas c ON c.id = m.cuenta_id`).Scan(&inicial, &ingT, &gasT)
	if err != nil {
		return r, err
	}
	err = s.db.QueryRow(`
		SELECT COALESCE(SUM(m.monto),0) FROM movimientos m JOIN cuentas c ON c.id = m.cuenta_id
		WHERE c.tipo = 'tarjeta' AND m.tipo = 'gasto' AND substr(m.fecha,1,7) = ?`, mes).Scan(&gasTarj)
	if err != nil {
		return r, err
	}
	r.GastosTarjeta = deCentavos(gasTarj)
	r.Ingresos, r.Gastos = deCentavos(ing), deCentavos(gas)
	r.SaldoMes = deCentavos(ing - gas)
	r.SaldoTotal = deCentavos(inicial + ingT - gasT)

	rows, err := s.db.Query(`
		SELECT g.nombre, SUM(m.monto) FROM movimientos m
		JOIN categorias g ON g.id = m.categoria_id
		WHERE m.tipo='gasto' AND substr(m.fecha,1,7) = ?
		GROUP BY g.id ORDER BY SUM(m.monto) DESC`, mes)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var gc GastoCategoria
		var t int64
		if err := rows.Scan(&gc.Categoria, &t); err != nil {
			return r, err
		}
		gc.Total = deCentavos(t)
		r.PorCategoria = append(r.PorCategoria, gc)
	}
	return r, rows.Err()
}

// CambiarCategoria reasigna la categoría de un movimiento (debe ser del mismo tipo).
func (s *Store) CambiarCategoria(id, categoriaID int64) error {
	var tipoMov, tipoCat string
	if err := s.db.QueryRow("SELECT tipo FROM movimientos WHERE id=?", id).Scan(&tipoMov); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoExiste
		}
		return err
	}
	if err := s.db.QueryRow("SELECT tipo FROM categorias WHERE id=?", categoriaID).Scan(&tipoCat); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return invalido("la categoría no existe")
		}
		return err
	}
	if tipoMov != tipoCat {
		return invalido("la categoría no corresponde al tipo del movimiento")
	}
	_, err := s.db.Exec("UPDATE movimientos SET categoria_id=? WHERE id=?", categoriaID, id)
	return err
}
