package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func nuevaBD(t *testing.T) *Store {
	t.Helper()
	s, err := Abrir(":memory:", tarjetasDePrueba)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Cerrar() })
	return s
}

func TestSaldosYResumen(t *testing.T) {
	s := nuevaBD(t)
	cats, _ := s.Categorias()
	var gas, ing int64
	for _, c := range cats {
		if c.Tipo == "gasto" && gas == 0 {
			gas = c.ID
		}
		if c.Tipo == "ingreso" && ing == 0 {
			ing = c.ID
		}
	}
	if _, err := s.AgregarMovimiento(NuevoMovimiento{Tipo: "ingreso", Monto: 1000, Descripcion: "Salario", Fecha: "2026-12-01", CuentaID: 2, CategoriaID: ing}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AgregarMovimiento(NuevoMovimiento{Tipo: "gasto", Monto: 250.50, Descripcion: "Súper", Fecha: "2026-12-05", CuentaID: 1, CategoriaID: gas}); err != nil {
		t.Fatal(err)
	}
	r, err := s.Resumen("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if r.Ingresos != 1000 || r.Gastos != 250.5 || r.SaldoMes != 749.5 || r.SaldoTotal != 749.5 {
		t.Fatalf("resumen incorrecto: %+v", r)
	}
	if len(r.PorCategoria) != 1 || r.PorCategoria[0].Total != 250.5 {
		t.Fatalf("categorías incorrectas: %+v", r.PorCategoria)
	}
	cs, _ := s.Cuentas("2026-12", false)
	if cs[0].Saldo != -250.5 || cs[1].Saldo != 1000 {
		t.Fatalf("saldos por cuenta incorrectos: %+v", cs)
	}
}

func TestValidaciones(t *testing.T) {
	s := nuevaBD(t)
	casos := []NuevoMovimiento{
		{Tipo: "otro", Monto: 1, Descripcion: "x", CuentaID: 1, CategoriaID: 1},
		{Tipo: "gasto", Monto: 0, Descripcion: "x", CuentaID: 1, CategoriaID: 1},
		{Tipo: "gasto", Monto: -5, Descripcion: "x", CuentaID: 1, CategoriaID: 1},
		{Tipo: "gasto", Monto: 5, Descripcion: "  ", CuentaID: 1, CategoriaID: 1},
		{Tipo: "gasto", Monto: 5, Descripcion: "x", Fecha: "ayer", CuentaID: 1, CategoriaID: 1},
		{Tipo: "gasto", Monto: 5, Descripcion: "x", CuentaID: 99, CategoriaID: 1},
		{Tipo: "gasto", Monto: 5, Descripcion: "x", CuentaID: 1, CategoriaID: 99},
		{Tipo: "gasto", Monto: 5, Descripcion: "x", CuentaID: 1, CategoriaID: 9}, // categoría 9 es de ingreso
	}
	for i, c := range casos {
		if _, err := s.AgregarMovimiento(c); err == nil {
			t.Errorf("caso %d: se esperaba error", i)
		}
	}
}

func TestEliminarYCuentaDuplicada(t *testing.T) {
	s := nuevaBD(t)
	id, _ := s.AgregarMovimiento(NuevoMovimiento{Tipo: "gasto", Monto: 5, Descripcion: "x", Fecha: "2026-12-01", CuentaID: 1, CategoriaID: 1})
	if err := s.EliminarMovimiento(id); err != nil {
		t.Fatal(err)
	}
	if err := s.EliminarMovimiento(id); err != ErrNoExiste {
		t.Fatalf("se esperaba ErrNoExiste, se obtuvo %v", err)
	}
	if _, err := s.CrearCuenta("Banco", 0); err == nil {
		t.Fatal("se esperaba error por cuenta duplicada")
	}
	c, err := s.CrearCuenta("Ahorros", 500)
	if err != nil || c.Saldo != 500 {
		t.Fatalf("cuenta nueva: %+v %v", c, err)
	}
}

func TestAPI(t *testing.T) {
	bd := nuevaBD(t)
	if err := bd.GuardarAjuste("api_token", "secreto"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(nuevoServidor(bd))
	defer srv.Close()

	post := func(cuerpo string) *http.Response {
		r, err := http.Post(srv.URL+"/api/movimientos", "application/json", bytes.NewBufferString(cuerpo))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := post(`{"tipo":"gasto","monto":3.5,"descripcion":"Café","fecha":"2026-12-10","cuenta_id":1,"categoria_id":1}`); r.StatusCode != http.StatusCreated {
		t.Fatalf("POST válido: %d", r.StatusCode)
	}
	if r := post(`{"tipo":"gasto","monto":-1,"descripcion":"x","cuenta_id":1,"categoria_id":1}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST inválido: %d", r.StatusCode)
	}
	r, _ := http.Get(srv.URL + "/api/movimientos?mes=2026-12")
	var movs []Movimiento
	json.NewDecoder(r.Body).Decode(&movs)
	if len(movs) != 1 || movs[0].Monto != 3.5 {
		t.Fatalf("listado: %+v", movs)
	}
	r, _ = http.Get(srv.URL + "/api/exportar.csv?mes=2026-12")
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatalf("csv: %d %s", r.StatusCode, r.Header.Get("Content-Type"))
	}
	if r, _ = http.Get(srv.URL + "/api/resumen?mes=mal"); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("mes inválido: %d", r.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/movimientos/999", nil)
	if r, _ = http.DefaultClient.Do(req); r.StatusCode != http.StatusNotFound {
		t.Fatalf("delete inexistente: %d", r.StatusCode)
	}
	// Apple Pay: sin token, token malo y token correcto
	ap := func(token, cuerpo string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/apple-pay", bytes.NewBufferString(cuerpo))
		if token != "" {
			req.Header.Set("X-Token", token)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	cuerpo := `{"comercio":"SHELL Zona 10","monto":"Q 215.50","tarjeta":"Ficohsa Gasolina","fecha":"2026-12-10"}`
	if r := ap("", cuerpo); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("sin token: %d", r.StatusCode)
	}
	if r := ap("malo", cuerpo); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token malo: %d", r.StatusCode)
	}
	r = ap("secreto", cuerpo)
	var res ResultadoApplePay
	json.NewDecoder(r.Body).Decode(&res)
	if r.StatusCode != http.StatusCreated || res.Tarjeta != "Ficohsa Gasolina" || res.Categoria != "Transporte" || res.Monto != 215.5 {
		t.Fatalf("apple pay: %d %+v", r.StatusCode, res)
	}
	r = ap("secreto", `{"comercio":"Algo raro","monto":10,"tarjeta":"Tarjeta desconocida"}`)
	json.NewDecoder(r.Body).Decode(&res)
	if r.StatusCode != http.StatusCreated || res.Tarjeta != tarjetaSinAsignar || res.Categoria != "Otros gastos" {
		t.Fatalf("sin asignar: %d %+v", r.StatusCode, res)
	}
	if r := ap("secreto", `{"comercio":"x","monto":"gratis"}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("monto inválido: %d", r.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/api/movimientos/1", bytes.NewBufferString(`{"comercio":"Café Barista","lugar":"Fontabella"}`))
	if r, _ = http.DefaultClient.Do(req); r.StatusCode != http.StatusOK {
		t.Fatalf("editar: %d", r.StatusCode)
	}
	r, _ = http.Get(srv.URL + "/api/sugerencias")
	var sug Sugerencias
	json.NewDecoder(r.Body).Decode(&sug)
	if len(sug.Lugares) != 1 || sug.Lugares[0] != "Fontabella" {
		t.Fatalf("sugerencias: %+v", sug)
	}
	if r, _ = http.Get(srv.URL + "/"); r.StatusCode != 200 {
		t.Fatalf("index: %d", r.StatusCode)
	}
}

func TestTarjetasYCambioDeCategoria(t *testing.T) {
	s := nuevaBD(t)
	cs, _ := s.Cuentas("2026-12", false)
	tarjetas := 0
	for _, c := range cs {
		if c.Tipo == "tarjeta" {
			tarjetas++
		}
	}
	if tarjetas != 7 {
		t.Fatalf("se esperaban 7 tarjetas, hay %d", tarjetas)
	}
	res, err := s.RegistrarCompra("Walmart Miraflores", 300, "BAC", "2026-12-11")
	if err != nil || res.Tarjeta != "BAC" || res.Categoria != "Alimentación" {
		t.Fatalf("compra: %+v %v", res, err)
	}
	r, _ := s.Resumen("2026-12")
	if r.GastosTarjeta != 300 || r.SaldoTotal != 0 {
		t.Fatalf("las tarjetas no deben afectar el saldo: %+v", r)
	}
	cats, _ := s.Categorias()
	var ocio int64
	for _, c := range cats {
		if c.Nombre == "Ocio" {
			ocio = c.ID
		}
	}
	if err := s.CambiarCategoria(res.ID, ocio); err != nil {
		t.Fatal(err)
	}
	if err := s.CambiarCategoria(res.ID, 9); err == nil { // 9 es categoría de ingreso
		t.Fatal("se esperaba error: tipo distinto")
	}
	if err := s.CambiarCategoria(9999, ocio); err != ErrNoExiste {
		t.Fatalf("se esperaba ErrNoExiste, se obtuvo %v", err)
	}
}

func idCategoria(t *testing.T, s *Store, nombre string) int64 {
	t.Helper()
	cats, _ := s.Categorias()
	for _, c := range cats {
		if c.Nombre == nombre {
			return c.ID
		}
	}
	t.Fatalf("no existe la categoría %q", nombre)
	return 0
}

func TestMedioDePago(t *testing.T) {
	s := nuevaBD(t)
	cs, _ := s.Cuentas("2026-12", false)
	var bac int64
	for _, c := range cs {
		if c.Nombre == "BAC" {
			bac = c.ID
		}
	}
	alta := func(cuenta int64, medio string) (int64, error) {
		return s.AgregarMovimiento(NuevoMovimiento{Tipo: "gasto", Monto: 10, Comercio: "Tienda", Lugar: " Oakland Mall ", Fecha: "2026-12-02", CuentaID: cuenta, CategoriaID: 1, Medio: medio})
	}
	if _, err := alta(1, ""); err != nil { // Efectivo
		t.Fatal(err)
	}
	if _, err := alta(2, "transferencia"); err != nil { // Banco
		t.Fatal(err)
	}
	if _, err := alta(2, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := alta(bac, "efectivo"); err != nil { // una tarjeta siempre es "tarjeta"
		t.Fatal(err)
	}
	if _, err := alta(1, "bitcoin"); err == nil {
		t.Fatal("se esperaba error por medio inválido")
	}
	movs, _ := s.Movimientos("2026-12", 0)
	esperado := []string{"tarjeta", "debito", "transferencia", "efectivo"} // del más reciente al más antiguo
	if len(movs) != 4 {
		t.Fatalf("movimientos: %d", len(movs))
	}
	for i, m := range movs {
		if m.Medio != esperado[i] || m.Comercio != "Tienda" || m.Lugar != "Oakland Mall" || m.Descripcion != "Tienda" {
			t.Errorf("mov %d: %+v", i, m)
		}
	}
}

func TestCorreccionesSeRecuerdan(t *testing.T) {
	s := nuevaBD(t)
	ocio := idCategoria(t, s, "Ocio")
	r1, err := s.RegistrarCompra("SHELL ZONA 10", 100, "BAC", "2026-12-01")
	if err != nil || r1.Comercio != "SHELL ZONA 10" || r1.Categoria != "Transporte" {
		t.Fatalf("primera compra: %+v %v", r1, err)
	}
	com, lug := "Shell", "Zona 10"
	if err := s.EditarMovimiento(r1.ID, Edicion{CategoriaID: &ocio, Comercio: &com, Lugar: &lug}); err != nil {
		t.Fatal(err)
	}
	// mismo texto: aplica la corrección completa
	r2, err := s.RegistrarCompra("Shell Zona 10", 50, "BAC", "2026-12-02")
	if err != nil || r2.Comercio != "Shell" || r2.Lugar != "Zona 10" || r2.Categoria != "Ocio" {
		t.Fatalf("regla no aplicada: %+v %v", r2, err)
	}
	// otro texto que contiene un comercio conocido: usa su nombre y su categoría, sin lugar
	r3, err := s.RegistrarCompra("SHELL ROOSEVELT", 50, "BAC", "2026-12-03")
	if err != nil || r3.Comercio != "Shell" || r3.Lugar != "" || r3.Categoria != "Ocio" {
		t.Fatalf("comercio conocido: %+v %v", r3, err)
	}
	// un lugar ya usado se reconoce dentro del texto
	if _, err := s.AgregarMovimiento(NuevoMovimiento{Tipo: "gasto", Monto: 5, Comercio: "Helados", Lugar: "Pradera Concepción", Fecha: "2026-12-03", CuentaID: 1, CategoriaID: 1}); err != nil {
		t.Fatal(err)
	}
	r4, err := s.RegistrarCompra("ZARA PRADERA CONCEPCION", 300, "BI", "2026-12-04")
	if err != nil || r4.Lugar != "Pradera Concepción" || r4.Comercio != "ZARA PRADERA CONCEPCION" || r4.Categoria != "Otros gastos" {
		t.Fatalf("lugar conocido: %+v %v", r4, err)
	}
	vacio := " "
	if err := s.EditarMovimiento(r4.ID, Edicion{Comercio: &vacio}); err == nil {
		t.Fatal("se esperaba error por comercio vacío")
	}
	sug, err := s.Sugerencias()
	if err != nil || len(sug.Lugares) != 2 || len(sug.Comercios) != 3 {
		t.Fatalf("sugerencias: %+v %v", sug, err)
	}
}
