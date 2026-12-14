# Mis Cuentas

MVP para llevar finanzas personales: cuentas, ingresos y gastos por categoría, resumen mensual y exportación a CSV. Backend en Go, base de datos SQLite y una interfaz web incluida en el binario.

## Funciones
- **Compras automáticas con Apple Pay:** un Atajo del iPhone envía cada compra a la app (guía en `docs/ATAJO_APPLE_PAY.md`). Se asigna a la tarjeta y se categoriza sola.
- Tarjetas (sin límite, solo control de compras) definidas en `config/tarjetas.json`, con lo gastado en el mes por tarjeta.
- Se puede corregir la categoría de cualquier movimiento desde la lista.
- Varias cuentas (Efectivo, Banco…) con saldo calculado; se pueden crear más.
- Registrar ingresos y gastos con categoría, cuenta y fecha; eliminar movimientos.
- Navegar por mes: ingresos, gastos, saldo del mes y saldo total.
- Gastos por categoría y filtro por cuenta.
- Descarga de los movimientos del mes en CSV.

## Configuración personal (no se sube a git)
- `.env`: copia `.env.example` y cambia `API_TOKEN` (`openssl rand -hex 16`).
- `config/tarjetas.json`: copia `config/tarjetas.example.json` y pon tus tarjetas (`nombre` y `ultimos4`). El nombre debe parecerse al que Wallet muestra.

## Ejecutar con Docker (no requiere Go)
    docker compose up --build
    # abrir http://localhost:8005
    docker compose down        # detener (los datos se conservan en el volumen)
    docker compose down -v     # detener y borrar los datos

## Ejecutar sin Docker (requiere Go 1.24)
    go mod tidy && go run .    # http://localhost:8080, base de datos en data/cuentas.db

## API
| Método | Ruta | Descripción |
| --- | --- | --- |
| GET/POST | `/api/cuentas` | Lista / crea cuentas (`nombre`, `saldo_inicial`) |
| GET | `/api/categorias` | Categorías de ingreso y gasto |
| GET/POST | `/api/movimientos?mes=AAAA-MM&cuenta=ID` | Lista / crea movimientos |
| DELETE | `/api/movimientos/{id}` | Elimina un movimiento |
| PUT | `/api/movimientos/{id}/categoria` | Cambia la categoría (`categoria_id`) |
| POST | `/api/apple-pay` | Registra una compra (`comercio`, `monto`, `tarjeta`); requiere cabecera `X-Token` |
| GET | `/api/resumen?mes=AAAA-MM` | Totales del mes y gasto por categoría |
| GET | `/api/exportar.csv?mes=AAAA-MM` | Exporta el mes a CSV |

Variables de entorno: `PORT` (8080), `DB_PATH` (`data/cuentas.db`), `API_TOKEN` (obligatoria para `/api/apple-pay`), `TARJETAS_FILE` (`config/tarjetas.json`).

## Pruebas
    go test ./...
