package main

import (
	"database/sql"
	"errors"
	"testing"
)

func TestEnTxDeshaceSiHayError(t *testing.T) {
	s := nuevaBD(t)
	falla := errors.New("falla a propósito")
	err := s.enTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO categorias(usuario_id, nombre, tipo) VALUES(?, 'Temporal', 'gasto')", s.uid); err != nil {
			return err
		}
		return falla
	})
	if !errors.Is(err, falla) {
		t.Fatalf("esperaba el error de la función, llegó %v", err)
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM categorias WHERE nombre = 'Temporal'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("la categoría debía deshacerse: n=%d err=%v", n, err)
	}
}

func TestEnTxConfirmaSiTodoSaleBien(t *testing.T) {
	s := nuevaBD(t)
	err := s.enTx(func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO categorias(usuario_id, nombre, tipo) VALUES(?, 'Definitiva', 'gasto')", s.uid)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM categorias WHERE nombre = 'Definitiva'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("la categoría debía quedar: n=%d err=%v", n, err)
	}
}

func TestEsUnica(t *testing.T) {
	s := nuevaBD(t)
	c := Compra{Texto: "CAFE UNO", Monto: 10, Ref: "r-1"}
	if _, err := s.registrar("prueba", c); err != nil {
		t.Fatal(err)
	}
	// Saltándose la consulta previa, el índice único rechaza la segunda inserción.
	_, err := s.registrar("prueba", c)
	if !esUnica(err) {
		t.Fatalf("esperaba violación de restricción única, llegó %v", err)
	}
	if esUnica(nil) || esUnica(errors.New("otro error")) {
		t.Error("solo debe reconocer la violación de restricción única")
	}
}

func TestMigracionesVersionadas(t *testing.T) {
	ruta := t.TempDir() + "/v.db"
	s, err := Abrir(ruta, nil)
	if err != nil {
		t.Fatal(err)
	}
	var v int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != versionEsquema() {
		t.Fatalf("versión = %d (err %v), esperaba %d", v, err, versionEsquema())
	}
	// Reabrir no repite ni rompe nada.
	_ = s.Cerrar()
	s, err = Abrir(ruta, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Una base de una versión futura se rechaza en vez de dañarse.
	if _, err := s.db.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	_ = s.Cerrar()
	if _, err := Abrir(ruta, nil); err == nil {
		t.Fatal("debía rechazar una base con versión mayor que la de la app")
	}
}
