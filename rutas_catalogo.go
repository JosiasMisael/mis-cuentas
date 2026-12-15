package main

import (
	"net/http"
)

// rutasCatalogo registra lo que el usuario configura: cuentas y tarjetas, categorías y palabras clave.
func rutasCatalogo(mux *http.ServeMux, s *Store) {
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
}
