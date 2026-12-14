package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// El SQL vive solo en los repositorios (repo_*.go) y en el esquema y las migraciones
// (migraciones.go). Así el filtro por usuario no se puede olvidar en una consulta suelta.
// Si esta prueba falla, mueve esa consulta a un método del repositorio de su tabla.
func TestElSQLViveSoloEnRepositorios(t *testing.T) {
	archivos, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	consulta := regexp.MustCompile(`\b(db|tx)\.(Query|QueryRow|Exec)\(`)
	for _, a := range archivos {
		if strings.HasSuffix(a, "_test.go") || strings.HasPrefix(a, "repo_") || a == "migraciones.go" {
			continue
		}
		b, err := os.ReadFile(a) //nolint:gosec // archivos del propio proyecto
		if err != nil {
			t.Fatal(err)
		}
		if loc := consulta.FindIndex(b); loc != nil {
			linea := 1 + strings.Count(string(b[:loc[0]]), "\n")
			t.Errorf("%s:%d ejecuta SQL fuera de un repositorio", a, linea)
		}
	}
}

// Todo repositorio de datos de usuario filtra por usuario_id en cada consulta que toca sus tablas.
func TestLosRepositoriosFiltranPorUsuario(t *testing.T) {
	archivos, _ := filepath.Glob("repo_*.go")
	consulta := regexp.MustCompile("(?s)r\\.q\\.(Query|QueryRow|Exec)\\(\\s*(`[^`]*`|\"[^\"]*\")")
	revisadas := 0
	for _, a := range archivos {
		if strings.HasSuffix(a, "_test.go") || a == "repo_usuarios.go" {
			continue
		}
		b, _ := os.ReadFile(a) //nolint:gosec // archivos del propio proyecto
		for _, m := range consulta.FindAllSubmatch(b, -1) {
			revisadas++
			if !strings.Contains(string(m[2]), "usuario_id") {
				t.Errorf("%s: consulta sin filtro por usuario_id: %s", a, m[2])
			}
		}
	}
	// Si la expresión dejara de encontrar consultas, la prueba pasaría sin revisar nada.
	if revisadas < 30 {
		t.Errorf("solo se revisaron %d consultas; la expresión ya no encuentra las de los repositorios", revisadas)
	}
}
