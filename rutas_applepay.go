package main

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
)

// rutasApplePay registra la entrada de compras desde el Atajo de iPhone.
func rutasApplePay(mux *http.ServeMux, s *Store) {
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
}
