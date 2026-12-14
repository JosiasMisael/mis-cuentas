package main

import (
	"database/sql"
	"encoding/json"
	"errors"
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

// palabrasIniciales se cargan en la base de datos la primera vez; después se editan desde Configuración.
// Las que llevan espacios alrededor solo coinciden como palabra completa.
var palabrasIniciales = []struct {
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

// ResultadoApplePay describe lo que se registró, para responderle al Atajo.
type ResultadoApplePay struct {
	ID        int64   `json:"id"`
	Tarjeta   string  `json:"tarjeta"`
	Categoria string  `json:"categoria"`
	Comercio  string  `json:"comercio"`
	Lugar     string  `json:"lugar"`
	Monto     float64 `json:"monto"`
}

// contienePalabras indica si frase aparece en texto como palabras completas (ambos normalizados).
func contienePalabras(texto, frase string) bool {
	return frase != "" && strings.Contains(" "+texto+" ", " "+frase+" ")
}

// reconocer deduce comercio, lugar y categoría de gasto a partir del texto que envía Wallet:
// 1) una corrección guardada para ese mismo texto, 2) un comercio o lugar ya conocido que
// aparezca dentro del texto, 3) palabras clave. Devuelve categoría 0 si no hay pista.
func (s *Store) reconocer(original string) (comercio, lugar string, catID int64, err error) {
	patron := normalizar(original)
	err = s.db.QueryRow("SELECT comercio, lugar, categoria_id FROM reglas_comercio WHERE usuario_id = ? AND patron = ?", s.uid, patron).Scan(&comercio, &lugar, &catID)
	if err == nil {
		return comercio, lugar, catID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", "", 0, err
	}
	comercio = original
	sug, err := s.Sugerencias()
	if err != nil {
		return "", "", 0, err
	}
	mejor := 0
	for _, c := range sug.Comercios {
		n := normalizar(c.Nombre)
		if len(n) >= 3 && len(n) > mejor && contienePalabras(patron, n) {
			comercio, catID, mejor = c.Nombre, c.CategoriaID, len(n)
		}
	}
	mejor = 0
	for _, l := range sug.Lugares {
		n := normalizar(l)
		if len(n) >= 3 && len(n) > mejor && contienePalabras(patron, n) {
			lugar, mejor = l, len(n)
		}
	}
	return comercio, lugar, catID, nil
}

// RegistrarCompra guarda una compra recibida desde Apple Pay como gasto de la tarjeta indicada.
func (s *Store) RegistrarCompra(textoComercio string, monto float64, tarjetaTxt, fecha string) (ResultadoApplePay, error) {
	r, _, err := s.RegistrarCompraDe("apple-pay", Compra{Texto: textoComercio, Monto: monto, Tarjeta: tarjetaTxt, Fecha: fecha})
	return r, err
}

// RegistrarCompraDe guarda una compra que llegó por el conector indicado. Si la compra trae Ref
// y ya se registró con ese mismo origen y Ref, no se duplica: devuelve la existente y duplicada=true.
func (s *Store) RegistrarCompraDe(origen string, c Compra) (res ResultadoApplePay, duplicada bool, err error) {
	if c.Ref != "" {
		var id int64
		err := s.db.QueryRow("SELECT id FROM movimientos WHERE usuario_id = ? AND origen = ? AND origen_ref = ?", s.uid, origen, c.Ref).Scan(&id)
		if err == nil {
			return ResultadoApplePay{ID: id}, true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return ResultadoApplePay{}, false, err
		}
	}
	res, err = s.registrar(origen, c)
	if err != nil && c.Ref != "" && esUnica(err) {
		// Otra petición idéntica se registró entre la consulta y el insert: no es un fallo, es un duplicado.
		var id int64
		if errQ := s.db.QueryRow("SELECT id FROM movimientos WHERE usuario_id = ? AND origen = ? AND origen_ref = ?", s.uid, origen, c.Ref).Scan(&id); errQ == nil {
			return ResultadoApplePay{ID: id}, true, nil
		}
	}
	return res, false, err
}

// esUnica indica si el error es la violación de una restricción única de SQLite.
func esUnica(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func (s *Store) registrar(origen string, c Compra) (ResultadoApplePay, error) {
	original, monto, tarjetaTxt, fecha := strings.TrimSpace(c.Texto), c.Monto, c.Tarjeta, c.Fecha
	if monto <= 0 {
		return ResultadoApplePay{}, invalido("el monto debe ser mayor que cero")
	}
	rows, err := s.db.Query("SELECT id, nombre, tipo, ultimos4, COALESCE(categoria_defecto_id, 0) FROM cuentas WHERE usuario_id = ? AND tipo = 'tarjeta' AND archivada = 0", s.uid)
	if err != nil {
		return ResultadoApplePay{}, err
	}
	var tarjetas []Cuenta
	for rows.Next() {
		var c Cuenta
		if err := rows.Scan(&c.ID, &c.Nombre, &c.Tipo, &c.Ultimos4, &c.CategoriaDefectoID); err != nil {
			_ = rows.Close()
			return ResultadoApplePay{}, err
		}
		tarjetas = append(tarjetas, c)
	}
	errIter := rows.Err()
	_ = rows.Close()
	if errIter != nil {
		return ResultadoApplePay{}, errIter
	}

	t, ok := elegirTarjeta(tarjetaTxt, tarjetas)
	if !ok {
		if _, err := s.db.Exec("INSERT OR IGNORE INTO cuentas(usuario_id, nombre, tipo) VALUES(?, ?, 'tarjeta')", s.uid, tarjetaSinAsignar); err != nil {
			return ResultadoApplePay{}, err
		}
		if err := s.db.QueryRow("SELECT id, nombre FROM cuentas WHERE usuario_id = ? AND nombre = ?", s.uid, tarjetaSinAsignar).Scan(&t.ID, &t.Nombre); err != nil {
			return ResultadoApplePay{}, err
		}
	}

	comercio, lugar := "Compra con tarjeta", ""
	var catID int64
	if original != "" {
		if comercio, lugar, catID, err = s.reconocer(original); err != nil {
			return ResultadoApplePay{}, err
		}
	}
	var nombreCat string
	if catID != 0 {
		if err := s.db.QueryRow("SELECT nombre FROM categorias WHERE id = ? AND tipo = 'gasto' AND usuario_id = ?", catID, s.uid).Scan(&nombreCat); err != nil {
			catID = 0 // la categoría guardada ya no sirve: se vuelve a deducir
		}
	}
	if catID == 0 && original != "" { // palabras clave configuradas
		palabras, err := s.Palabras()
		if err != nil {
			return ResultadoApplePay{}, err
		}
		if pc, ok := buscarPalabra(original, palabras); ok {
			catID, nombreCat = pc.CategoriaID, pc.Categoria
		}
	}
	if catID == 0 && t.CategoriaDefectoID != 0 { // categoría por defecto de la tarjeta
		if err := s.db.QueryRow("SELECT nombre FROM categorias WHERE id = ? AND tipo = 'gasto' AND usuario_id = ?", t.CategoriaDefectoID, s.uid).Scan(&nombreCat); err == nil {
			catID = t.CategoriaDefectoID
		}
	}
	if catID == 0 {
		if catID, nombreCat, err = s.categoriaDeReserva(); err != nil {
			return ResultadoApplePay{}, fmt.Errorf("no hay categorías de gasto: %w", err)
		}
	}
	if fecha == "" {
		fecha = time.Now().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", fecha); err != nil {
		return ResultadoApplePay{}, invalido("la fecha debe tener formato AAAA-MM-DD")
	}
	descripcion := original
	if descripcion == "" {
		descripcion = comercio
	}
	res, err := s.db.Exec(
		`INSERT INTO movimientos(usuario_id,tipo,monto,descripcion,fecha,cuenta_id,categoria_id,origen,origen_ref,comercio,lugar,medio,texto_original)
		 VALUES(?,'gasto',?,?,?,?,?,?,?,?,?,'tarjeta',?)`,
		s.uid, aCentavos(monto), descripcion, fecha, t.ID, catID, origen, c.Ref, comercio, lugar, original)
	if err != nil {
		return ResultadoApplePay{}, err
	}
	id, _ := res.LastInsertId()
	return ResultadoApplePay{ID: id, Tarjeta: t.Nombre, Categoria: nombreCat, Comercio: comercio, Lugar: lugar, Monto: monto}, nil
}
