package main

import (
	"net/http"
)

// rutasConfig registra los ajustes generales: moneda, estado de configuración y clave del Atajo.
func rutasConfig(mux *http.ServeMux, s *Store) {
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
}
