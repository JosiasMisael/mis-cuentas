package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

// momentoDeRespaldo devuelve la fecha que lleva en el nombre un respaldo; ok es false si el nombre
// no es exactamente el de un respaldo (así la poda nunca toca archivos ajenos).
func momentoDeRespaldo(nombre string) (time.Time, bool) {
	if !strings.HasPrefix(nombre, prefijoRespaldo) || !strings.HasSuffix(nombre, sufijoRespaldo) {
		return time.Time{}, false
	}
	marca := strings.TrimSuffix(strings.TrimPrefix(nombre, prefijoRespaldo), sufijoRespaldo)
	t, err := time.Parse(formatoRespaldo, marca)
	if err != nil || nombreRespaldo(t) != nombre {
		return time.Time{}, false
	}
	return t, true
}

// listarRespaldos devuelve los nombres de los respaldos de dir, del más antiguo al más reciente.
// Una carpeta que no existe equivale a no tener respaldos.
func listarRespaldos(dir string) ([]string, error) {
	entradas, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var nombres []string
	for _, e := range entradas {
		if e.Type().IsRegular() {
			if _, ok := momentoDeRespaldo(e.Name()); ok {
				nombres = append(nombres, e.Name())
			}
		}
	}
	sort.Strings(nombres) // el orden alfabético es el cronológico
	return nombres, nil
}

// PodarRespaldos borra los respaldos más antiguos de dir y deja los "conservar" más recientes.
// Solo toca archivos con nombre de respaldo. Pedir conservar menos de 1 es un error: una poda mal
// configurada no debe poder borrar todos los respaldos.
func PodarRespaldos(dir string, conservar int) (borrados []string, err error) {
	if conservar < 1 {
		return nil, fmt.Errorf("hay que conservar al menos 1 respaldo (se pidió %d)", conservar)
	}
	nombres, err := listarRespaldos(dir)
	if err != nil {
		return nil, err
	}
	if len(nombres) <= conservar {
		return nil, nil
	}
	for _, n := range nombres[:len(nombres)-conservar] {
		if err := os.Remove(filepath.Join(dir, n)); err != nil {
			return borrados, err
		}
		borrados = append(borrados, n)
	}
	return borrados, nil
}
