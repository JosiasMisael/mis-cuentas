package main

import (
	"database/sql"
	"errors"
	"fmt"
)

// Clasificacion es lo que la cadena de reconocimiento deduce de una compra: comercio, lugar y categoría.
type Clasificacion struct {
	Comercio    string
	Lugar       string
	CategoriaID int64
	Categoria   string
	porRegla    bool // una corrección guardada ya decidió comercio y lugar
}

// paso es un eslabón de la cadena. Mira lo que ya se dedujo y completa lo que falta; si ya no le
// toca actuar, no hace nada. Así se pueden añadir fuentes de pistas (correo, estados de cuenta)
// sin tocar los demás pasos ni la función que registra.
type paso struct {
	nombre string
	aplica func(s *Store, texto string, t Cuenta, c *Clasificacion) error
}

// cadenaDeReconocimiento va de lo más fiable a lo menos. El orden es parte del comportamiento:
// el primer paso que fija una categoría gana y los siguientes la respetan.
var cadenaDeReconocimiento = []paso{
	{"regla guardada", (*Store).pasoReglaGuardada},
	{"comercio conocido", (*Store).pasoComercioConocido},
	{"palabra clave", (*Store).pasoPalabraClave},
	{"categoría de la tarjeta", (*Store).pasoCategoriaDeTarjeta},
	{"categoría de reserva", (*Store).pasoReserva},
}

// clasificar recorre la cadena para el texto del comercio y la tarjeta usada.
func (s *Store) clasificar(texto string, t Cuenta) (Clasificacion, error) {
	c := Clasificacion{Comercio: "Compra con tarjeta"}
	if texto != "" {
		c.Comercio = texto
	}
	for _, p := range cadenaDeReconocimiento {
		if err := p.aplica(s, texto, t, &c); err != nil {
			return Clasificacion{}, fmt.Errorf("%s: %w", p.nombre, err)
		}
	}
	return c, nil
}

// nombreCategoriaGasto devuelve el nombre de la categoría si existe y es de gasto.
func (s *Store) nombreCategoriaGasto(id int64) (string, bool, error) {
	var nombre string
	err := s.db.QueryRow("SELECT nombre FROM categorias WHERE id = ? AND tipo = 'gasto' AND usuario_id = ?", id, s.uid).Scan(&nombre)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return nombre, err == nil, err
}

// fijarCategoria asigna la categoría solo si sirve (existe y es de gasto).
func (s *Store) fijarCategoria(c *Clasificacion, id int64) error {
	if id == 0 {
		return nil
	}
	nombre, ok, err := s.nombreCategoriaGasto(id)
	if err != nil || !ok {
		return err // una categoría guardada que ya no sirve se ignora y se sigue deduciendo
	}
	c.CategoriaID, c.Categoria = id, nombre
	return nil
}

// pasoReglaGuardada aplica la corrección que el usuario hizo antes para ese mismo texto.
func (s *Store) pasoReglaGuardada(texto string, _ Cuenta, c *Clasificacion) error {
	if texto == "" {
		return nil
	}
	var comercio, lugar string
	var catID int64
	err := s.db.QueryRow("SELECT comercio, lugar, categoria_id FROM reglas_comercio WHERE usuario_id = ? AND patron = ?", s.uid, normalizar(texto)).Scan(&comercio, &lugar, &catID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	c.Comercio, c.Lugar, c.porRegla = comercio, lugar, true
	return s.fijarCategoria(c, catID)
}

// pasoComercioConocido busca, dentro del texto, un comercio o lugar ya usado en movimientos anteriores.
func (s *Store) pasoComercioConocido(texto string, _ Cuenta, c *Clasificacion) error {
	if texto == "" || c.porRegla {
		return nil
	}
	patron := normalizar(texto)
	sug, err := s.Sugerencias()
	if err != nil {
		return err
	}
	var catID int64
	mejor := 0
	for _, cm := range sug.Comercios {
		n := normalizar(cm.Nombre)
		if len(n) >= 3 && len(n) > mejor && contienePalabras(patron, n) {
			c.Comercio, catID, mejor = cm.Nombre, cm.CategoriaID, len(n)
		}
	}
	mejor = 0
	for _, l := range sug.Lugares {
		n := normalizar(l)
		if len(n) >= 3 && len(n) > mejor && contienePalabras(patron, n) {
			c.Lugar, mejor = l, len(n)
		}
	}
	return s.fijarCategoria(c, catID)
}

// pasoPalabraClave usa las palabras clave configuradas por el usuario.
func (s *Store) pasoPalabraClave(texto string, _ Cuenta, c *Clasificacion) error {
	if texto == "" || c.CategoriaID != 0 {
		return nil
	}
	palabras, err := s.Palabras()
	if err != nil {
		return err
	}
	if pc, ok := buscarPalabra(texto, palabras); ok {
		c.CategoriaID, c.Categoria = pc.CategoriaID, pc.Categoria
	}
	return nil
}

// pasoCategoriaDeTarjeta usa la categoría por defecto de la tarjeta, si tiene una.
func (s *Store) pasoCategoriaDeTarjeta(_ string, t Cuenta, c *Clasificacion) error {
	if c.CategoriaID != 0 {
		return nil
	}
	return s.fijarCategoria(c, t.CategoriaDefectoID)
}

// pasoReserva es el último recurso: "Otros gastos" u otra categoría de gasto cualquiera.
func (s *Store) pasoReserva(_ string, _ Cuenta, c *Clasificacion) error {
	if c.CategoriaID != 0 {
		return nil
	}
	id, nombre, err := s.categoriaDeReserva()
	if err != nil {
		return fmt.Errorf("no hay categorías de gasto: %w", err)
	}
	c.CategoriaID, c.Categoria = id, nombre
	return nil
}
