package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func entornoDe(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestConfigRespaldoPorDefecto(t *testing.T) {
	cfg, err := leerConfigRespaldo("/datos/cuentas.db", entornoDe(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Dir != filepath.Join("/datos", "respaldos") || cfg.Cada != 24*time.Hour || cfg.Conservar != 14 {
		t.Errorf("valores por defecto inesperados: %+v", cfg)
	}
}

func TestConfigRespaldoDesdeEntorno(t *testing.T) {
	cfg, err := leerConfigRespaldo("/datos/cuentas.db", entornoDe(map[string]string{
		"RESPALDO_DIR": "/copias", "RESPALDO_CADA": "6h", "RESPALDO_CONSERVAR": "30",
	}))
	if err != nil || cfg.Dir != "/copias" || cfg.Cada != 6*time.Hour || cfg.Conservar != 30 {
		t.Fatalf("%+v %v", cfg, err)
	}
	for _, v := range []string{"off", "0"} {
		cfg, err := leerConfigRespaldo("/d/c.db", entornoDe(map[string]string{"RESPALDO_CADA": v}))
		if err != nil || cfg.Cada != 0 {
			t.Errorf("RESPALDO_CADA=%s debe desactivar: %+v %v", v, cfg, err)
		}
	}
}

func TestConfigRespaldoRechazaValoresInvalidos(t *testing.T) {
	malos := []map[string]string{
		{"RESPALDO_CADA": "cada rato"},
		{"RESPALDO_CADA": "10s"}, // demasiado seguido
		{"RESPALDO_CONSERVAR": "0"},
		{"RESPALDO_CONSERVAR": "-3"},
		{"RESPALDO_CONSERVAR": "muchos"},
	}
	for _, m := range malos {
		if _, err := leerConfigRespaldo("/d/c.db", entornoDe(m)); err == nil {
			t.Errorf("%v debía rechazarse", m)
		}
	}
}

func TestEsperaHastaElProximo(t *testing.T) {
	dir := t.TempDir()
	cada := 24 * time.Hour
	// Sin respaldos (o sin carpeta): hay que hacer uno ya.
	if e, err := esperaHastaElProximo(filepath.Join(dir, "no-existe"), cada, momentoDePrueba); err != nil || e != 0 {
		t.Errorf("sin carpeta: %v %v", e, err)
	}
	if e, err := esperaHastaElProximo(dir, cada, momentoDePrueba); err != nil || e != 0 {
		t.Errorf("sin respaldos: %v %v", e, err)
	}
	crearRespaldosFalsos(t, dir, 1) // uno en momentoDePrueba
	// Reciente: falta lo que reste del intervalo.
	if e, _ := esperaHastaElProximo(dir, cada, momentoDePrueba.Add(10*time.Hour)); e != 14*time.Hour {
		t.Errorf("reciente: esperaba 14h, llegó %v", e)
	}
	// Viejo (pasó más del intervalo, p. ej. la app estuvo apagada): ya toca.
	if e, _ := esperaHastaElProximo(dir, cada, momentoDePrueba.Add(30*time.Hour)); e != 0 {
		t.Errorf("viejo: esperaba 0, llegó %v", e)
	}
}

// relojDePrueba avanza el tiempo a mano: Esperar no espera, solo anota y avanza el reloj.
type relojDePrueba struct {
	ahora    time.Time
	esperas  []time.Duration
	alLlamar func(n int) // se ejecuta en cada espera; sirve para cancelar el contexto en el momento justo
}

func (r *relojDePrueba) reloj() reloj {
	return reloj{
		Ahora: func() time.Time { return r.ahora },
		Esperar: func(d time.Duration) <-chan time.Time {
			r.esperas = append(r.esperas, d)
			r.ahora = r.ahora.Add(d)
			if r.alLlamar != nil {
				r.alLlamar(len(r.esperas))
			}
			c := make(chan time.Time, 1)
			c <- r.ahora
			return c
		},
	}
}

func TestProgramarHaceRespaldosPeriodicosYPoda(t *testing.T) {
	s := nuevaBD(t)
	cfg := ConfigRespaldo{Dir: filepath.Join(t.TempDir(), "r"), Cada: time.Hour, Conservar: 2}
	ctx, cancelar := context.WithCancel(context.Background())
	rl := &relojDePrueba{ahora: momentoDePrueba}
	// Tras la 4.ª espera (cuarto respaldo), se detiene.
	rl.alLlamar = func(n int) {
		if n == 4 {
			defer cancelar()
		}
	}
	s.ProgramarRespaldos(ctx, cfg, rl.reloj())

	nombres, err := listarRespaldos(cfg.Dir)
	if err != nil {
		t.Fatal(err)
	}
	// Se hicieron 3 respaldos (el 4.º se canceló antes de hacerse) y la poda dejó solo 2.
	if len(nombres) != 2 {
		t.Fatalf("debían quedar 2 respaldos: %v", nombres)
	}
	if want := nombreRespaldo(momentoDePrueba.Add(2 * time.Hour)); nombres[1] != want {
		t.Errorf("el más reciente debía ser %s, es %s", want, nombres[1])
	}
	if rl.esperas[0] != 0 || rl.esperas[1] != time.Hour {
		t.Errorf("la primera espera es 0 (no había respaldos) y luego 1h: %v", rl.esperas)
	}
}

func TestProgramarDesactivadoNoHaceNada(t *testing.T) {
	s := nuevaBD(t)
	cfg := ConfigRespaldo{Dir: t.TempDir(), Cada: 0, Conservar: 3}
	rl := &relojDePrueba{ahora: momentoDePrueba}
	s.ProgramarRespaldos(context.Background(), cfg, rl.reloj()) // vuelve de inmediato
	if len(rl.esperas) != 0 {
		t.Errorf("desactivado no debe esperar nada: %v", rl.esperas)
	}
	if n, _ := listarRespaldos(cfg.Dir); len(n) != 0 {
		t.Errorf("desactivado no debe respaldar: %v", n)
	}
}

func TestProgramarSeguiraTrasUnFallo(t *testing.T) {
	s := nuevaBD(t)
	// La carpeta de respaldos cuelga de un archivo: cada intento falla.
	archivo := filepath.Join(t.TempDir(), "archivo")
	if err := writeFile(archivo); err != nil {
		t.Fatal(err)
	}
	cfg := ConfigRespaldo{Dir: filepath.Join(archivo, "r"), Cada: 24 * time.Hour, Conservar: 3}
	ctx, cancelar := context.WithCancel(context.Background())
	rl := &relojDePrueba{ahora: momentoDePrueba}
	rl.alLlamar = func(n int) {
		if n == 3 {
			defer cancelar()
		}
	}
	s.ProgramarRespaldos(ctx, cfg, rl.reloj())
	// 1.ª espera: nada que esperar (error al leer o no hay carpeta); luego reintentos de hasta 15 min, no 24 h.
	if len(rl.esperas) < 3 {
		t.Fatalf("debía reintentar tras fallar: %v", rl.esperas)
	}
	for _, e := range rl.esperas[1:] {
		if e > reintentoMaximo {
			t.Errorf("el reintento debe ser pronto (≤ %v), fue %v", reintentoMaximo, e)
		}
	}
}

func TestHacerRespaldoDevuelveLaRutaYPoda(t *testing.T) {
	s := nuevaBD(t)
	cfg := ConfigRespaldo{Dir: t.TempDir(), Cada: time.Hour, Conservar: 1}
	crearRespaldosFalsos(t, cfg.Dir, 2) // anteriores a momentoDePrueba+2 días
	ruta, errPoda, err := s.HacerRespaldo(cfg, momentoDePrueba.AddDate(0, 0, 10))
	if err != nil || errPoda != nil || !strings.HasSuffix(ruta, ".db") {
		t.Fatalf("%q %v %v", ruta, errPoda, err)
	}
	if n, _ := listarRespaldos(cfg.Dir); len(n) != 1 || n[0] != filepath.Base(ruta) {
		t.Errorf("debía quedar solo el nuevo: %v", n)
	}
}

func TestIniciarRespaldosDesactivadoYActivo(t *testing.T) {
	s := nuevaBD(t)
	esperar := iniciarRespaldos(context.Background(), s, ConfigRespaldo{Cada: 0})
	esperar() // no se cuelga

	cfg := ConfigRespaldo{Dir: filepath.Join(t.TempDir(), "r"), Cada: time.Hour, Conservar: 3}
	ctx, cancelar := context.WithCancel(context.Background())
	esperar = iniciarRespaldos(ctx, s, cfg)
	// Con la carpeta vacía, el primer respaldo se hace de inmediato (reloj real).
	limite := time.After(10 * time.Second)
	for {
		if n, _ := listarRespaldos(cfg.Dir); len(n) == 1 {
			break
		}
		select {
		case <-limite:
			t.Fatal("el respaldo inicial no se hizo a tiempo")
		case <-time.After(20 * time.Millisecond):
		}
	}
	cancelar()
	esperar() // termina limpiamente al cancelar
}
