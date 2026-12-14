package main

import (
	"errors"
	"testing"
)

func movimientoDePrueba(t *testing.T, s *Store, ref string) int64 {
	t.Helper()
	tarjetas, err := s.cuentas().TarjetasActivas()
	if err != nil || len(tarjetas) == 0 {
		t.Fatalf("sin tarjetas de prueba: %v", err)
	}
	id, err := s.movimientos().Insertar(filaMovimiento{
		Tipo: "gasto", Centavos: 2500, Descripcion: "CAFE UNO", Fecha: "2026-12-05",
		CuentaID: tarjetas[0].ID, CategoriaID: idCategoria(t, s, "Alimentación"),
		Origen: "prueba", Ref: ref, Comercio: "Café Uno", Lugar: "Plaza", Medio: "tarjeta", TextoOriginal: "CAFE UNO",
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRepoMovimientosAislaPorUsuario(t *testing.T) {
	s := nuevaBD(t)
	otro, err := s.NuevoUsuario("Otro")
	if err != nil {
		t.Fatal(err)
	}
	id := movimientoDePrueba(t, s, "r-1")

	if _, err := otro.movimientos().Editables(id); !errors.Is(err, ErrNoExiste) {
		t.Errorf("otro usuario no debe ver mi movimiento: %v", err)
	}
	if err := otro.movimientos().Eliminar(id); !errors.Is(err, ErrNoExiste) {
		t.Errorf("otro usuario no debe borrar mi movimiento: %v", err)
	}
	if _, ok, _ := otro.movimientos().IDPorReferencia("prueba", "r-1"); ok {
		t.Error("la referencia no debe cruzar usuarios")
	}
	if l, _ := otro.movimientos().Listar("2026-12", 0); len(l) != 0 {
		t.Errorf("el otro usuario no debe listar nada: %v", l)
	}
	if c, _ := otro.movimientos().ComerciosConocidos(); len(c) != 0 {
		t.Errorf("comercios conocidos no deben cruzar usuarios: %v", c)
	}
	if l, _ := otro.movimientos().LugaresConocidos(); len(l) != 0 {
		t.Errorf("lugares conocidos no deben cruzar usuarios: %v", l)
	}
	if ing, gas, _ := otro.movimientos().TotalesDelMes("2026-12"); ing != 0 || gas != 0 {
		t.Errorf("totales no deben cruzar usuarios: %d %d", ing, gas)
	}
}

func TestRepoMovimientosOperaciones(t *testing.T) {
	s := nuevaBD(t)
	r := s.movimientos()
	id := movimientoDePrueba(t, s, "r-1")

	if got, ok, err := r.IDPorReferencia("prueba", "r-1"); err != nil || !ok || got != id {
		t.Errorf("IDPorReferencia = %d %v %v", got, ok, err)
	}
	if _, ok, _ := r.IDPorReferencia("prueba", "nada"); ok {
		t.Error("una referencia inexistente no debe encontrarse")
	}
	lista, err := r.Listar("2026-12", 0)
	if err != nil || len(lista) != 1 || lista[0].Monto != 25 || lista[0].Origen != "prueba" {
		t.Fatalf("Listar: %+v %v", lista, err)
	}
	if l, _ := r.Listar("2026-11", 0); len(l) != 0 {
		t.Error("otro mes no debe listar el movimiento")
	}
	if ing, gas, err := r.TotalesDelMes("2026-12"); err != nil || ing != 0 || gas != 2500 {
		t.Errorf("TotalesDelMes = %d %d %v", ing, gas, err)
	}
	if g, err := r.GastoEnTarjetas("2026-12"); err != nil || g != 2500 {
		t.Errorf("GastoEnTarjetas = %d %v", g, err)
	}
	if porCat, err := r.GastoPorCategoria("2026-12"); err != nil || len(porCat) != 1 || porCat[0].Total != 25 {
		t.Errorf("GastoPorCategoria = %+v %v", porCat, err)
	}
	if _, _, _, err := r.AcumuladoDeCuentas(); err != nil {
		t.Error(err)
	}
	if c, err := r.ComerciosConocidos(); err != nil || len(c) != 1 || c[0].Nombre != "Café Uno" {
		t.Errorf("ComerciosConocidos = %+v %v", c, err)
	}
	if l, err := r.LugaresConocidos(); err != nil || len(l) != 1 || l[0] != "Plaza" {
		t.Errorf("LugaresConocidos = %v %v", l, err)
	}
	d, err := r.Editables(id)
	if err != nil || d.Tipo != "gasto" || d.TextoOriginal != "CAFE UNO" {
		t.Fatalf("Editables: %+v %v", d, err)
	}
	trans := idCategoria(t, s, "Transporte")
	if err := r.Reclasificar(id, trans, "Taxi", "Centro"); err != nil {
		t.Fatal(err)
	}
	if d, _ := r.Editables(id); d.CategoriaID != trans || d.Comercio != "Taxi" || d.Lugar != "Centro" {
		t.Errorf("Reclasificar no se aplicó: %+v", d)
	}
	tarj, _ := s.cuentas().TarjetasActivas()
	if n, err := r.ContarDeCuenta(tarj[0].ID); err != nil || n != 1 {
		t.Errorf("ContarDeCuenta = %d %v", n, err)
	}
	if err := r.Eliminar(id); err != nil {
		t.Fatal(err)
	}
	if err := r.Eliminar(id); !errors.Is(err, ErrNoExiste) {
		t.Errorf("borrar dos veces debe dar ErrNoExiste: %v", err)
	}
}

func TestRepoReglas(t *testing.T) {
	s := nuevaBD(t)
	otro, _ := s.NuevoUsuario("Otro")
	cat := idCategoria(t, s, "Alimentación")
	if _, ok, err := s.reglas().Buscar("cafe uno"); err != nil || ok {
		t.Fatalf("no debía haber regla: %v %v", ok, err)
	}
	if err := s.reglas().Guardar("cafe uno", regla{Comercio: "Café", Lugar: "Plaza", CategoriaID: cat}); err != nil {
		t.Fatal(err)
	}
	// Guardar de nuevo reemplaza, no duplica ni falla.
	if err := s.reglas().Guardar("cafe uno", regla{Comercio: "Café Uno", Lugar: "Centro", CategoriaID: cat}); err != nil {
		t.Fatal(err)
	}
	g, ok, err := s.reglas().Buscar("cafe uno")
	if err != nil || !ok || g.Comercio != "Café Uno" || g.Lugar != "Centro" || g.CategoriaID != cat {
		t.Fatalf("Buscar: %+v %v %v", g, ok, err)
	}
	if _, ok, _ := otro.reglas().Buscar("cafe uno"); ok {
		t.Error("la regla no debe cruzar usuarios")
	}
}
