package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

//go:embed web
var web embed.FS

func mesActual() string { return time.Now().Format("2006-01") }

// hecho es la respuesta de las operaciones que solo confirman que se hicieron.
var hecho = map[string]bool{"ok": true}

// idRuta lee el {id} numérico de la ruta (0 si no es un número, que luego da "no existe").
func idRuta(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

// nuevoServidor arma el servidor HTTP juntando los grupos de rutas. Para añadir una ruta se
// edita el grupo al que pertenece (rutas_*.go) y se anota en rutasEsperadas (rutas_test.go).
func nuevoServidor(s *Store) http.Handler {
	mux := http.NewServeMux()
	rutasConfig(mux, s)
	rutasCatalogo(mux, s)
	rutasMovimientos(mux, s)
	rutasApplePay(mux, s)
	rutasEstaticas(mux, s)
	return soloMismoOrigen(mux)
}

// rutasEstaticas registra la comprobación de salud y la interfaz web.
func rutasEstaticas(mux *http.ServeMux, s *Store) {
	sub, _ := fs.Sub(web, "web")
	mux.HandleFunc("GET /healthz", manejadorSalud(s))
	mux.Handle("GET /", http.FileServer(http.FS(sub)))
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
