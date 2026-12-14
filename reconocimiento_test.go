package main

import "testing"

func TestCadenaDeReconocimiento(t *testing.T) {
	s := nuevaBD(t)
	alim, trans, ocio := idCategoria(t, s, "Alimentación"), idCategoria(t, s, "Transporte"), idCategoria(t, s, "Ocio")
	sinTarjeta := Cuenta{}
	conDefecto := Cuenta{CategoriaDefectoID: ocio}

	// Sin ninguna pista: categoría de reserva.
	c, err := s.clasificar("TIENDA RARA XYZ", sinTarjeta)
	if err != nil || c.Categoria != "Otros gastos" || c.Comercio != "TIENDA RARA XYZ" {
		t.Fatalf("reserva: %+v %v", c, err)
	}
	// Sin texto: comercio genérico y categoría de la tarjeta si la tiene.
	c, _ = s.clasificar("", conDefecto)
	if c.Comercio != "Compra con tarjeta" || c.CategoriaID != ocio {
		t.Errorf("sin texto con tarjeta por defecto: %+v", c)
	}
	// Categoría de la tarjeta antes que la reserva.
	c, _ = s.clasificar("TIENDA RARA XYZ", conDefecto)
	if c.CategoriaID != ocio {
		t.Errorf("categoría de la tarjeta: %+v", c)
	}
	// Palabra clave antes que la categoría de la tarjeta.
	if _, err := s.db.Exec("INSERT INTO palabras_clave(usuario_id, palabra, completa, categoria_id) VALUES(?, 'zzcafe', 0, ?)", s.uid, alim); err != nil {
		t.Fatal(err)
	}
	c, _ = s.clasificar("ZZCAFE CENTRAL", conDefecto)
	if c.CategoriaID != alim || c.Categoria != "Alimentación" {
		t.Errorf("palabra clave: %+v", c)
	}
	// Regla guardada antes que la palabra clave, y fija también comercio y lugar.
	if _, err := s.db.Exec("INSERT INTO reglas_comercio(usuario_id, patron, comercio, lugar, categoria_id) VALUES(?, ?, 'Mi Café', 'Plaza Uno', ?)", s.uid, normalizar("ZZCAFE CENTRAL"), trans); err != nil {
		t.Fatal(err)
	}
	c, _ = s.clasificar("ZZCAFE CENTRAL", conDefecto)
	if c.CategoriaID != trans || c.Comercio != "Mi Café" || c.Lugar != "Plaza Uno" {
		t.Errorf("regla guardada: %+v", c)
	}
	// Si la categoría de la regla ya no sirve, se sigue deduciendo y se conservan comercio y lugar.
	if _, err := s.db.Exec("UPDATE reglas_comercio SET categoria_id = 99999 WHERE usuario_id = ?", s.uid); err == nil {
		// la clave foránea puede impedirlo; en ese caso se usa una categoría de ingreso
		c, _ = s.clasificar("ZZCAFE CENTRAL", conDefecto)
		if c.CategoriaID != alim || c.Comercio != "Mi Café" {
			t.Errorf("regla con categoría inválida: %+v", c)
		}
	} else {
		ing := idCategoria(t, s, "Salario")
		if _, err := s.db.Exec("UPDATE reglas_comercio SET categoria_id = ? WHERE usuario_id = ?", ing, s.uid); err != nil {
			t.Fatal(err)
		}
		c, _ = s.clasificar("ZZCAFE CENTRAL", conDefecto)
		if c.CategoriaID != alim || c.Comercio != "Mi Café" {
			t.Errorf("regla con categoría de ingreso: %+v", c)
		}
	}
}

func TestComercioConocidoSugiereCategoria(t *testing.T) {
	s := nuevaBD(t)
	alim := idCategoria(t, s, "Alimentación")
	if _, err := s.RegistrarCompra("SUPER NORTE 123", 50, "", "2026-12-01"); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("SELECT id FROM movimientos LIMIT 1").Scan(new(int64)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE movimientos SET comercio = 'Super Norte', categoria_id = ?, lugar = 'Zona 4'", alim); err != nil {
		t.Fatal(err)
	}
	c, err := s.clasificar("COMPRA SUPER NORTE ZONA 4", Cuenta{})
	if err != nil || c.Comercio != "Super Norte" || c.Lugar != "Zona 4" || c.CategoriaID != alim {
		t.Fatalf("comercio conocido: %+v %v", c, err)
	}
}
