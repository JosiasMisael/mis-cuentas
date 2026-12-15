package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed web
var web embed.FS

func mesActual() string { return time.Now().Format("2006-01") }

func nuevoServidor(s *Store) http.Handler {
	mux := http.NewServeMux()

	idRuta := func(r *http.Request) int64 {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		return id
	}
	hecho := map[string]bool{"ok": true}

	// --- Configuración general ---
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Config()
		responder(w, http.StatusOK, v, err)
	})
	mux.HandleFunc("PUT /api/config", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Moneda      *string `json:"moneda"`
			Configurado *bool   `json:"configurado"`
		}
		if !leerJSON(w, r, &in) {
			return
		}
		var err error
		if in.Moneda != nil {
			err = s.GuardarMoneda(*in.Moneda)
		}
		if err == nil && in.Configurado != nil && *in.Configurado {
			err = s.GuardarAjuste("configurado", "1")
		}
		responder(w, http.StatusOK, hecho, err)
	})
	mux.HandleFunc("POST /api/config/token", func(w http.ResponseWriter, r *http.Request) {
		t, err := s.RegenerarToken()
		responder(w, http.StatusOK, map[string]string{"token": t}, err)
	})

	// --- Cuentas y tarjetas ---
	mux.HandleFunc("GET /api/cuentas", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Cuentas(paramMes(r), r.URL.Query().Get("todas") == "1")
		responder(w, http.StatusOK, v, err)
	})
	mux.HandleFunc("POST /api/cuentas", func(w http.ResponseWriter, r *http.Request) {
		var in NuevaCuenta
		if !leerJSON(w, r, &in) {
			return
		}
		v, err := s.CrearCuentaNueva(in)
		responder(w, http.StatusCreated, v, err)
	})
	mux.HandleFunc("PUT /api/cuentas/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in EdicionCuenta
		if !leerJSON(w, r, &in) {
			return
		}
		responder(w, http.StatusOK, hecho, s.EditarCuenta(idRuta(r), in))
	})
	mux.HandleFunc("DELETE /api/cuentas/{id}", func(w http.ResponseWriter, r *http.Request) {
		responder(w, http.StatusOK, hecho, s.EliminarCuenta(idRuta(r)))
	})

	// --- Categorías ---
	mux.HandleFunc("GET /api/categorias", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Categorias()
		responder(w, http.StatusOK, v, err)
	})
	mux.HandleFunc("POST /api/categorias", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Nombre string `json:"nombre"`
			Tipo   string `json:"tipo"`
		}
		if !leerJSON(w, r, &in) {
			return
		}
		v, err := s.CrearCategoria(in.Nombre, in.Tipo)
		responder(w, http.StatusCreated, v, err)
	})
	mux.HandleFunc("PUT /api/categorias/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in EdicionCategoria
		if !leerJSON(w, r, &in) {
			return
		}
		responder(w, http.StatusOK, hecho, s.EditarCategoria(idRuta(r), in))
	})
	mux.HandleFunc("DELETE /api/categorias/{id}", func(w http.ResponseWriter, r *http.Request) {
		responder(w, http.StatusOK, hecho, s.EliminarCategoria(idRuta(r)))
	})

	// --- Palabras clave: comercio -> categoría ---
	mux.HandleFunc("GET /api/palabras", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Palabras()
		responder(w, http.StatusOK, v, err)
	})
	mux.HandleFunc("POST /api/palabras", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Palabra     string `json:"palabra"`
			CategoriaID int64  `json:"categoria_id"`
		}
		if !leerJSON(w, r, &in) {
			return
		}
		v, err := s.CrearPalabra(in.Palabra, in.CategoriaID)
		responder(w, http.StatusCreated, v, err)
	})
	mux.HandleFunc("DELETE /api/palabras/{id}", func(w http.ResponseWriter, r *http.Request) {
		responder(w, http.StatusOK, hecho, s.EliminarPalabra(idRuta(r)))
	})

	// --- Movimientos ---
	mux.HandleFunc("GET /api/movimientos", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Movimientos(paramMes(r), paramCuenta(r))
		responder(w, http.StatusOK, v, err)
	})
	mux.HandleFunc("POST /api/movimientos", func(w http.ResponseWriter, r *http.Request) {
		var in NuevoMovimiento
		if !leerJSON(w, r, &in) {
			return
		}
		id, err := s.AgregarMovimiento(in)
		responder(w, http.StatusCreated, map[string]int64{"id": id}, err)
	})
	mux.HandleFunc("DELETE /api/movimientos/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		err := s.EliminarMovimiento(id)
		responder(w, http.StatusOK, map[string]bool{"ok": true}, err)
	})
	// Corrige categoría, comercio o lugar; solo cambia los campos enviados.
	mux.HandleFunc("PUT /api/movimientos/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		var in Edicion
		if !leerJSON(w, r, &in) {
			return
		}
		err := s.EditarMovimiento(id, in)
		responder(w, http.StatusOK, map[string]bool{"ok": true}, err)
	})
	mux.HandleFunc("GET /api/sugerencias", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Sugerencias()
		responder(w, http.StatusOK, v, err)
	})
	// Lo llama el Atajo de iPhone cada vez que pagas con Apple Pay. Requiere la cabecera X-Token.
	mux.HandleFunc("POST /api/apple-pay", func(w http.ResponseWriter, r *http.Request) {
		token, err := s.Ajuste("api_token")
		if err != nil || token == "" {
			http.Error(w, `{"error":"la clave del Atajo no está configurada"}`, http.StatusServiceUnavailable)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Token")), []byte(token)) != 1 {
			http.Error(w, `{"error":"token inválido"}`, http.StatusUnauthorized)
			return
		}
		var in struct {
			Comercio string          `json:"comercio"`
			Monto    json.RawMessage `json:"monto"`
			Tarjeta  string          `json:"tarjeta"`
			Fecha    string          `json:"fecha"`
		}
		if !leerJSON(w, r, &in) {
			return
		}
		monto, err := parseMonto(in.Monto)
		if err != nil {
			responder(w, 0, nil, err)
			return
		}
		v, err := s.RegistrarCompra(in.Comercio, monto, in.Tarjeta, in.Fecha)
		responder(w, http.StatusCreated, v, err)
	})
	mux.HandleFunc("GET /api/resumen", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Resumen(paramMes(r))
		responder(w, http.StatusOK, v, err)
	})
	mux.HandleFunc("GET /api/exportar.csv", func(w http.ResponseWriter, r *http.Request) {
		mes := paramMes(r)
		movs, err := s.Movimientos(mes, paramCuenta(r))
		if err != nil {
			responder(w, 0, nil, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="movimientos-%s.csv"`, mes))
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"fecha", "tipo", "categoria", "comercio", "lugar", "cuenta", "medio", "origen", "descripcion", "monto"})
		for _, m := range movs {
			_ = cw.Write([]string{m.Fecha, m.Tipo, m.Categoria, m.Comercio, m.Lugar, m.Cuenta, m.Medio, m.Origen, m.Descripcion, strconv.FormatFloat(m.Monto, 'f', 2, 64)})
		}
		cw.Flush()
		if err := cw.Error(); err != nil { // los errores de escritura de csv se acumulan y salen aquí
			log.Println("error al escribir el CSV:", err)
		}
	})

	sub, _ := fs.Sub(web, "web")
	mux.HandleFunc("GET /healthz", manejadorSalud(s))
	mux.Handle("GET /", http.FileServer(http.FS(sub)))
	return soloMismoOrigen(mux)
}

// soloMismoOrigen protege contra CSRF: una página de otro sitio abierta en tu navegador no puede
// cambiar datos de la app (por ejemplo regenerar la clave del Atajo). Las peticiones que modifican
// datos se rechazan si el navegador dice que vienen de otro origen (Sec-Fetch-Site u Origin).
// Las que no traen esas cabeceras (curl, el Atajo) pasan. /api/apple-pay queda fuera porque ya
// exige la clave X-Token y la llama el Atajo, no un navegador.
func soloMismoOrigen(sig http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions &&
			r.URL.Path != "/api/apple-pay" && !origenPermitido(r) {
			http.Error(w, `{"error":"petición de otro origen rechazada"}`, http.StatusForbidden)
			return
		}
		sig.ServeHTTP(w, r)
	})
}

func origenPermitido(r *http.Request) bool {
	if fs := r.Header.Get("Sec-Fetch-Site"); fs != "" && fs != "same-origin" && fs != "none" {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		return err == nil && u.Host == r.Host
	}
	return true
}

func paramMes(r *http.Request) string {
	if m := r.URL.Query().Get("mes"); m != "" {
		return m
	}
	return mesActual()
}

func paramCuenta(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.URL.Query().Get("cuenta"), 10, 64)
	return id
}

func leerJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		responder(w, 0, nil, invalido("JSON inválido"))
		return false
	}
	return true
}

// responder serializa v, o traduce el error al código HTTP que corresponde.
func responder(w http.ResponseWriter, code int, v any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalido):
			code = http.StatusBadRequest
		case errors.Is(err, ErrNoExiste):
			code = http.StatusNotFound
		default:
			log.Println("error:", err)
			code, err = http.StatusInternalServerError, errors.New("error interno")
		}
		w.WriteHeader(code)
		escribirJSON(w, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(code)
	escribirJSON(w, v)
}

// escribirJSON no puede devolver el error al cliente (la cabecera ya salió); lo deja en el registro.
func escribirJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Println("error al escribir la respuesta:", err)
	}
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run arranca la aplicación y devuelve al terminar, para que los defer (cerrar la base) sí se ejecuten.
func run() error {
	ruta := os.Getenv("DB_PATH")
	if ruta == "" {
		ruta = "data/cuentas.db"
	}
	if err := os.MkdirAll(filepath.Dir(ruta), 0o750); err != nil { //nolint:gosec // DB_PATH la define el operador, no el usuario de la web
		return err
	}
	tarjetas, err := cargarTarjetas(os.Getenv("TARJETAS_FILE"))
	if err != nil {
		return err
	}
	s, err := Abrir(ruta, tarjetas)
	if err != nil {
		return err
	}
	defer func() {
		if err := s.Cerrar(); err != nil {
			log.Println("error al cerrar la base de datos:", err)
		}
	}()

	puerto := os.Getenv("PORT")
	if puerto == "" {
		puerto = "8080"
	}
	if err := s.PrepararToken(os.Getenv("API_TOKEN")); err != nil {
		return err
	}
	cfgRespaldo, err := leerConfigRespaldo(ruta, os.Getenv)
	if err != nil {
		return err
	}
	srv := nuevoServidorHTTP(":"+puerto, nuevoServidor(s))
	log.Printf("Escuchando en http://localhost%s (base de datos: %q)", srv.Addr, ruta) //nolint:gosec // valores de configuración del operador, citados con %q
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()
	esperarRespaldos := iniciarRespaldos(ctx, s, cfgRespaldo)
	errServir := servir(ctx, srv)
	// Pase lo que pase con el servidor, se cancela y se espera a que un respaldo en curso termine
	// antes de que el defer de arriba cierre la base.
	parar()
	esperarRespaldos()
	return errServir
}

// nuevoServidorHTTP configura los tiempos máximos: sin ellos una conexión lenta o abandonada
// ocuparía recursos indefinidamente.
func nuevoServidorHTTP(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
}

// tiempoSalud es lo máximo que se espera a que la base conteste antes de declararla caída.
const tiempoSalud = 2 * time.Second

// manejadorSalud responde 200 si la base de datos contesta a tiempo y 503 si no. Es lo que consulta
// el HEALTHCHECK de Docker. No toca tablas ni devuelve datos: solo dice si la app puede trabajar.
func manejadorSalud(s *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancelar := context.WithTimeout(r.Context(), tiempoSalud)
		defer cancelar()
		if err := s.Ping(ctx); err != nil {
			log.Printf("salud: la base no responde: %v", err)
			responder(w, http.StatusServiceUnavailable, map[string]string{"estado": "sin base de datos"}, nil)
			return
		}
		responder(w, http.StatusOK, map[string]string{"estado": "ok"}, nil)
	}
}

// servir atiende peticiones hasta que ctx se cancele (Ctrl+C o docker stop) y entonces termina
// las que están en curso, con un máximo de 10 segundos, antes de devolver.
func servir(ctx context.Context, srv *http.Server) error {
	fallo := make(chan error, 1)
	go func() { fallo <- srv.ListenAndServe() }()
	select {
	case err := <-fallo:
		return err
	case <-ctx.Done():
	}
	log.Println("Cerrando: se terminan las peticiones en curso…")
	cierre, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelar()
	return srv.Shutdown(cierre)
}

// cargarTarjetas lee un archivo JSON opcional con tarjetas para importarlas la primera vez
// (por defecto config/tarjetas.json). Después las tarjetas se administran desde Configuración.
func cargarTarjetas(ruta string) ([]TarjetaConfig, error) {
	if ruta == "" {
		ruta = "config/tarjetas.json"
	}
	b, err := os.ReadFile(ruta) //nolint:gosec // la ruta la define el operador (variable TARJETAS_FILE), no el usuario de la web
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var t []TarjetaConfig
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("%s: %w", ruta, err)
	}
	for _, x := range t {
		if strings.TrimSpace(x.Nombre) == "" {
			return nil, fmt.Errorf("%s: cada tarjeta necesita un nombre", ruta)
		}
	}
	return t, nil
}
