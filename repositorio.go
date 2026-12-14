package main

import "database/sql"

// ejecutor es lo que comparten *sql.DB y *sql.Tx. Los repositorios trabajan sobre un ejecutor, así
// el mismo código sirve fuera de una transacción (s.db) y dentro de una (el tx de enTx).
type ejecutor interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Los repositorios concentran el SQL de una tabla (o de un grupo pequeño de tablas) y añaden solos
// el filtro por usuario. Las reglas de negocio (validar, decidir, combinar) se quedan en Store;
// un repositorio solo guarda y consulta. Si una consulta nueva de estas tablas no pasa por aquí,
// es fácil que olvide filtrar por usuario_id.
