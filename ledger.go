package main

import (
	"context"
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
	s := &Store{db: db, uid: UsuarioPrincipal}
	if err := crearEsquema(db, ruta == ":memory:"); err != nil {
		return nil, err
	}
	if err := s.migrar(); err != nil {
		return nil, err
	}
	if err := crearIndices(db); err != nil {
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
	id, err := repoUsuarios{q: s.db}.Crear(nombre)
	if err != nil {
		return nil, err
	}
	u := s.ParaUsuario(id)
	if err := u.sembrar(); err != nil {
		return nil, err
	}
	return u, u.prepararConfig(nil)
}

// TarjetaConfig describe una tarjeta a importar la primera vez (archivo JSON opcional, ver main.go).
type TarjetaConfig struct {
	Nombre   string `json:"nombre"`
	Ultimos4 string `json:"ultimos4"`
}

func (s *Store) asegurarTarjetas(tarjetas []TarjetaConfig) error {
	for _, t := range tarjetas {
		if err := s.cuentas().CrearSiFalta(t.Nombre, "tarjeta", t.Ultimos4); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Cerrar() error { return s.db.Close() }

// Ping comprueba que la base de datos responde antes de que venza ctx.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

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
	if hay, err := s.categorias().HayAlguna(); err != nil || hay {
		return err
	}
	for _, nombre := range []string{"Alimentación", "Transporte", "Vivienda", "Servicios", "Salud", "Educación", "Ocio", "Otros gastos"} {
		if _, err := s.categorias().Crear(nombre, "gasto"); err != nil {
			return err
		}
	}
	for _, nombre := range []string{"Salario", "Ventas", "Otros ingresos"} {
		if _, err := s.categorias().Crear(nombre, "ingreso"); err != nil {
			return err
		}
	}
	for _, nombre := range []string{"Efectivo", "Banco"} {
		if _, err := s.cuentas().Crear(nombre, "cuenta", "", 0, nil); err != nil {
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
	return s.cuentas().Listar(mes, todas)
}

func (s *Store) CrearCuenta(nombre string, saldoInicial float64) (Cuenta, error) {
	return s.CrearCuentaNueva(NuevaCuenta{Nombre: nombre, Tipo: "cuenta", SaldoInicial: saldoInicial})
}

func (s *Store) Categorias() ([]Categoria, error) { return s.categorias().Listar() }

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
	cuenta, err := s.cuentas().Obtener(n.CuentaID)
	if errors.Is(err, ErrNoExiste) {
		return 0, invalido("la cuenta no existe")
	}
	if err != nil {
		return 0, err
	}
	medio, err := medioDePago(n.Tipo, cuenta.Tipo, cuenta.Nombre, n.Medio)
	if err != nil {
		return 0, err
	}
	existe, err := s.categorias().ExisteDeTipo(n.CategoriaID, n.Tipo)
	if err != nil {
		return 0, err
	}
	if !existe {
		return 0, invalido("la categoría no existe o no corresponde al tipo %q", n.Tipo)
	}
	return s.movimientos().Insertar(filaMovimiento{
		Tipo: n.Tipo, Centavos: aCentavos(n.Monto), Descripcion: n.Descripcion, Fecha: n.Fecha,
		CuentaID: n.CuentaID, CategoriaID: n.CategoriaID, Comercio: n.Comercio, Lugar: n.Lugar, Medio: medio,
	})
}

// Movimientos lista los del mes (AAAA-MM), opcionalmente de una sola cuenta (cuentaID > 0).
func (s *Store) Movimientos(mes string, cuentaID int64) ([]Movimiento, error) {
	if err := validarMes(mes); err != nil {
		return nil, err
	}
	return s.movimientos().Listar(mes, cuentaID)
}

func (s *Store) EliminarMovimiento(id int64) error { return s.movimientos().Eliminar(id) }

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
	m := s.movimientos()
	r := Resumen{Mes: mes}
	ing, gas, err := m.TotalesDelMes(mes)
	if err != nil {
		return r, err
	}
	inicial, ingT, gasT, err := m.AcumuladoDeCuentas()
	if err != nil {
		return r, err
	}
	gasTarj, err := m.GastoEnTarjetas(mes)
	if err != nil {
		return r, err
	}
	r.GastosTarjeta = deCentavos(gasTarj)
	r.Ingresos, r.Gastos = deCentavos(ing), deCentavos(gas)
	r.SaldoMes = deCentavos(ing - gas)
	r.SaldoTotal = deCentavos(inicial + ingT - gasT)
	r.PorCategoria, err = m.GastoPorCategoria(mes)
	return r, err
}

// CambiarCategoria reasigna la categoría de un movimiento (debe ser del mismo tipo).
func (s *Store) CambiarCategoria(id, categoriaID int64) error {
	return s.EditarMovimiento(id, Edicion{CategoriaID: &categoriaID})
}

// EditarMovimiento corrige categoría, comercio o lugar. Si el movimiento llegó por Apple Pay,
// la corrección se guarda como regla y se aplica sola a las próximas compras con el mismo texto.
func (s *Store) EditarMovimiento(id int64, e Edicion) error {
	d, err := s.movimientos().Editables(id)
	if err != nil {
		return err
	}
	tipo, catID, comercio, lugar := d.Tipo, d.CategoriaID, d.Comercio, d.Lugar
	if e.CategoriaID != nil {
		_, tipoCat, _, err := s.categorias().Obtener(*e.CategoriaID)
		if errors.Is(err, ErrNoExiste) {
			return invalido("la categoría no existe")
		}
		if err != nil {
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
	patron := normalizar(d.TextoOriginal)
	// La corrección y la regla que la recuerda se guardan juntas o no se guarda ninguna.
	return s.enTx(func(tx *sql.Tx) error {
		if err := (repoMovimientos{q: tx, uid: s.uid}).Reclasificar(id, catID, comercio, lugar); err != nil {
			return err
		}
		if patron == "" {
			return nil
		}
		if comercio == "" {
			comercio = d.Descripcion
		}
		return repoReglas{q: tx, uid: s.uid}.Guardar(patron, regla{Comercio: comercio, Lugar: lugar, CategoriaID: catID})
	})
}

// Sugerencias devuelve los comercios y lugares ya usados, para autocompletar.
func (s *Store) Sugerencias() (Sugerencias, error) {
	out := Sugerencias{Comercios: []ComercioConocido{}, Lugares: []string{}}
	var err error
	if out.Comercios, err = s.movimientos().ComerciosConocidos(); err != nil {
		return out, err
	}
	out.Lugares, err = s.movimientos().LugaresConocidos()
	return out, err
}
