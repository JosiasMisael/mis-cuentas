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
	// Archivada: ya no se usa, pero conserva su historial. CategoriaDefectoID: categoría que reciben
	// las compras de esta tarjeta cuando el comercio no da ninguna pista (0 = ninguna).
	Archivada          bool  `json:"archivada"`
	CategoriaDefectoID int64 `json:"categoria_defecto_id"`
}

type Categoria struct {
	ID     int64  `json:"id"`
	Nombre string `json:"nombre"`
	Tipo   string `json:"tipo"`
	Oculta bool   `json:"oculta"` // no se ofrece para movimientos nuevos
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
	Comercio    string  `json:"comercio"`
	Lugar       string  `json:"lugar"` // centro comercial o sucursal
	Medio       string  `json:"medio"` // tarjeta, efectivo, debito o transferencia
}

type NuevoMovimiento struct {
	Tipo        string  `json:"tipo"`
	Monto       float64 `json:"monto"`
	Descripcion string  `json:"descripcion"`
	Fecha       string  `json:"fecha"`
	CuentaID    int64   `json:"cuenta_id"`
	CategoriaID int64   `json:"categoria_id"`
	Comercio    string  `json:"comercio"`
	Lugar       string  `json:"lugar"`
	Medio       string  `json:"medio"`
}

// Edicion lleva los campos que se quieren cambiar de un movimiento (nil = no tocar).
type Edicion struct {
	CategoriaID *int64  `json:"categoria_id"`
	Comercio    *string `json:"comercio"`
	Lugar       *string `json:"lugar"`
}

// ComercioConocido es un comercio ya usado, con su última categoría y lugar.
type ComercioConocido struct {
	Nombre      string `json:"nombre"`
	CategoriaID int64  `json:"categoria_id"`
	Lugar       string `json:"lugar"`
}

type Sugerencias struct {
	Comercios []ComercioConocido `json:"comercios"`
	Lugares   []string           `json:"lugares"`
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

// UsuarioPrincipal es el único usuario de hoy; todas las tablas ya guardan a quién pertenece cada fila.
const UsuarioPrincipal int64 = 1

// Store encapsula el acceso a la base de datos SQLite para un usuario (uid).
type Store struct {
	db  *sql.DB
	uid int64
}

const esquema = `
CREATE TABLE IF NOT EXISTS usuarios (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  nombre TEXT NOT NULL,
  creado TEXT NOT NULL DEFAULT (date('now'))
);
CREATE TABLE IF NOT EXISTS cuentas (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  usuario_id INTEGER NOT NULL REFERENCES usuarios(id),
  nombre TEXT NOT NULL,
  saldo_inicial INTEGER NOT NULL DEFAULT 0,
  tipo TEXT NOT NULL DEFAULT 'cuenta' CHECK (tipo IN ('cuenta','tarjeta')),
  ultimos4 TEXT NOT NULL DEFAULT '',
  archivada INTEGER NOT NULL DEFAULT 0,
  categoria_defecto_id INTEGER,
  UNIQUE (usuario_id, nombre)
);
CREATE TABLE IF NOT EXISTS categorias (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  usuario_id INTEGER NOT NULL REFERENCES usuarios(id),
  nombre TEXT NOT NULL,
  tipo TEXT NOT NULL CHECK (tipo IN ('ingreso','gasto')),
  oculta INTEGER NOT NULL DEFAULT 0,
  UNIQUE (usuario_id, nombre, tipo)
);
CREATE TABLE IF NOT EXISTS movimientos (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  usuario_id INTEGER NOT NULL REFERENCES usuarios(id),
  tipo TEXT NOT NULL CHECK (tipo IN ('ingreso','gasto')),
  monto INTEGER NOT NULL CHECK (monto > 0),
  descripcion TEXT NOT NULL,
  fecha TEXT NOT NULL,
  cuenta_id INTEGER NOT NULL REFERENCES cuentas(id),
  categoria_id INTEGER NOT NULL REFERENCES categorias(id),
  origen TEXT NOT NULL DEFAULT 'manual',
  origen_ref TEXT NOT NULL DEFAULT '',
  comercio TEXT NOT NULL DEFAULT '',
  lugar TEXT NOT NULL DEFAULT '',
  medio TEXT NOT NULL DEFAULT '',
  texto_original TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS reglas_comercio (
  usuario_id INTEGER NOT NULL REFERENCES usuarios(id),
  patron TEXT NOT NULL,
  comercio TEXT NOT NULL,
  lugar TEXT NOT NULL DEFAULT '',
  categoria_id INTEGER NOT NULL REFERENCES categorias(id),
  PRIMARY KEY (usuario_id, patron)
);
CREATE TABLE IF NOT EXISTS ajustes (
  usuario_id INTEGER NOT NULL REFERENCES usuarios(id),
  clave TEXT NOT NULL,
  valor TEXT NOT NULL,
  PRIMARY KEY (usuario_id, clave)
);
CREATE TABLE IF NOT EXISTS palabras_clave (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  usuario_id INTEGER NOT NULL REFERENCES usuarios(id),
  palabra TEXT NOT NULL,
  completa INTEGER NOT NULL DEFAULT 0,
  categoria_id INTEGER NOT NULL REFERENCES categorias(id),
  UNIQUE (usuario_id, palabra)
);
`

// Los índices van aparte: en una base vieja solo pueden crearse después de añadir usuario_id (ver migrar).
const indices = `
CREATE INDEX IF NOT EXISTS idx_mov_fecha ON movimientos(usuario_id, fecha);
CREATE UNIQUE INDEX IF NOT EXISTS idx_mov_origen_ref ON movimientos(usuario_id, origen, origen_ref) WHERE origen_ref != '';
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
	s := &Store{db: db, uid: UsuarioPrincipal}
	if _, err := db.Exec("INSERT OR IGNORE INTO usuarios(id, nombre) VALUES(?, 'Principal')", UsuarioPrincipal); err != nil {
		return nil, err
	}
	if err := s.migrar(); err != nil {
		return nil, err
	}
	if _, err := db.Exec(indices); err != nil {
		return nil, err
	}
	if err := s.sembrar(); err != nil {
		return nil, err
	}
	return s, s.prepararConfig(tarjetas)
}

// ParaUsuario devuelve un Store que comparte la base de datos pero ve solo los datos de ese usuario.
func (s *Store) ParaUsuario(id int64) *Store { return &Store{db: s.db, uid: id} }

// NuevoUsuario crea un usuario con sus categorías y ajustes iniciales y devuelve su Store.
func (s *Store) NuevoUsuario(nombre string) (*Store, error) {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return nil, invalido("el nombre del usuario no puede estar vacío")
	}
	res, err := s.db.Exec("INSERT INTO usuarios(nombre) VALUES(?)", nombre)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	u := s.ParaUsuario(id)
	if err := u.sembrar(); err != nil {
		return nil, err
	}
	return u, u.prepararConfig(nil)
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

// TarjetaConfig describe una tarjeta a importar la primera vez (archivo JSON opcional, ver main.go).
type TarjetaConfig struct {
	Nombre   string `json:"nombre"`
	Ultimos4 string `json:"ultimos4"`
}

func (s *Store) asegurarTarjetas(tarjetas []TarjetaConfig) error {
	for _, t := range tarjetas {
		if _, err := s.db.Exec("INSERT OR IGNORE INTO cuentas(usuario_id, nombre, tipo, ultimos4) VALUES(?, ?, 'tarjeta', ?)", s.uid, t.Nombre, t.Ultimos4); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Cerrar() error { return s.db.Close() }

// enTx ejecuta f dentro de una transacción: si f devuelve error se deshace todo, y si no, se confirma.
// Con una sola conexión, dentro de f hay que usar solo tx (no s.db), o la consulta se queda esperando.
func (s *Store) enTx(f func(tx *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // tras Commit no hace nada
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) sembrar() error {
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM categorias WHERE usuario_id = ?", s.uid).Scan(&n); err != nil || n > 0 {
		return err
	}
	for _, nombre := range []string{"Alimentación", "Transporte", "Vivienda", "Servicios", "Salud", "Educación", "Ocio", "Otros gastos"} {
		if _, err := s.db.Exec("INSERT INTO categorias(usuario_id, nombre, tipo) VALUES(?, ?, 'gasto')", s.uid, nombre); err != nil {
			return err
		}
	}
	for _, nombre := range []string{"Salario", "Ventas", "Otros ingresos"} {
		if _, err := s.db.Exec("INSERT INTO categorias(usuario_id, nombre, tipo) VALUES(?, ?, 'ingreso')", s.uid, nombre); err != nil {
			return err
		}
	}
	for _, nombre := range []string{"Efectivo", "Banco"} {
		if _, err := s.db.Exec("INSERT INTO cuentas(usuario_id, nombre) VALUES(?, ?)", s.uid, nombre); err != nil {
			return err
		}
	}
	return nil
}

func aCentavos(v float64) int64  { return int64(math.Round(v * 100)) }
func deCentavos(c int64) float64 { return float64(c) / 100 }

// Cuentas devuelve cuentas y tarjetas. GastoMes es lo gastado en el mes indicado (AAAA-MM).
// Las archivadas solo se incluyen si todas es true.
func (s *Store) Cuentas(mes string, todas bool) ([]Cuenta, error) {
	if err := validarMes(mes); err != nil {
		return nil, err
	}
	incluir := 0
	if todas {
		incluir = 1
	}
	rows, err := s.db.Query(`
		SELECT c.id, c.nombre, c.tipo, c.ultimos4, c.archivada, COALESCE(c.categoria_defecto_id, 0),
		  c.saldo_inicial + COALESCE(SUM(CASE m.tipo WHEN 'ingreso' THEN m.monto ELSE -m.monto END), 0),
		  COALESCE(SUM(CASE WHEN m.tipo = 'gasto' AND substr(m.fecha,1,7) = ? THEN m.monto END), 0)
		FROM cuentas c LEFT JOIN movimientos m ON m.cuenta_id = c.id
		WHERE c.usuario_id = ? AND (? = 1 OR c.archivada = 0)
		GROUP BY c.id ORDER BY (c.tipo = 'tarjeta'), c.id`, mes, s.uid, incluir)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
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

func (s *Store) CrearCuenta(nombre string, saldoInicial float64) (Cuenta, error) {
	return s.CrearCuentaNueva(NuevaCuenta{Nombre: nombre, Tipo: "cuenta", SaldoInicial: saldoInicial})
}

func (s *Store) Categorias() ([]Categoria, error) {
	rows, err := s.db.Query("SELECT id, nombre, tipo, oculta FROM categorias WHERE usuario_id = ? ORDER BY tipo DESC, id", s.uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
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

// medioDePago decide el medio de un movimiento según la cuenta usada y lo que pidió el usuario.
func medioDePago(tipoMov, tipoCuenta, nombreCuenta, pedido string) (string, error) {
	switch pedido {
	case "", "tarjeta", "efectivo", "debito", "transferencia":
	default:
		return "", invalido("el medio de pago debe ser tarjeta, efectivo, debito o transferencia")
	}
	if tipoCuenta == "tarjeta" {
		return "tarjeta", nil
	}
	if pedido != "" && pedido != "tarjeta" {
		return pedido, nil
	}
	if tipoMov == "ingreso" {
		return "", nil
	}
	if normalizar(nombreCuenta) == "efectivo" {
		return "efectivo", nil
	}
	return "debito", nil
}

func (s *Store) AgregarMovimiento(n NuevoMovimiento) (int64, error) {
	n.Descripcion = strings.TrimSpace(n.Descripcion)
	n.Comercio = strings.TrimSpace(n.Comercio)
	n.Lugar = strings.TrimSpace(n.Lugar)
	if n.Tipo != "ingreso" && n.Tipo != "gasto" {
		return 0, invalido("el tipo debe ser 'ingreso' o 'gasto'")
	}
	if n.Monto <= 0 || math.IsNaN(n.Monto) || math.IsInf(n.Monto, 0) {
		return 0, invalido("el monto debe ser mayor que cero")
	}
	if n.Descripcion == "" {
		n.Descripcion = n.Comercio
	}
	if n.Descripcion == "" {
		return 0, invalido("escribe el comercio o una descripción")
	}
	if n.Tipo == "gasto" && n.Comercio == "" {
		n.Comercio = n.Descripcion
	}
	if n.Fecha == "" {
		n.Fecha = time.Now().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", n.Fecha); err != nil {
		return 0, invalido("la fecha debe tener formato AAAA-MM-DD")
	}
	var tipoCuenta, nombreCuenta string
	if err := s.db.QueryRow("SELECT tipo, nombre FROM cuentas WHERE id=? AND usuario_id=?", n.CuentaID, s.uid).Scan(&tipoCuenta, &nombreCuenta); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, invalido("la cuenta no existe")
		}
		return 0, err
	}
	medio, err := medioDePago(n.Tipo, tipoCuenta, nombreCuenta, n.Medio)
	if err != nil {
		return 0, err
	}
	var existe int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM categorias WHERE id=? AND tipo=? AND usuario_id=?", n.CategoriaID, n.Tipo, s.uid).Scan(&existe); err != nil {
		return 0, err
	}
	if existe == 0 {
		return 0, invalido("la categoría no existe o no corresponde al tipo %q", n.Tipo)
	}
	res, err := s.db.Exec(
		"INSERT INTO movimientos(usuario_id,tipo,monto,descripcion,fecha,cuenta_id,categoria_id,comercio,lugar,medio) VALUES(?,?,?,?,?,?,?,?,?,?)",
		s.uid, n.Tipo, aCentavos(n.Monto), n.Descripcion, n.Fecha, n.CuentaID, n.CategoriaID, n.Comercio, n.Lugar, medio)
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
		SELECT m.id, m.tipo, m.monto, m.descripcion, m.fecha, m.cuenta_id, c.nombre, m.categoria_id, g.nombre, m.origen, m.comercio, m.lugar, m.medio
		FROM movimientos m
		JOIN cuentas c ON c.id = m.cuenta_id
		JOIN categorias g ON g.id = m.categoria_id
		WHERE m.usuario_id = ? AND substr(m.fecha,1,7) = ? AND (? = 0 OR m.cuenta_id = ?)
		ORDER BY m.fecha DESC, m.id DESC`, s.uid, mes, cuentaID, cuentaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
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

func (s *Store) EliminarMovimiento(id int64) error {
	res, err := s.db.Exec("DELETE FROM movimientos WHERE id=? AND usuario_id=?", id, s.uid)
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
		FROM movimientos WHERE usuario_id = ? AND substr(fecha,1,7) = ?`, s.uid, mes).Scan(&ing, &gas)
	if err != nil {
		return r, err
	}
	var inicial, ingT, gasT, gasTarj int64
	err = s.db.QueryRow(`
		SELECT (SELECT COALESCE(SUM(saldo_inicial),0) FROM cuentas WHERE tipo = 'cuenta' AND usuario_id = ?),
		       COALESCE(SUM(CASE WHEN c.tipo = 'cuenta' AND m.tipo = 'ingreso' THEN m.monto END),0),
		       COALESCE(SUM(CASE WHEN c.tipo = 'cuenta' AND m.tipo = 'gasto' THEN m.monto END),0)
		FROM movimientos m JOIN cuentas c ON c.id = m.cuenta_id WHERE m.usuario_id = ?`, s.uid, s.uid).Scan(&inicial, &ingT, &gasT)
	if err != nil {
		return r, err
	}
	err = s.db.QueryRow(`
		SELECT COALESCE(SUM(m.monto),0) FROM movimientos m JOIN cuentas c ON c.id = m.cuenta_id
		WHERE m.usuario_id = ? AND c.tipo = 'tarjeta' AND m.tipo = 'gasto' AND substr(m.fecha,1,7) = ?`, s.uid, mes).Scan(&gasTarj)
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
		WHERE m.usuario_id = ? AND m.tipo='gasto' AND substr(m.fecha,1,7) = ?
		GROUP BY g.id ORDER BY SUM(m.monto) DESC`, s.uid, mes)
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
	return s.EditarMovimiento(id, Edicion{CategoriaID: &categoriaID})
}

// EditarMovimiento corrige categoría, comercio o lugar. Si el movimiento llegó por Apple Pay,
// la corrección se guarda como regla y se aplica sola a las próximas compras con el mismo texto.
func (s *Store) EditarMovimiento(id int64, e Edicion) error {
	var tipo, comercio, lugar, original, descripcion string
	var catID int64
	err := s.db.QueryRow("SELECT tipo, categoria_id, comercio, lugar, texto_original, descripcion FROM movimientos WHERE id=? AND usuario_id=?", id, s.uid).
		Scan(&tipo, &catID, &comercio, &lugar, &original, &descripcion)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoExiste
		}
		return err
	}
	if e.CategoriaID != nil {
		var tipoCat string
		if err := s.db.QueryRow("SELECT tipo FROM categorias WHERE id=? AND usuario_id=?", *e.CategoriaID, s.uid).Scan(&tipoCat); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return invalido("la categoría no existe")
			}
			return err
		}
		if tipoCat != tipo {
			return invalido("la categoría no corresponde al tipo del movimiento")
		}
		catID = *e.CategoriaID
	}
	if e.Comercio != nil {
		comercio = strings.TrimSpace(*e.Comercio)
		if comercio == "" {
			return invalido("el comercio no puede estar vacío")
		}
	}
	if e.Lugar != nil {
		lugar = strings.TrimSpace(*e.Lugar)
	}
	patron := normalizar(original)
	return s.enTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE movimientos SET categoria_id=?, comercio=?, lugar=? WHERE id=? AND usuario_id=?", catID, comercio, lugar, id, s.uid); err != nil {
			return err
		}
		if patron == "" {
			return nil
		}
		if comercio == "" {
			comercio = descripcion
		}
		_, err := tx.Exec(`
			INSERT INTO reglas_comercio(usuario_id, patron, comercio, lugar, categoria_id) VALUES(?,?,?,?,?)
			ON CONFLICT(usuario_id, patron) DO UPDATE SET comercio=excluded.comercio, lugar=excluded.lugar, categoria_id=excluded.categoria_id`,
			s.uid, patron, comercio, lugar, catID)
		return err
	})
}

// Sugerencias devuelve los comercios y lugares ya usados, para autocompletar.
func (s *Store) Sugerencias() (Sugerencias, error) {
	out := Sugerencias{Comercios: []ComercioConocido{}, Lugares: []string{}}
	rows, err := s.db.Query(`
		SELECT m.comercio, m.categoria_id, m.lugar FROM movimientos m
		WHERE m.usuario_id = ? AND m.tipo = 'gasto' AND m.comercio != ''
		  AND m.id = (SELECT MAX(x.id) FROM movimientos x WHERE x.usuario_id = m.usuario_id AND x.tipo = 'gasto' AND x.comercio = m.comercio)
		ORDER BY m.comercio COLLATE NOCASE`, s.uid)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var c ComercioConocido
		if err := rows.Scan(&c.Nombre, &c.CategoriaID, &c.Lugar); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Comercios = append(out.Comercios, c)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows, err = s.db.Query("SELECT DISTINCT lugar FROM movimientos WHERE usuario_id = ? AND lugar != '' ORDER BY lugar COLLATE NOCASE", s.uid)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return out, err
		}
		out.Lugares = append(out.Lugares, l)
	}
	return out, rows.Err()
}
