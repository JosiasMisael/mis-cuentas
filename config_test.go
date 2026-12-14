package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestConfigInicial(t *testing.T) {
	s := nuevaBD(t)
	c, err := s.Config()
	if err != nil || c.Moneda != "Q" || !c.Configurado { // hay tarjetas de prueba: se considera en uso
		t.Fatalf("config: %+v %v", c, err)
	}
	vacia, err := Abrir(":memory:", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer vacia.Cerrar()
	if c, _ := vacia.Config(); c.Configurado {
		t.Fatal("una instalación nueva debe mostrar la bienvenida")
	}
	if err := vacia.PrepararToken(""); err != nil {
		t.Fatal(err)
	}
	c, _ = vacia.Config()
	if len(c.Token) != 32 {
		t.Fatalf("token generado: %q", c.Token)
	}
	if err := vacia.PrepararToken("otro"); err != nil { // no pisa una clave existente
		t.Fatal(err)
	}
	if c2, _ := vacia.Config(); c2.Token != c.Token {
		t.Fatal("PrepararToken no debe cambiar una clave existente")
	}
	nuevo, err := vacia.RegenerarToken()
	if err != nil || nuevo == c.Token {
		t.Fatalf("regenerar: %q %v", nuevo, err)
	}
	if err := vacia.GuardarMoneda("  "); err == nil {
		t.Fatal("moneda vacía debe fallar")
	}
	if err := vacia.GuardarMoneda("MXN"); err != nil {
		t.Fatal(err)
	}
}

func TestCuentasConfigurables(t *testing.T) {
	s := nuevaBD(t)
	transporte := idCategoria(t, s, "Transporte")
	salario := idCategoria(t, s, "Salario")
	tj, err := s.CrearCuentaNueva(NuevaCuenta{Nombre: "Visa Viajes", Tipo: "tarjeta", Ultimos4: "9090", SaldoInicial: 500})
	if err != nil || tj.Tipo != "tarjeta" || tj.Saldo != 0 {
		t.Fatalf("tarjeta nueva: %+v %v", tj, err)
	}
	for _, mala := range []NuevaCuenta{
		{Nombre: "", Tipo: "tarjeta"},
		{Nombre: "X", Tipo: "cripto"},
		{Nombre: "X", Tipo: "tarjeta", Ultimos4: "12"},
		{Nombre: "Visa Viajes", Tipo: "tarjeta"},
		{Nombre: "Y", Tipo: "tarjeta", CategoriaDefectoID: salario},
	} {
		if _, err := s.CrearCuentaNueva(mala); err == nil {
			t.Errorf("se esperaba error para %+v", mala)
		}
	}
	// La compra se reconoce por los últimos 4 dígitos y cae en la categoría por defecto de la tarjeta.
	if err := s.EditarCuenta(tj.ID, EdicionCuenta{CategoriaDefectoID: &transporte}); err != nil {
		t.Fatal(err)
	}
	r, err := s.RegistrarCompra("Comercio desconocido", 10, "•••• 9090", "2026-12-01")
	if err != nil || r.Tarjeta != "Visa Viajes" || r.Categoria != "Transporte" {
		t.Fatalf("compra: %+v %v", r, err)
	}
	// La tarjeta "de gasolina" conserva Transporte por defecto; las demás caen en Otros gastos.
	if r, _ := s.RegistrarCompra("Kiosko ABC", 10, "Ficohsa Gasolina", "2026-12-01"); r.Categoria != "Transporte" {
		t.Fatalf("gasolina: %+v", r)
	}
	if r, _ := s.RegistrarCompra("Puesto XYZ", 10, "BAC", "2026-12-01"); r.Categoria != "Otros gastos" {
		t.Fatalf("reserva: %+v", r)
	}
	// Con movimientos no se elimina: se archiva, deja de listarse y Apple Pay ya no la usa.
	if err := s.EliminarCuenta(tj.ID); err == nil {
		t.Fatal("no debe eliminarse una tarjeta con movimientos")
	}
	si, nombre := true, "Visa Vieja"
	if err := s.EditarCuenta(tj.ID, EdicionCuenta{Archivada: &si, Nombre: &nombre}); err != nil {
		t.Fatal(err)
	}
	activas, _ := s.Cuentas("2026-12", false)
	todas, _ := s.Cuentas("2026-12", true)
	if len(todas) != len(activas)+1 {
		t.Fatalf("archivadas: %d activas, %d en total", len(activas), len(todas))
	}
	if r, _ := s.RegistrarCompra("Otra", 10, "9090", "2026-12-02"); r.Tarjeta != tarjetaSinAsignar {
		t.Fatalf("una tarjeta archivada no debe recibir compras: %+v", r)
	}
	dup := "BAC"
	if err := s.EditarCuenta(tj.ID, EdicionCuenta{Nombre: &dup}); err == nil {
		t.Fatal("nombre duplicado debe fallar")
	}
	sinUso, _ := s.CrearCuentaNueva(NuevaCuenta{Nombre: "Temporal"})
	if err := s.EliminarCuenta(sinUso.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.EliminarCuenta(sinUso.ID); !errors.Is(err, ErrNoExiste) {
		t.Fatalf("se esperaba ErrNoExiste: %v", err)
	}
}

func TestCategoriasYPalabrasConfigurables(t *testing.T) {
	s := nuevaBD(t)
	masc, err := s.CrearCategoria(" Mascotas ", "gasto")
	if err != nil || masc.Nombre != "Mascotas" {
		t.Fatalf("categoría: %+v %v", masc, err)
	}
	if _, err := s.CrearCategoria("Mascotas", "gasto"); err == nil {
		t.Fatal("categoría duplicada debe fallar")
	}
	if _, err := s.CrearCategoria("X", "otro"); err == nil {
		t.Fatal("tipo inválido debe fallar")
	}
	p, err := s.CrearPalabra("Veterinária", masc.ID)
	if err != nil || p.Palabra != "veterinaria" || p.Completa {
		t.Fatalf("palabra: %+v %v", p, err)
	}
	if _, err := s.CrearPalabra("veterinaria", masc.ID); err == nil {
		t.Fatal("palabra duplicada debe fallar")
	}
	if _, err := s.CrearPalabra("pet", idCategoria(t, s, "Salario")); err == nil {
		t.Fatal("una palabra solo puede apuntar a una categoría de gasto")
	}
	corta, _ := s.CrearPalabra("pet", masc.ID)
	if !corta.Completa {
		t.Fatal("las palabras de 3 letras o menos deben ser de palabra completa")
	}
	r, err := s.RegistrarCompra("CLINICA VETERINARIA SAN FRANCISCO", 90, "BI", "2026-12-05")
	if err != nil || r.Categoria != "Mascotas" { // gana la palabra más larga ("veterinaria" sobre "clinica")
		t.Fatalf("compra: %+v %v", r, err)
	}
	if err := s.EliminarCategoria(masc.ID); err == nil {
		t.Fatal("no debe eliminarse una categoría con movimientos")
	}
	si, nombre := true, "Mascotas y veterinario"
	if err := s.EditarCategoria(masc.ID, EdicionCategoria{Oculta: &si, Nombre: &nombre}); err != nil {
		t.Fatal(err)
	}
	cats, _ := s.Categorias()
	visto := false
	for _, c := range cats {
		if c.ID == masc.ID {
			visto = c.Oculta && c.Nombre == nombre
		}
	}
	if !visto {
		t.Fatal("la categoría debería seguir existiendo, oculta y renombrada")
	}
	// Una categoría sin uso se elimina junto con sus palabras clave.
	tmp, _ := s.CrearCategoria("Temporal", "gasto")
	pt, _ := s.CrearPalabra("temporalisimo", tmp.ID)
	if err := s.EliminarCategoria(tmp.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.EliminarPalabra(pt.ID); !errors.Is(err, ErrNoExiste) {
		t.Fatalf("la palabra debió borrarse con su categoría: %v", err)
	}
	if err := s.EliminarPalabra(p.ID); err != nil {
		t.Fatal(err)
	}
}

func TestAPIConfig(t *testing.T) {
	s := nuevaBD(t)
	srv := httptest.NewServer(nuevoServidor(s))
	defer srv.Close()
	// respuesta guarda solo lo que las pruebas miran; el cuerpo ya se leyó y se cerró dentro de hacer.
	type respuesta struct{ StatusCode int }
	hacer := func(metodo, ruta, cuerpo string) (respuesta, map[string]any) {
		req, _ := http.NewRequest(metodo, srv.URL+ruta, bytes.NewBufferString(cuerpo))
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var v map[string]any
		_ = json.NewDecoder(r.Body).Decode(&v)
		return respuesta{StatusCode: r.StatusCode}, v
	}
	if r, _ := hacer("PUT", "/api/config", `{"moneda":"$","configurado":true}`); r.StatusCode != 200 {
		t.Fatalf("config: %d", r.StatusCode)
	}
	if _, v := hacer("GET", "/api/config", ""); v["moneda"] != "$" || v["configurado"] != true {
		t.Fatalf("config leída: %+v", v)
	}
	_, v := hacer("POST", "/api/config/token", "")
	token, _ := v["token"].(string)
	if len(token) != 32 {
		t.Fatalf("token: %+v", v)
	}
	r, v := hacer("POST", "/api/cuentas", `{"nombre":"Amex","tipo":"tarjeta","ultimos4":"0005"}`)
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("crear tarjeta: %d %+v", r.StatusCode, v)
	}
	id := int64(v["id"].(float64))
	ruta := "/api/cuentas/" + strconv.FormatInt(id, 10)
	if r, _ := hacer("PUT", ruta, `{"archivada":true}`); r.StatusCode != 200 {
		t.Fatalf("archivar: %d", r.StatusCode)
	}
	if r, _ := hacer("DELETE", ruta, ""); r.StatusCode != 200 {
		t.Fatalf("eliminar: %d", r.StatusCode)
	}
	if r, _ := hacer("PUT", "/api/cuentas/9999", `{"archivada":true}`); r.StatusCode != http.StatusNotFound {
		t.Fatalf("cuenta inexistente: %d", r.StatusCode)
	}
	if r, _ := hacer("POST", "/api/categorias", `{"nombre":"Regalos","tipo":"gasto"}`); r.StatusCode != http.StatusCreated {
		t.Fatalf("categoría: %d", r.StatusCode)
	}
	if r, _ := hacer("POST", "/api/palabras", `{"palabra":"x","categoria_id":1}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("palabra corta: %d", r.StatusCode)
	}
	if r, _ := hacer("POST", "/api/palabras", `{"palabra":"gasolinera","categoria_id":2}`); r.StatusCode != http.StatusCreated {
		t.Fatalf("palabra: %d", r.StatusCode)
	}
}
