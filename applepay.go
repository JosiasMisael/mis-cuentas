package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const tarjetaSinAsignar = "Tarjeta sin asignar"

var reemplazos = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n", "&", "")

// normalizar pasa a minúsculas, quita tildes y deja solo letras y números separados por espacios.
func normalizar(s string) string {
	s = reemplazos.Replace(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var reMonto = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)

// parseMonto acepta un número o un texto como "Q 1,234.50" y devuelve el valor absoluto.
func parseMonto(raw json.RawMessage) (float64, error) {
	var texto string
	var num float64
	if err := json.Unmarshal(raw, &num); err == nil {
		texto = strconv.FormatFloat(num, 'f', -1, 64)
	} else if err := json.Unmarshal(raw, &texto); err != nil {
		return 0, invalido("el monto debe ser un número o un texto con el monto")
	}
	m := reMonto.FindString(texto)
	if m == "" {
		return 0, invalido("no se encontró un monto en %q", texto)
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(m, ",", ""), 64)
	if err != nil || v <= 0 {
		return 0, invalido("monto inválido: %q", texto)
	}
	return v, nil
}

var reCuatro = regexp.MustCompile(`\d{4}`)

// elegirTarjeta busca la tarjeta que corresponde al texto recibido de Wallet:
// primero por los últimos 4 dígitos y luego por las palabras del nombre.
func elegirTarjeta(texto string, tarjetas []Cuenta) (Cuenta, bool) {
	for _, d := range reCuatro.FindAllString(texto, -1) {
		for _, t := range tarjetas {
			if t.Nombre != tarjetaSinAsignar && t.Ultimos4 == d {
				return t, true
			}
		}
	}
	palabras := map[string]bool{}
	for _, p := range strings.Fields(normalizar(texto)) {
		palabras[p] = true
	}
	var mejor Cuenta
	mejorN, empate := 0, false
	for _, t := range tarjetas {
		if t.Nombre == tarjetaSinAsignar {
			continue
		}
		toks := strings.Fields(normalizar(t.Nombre))
		ok := len(toks) > 0
		for _, tk := range toks {
			if !palabras[tk] {
				ok = false
				break
			}
		}
		switch {
		case !ok:
		case len(toks) > mejorN:
			mejor, mejorN, empate = t, len(toks), false
		case len(toks) == mejorN:
			empate = true
		}
	}
	return mejor, mejorN > 0 && !empate
}

// Palabras clave -> categoría de gasto. Las que llevan espacios solo coinciden como palabra completa.
var reglas = []struct {
	Categoria string
	Claves    []string
}{
	{"Transporte", []string{"gasolin", "shell", "texaco", " puma ", " uno ", "uber", "indrive", "parqueo", "peaje"}},
	{"Alimentación", []string{"super", "walmart", "paiz", "maxi", "la torre", "despensa", "mcdonald", "pollo", "campero", "pizza", "restaur", "cafe", "starbucks", "burger", "taco", "panaderia", "pedidosya", "pedidos ya", "rappi"}},
	{"Salud", []string{"farmacia", "clinica", "hospital", "laboratorio", "cruz verde", "medic"}},
	{"Servicios", []string{" claro ", " tigo ", "energuate", "eegsa", "empagua", "internet"}},
	{"Ocio", []string{"netflix", "spotify", "cine", "steam", "hbo", "disney", "youtube", "prime video", "playstation"}},
	{"Educación", []string{"universidad", "colegio", "udemy", "coursera", "libreria"}},
	{"Vivienda", []string{" epa ", "cemaco", "ferreteria", "alquiler", "novex"}},
}

// categoriaSugerida devuelve el nombre de la categoría de gasto para un comercio ("" si no hay pista).
func categoriaSugerida(comercio, tarjeta string) string {
	texto := " " + normalizar(comercio) + " "
	for _, r := range reglas {
		for _, k := range r.Claves {
			if strings.Contains(texto, k) {
				return r.Categoria
			}
		}
	}
	if strings.Contains(normalizar(tarjeta), "gasolina") {
		return "Transporte"
	}
	return ""
}

// ResultadoApplePay describe lo que se registró, para responderle al Atajo.
type ResultadoApplePay struct {
	ID        int64   `json:"id"`
	Tarjeta   string  `json:"tarjeta"`
	Categoria string  `json:"categoria"`
	Comercio  string  `json:"comercio"`
	Monto     float64 `json:"monto"`
}

// RegistrarCompra guarda una compra recibida desde Apple Pay como gasto de la tarjeta indicada.
func (s *Store) RegistrarCompra(comercio string, monto float64, tarjetaTxt, fecha string) (ResultadoApplePay, error) {
	comercio = strings.TrimSpace(comercio)
	if comercio == "" {
		comercio = "Compra con tarjeta"
	}
	rows, err := s.db.Query("SELECT id, nombre, tipo, ultimos4 FROM cuentas WHERE tipo = 'tarjeta'")
	if err != nil {
		return ResultadoApplePay{}, err
	}
	var tarjetas []Cuenta
	for rows.Next() {
		var c Cuenta
		if err := rows.Scan(&c.ID, &c.Nombre, &c.Tipo, &c.Ultimos4); err != nil {
			rows.Close()
			return ResultadoApplePay{}, err
		}
		tarjetas = append(tarjetas, c)
	}
	rows.Close()

	t, ok := elegirTarjeta(tarjetaTxt, tarjetas)
	if !ok {
		if _, err := s.db.Exec("INSERT OR IGNORE INTO cuentas(nombre, tipo) VALUES(?, 'tarjeta')", tarjetaSinAsignar); err != nil {
			return ResultadoApplePay{}, err
		}
		if err := s.db.QueryRow("SELECT id, nombre FROM cuentas WHERE nombre = ?", tarjetaSinAsignar).Scan(&t.ID, &t.Nombre); err != nil {
			return ResultadoApplePay{}, err
		}
	}

	nombreCat := categoriaSugerida(comercio, t.Nombre)
	if nombreCat == "" {
		nombreCat = "Otros gastos"
	}
	var catID int64
	if err := s.db.QueryRow("SELECT id FROM categorias WHERE nombre = ? AND tipo = 'gasto'", nombreCat).Scan(&catID); err != nil {
		return ResultadoApplePay{}, fmt.Errorf("categoría %q: %w", nombreCat, err)
	}
	if fecha == "" {
		fecha = time.Now().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", fecha); err != nil {
		return ResultadoApplePay{}, invalido("la fecha debe tener formato AAAA-MM-DD")
	}
	res, err := s.db.Exec(
		"INSERT INTO movimientos(tipo,monto,descripcion,fecha,cuenta_id,categoria_id,origen) VALUES('gasto',?,?,?,?,?,'apple-pay')",
		aCentavos(monto), comercio, fecha, t.ID, catID)
	if err != nil {
		return ResultadoApplePay{}, err
	}
	id, _ := res.LastInsertId()
	return ResultadoApplePay{ID: id, Tarjeta: t.Nombre, Categoria: nombreCat, Comercio: comercio, Monto: monto}, nil
}
