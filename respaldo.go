package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	prefijoRespaldo  = "cuentas-"
	sufijoRespaldo   = ".db"
	formatoRespaldo  = "20060102-150405"
	sufijoParcialBak = ".parcial"
)

// nombreRespaldo es el archivo que corresponde a una fecha; el orden alfabético es el cronológico.
func nombreRespaldo(t time.Time) string {
	return prefijoRespaldo + t.UTC().Format(formatoRespaldo) + sufijoRespaldo
}

// Respaldar guarda una copia completa y consistente de la base de datos en dir y devuelve su ruta.
//
// Usa VACUUM INTO, que genera una copia coherente aunque la app esté en uso (copiar el archivo a mano
// podría llevarse una escritura a medias). La copia se escribe primero con extensión ".parcial", se
// comprueba abriéndola y solo entonces recibe su nombre definitivo: así nunca queda un respaldo
// dañado que parezca bueno. Mientras copia, la app espera (la base tiene una sola conexión); con
// los tamaños de este proyecto son milisegundos.
func (s *Store) Respaldar(dir string, ahora time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("crear la carpeta de respaldos: %w", err)
	}
	destino := filepath.Join(dir, nombreRespaldo(ahora))
	if _, err := os.Stat(destino); err == nil {
		return "", fmt.Errorf("ya existe el respaldo %s", filepath.Base(destino))
	}
	parcial := destino + sufijoParcialBak
	_ = os.Remove(parcial) // restos de un intento anterior interrumpido
	if err := copiarBase(s.db, parcial); err != nil {
		_ = os.Remove(parcial)
		return "", fmt.Errorf("copiar la base de datos: %w", err)
	}
	if err := verificarRespaldo(parcial); err != nil {
		_ = os.Remove(parcial)
		return "", fmt.Errorf("el respaldo no pasó la verificación: %w", err)
	}
	// Tiene datos financieros: solo el dueño del proceso debe poder leerlo.
	if err := os.Chmod(parcial, 0o600); err != nil {
		_ = os.Remove(parcial)
		return "", err
	}
	if err := os.Rename(parcial, destino); err != nil {
		_ = os.Remove(parcial)
		return "", err
	}
	return destino, nil
}
