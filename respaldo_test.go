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

func crearRespaldosFalsos(t *testing.T, dir string, n int) []string {
	t.Helper()
	var nombres []string
	for i := 0; i < n; i++ {
		nombre := nombreRespaldo(momentoDePrueba.AddDate(0, 0, i))
		if err := os.WriteFile(filepath.Join(dir, nombre), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		nombres = append(nombres, nombre)
	}
	return nombres
}

func existe(dir, nombre string) bool {
	_, err := os.Stat(filepath.Join(dir, nombre))
	return err == nil
}

func TestPodarConservaLosMasRecientes(t *testing.T) {
	dir := t.TempDir()
	nombres := crearRespaldosFalsos(t, dir, 5)
	borrados, err := PodarRespaldos(dir, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(borrados) != 2 || borrados[0] != nombres[0] || borrados[1] != nombres[1] {
		t.Fatalf("debía borrar los 2 más antiguos: %v", borrados)
	}
	for i, n := range nombres {
		if want := i >= 2; existe(dir, n) != want {
			t.Errorf("%s: existe=%v, esperaba %v", n, existe(dir, n), want)
		}
	}
}

func TestPodarNoHaceNadaSiHayPocos(t *testing.T) {
	dir := t.TempDir()
	nombres := crearRespaldosFalsos(t, dir, 3)
	for _, conservar := range []int{3, 10} {
		borrados, err := PodarRespaldos(dir, conservar)
		if err != nil || len(borrados) != 0 {
			t.Fatalf("conservar=%d: borrados=%v err=%v", conservar, borrados, err)
		}
	}
	for _, n := range nombres {
		if !existe(dir, n) {
			t.Errorf("%s no debía borrarse", n)
		}
	}
}

func TestPodarNuncaBorraTodo(t *testing.T) {
	dir := t.TempDir()
	nombres := crearRespaldosFalsos(t, dir, 3)
	for _, conservar := range []int{0, -1} {
		if _, err := PodarRespaldos(dir, conservar); err == nil {
			t.Errorf("conservar=%d debía ser un error", conservar)
		}
	}
	for _, n := range nombres {
		if !existe(dir, n) {
			t.Errorf("%s se borró aunque la configuración era inválida", n)
		}
	}
}

func TestPodarNoTocaArchivosAjenos(t *testing.T) {
	dir := t.TempDir()
	crearRespaldosFalsos(t, dir, 4)
	ajenos := []string{
		"notas.txt",
		"cuentas.db",                 // la base real, nunca un respaldo
		"cuentas-mal.db",             // nombre parecido pero sin fecha
		"cuentas-20261301-000000.db", // fecha imposible (mes 13)
		"cuentas-20261214-083000.db.parcial",
		"cuentas-20261214-083000.db.bak",
	}
	for _, a := range ajenos {
		if err := os.WriteFile(filepath.Join(dir, a), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Una carpeta con nombre de respaldo tampoco se toca.
	carpeta := nombreRespaldo(momentoDePrueba.AddDate(-1, 0, 0))
	if err := os.Mkdir(filepath.Join(dir, carpeta), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := PodarRespaldos(dir, 1); err != nil {
		t.Fatal(err)
	}
	for _, a := range append(ajenos, carpeta) {
		if !existe(dir, a) {
			t.Errorf("%s no es un respaldo y no debía borrarse", a)
		}
	}
	if l, _ := listarRespaldos(dir); len(l) != 1 {
		t.Errorf("debía quedar 1 respaldo: %v", l)
	}
}

func TestPodarCarpetaInexistenteNoEsError(t *testing.T) {
	borrados, err := PodarRespaldos(filepath.Join(t.TempDir(), "no-existe"), 3)
	if err != nil || len(borrados) != 0 {
		t.Fatalf("borrados=%v err=%v", borrados, err)
	}
}

func TestPodarOrdenaBienEntreAnios(t *testing.T) {
	dir := t.TempDir()
	viejo := nombreRespaldo(time.Date(2025, 12, 31, 23, 59, 59, 0, time.UTC))
	nuevo := nombreRespaldo(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	for _, n := range []string{nuevo, viejo} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := PodarRespaldos(dir, 1); err != nil {
		t.Fatal(err)
	}
	if existe(dir, viejo) || !existe(dir, nuevo) {
		t.Error("debía quedar solo el de 2026")
	}
}

func TestMomentoDeRespaldo(t *testing.T) {
	if m, ok := momentoDeRespaldo(nombreRespaldo(momentoDePrueba)); !ok || !m.Equal(momentoDePrueba) {
		t.Errorf("no reconoce un nombre válido: %v %v", m, ok)
	}
	for _, malo := range []string{"", "cuentas.db", "cuentas-.db", "cuentas-2026.db", "otra-20261214-083000.db", "cuentas-20261214-083000.sql"} {
		if _, ok := momentoDeRespaldo(malo); ok {
			t.Errorf("%q no es un respaldo", malo)
		}
	}
}
