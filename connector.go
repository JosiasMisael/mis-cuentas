package main

import "time"

// Compra es un gasto con tarjeta tal como lo entrega una fuente de datos externa.
type Compra struct {
	Texto   string  // texto del comercio como lo escribe la fuente
	Monto   float64 // siempre positivo
	Tarjeta string  // texto para reconocer la tarjeta (últimos 4 dígitos o nombre)
	Fecha   string  // AAAA-MM-DD; vacío = hoy
	Ref     string  // identificador estable en la fuente (id de correo, línea de estado de cuenta); vacío = no deduplicar
}

// Conector es una fuente de datos: Apple Pay, correo del banco, estado de cuenta.
// Las fuentes que consultan (correo, estados de cuenta) devuelven sus compras desde una fecha;
// las que empujan los datos por su cuenta (Apple Pay) devuelven una lista vacía.
type Conector interface {
	// Nombre es el origen que queda guardado en cada movimiento ("apple-pay", "correo", ...).
	Nombre() string
	Compras(desde time.Time) ([]Compra, error)
}

// ApplePay es el conector del Atajo de iPhone: la compra llega sola al endpoint /api/apple-pay.
type ApplePay struct{}

func (ApplePay) Nombre() string                      { return "apple-pay" }
func (ApplePay) Compras(time.Time) ([]Compra, error) { return nil, nil }

// Importar trae las compras del conector y registra las nuevas; las ya registradas se cuentan aparte.
func (s *Store) Importar(c Conector, desde time.Time) (nuevas, duplicadas int, err error) {
	compras, err := c.Compras(desde)
	if err != nil {
		return 0, 0, err
	}
	for _, compra := range compras {
		_, dup, err := s.RegistrarCompraDe(c.Nombre(), compra)
		if err != nil {
			return nuevas, duplicadas, err
		}
		if dup {
			duplicadas++
		} else {
			nuevas++
		}
	}
	return nuevas, duplicadas, nil
}
