package main

import (
	"encoding/csv"
	"fmt"
	"log"
	"net/http"
	"strconv"
)

// rutasMovimientos registra los movimientos y lo que se calcula con ellos: sugerencias, resumen y exportación.
func rutasMovimientos(mux *http.ServeMux, s *Store) {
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
		responder(w, http.StatusOK, hecho, s.EliminarMovimiento(idRuta(r)))
	})
	// Corrige categoría, comercio o lugar; solo cambia los campos enviados.
	mux.HandleFunc("PUT /api/movimientos/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in Edicion
		if !leerJSON(w, r, &in) {
			return
		}
		responder(w, http.StatusOK, hecho, s.EditarMovimiento(idRuta(r), in))
	})
	mux.HandleFunc("GET /api/sugerencias", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Sugerencias()
		responder(w, http.StatusOK, v, err)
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
}
