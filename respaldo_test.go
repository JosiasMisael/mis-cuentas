package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var momentoDePrueba = time.Date(2026, 12, 14, 8, 30, 0, 0, time.UTC)

func TestRespaldarCreaUnaCopiaQueSeAbreConLosMismosDatos(t *testing.T) {
	s := nuevaBD(t)
	movimientoDePrueba(t, s, "r-1")
	dir := filepath.Join(t.TempDir(), "respaldos")

	ruta, err := s.Respaldar(dir, momentoDePrueba)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(ruta) != "cuentas-20261214-083000.db" {
		t.Errorf("nombre inesperado: %s", ruta)
	}
	// La copia es una base completa: se abre con la app y trae lo mismo.
	copia, err := Abrir(ruta, nil)
	if err != nil {
		t.Fatalf("no se pudo abrir la copia: %v", err)
	}
	defer func() { _ = copia.Cerrar() }()
	orig, _ := s.Movimientos("2026-12", 0)
	dup, err := copia.Movimientos("2026-12", 0)
	if err != nil || len(dup) != len(orig) || len(dup) != 1 || dup[0].Comercio != "Café Uno" {
		t.Fatalf("la copia no tiene los mismos movimientos: %+v %v", dup, err)
	}
	cats, _ := copia.Categorias()
	if len(cats) == 0 {
		t.Error("la copia debe traer las categorías")
	}
}

func TestRespaldoNoDejaArchivosParcialesYEsPrivado(t *testing.T) {
	s := nuevaBD(t)
	dir := t.TempDir()
	ruta, err := s.Respaldar(dir, momentoDePrueba)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(ruta)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("permisos = %v, esperaba 0600 (tiene datos financieros)", info.Mode().Perm())
	}
	restos, _ := filepath.Glob(filepath.Join(dir, "*"+sufijoParcialBak))
	if len(restos) != 0 {
		t.Errorf("no deben quedar archivos parciales: %v", restos)
	}
}

func TestRespaldarNoSobrescribeUnRespaldoExistente(t *testing.T) {
	s := nuevaBD(t)
	dir := t.TempDir()
	if _, err := s.Respaldar(dir, momentoDePrueba); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Respaldar(dir, momentoDePrueba); err == nil || !strings.Contains(err.Error(), "ya existe") {
		t.Fatalf("debía negarse a sobrescribir: %v", err)
	}
}

func TestRespaldarFallaSiLaCarpetaNoSePuedeCrear(t *testing.T) {
	s := nuevaBD(t)
	archivo := filepath.Join(t.TempDir(), "es-un-archivo")
	if err := os.WriteFile(archivo, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Respaldar(filepath.Join(archivo, "dentro"), momentoDePrueba); err == nil {
		t.Fatal("debía fallar: la ruta cuelga de un archivo")
	}
}

func TestRespaldarLimpiaRestosDeUnIntentoInterrumpido(t *testing.T) {
	s := nuevaBD(t)
	dir := t.TempDir()
	resto := filepath.Join(dir, nombreRespaldo(momentoDePrueba)+sufijoParcialBak)
	if err := os.WriteFile(resto, []byte("basura de un intento anterior"), 0o600); err != nil {
		t.Fatal(err)
	}
	ruta, err := s.Respaldar(dir, momentoDePrueba)
	if err != nil {
		t.Fatalf("un resto parcial no debe impedir el respaldo: %v", err)
	}
	if err := verificarRespaldo(ruta); err != nil {
		t.Error(err)
	}
}

func TestVerificarRespaldoRechazaArchivosQueNoSonUnaBase(t *testing.T) {
	dir := t.TempDir()
	basura := filepath.Join(dir, "basura.db")
	if err := os.WriteFile(basura, []byte(strings.Repeat("no soy sqlite ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verificarRespaldo(basura); err == nil {
		t.Error("un archivo que no es SQLite no debe pasar la verificación")
	}
	if err := verificarRespaldo(filepath.Join(dir, "no-existe.db")); err == nil {
		t.Error("un archivo inexistente no debe pasar la verificación")
	}
}

func TestVerificarRespaldoExigeLaTablaDeMovimientos(t *testing.T) {
	// Una base SQLite válida pero ajena (sin nuestras tablas) no es un respaldo de la app.
	ajena := filepath.Join(t.TempDir(), "ajena.db")
	db, err := sqlOpenParaPrueba(ajena)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE otra(x INTEGER)"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := verificarRespaldo(ajena); err == nil || !strings.Contains(err.Error(), "movimientos") {
		t.Errorf("debía rechazar una base sin la tabla movimientos: %v", err)
	}
}

func TestNombreRespaldoOrdenaCronologicamente(t *testing.T) {
	antes := nombreRespaldo(momentoDePrueba)
	despues := nombreRespaldo(momentoDePrueba.Add(time.Second))
	if antes >= despues {
		t.Errorf("el orden alfabético debe ser el cronológico: %s %s", antes, despues)
	}
}
