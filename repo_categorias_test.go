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
