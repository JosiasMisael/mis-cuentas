package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
)

// ---------- Ajustes generales ----------

// Ajuste devuelve el valor guardado para una clave ("" si no existe).
func (s *Store) Ajuste(clave string) (string, error) {
	var v string
	err := s.db.QueryRow("SELECT valor FROM ajustes WHERE usuario_id = ? AND clave = ?", s.uid, clave).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) GuardarAjuste(clave, valor string) error {
	_, err := s.db.Exec(`INSERT INTO ajustes(usuario_id, clave, valor) VALUES(?, ?, ?)
		ON CONFLICT(usuario_id, clave) DO UPDATE SET valor = excluded.valor`, s.uid, clave, valor)
	return err
}

// Config es lo que la interfaz necesita saber de la instalación.
type Config struct {
	Moneda      string `json:"moneda"`
	Token       string `json:"token"`
	Configurado bool   `json:"configurado"`
}

func (s *Store) Config() (Config, error) {
	var c Config
	var err error
	if c.Moneda, err = s.Ajuste("moneda"); err != nil {
		return c, err
	}
	if c.Token, err = s.Ajuste("api_token"); err != nil {
		return c, err
	}
	conf, err := s.Ajuste("configurado")
	c.Configurado = conf == "1"
	return c, err
}

func (s *Store) GuardarMoneda(m string) error {
	m = strings.TrimSpace(m)
	if m == "" || len([]rune(m)) > 5 {
		return invalido("la moneda debe tener entre 1 y 5 caracteres (por ejemplo Q, $, MXN)")
	}
	return s.GuardarAjuste("moneda", m)
}

func nuevoToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// RegenerarToken cambia la clave que usa el Atajo; la anterior deja de funcionar.
func (s *Store) RegenerarToken() (string, error) {
	t, err := nuevoToken()
	if err != nil {
		return "", err
	}
	return t, s.GuardarAjuste("api_token", t)
}

// PrepararToken deja una clave lista la primera vez: la de la variable API_TOKEN si existe, o una nueva.
func (s *Store) PrepararToken(inicial string) error {
	actual, err := s.Ajuste("api_token")
	if err != nil || actual != "" {
		return err
	}
	if inicial = strings.TrimSpace(inicial); inicial != "" {
		return s.GuardarAjuste("api_token", inicial)
	}
	_, err = s.RegenerarToken()
	return err
}

// prepararConfig deja los valores iniciales la primera vez que arranca esta versión.
func (s *Store) prepararConfig(tarjetas []TarjetaConfig) error {
	// El archivo de tarjetas solo se importa una vez; después se administran desde Configuración.
	if v, err := s.Ajuste("tarjetas_importadas"); err != nil {
		return err
	} else if v == "" {
		if err := s.asegurarTarjetas(tarjetas); err != nil {
			return err
		}
		if err := s.GuardarAjuste("tarjetas_importadas", "1"); err != nil {
			return err
		}
	}
	if v, err := s.Ajuste("palabras_sembradas"); err != nil {
		return err
	} else if v == "" {
		for _, r := range palabrasIniciales {
			for _, k := range r.Claves {
				completa := 0
				if strings.HasPrefix(k, " ") {
					completa = 1
				}
				if _, err := s.db.Exec(`INSERT OR IGNORE INTO palabras_clave(usuario_id, palabra, completa, categoria_id)
					SELECT ?, ?, ?, id FROM categorias WHERE usuario_id = ? AND nombre = ? AND tipo = 'gasto'`, s.uid, strings.TrimSpace(k), completa, s.uid, r.Categoria); err != nil {
					return err
				}
			}
		}
		// Conserva el comportamiento anterior: una tarjeta "de gasolina" cae en Transporte por defecto.
		if _, err := s.db.Exec(`UPDATE cuentas SET categoria_defecto_id = (SELECT id FROM categorias WHERE usuario_id = ? AND nombre = 'Transporte' AND tipo = 'gasto')
			WHERE usuario_id = ? AND tipo = 'tarjeta' AND categoria_defecto_id IS NULL AND lower(nombre) LIKE '%gasolina%'`, s.uid, s.uid); err != nil {
			return err
		}
		if err := s.GuardarAjuste("palabras_sembradas", "1"); err != nil {
			return err
		}
	}
	if v, err := s.Ajuste("moneda"); err != nil {
		return err
	} else if v == "" {
		if err := s.GuardarAjuste("moneda", "Q"); err != nil {
			return err
		}
	}
	if v, err := s.Ajuste("configurado"); err != nil {
		return err
	} else if v == "" {
		var n int
		if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM movimientos WHERE usuario_id = ?) + (SELECT COUNT(*) FROM cuentas WHERE usuario_id = ? AND tipo = 'tarjeta')`, s.uid, s.uid).Scan(&n); err != nil {
			return err
		}
		if n > 0 { // instalación que ya estaba en uso: no mostrar la bienvenida
			return s.GuardarAjuste("configurado", "1")
		}
	}
	return nil
}

func esUnico(err error) bool { return err != nil && strings.Contains(err.Error(), "UNIQUE") }

// ---------- Cuentas y tarjetas ----------

type NuevaCuenta struct {
	Nombre             string  `json:"nombre"`
	Tipo               string  `json:"tipo"` // "cuenta" o "tarjeta"
	Ultimos4           string  `json:"ultimos4"`
	SaldoInicial       float64 `json:"saldo_inicial"`
	CategoriaDefectoID int64   `json:"categoria_defecto_id"`
}

type EdicionCuenta struct {
	Nombre             *string `json:"nombre"`
	Ultimos4           *string `json:"ultimos4"`
	Archivada          *bool   `json:"archivada"`
	CategoriaDefectoID *int64  `json:"categoria_defecto_id"` // 0 = ninguna
}

var reUltimos4 = regexp.MustCompile(`^\d{4}$`)

func validarUltimos4(u string) (string, error) {
	u = strings.TrimSpace(u)
	if u != "" && !reUltimos4.MatchString(u) {
		return "", invalido("los últimos dígitos deben ser exactamente 4 números (o dejarse vacíos)")
	}
	return u, nil
}

// categoriaGastoONula valida una categoría por defecto: 0 significa "ninguna".
func (s *Store) categoriaGastoONula(id int64) (any, error) {
	if id == 0 {
		return nil, nil
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM categorias WHERE id = ? AND tipo = 'gasto' AND usuario_id = ?", id, s.uid).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, invalido("la categoría por defecto debe ser una categoría de gasto existente")
	}
	return id, nil
}

func (s *Store) CrearCuentaNueva(n NuevaCuenta) (Cuenta, error) {
	n.Nombre = strings.TrimSpace(n.Nombre)
	if n.Nombre == "" {
		return Cuenta{}, invalido("el nombre no puede estar vacío")
	}
	if n.Tipo == "" {
		n.Tipo = "cuenta"
	}
	if n.Tipo != "cuenta" && n.Tipo != "tarjeta" {
		return Cuenta{}, invalido("el tipo debe ser 'cuenta' o 'tarjeta'")
	}
	u4, err := validarUltimos4(n.Ultimos4)
	if err != nil {
		return Cuenta{}, err
	}
	if n.Tipo == "tarjeta" {
		n.SaldoInicial = 0
	} else {
		n.CategoriaDefectoID = 0
	}
	def, err := s.categoriaGastoONula(n.CategoriaDefectoID)
	if err != nil {
		return Cuenta{}, err
	}
	res, err := s.db.Exec("INSERT INTO cuentas(usuario_id, nombre, saldo_inicial, tipo, ultimos4, categoria_defecto_id) VALUES(?,?,?,?,?,?)",
		s.uid, n.Nombre, aCentavos(n.SaldoInicial), n.Tipo, u4, def)
	if err != nil {
		if esUnico(err) {
			return Cuenta{}, invalido("ya existe una cuenta o tarjeta llamada %q", n.Nombre)
		}
		return Cuenta{}, err
	}
	id, _ := res.LastInsertId()
	return Cuenta{ID: id, Nombre: n.Nombre, Tipo: n.Tipo, Ultimos4: u4, Saldo: n.SaldoInicial, CategoriaDefectoID: n.CategoriaDefectoID}, nil
}

func (s *Store) EditarCuenta(id int64, e EdicionCuenta) error {
	var nombre, u4 string
	var archivada int
	var def sql.NullInt64
	err := s.db.QueryRow("SELECT nombre, ultimos4, archivada, categoria_defecto_id FROM cuentas WHERE id = ? AND usuario_id = ?", id, s.uid).Scan(&nombre, &u4, &archivada, &def)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoExiste
	}
	if err != nil {
		return err
	}
	if e.Nombre != nil {
		if nombre = strings.TrimSpace(*e.Nombre); nombre == "" {
			return invalido("el nombre no puede estar vacío")
		}
	}
	if e.Ultimos4 != nil {
		if u4, err = validarUltimos4(*e.Ultimos4); err != nil {
			return err
		}
	}
	if e.Archivada != nil {
		archivada = 0
		if *e.Archivada {
			archivada = 1
		}
	}
	var defVal any
	if def.Valid {
		defVal = def.Int64
	}
	if e.CategoriaDefectoID != nil {
		if defVal, err = s.categoriaGastoONula(*e.CategoriaDefectoID); err != nil {
			return err
		}
	}
	_, err = s.db.Exec("UPDATE cuentas SET nombre = ?, ultimos4 = ?, archivada = ?, categoria_defecto_id = ? WHERE id = ? AND usuario_id = ?", nombre, u4, archivada, defVal, id, s.uid)
	if esUnico(err) {
		return invalido("ya existe una cuenta o tarjeta llamada %q", nombre)
	}
	return err
}

// EliminarCuenta borra una cuenta o tarjeta que nunca se usó; si tiene movimientos hay que archivarla.
func (s *Store) EliminarCuenta(id int64) error {
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM movimientos WHERE cuenta_id = ? AND usuario_id = ?", id, s.uid).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return invalido("tiene movimientos registrados; archívala en lugar de eliminarla")
	}
	res, err := s.db.Exec("DELETE FROM cuentas WHERE id = ? AND usuario_id = ?", id, s.uid)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrNoExiste
	}
	return nil
}

// ---------- Categorías ----------

type EdicionCategoria struct {
	Nombre *string `json:"nombre"`
	Oculta *bool   `json:"oculta"`
}

func (s *Store) CrearCategoria(nombre, tipo string) (Categoria, error) {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return Categoria{}, invalido("el nombre de la categoría no puede estar vacío")
	}
	if tipo != "ingreso" && tipo != "gasto" {
		return Categoria{}, invalido("el tipo debe ser 'ingreso' o 'gasto'")
	}
	res, err := s.db.Exec("INSERT INTO categorias(usuario_id, nombre, tipo) VALUES(?, ?, ?)", s.uid, nombre, tipo)
	if err != nil {
		if esUnico(err) {
			return Categoria{}, invalido("ya existe la categoría %q", nombre)
		}
		return Categoria{}, err
	}
	id, _ := res.LastInsertId()
	return Categoria{ID: id, Nombre: nombre, Tipo: tipo}, nil
}

func (s *Store) EditarCategoria(id int64, e EdicionCategoria) error {
	var nombre string
	var oculta int
	err := s.db.QueryRow("SELECT nombre, oculta FROM categorias WHERE id = ? AND usuario_id = ?", id, s.uid).Scan(&nombre, &oculta)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoExiste
	}
	if err != nil {
		return err
	}
	if e.Nombre != nil {
		if nombre = strings.TrimSpace(*e.Nombre); nombre == "" {
			return invalido("el nombre de la categoría no puede estar vacío")
		}
	}
	if e.Oculta != nil {
		oculta = 0
		if *e.Oculta {
			oculta = 1
		}
	}
	_, err = s.db.Exec("UPDATE categorias SET nombre = ?, oculta = ? WHERE id = ? AND usuario_id = ?", nombre, oculta, id, s.uid)
	if esUnico(err) {
		return invalido("ya existe la categoría %q", nombre)
	}
	return err
}

// EliminarCategoria borra una categoría sin uso; si ya tiene movimientos hay que ocultarla.
func (s *Store) EliminarCategoria(id int64) error {
	var tipo string
	err := s.db.QueryRow("SELECT tipo FROM categorias WHERE id = ? AND usuario_id = ?", id, s.uid).Scan(&tipo)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoExiste
	}
	if err != nil {
		return err
	}
	var usos, hermanas int
	if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM movimientos WHERE categoria_id = ? AND usuario_id = ?) + (SELECT COUNT(*) FROM reglas_comercio WHERE categoria_id = ? AND usuario_id = ?)`, id, s.uid, id, s.uid).Scan(&usos); err != nil {
		return err
	}
	if usos > 0 {
		return invalido("la categoría ya tiene movimientos; ocúltala en lugar de eliminarla")
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM categorias WHERE tipo = ? AND id != ? AND usuario_id = ?", tipo, id, s.uid).Scan(&hermanas); err != nil {
		return err
	}
	if hermanas == 0 {
		return invalido("debe quedar al menos una categoría de %s", tipo)
	}
	for _, q := range []string{
		"DELETE FROM palabras_clave WHERE categoria_id = ? AND usuario_id = ?",
		"UPDATE cuentas SET categoria_defecto_id = NULL WHERE categoria_defecto_id = ? AND usuario_id = ?",
		"DELETE FROM categorias WHERE id = ? AND usuario_id = ?",
	} {
		if _, err := s.db.Exec(q, id, s.uid); err != nil {
			return err
		}
	}
	return nil
}

// categoriaDeReserva es la que recibe una compra cuando no hay ninguna pista ("Otros gastos" si existe).
func (s *Store) categoriaDeReserva() (int64, string, error) {
	var id int64
	var nombre string
	err := s.db.QueryRow("SELECT id, nombre FROM categorias WHERE usuario_id = ? AND tipo = 'gasto' ORDER BY (nombre = 'Otros gastos') DESC, id DESC LIMIT 1", s.uid).Scan(&id, &nombre)
	return id, nombre, err
}

// ---------- Palabras clave (comercio -> categoría) ----------

type PalabraClave struct {
	ID          int64  `json:"id"`
	Palabra     string `json:"palabra"`
	Completa    bool   `json:"completa"` // solo coincide como palabra entera
	CategoriaID int64  `json:"categoria_id"`
	Categoria   string `json:"categoria"`
}

func (s *Store) Palabras() ([]PalabraClave, error) {
	rows, err := s.db.Query(`SELECT p.id, p.palabra, p.completa, p.categoria_id, g.nombre
		FROM palabras_clave p JOIN categorias g ON g.id = p.categoria_id WHERE p.usuario_id = ? ORDER BY g.nombre COLLATE NOCASE, p.palabra`, s.uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PalabraClave{}
	for rows.Next() {
		var p PalabraClave
		var completa int
		if err := rows.Scan(&p.ID, &p.Palabra, &completa, &p.CategoriaID, &p.Categoria); err != nil {
			return nil, err
		}
		p.Completa = completa != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CrearPalabra(palabra string, categoriaID int64) (PalabraClave, error) {
	p := normalizar(palabra)
	if len(p) < 2 {
		return PalabraClave{}, invalido("la palabra debe tener al menos 2 letras")
	}
	var nombreCat string
	err := s.db.QueryRow("SELECT nombre FROM categorias WHERE id = ? AND tipo = 'gasto' AND usuario_id = ?", categoriaID, s.uid).Scan(&nombreCat)
	if errors.Is(err, sql.ErrNoRows) {
		return PalabraClave{}, invalido("elige una categoría de gasto")
	}
	if err != nil {
		return PalabraClave{}, err
	}
	completa := 0
	if len(p) <= 3 { // las palabras muy cortas solo valen enteras, para no coincidir dentro de otras
		completa = 1
	}
	res, err := s.db.Exec("INSERT INTO palabras_clave(usuario_id, palabra, completa, categoria_id) VALUES(?,?,?,?)", s.uid, p, completa, categoriaID)
	if err != nil {
		if esUnico(err) {
			return PalabraClave{}, invalido("la palabra %q ya está asignada a una categoría", p)
		}
		return PalabraClave{}, err
	}
	id, _ := res.LastInsertId()
	return PalabraClave{ID: id, Palabra: p, Completa: completa == 1, CategoriaID: categoriaID, Categoria: nombreCat}, nil
}

func (s *Store) EliminarPalabra(id int64) error {
	res, err := s.db.Exec("DELETE FROM palabras_clave WHERE id = ? AND usuario_id = ?", id, s.uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoExiste
	}
	return nil
}

// buscarPalabra devuelve la palabra clave más larga que aparece en el texto del comercio.
func buscarPalabra(texto string, palabras []PalabraClave) (PalabraClave, bool) {
	n := normalizar(texto)
	var mejor PalabraClave
	ok := false
	for _, p := range palabras {
		coincide := strings.Contains(n, p.Palabra)
		if p.Completa {
			coincide = contienePalabras(n, p.Palabra)
		}
		if coincide && len(p.Palabra) > len(mejor.Palabra) {
			mejor, ok = p, true
		}
	}
	return mejor, ok
}
