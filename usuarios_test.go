package main

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// esquemaViejo es el de antes de existir usuario_id (datos ficticios en las pruebas).
const esquemaViejo = `
CREATE TABLE cuentas (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  nombre TEXT NOT NULL UNIQUE,
  saldo_inicial INTEGER NOT NULL DEFAULT 0,
  tipo TEXT NOT NULL DEFAULT 'cuenta' CHECK (tipo IN ('cuenta','tarjeta')),
  ultimos4 TEXT NOT NULL DEFAULT '',
  archivada INTEGER NOT NULL DEFAULT 0,
  categoria_defecto_id INTEGER
);
CREATE TABLE categorias (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  nombre TEXT NOT NULL,
  tipo TEXT NOT NULL CHECK (tipo IN ('ingreso','gasto')),
  oculta INTEGER NOT NULL DEFAULT 0,
  UNIQUE (nombre, tipo)
);
CREATE TABLE movimientos (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  tipo TEXT NOT NULL CHECK (tipo IN ('ingreso','gasto')),
  monto INTEGER NOT NULL CHECK (monto > 0),
  descripcion TEXT NOT NULL,
  fecha TEXT NOT NULL,
  cuenta_id INTEGER NOT NULL REFERENCES cuentas(id),
  categoria_id INTEGER NOT NULL REFERENCES categorias(id),
  origen TEXT NOT NULL DEFAULT 'manual',
  comercio TEXT NOT NULL DEFAULT '',
  lugar TEXT NOT NULL DEFAULT '',
  medio TEXT NOT NULL DEFAULT '',
  texto_original TEXT NOT NULL DEFAULT ''
);
CREATE TABLE reglas_comercio (
  patron TEXT PRIMARY KEY,
  comercio TEXT NOT NULL,
  lugar TEXT NOT NULL DEFAULT '',
  categoria_id INTEGER NOT NULL REFERENCES categorias(id)
);
CREATE TABLE ajustes (clave TEXT PRIMARY KEY, valor TEXT NOT NULL);
CREATE TABLE palabras_clave (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  palabra TEXT NOT NULL UNIQUE,
  completa INTEGER NOT NULL DEFAULT 0,
  categoria_id INTEGER NOT NULL REFERENCES categorias(id)
);
CREATE INDEX idx_mov_fecha ON movimientos(fecha);
INSERT INTO cuentas(id, nombre, saldo_inicial, tipo, ultimos4) VALUES (1,'Efectivo',5000,'cuenta',''),(2,'Visa de prueba',0,'tarjeta','1234');
INSERT INTO categorias(id, nombre, tipo) VALUES (1,'Alimentación','gasto'),(2,'Salario','ingreso');
INSERT INTO movimientos(id, tipo, monto, descripcion, fecha, cuenta_id, categoria_id, origen, comercio, texto_original)
  VALUES (7,'gasto',2550,'SUPER PRUEBA','2026-12-03',2,1,'apple-pay','Super Prueba','SUPER PRUEBA');
INSERT INTO reglas_comercio(patron, comercio, lugar, categoria_id) VALUES ('super prueba','Super Prueba','Zona 1',1);
INSERT INTO ajustes(clave, valor) VALUES ('moneda','$'),('api_token','abc123'),('configurado','1'),('palabras_sembradas','1'),('tarjetas_importadas','1');
INSERT INTO palabras_clave(id, palabra, completa, categoria_id) VALUES (3,'super',0,1);
`

func TestMigracionDeBaseSinUsuarios(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "vieja.db")
	vieja, err := sql.Open("sqlite", ruta)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vieja.Exec(esquemaViejo); err != nil {
		t.Fatal(err)
	}
	vieja.Close()

	// Se abre dos veces: la migración debe ser repetible y no perder nada.
	for i := 0; i < 2; i++ {
		s, err := Abrir(ruta, nil)
		if err != nil {
			t.Fatalf("abrir (vez %d): %v", i+1, err)
		}
		movs, err := s.Movimientos("2026-12", 0)
		// En la segunda pasada ya existe el movimiento nuevo que se agrega al final de la primera.
		if err != nil || len(movs) != 1+i || movs[len(movs)-1].ID != 7 || movs[len(movs)-1].Monto != 25.50 ||
			movs[len(movs)-1].Cuenta != "Visa de prueba" || movs[len(movs)-1].Origen != "apple-pay" {
			t.Fatalf("movimientos tras migrar: %+v, %v", movs, err)
		}
		if m, _ := s.Ajuste("moneda"); m != "$" {
			t.Errorf("moneda = %q, quería $", m)
		}
		if tk, _ := s.Ajuste("api_token"); tk != "abc123" {
			t.Errorf("la clave del Atajo se perdió: %q", tk)
		}
		palabras, _ := s.Palabras()
		if len(palabras) != 1 || palabras[0].ID != 3 || palabras[0].Palabra != "super" {
			t.Errorf("palabras tras migrar: %+v", palabras)
		}
		var n int
		s.db.QueryRow("SELECT COUNT(*) FROM reglas_comercio WHERE usuario_id = 1 AND patron = 'super prueba'").Scan(&n)
		if n != 1 {
			t.Errorf("la regla de comercio no pasó al usuario principal")
		}
		var fk int
		s.db.QueryRow("PRAGMA foreign_keys").Scan(&fk)
		if fk != 1 {
			t.Errorf("las claves foráneas deben quedar activas tras migrar")
		}
		if _, err := s.db.Exec("INSERT INTO movimientos(usuario_id,tipo,monto,descripcion,fecha,cuenta_id,categoria_id) VALUES(1,'gasto',100,'x','2026-12-04',999,1)"); err == nil {
			t.Errorf("la clave foránea de cuenta_id debería rechazar una cuenta inexistente")
		}
		// Los AUTOINCREMENT siguen donde iban.
		id, err := s.AgregarMovimiento(NuevoMovimiento{Tipo: "gasto", Monto: 10, Descripcion: "nuevo", Fecha: "2026-12-04", CuentaID: 1, CategoriaID: 1})
		if err != nil || id <= 7 {
			t.Errorf("id nuevo = %d, %v; debía ser mayor que 7", id, err)
		}
		s.Cerrar()
	}
}

func TestUsuariosAislados(t *testing.T) {
	a := nuevaBD(t)
	b, err := a.NuevoUsuario("Otra persona")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.NuevoUsuario("  "); !errors.Is(err, ErrInvalido) {
		t.Errorf("un usuario sin nombre debe ser inválido, obtuve %v", err)
	}

	// El mismo nombre de cuenta y de categoría es válido en usuarios distintos.
	if _, err := a.CrearCuenta("Ahorros", 100); err != nil {
		t.Fatal(err)
	}
	cb, err := b.CrearCuenta("Ahorros", 5)
	if err != nil {
		t.Fatalf("el segundo usuario debe poder usar el mismo nombre: %v", err)
	}
	if _, err := b.CrearCuenta("Ahorros", 5); !errors.Is(err, ErrInvalido) {
		t.Errorf("repetirlo dentro del mismo usuario sigue siendo inválido: %v", err)
	}
	catsB, _ := b.Categorias()
	if len(catsB) == 0 {
		t.Fatal("el usuario nuevo debe recibir las categorías iniciales")
	}
	var gasB int64
	for _, c := range catsB {
		if c.Tipo == "gasto" {
			gasB = c.ID
			break
		}
	}
	idB, err := b.AgregarMovimiento(NuevoMovimiento{Tipo: "gasto", Monto: 40, Descripcion: "Café", Fecha: "2026-12-02", CuentaID: cb.ID, CategoriaID: gasB})
	if err != nil {
		t.Fatal(err)
	}

	// A no ve nada de B.
	if movs, _ := a.Movimientos("2026-12", 0); len(movs) != 0 {
		t.Errorf("A ve movimientos de B: %+v", movs)
	}
	if r, _ := a.Resumen("2026-12"); r.Gastos != 0 {
		t.Errorf("el resumen de A incluye gastos de B: %+v", r)
	}
	if sug, _ := a.Sugerencias(); len(sug.Comercios) != 0 {
		t.Errorf("A ve comercios de B: %+v", sug.Comercios)
	}
	// A no puede tocar lo de B: ni borrar, ni editar, ni usar su cuenta o su categoría.
	if err := a.EliminarMovimiento(idB); !errors.Is(err, ErrNoExiste) {
		t.Errorf("A borró (o no distinguió) un movimiento de B: %v", err)
	}
	if err := a.CambiarCategoria(idB, gasB); !errors.Is(err, ErrNoExiste) {
		t.Errorf("A editó un movimiento de B: %v", err)
	}
	if _, err := a.AgregarMovimiento(NuevoMovimiento{Tipo: "gasto", Monto: 1, Descripcion: "x", CuentaID: cb.ID, CategoriaID: gasB}); !errors.Is(err, ErrInvalido) {
		t.Errorf("A usó la cuenta de B: %v", err)
	}
	if err := a.EditarCuenta(cb.ID, EdicionCuenta{Archivada: new(bool)}); !errors.Is(err, ErrNoExiste) {
		t.Errorf("A editó la cuenta de B: %v", err)
	}
	if err := a.EliminarCuenta(cb.ID); !errors.Is(err, ErrNoExiste) {
		t.Errorf("A eliminó la cuenta de B: %v", err)
	}
	if err := a.EliminarCategoria(gasB); !errors.Is(err, ErrNoExiste) {
		t.Errorf("A eliminó una categoría de B: %v", err)
	}
	if err := a.EliminarPalabra(1 << 40); !errors.Is(err, ErrNoExiste) {
		t.Errorf("eliminar una palabra inexistente debe dar ErrNoExiste: %v", err)
	}
	if movs, _ := b.Movimientos("2026-12", 0); len(movs) != 1 {
		t.Errorf("B perdió su movimiento: %+v", movs)
	}

	// Los ajustes son de cada quien.
	if err := b.GuardarMoneda("EUR"); err != nil {
		t.Fatal(err)
	}
	if m, _ := a.Ajuste("moneda"); m != "Q" {
		t.Errorf("la moneda de A cambió a %q", m)
	}
	tb, _ := b.Ajuste("api_token")
	ta, _ := a.Ajuste("api_token")
	if tb != "" && tb == ta {
		t.Errorf("A y B no deben compartir la clave del Atajo")
	}
}

type conectorDePrueba struct{ compras []Compra }

func (c conectorDePrueba) Nombre() string                      { return "prueba" }
func (c conectorDePrueba) Compras(time.Time) ([]Compra, error) { return c.compras, nil }

func TestImportarNoDuplica(t *testing.T) {
	s := nuevaBD(t)
	c := conectorDePrueba{compras: []Compra{
		{Texto: "CAFE UNO", Monto: 12.5, Tarjeta: "1234", Fecha: "2026-12-02", Ref: "msg-1"},
		{Texto: "GASOLINERA", Monto: 200, Tarjeta: "1234", Fecha: "2026-12-03", Ref: "msg-2"},
		{Texto: "SIN REF", Monto: 5, Tarjeta: "1234", Fecha: "2026-12-03"},
	}}
	n, d, err := s.Importar(c, time.Time{})
	if err != nil || n != 3 || d != 0 {
		t.Fatalf("primera importación: nuevas=%d duplicadas=%d err=%v", n, d, err)
	}
	// Segunda vez: las que tienen Ref no se repiten; la que no tiene Ref no se puede deduplicar.
	n, d, err = s.Importar(c, time.Time{})
	if err != nil || n != 1 || d != 2 {
		t.Fatalf("segunda importación: nuevas=%d duplicadas=%d err=%v", n, d, err)
	}
	movs, _ := s.Movimientos("2026-12", 0)
	if len(movs) != 4 {
		t.Fatalf("hay %d movimientos, esperaba 4", len(movs))
	}
	for _, m := range movs {
		if m.Origen != "prueba" {
			t.Errorf("origen = %q, esperaba %q", m.Origen, "prueba")
		}
	}
	// El mismo Ref de otro usuario o de otro origen no cuenta como duplicado.
	otro, _ := s.NuevoUsuario("Otro")
	if _, _, err := otro.RegistrarCompraDe("prueba", Compra{Texto: "CAFE UNO", Monto: 12.5, Ref: "msg-1"}); err != nil {
		t.Fatal(err)
	}
	if _, dup, _ := s.RegistrarCompraDe("correo", Compra{Texto: "CAFE UNO", Monto: 12.5, Ref: "msg-1"}); dup {
		t.Errorf("el mismo Ref con otro origen no debe ser duplicado")
	}
	if _, _, err := s.RegistrarCompraDe("prueba", Compra{Texto: "x", Monto: 0}); !errors.Is(err, ErrInvalido) {
		t.Errorf("un monto cero debe ser inválido: %v", err)
	}
	// Apple Pay sigue siendo un conector válido que no consulta nada.
	var _ Conector = ApplePay{}
	if n, d, err := s.Importar(ApplePay{}, time.Time{}); err != nil || n != 0 || d != 0 {
		t.Errorf("ApplePay no consulta: %d %d %v", n, d, err)
	}
}
