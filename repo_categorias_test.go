package main

import (
	"errors"
	"testing"
)

func TestRepoCategoriasAislaPorUsuario(t *testing.T) {
	s := nuevaBD(t)
	otro, err := s.NuevoUsuario("Otro")
	if err != nil {
		t.Fatal(err)
	}
	gasto := idCategoria(t, s, "Alimentación")

	if _, _, _, err := otro.categorias().Obtener(gasto); !errors.Is(err, ErrNoExiste) {
		t.Errorf("otro usuario no debe ver mi categoría: %v", err)
	}
	if _, ok, _ := otro.categorias().NombreDeGasto(gasto); ok {
		t.Error("NombreDeGasto no debe cruzar usuarios")
	}
	if ok, _ := otro.categorias().ExisteDeTipo(gasto, "gasto"); ok {
		t.Error("ExisteDeTipo no debe cruzar usuarios")
	}
	mias, _ := s.categorias().Listar()
	suyas, _ := otro.categorias().Listar()
	for _, c := range suyas {
		for _, m := range mias {
			if c.ID == m.ID {
				t.Fatalf("la categoría %d aparece en ambos usuarios", c.ID)
			}
		}
	}
}

func TestRepoCategoriasOperaciones(t *testing.T) {
	s := nuevaBD(t)
	r := s.categorias()
	if hay, err := r.HayAlguna(); err != nil || !hay {
		t.Fatalf("HayAlguna = %v, %v", hay, err)
	}
	id, err := r.Crear("Mascotas", "gasto")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Crear("Mascotas", "gasto"); !esUnico(err) {
		t.Errorf("un nombre repetido debe dar error único: %v", err)
	}
	nombre, tipo, oculta, err := r.Obtener(id)
	if err != nil || nombre != "Mascotas" || tipo != "gasto" || oculta {
		t.Fatalf("Obtener: %q %q %v %v", nombre, tipo, oculta, err)
	}
	if err := r.Actualizar(id, "Mascotas y más", true); err != nil {
		t.Fatal(err)
	}
	if n, _, o, _ := r.Obtener(id); n != "Mascotas y más" || !o {
		t.Errorf("Actualizar no se aplicó: %q %v", n, o)
	}
	if n, err := r.Usos(id); err != nil || n != 0 {
		t.Errorf("Usos = %d, %v", n, err)
	}
	if n, err := r.OtrasDelTipo(id, "gasto"); err != nil || n < 1 {
		t.Errorf("OtrasDelTipo = %d, %v", n, err)
	}
	if rid, rn, err := r.Reserva(); err != nil || rn != "Otros gastos" || rid == 0 {
		t.Errorf("Reserva = %d %q %v", rid, rn, err)
	}
	if err := r.Eliminar(id); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := r.Obtener(id); !errors.Is(err, ErrNoExiste) {
		t.Errorf("tras Eliminar debe dar ErrNoExiste: %v", err)
	}
}

func TestRepoAjustesYPalabras(t *testing.T) {
	s := nuevaBD(t)
	otro, _ := s.NuevoUsuario("Otro")

	if v, err := s.ajustes().Obtener("clave-x"); err != nil || v != "" {
		t.Fatalf("clave inexistente debe dar vacío: %q %v", v, err)
	}
	if err := s.ajustes().Guardar("clave-x", "1"); err != nil {
		t.Fatal(err)
	}
	if err := s.ajustes().Guardar("clave-x", "2"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.ajustes().Obtener("clave-x"); v != "2" {
		t.Errorf("Guardar debe reemplazar: %q", v)
	}
	if v, _ := otro.ajustes().Obtener("clave-x"); v != "" {
		t.Errorf("los ajustes no deben cruzar usuarios: %q", v)
	}

	alim := idCategoria(t, s, "Alimentación")
	id, err := s.palabras().Crear("zzpalabra", false, alim)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.palabras().Crear("zzpalabra", false, alim); !esUnico(err) {
		t.Errorf("palabra repetida debe dar error único: %v", err)
	}
	if err := s.palabras().CrearEnCategoriaNombrada("zzsembrada", true, "Alimentación"); err != nil {
		t.Fatal(err)
	}
	if err := s.palabras().CrearEnCategoriaNombrada("zzhuerfana", true, "No existe"); err != nil {
		t.Fatal(err) // categoría inexistente: no inserta nada y no falla
	}
	lista, _ := s.palabras().Listar()
	var tiene, huerfana bool
	for _, p := range lista {
		tiene = tiene || p.Palabra == "zzsembrada" && p.Completa
		huerfana = huerfana || p.Palabra == "zzhuerfana"
	}
	if !tiene || huerfana {
		t.Errorf("sembrada=%v huérfana=%v", tiene, huerfana)
	}
	if l, _ := otro.palabras().Listar(); len(l) != 0 && contiene(l, "zzpalabra") {
		t.Error("las palabras no deben cruzar usuarios")
	}
	if err := otro.palabras().Eliminar(id); !errors.Is(err, ErrNoExiste) {
		t.Errorf("otro usuario no debe borrar mi palabra: %v", err)
	}
	if err := s.palabras().Eliminar(id); err != nil {
		t.Fatal(err)
	}
}

func contiene(l []PalabraClave, palabra string) bool {
	for _, p := range l {
		if p.Palabra == palabra {
			return true
		}
	}
	return false
}

func TestRepoContadoresYDefectoPorNombre(t *testing.T) {
	s := nuevaBD(t)
	if n, err := s.movimientos().Contar(); err != nil || n != 0 {
		t.Errorf("Contar = %d %v", n, err)
	}
	antes, _ := s.cuentas().ContarTarjetas()
	id, err := s.cuentas().Crear("Tarjeta Gasolina Prueba", "tarjeta", "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := s.cuentas().ContarTarjetas(); n != antes+1 {
		t.Errorf("ContarTarjetas = %d, esperaba %d", n, antes+1)
	}
	if err := s.cuentas().AsignarCategoriaALasQueContienen("gasolina", "Transporte"); err != nil {
		t.Fatal(err)
	}
	if f, _ := s.cuentas().Obtener(id); !f.CategoriaDefectoID.Valid || f.CategoriaDefectoID.Int64 != idCategoria(t, s, "Transporte") {
		t.Errorf("categoría por defecto = %+v", f.CategoriaDefectoID)
	}
}
