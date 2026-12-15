package main

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ConfigRespaldo define dónde, cada cuánto y cuántos respaldos automáticos se guardan.
type ConfigRespaldo struct {
	Dir       string
	Cada      time.Duration // 0 = respaldos automáticos desactivados
	Conservar int
}

const (
	respaldoCadaPorDefecto      = 24 * time.Hour
	respaldoConservarPorDefecto = 14
	respaldoCadaMinimo          = time.Minute
	reintentoMaximo             = 15 * time.Minute
)

// leerConfigRespaldo arma la configuración desde variables de entorno (entorno devuelve el valor de
// una variable, o "" si no está). Sin nada configurado: una copia al día en "respaldos" junto a la
// base de datos, conservando las últimas 14.
func leerConfigRespaldo(rutaDB string, entorno func(string) string) (ConfigRespaldo, error) {
	cfg := ConfigRespaldo{
		Dir:       entorno("RESPALDO_DIR"),
		Cada:      respaldoCadaPorDefecto,
		Conservar: respaldoConservarPorDefecto,
	}
	if cfg.Dir == "" {
		cfg.Dir = filepath.Join(filepath.Dir(rutaDB), "respaldos")
	}
	if v := strings.TrimSpace(entorno("RESPALDO_CADA")); v != "" {
		if v == "off" || v == "0" {
			cfg.Cada = 0
		} else {
			d, err := time.ParseDuration(v)
			if err != nil {
				return cfg, fmt.Errorf("RESPALDO_CADA %q no es una duración válida (ejemplos: 24h, 6h, off)", v)
			}
			if d < respaldoCadaMinimo {
				return cfg, fmt.Errorf("RESPALDO_CADA debe ser al menos %s", respaldoCadaMinimo)
			}
			cfg.Cada = d
		}
	}
	if v := strings.TrimSpace(entorno("RESPALDO_CONSERVAR")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return cfg, fmt.Errorf("RESPALDO_CONSERVAR %q debe ser un número entero de al menos 1", v)
		}
		cfg.Conservar = n
	}
	return cfg, nil
}

// HacerRespaldo guarda una copia nueva y poda las antiguas. Un fallo al podar no invalida la copia
// recién hecha: se devuelve la ruta y el error de la poda para que quien llama lo registre.
func (s *Store) HacerRespaldo(cfg ConfigRespaldo, ahora time.Time) (ruta string, errPoda error, err error) {
	ruta, err = s.Respaldar(cfg.Dir, ahora)
	if err != nil {
		return "", nil, err
	}
	_, errPoda = PodarRespaldos(cfg.Dir, cfg.Conservar)
	return ruta, errPoda, nil
}

// esperaHastaElProximo calcula cuánto falta para el siguiente respaldo: cero si no hay ninguno o si
// el último es más viejo que el intervalo. Mirar los archivos (y no la memoria) hace que un reinicio
// de la app no atrase ni adelante el calendario.
func esperaHastaElProximo(dir string, cada time.Duration, ahora time.Time) (time.Duration, error) {
	nombres, err := listarRespaldos(dir)
	if err != nil || len(nombres) == 0 {
		return 0, err
	}
	ultimo, _ := momentoDeRespaldo(nombres[len(nombres)-1])
	if falta := ultimo.Add(cada).Sub(ahora); falta > 0 {
		return falta, nil
	}
	return 0, nil
}

// reloj agrupa lo que el programador necesita del tiempo, para poder probarlo sin esperar.
type reloj struct {
	Ahora   func() time.Time
	Esperar func(time.Duration) <-chan time.Time
}

var relojReal = reloj{Ahora: time.Now, Esperar: time.After}

// ProgramarRespaldos hace respaldos periódicos hasta que ctx se cancele. Si un respaldo falla lo
// registra y reintenta pronto (como mucho en 15 minutos): un disco lleno no debe tumbar la app.
func (s *Store) ProgramarRespaldos(ctx context.Context, cfg ConfigRespaldo, r reloj) {
	if cfg.Cada <= 0 {
		return
	}
	for {
		espera, err := esperaHastaElProximo(cfg.Dir, cfg.Cada, r.Ahora())
		if err != nil {
			log.Printf("respaldo: no se pudo leer la carpeta de respaldos: %v", err)
			espera = min(cfg.Cada, reintentoMaximo)
		}
		select {
		case <-ctx.Done():
			return
		case <-r.Esperar(espera):
		}
		if ctx.Err() != nil {
			return
		}
		ruta, errPoda, err := s.HacerRespaldo(cfg, r.Ahora())
		switch {
		case err != nil:
			log.Printf("respaldo: falló: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-r.Esperar(min(cfg.Cada, reintentoMaximo)):
			}
			continue
		case errPoda != nil:
			log.Printf("respaldo: guardado %q pero no se pudo podar: %v", ruta, errPoda) //nolint:gosec // la ruta sale de la configuración del operador
		default:
			log.Printf("respaldo: guardado %q", ruta) //nolint:gosec // la ruta sale de la configuración del operador
		}
		// Tras un respaldo bueno, esperaHastaElProximo vuelve a calcular desde el archivo recién creado.
	}
}

// iniciarRespaldos lanza el programador en segundo plano y devuelve una función que espera a que
// termine (hay que llamarla antes de cerrar la base, por si hay un respaldo a medias).
func iniciarRespaldos(ctx context.Context, s *Store, cfg ConfigRespaldo) (esperar func()) {
	if cfg.Cada <= 0 {
		log.Println("respaldo: automático desactivado (RESPALDO_CADA=off)")
		return func() {}
	}
	log.Printf("respaldo: cada %s en %q, conservando %d", cfg.Cada, cfg.Dir, cfg.Conservar) //nolint:gosec // valores de configuración del operador
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.ProgramarRespaldos(ctx, cfg, relojReal)
	}()
	return wg.Wait
}
