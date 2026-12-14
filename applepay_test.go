package main

import (
	"encoding/json"
	"testing"
)

func TestNormalizar(t *testing.T) {
	if g := normalizar("  Cuscatlán – G&T!  "); g != "cuscatlan gt" {
		t.Fatalf("normalizar: %q", g)
	}
}

func TestParseMonto(t *testing.T) {
	casos := map[string]float64{`12.5`: 12.5, `"Q 1,234.50"`: 1234.5, `"GTQ215"`: 215, `-40`: 40, `"$3.00 USD"`: 3}
	for in, esperado := range casos {
		v, err := parseMonto(json.RawMessage(in))
		if err != nil || v != esperado {
			t.Errorf("parseMonto(%s) = %v, %v", in, v, err)
		}
	}
	for _, mal := range []string{`"gratis"`, `0`, `null`, `{}`} {
		if _, err := parseMonto(json.RawMessage(mal)); err == nil {
			t.Errorf("parseMonto(%s): se esperaba error", mal)
		}
	}
}

// Tarjetas ficticias para las pruebas (los dígitos no son reales).
var tarjetasDePrueba = []TarjetaConfig{
	{"Ficohsa Gasolina", "1111"},
	{"Ficohsa Cashback", "2222"},
	{"BI", "3333"},
	{"Promerica", "4444"},
	{"G&T", "5555"},
	{"Cuscatlán", "6666"},
	{"BAC", "7777"},
}

var tarjetasPrueba = func() []Cuenta {
	var out []Cuenta
	for i, t := range tarjetasDePrueba {
		out = append(out, Cuenta{ID: int64(i + 1), Nombre: t.Nombre, Tipo: "tarjeta", Ultimos4: t.Ultimos4})
	}
	return out
}()

func TestElegirTarjeta(t *testing.T) {
	casos := []struct{ texto, esperado string }{
		{"Ficohsa Gasolina", "Ficohsa Gasolina"},
		{"Ficohsa Cashback Visa", "Ficohsa Cashback"},
		{"BI Visa Platinum", "BI"},
		{"G&T Continental", "G&T"},
		{"Banco Cuscatlán", "Cuscatlán"},
		{"BAC Credomatic", "BAC"},
		{"Tarjeta terminada en 4444", "Promerica"},
		{"•••• 1111", "Ficohsa Gasolina"},
		{"promerica", "Promerica"},
	}
	for _, c := range casos {
		got, ok := elegirTarjeta(c.texto, tarjetasPrueba)
		if !ok || got.Nombre != c.esperado {
			t.Errorf("elegirTarjeta(%q) = %q, %v; se esperaba %q", c.texto, got.Nombre, ok, c.esperado)
		}
	}
	for _, mal := range []string{"", "Ficohsa", "Visa Gold", "Banrural"} {
		if got, ok := elegirTarjeta(mal, tarjetasPrueba); ok {
			t.Errorf("elegirTarjeta(%q) no debería coincidir, dio %q", mal, got.Nombre)
		}
	}
}

func TestPalabrasClave(t *testing.T) {
	s := nuevaBD(t)
	palabras, err := s.Palabras()
	if err != nil || len(palabras) < 40 {
		t.Fatalf("palabras iniciales: %d %v", len(palabras), err)
	}
	casos := []struct{ comercio, esperado string }{
		{"SHELL Roosevelt", "Transporte"},
		{"Uber *Trip", "Transporte"},
		{"Walmart Express", "Alimentación"},
		{"Farmacia Galeno", "Salud"},
		{"NETFLIX.COM", "Ocio"},
		{"Claro Guatemala", "Servicios"},
		{"Desayuno aclarado", ""}, // "uno" y "claro" solo valen como palabra completa
		{"Comercio desconocido", ""},
	}
	for _, c := range casos {
		p, _ := buscarPalabra(c.comercio, palabras)
		if p.Categoria != c.esperado {
			t.Errorf("buscarPalabra(%q) = %q; se esperaba %q", c.comercio, p.Categoria, c.esperado)
		}
	}
}
