package main

import (
	"errors"
	"testing"
)

func TestRepoCuentasAislaPorUsuario(t *testing.T) {
	s := nuevaBD(t)
	otro, err := s.NuevoUsuario("Otro")
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.cuentas().Crear("Ahorro", "cuenta", "", 10000, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otro.cuentas().Obtener(id); !errors.Is(err, ErrNoExiste) {
		t.Errorf("otro usuario no debe ver mi cuenta: %v", err)
	}
	if err := otro.cuentas().Eliminar(id); !errors.Is(err, ErrNoExiste) {
		t.Errorf("otro usuario no debe borrar mi cuenta: %v", err)
	}
	if _, err := otro.cuentas().PorNombre("Ahorro"); !errors.Is(err, ErrNoExiste) {
		t.Errorf("PorNombre no debe cruzar usuarios: %v", err)
	}
	// El mismo nombre en otro usuario es válido: la unicidad es por usuario.
	if _, err := otro.cuentas().Crear("Ahorro", "cuenta", "", 0, nil); err != nil {
		t.Errorf("la unicidad debe ser por usuario: %v", err)
	}
}

func TestRepoCuentasOperaciones(t *testing.T) {
	s := nuevaBD(t)
	r := s.cuentas()
	id, err := r.Crear("Visa Prueba", "tarjeta", "1234", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Crear("Visa Prueba", "tarjeta", "", 0, nil); !esUnico(err) {
		t.Errorf("nombre repetido debe dar error único: %v", err)
	}
	f, err := r.Obtener(id)
	if err != nil || f.Nombre != "Visa Prueba" || f.Ultimos4 != "1234" || f.Tipo != "tarjeta" || f.Archivada || f.CategoriaDefectoID.Valid {
		t.Fatalf("Obtener: %+v %v", f, err)
	}
	if err := r.CrearSiFalta("Visa Prueba", "tarjeta", "9999"); err != nil {
		t.Fatal(err) // ya existe: no falla ni cambia nada
	}
	if f, _ := r.Obtener(id); f.Ultimos4 != "1234" {
		t.Errorf("CrearSiFalta no debe modificar la existente: %+v", f)
	}
	activas, err := r.TarjetasActivas()
	if err != nil || len(activas) == 0 {
		t.Fatalf("TarjetasActivas: %v %v", activas, err)
	}
	if err := r.Actualizar(id, "Visa Renombrada", "4321", true, nil); err != nil {
		t.Fatal(err)
	}
	if f, _ := r.Obtener(id); f.Nombre != "Visa Renombrada" || !f.Archivada {
		t.Errorf("Actualizar no se aplicó: %+v", f)
	}
	for _, c := range mustTarjetas(t, r) {
		if c.ID == id {
			t.Error("una tarjeta archivada no debe salir en TarjetasActivas")
		}
	}
	if err := r.Eliminar(id); err != nil {
		t.Fatal(err)
	}
	if err := r.Eliminar(id); !errors.Is(err, ErrNoExiste) {
		t.Errorf("borrar dos veces debe dar ErrNoExiste: %v", err)
	}
}

func mustTarjetas(t *testing.T, r repoCuentas) []Cuenta {
	t.Helper()
	c, err := r.TarjetasActivas()
	if err != nil {
		t.Fatal(err)
	}
	return c
}
