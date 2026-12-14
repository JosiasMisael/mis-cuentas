# Mis Cuentas

MVP para llevar finanzas personales: cuentas, ingresos y gastos por categoría, resumen mensual y exportación a CSV. Backend en Go, base de datos SQLite y una interfaz web incluida en el binario.

## Funciones
- **Compras automáticas con Apple Pay:** un Atajo del iPhone envía cada compra a la app (guía en `docs/ATAJO_APPLE_PAY.md`). Se asigna a la tarjeta y se categoriza sola.
- **Todo configurable desde la app** (⚙ Configuración): moneda, tarjetas y cuentas, categorías, reglas de categorización y la clave del Atajo. La primera vez se abre un arranque guiado.
- Tarjetas (sin límite, solo control de compras) con lo gastado en el mes por tarjeta.
- **Comercio y lugar** (centro comercial o sucursal) como datos propios de cada gasto, con autocompletado.
- **Medio de pago** de cada gasto: tarjeta, efectivo, débito o transferencia.
- **Correcciones que se recuerdan:** al corregir el comercio, el lugar o la categoría de una compra de Apple Pay, la app aplica lo mismo a las siguientes compras con ese texto, y reconoce comercios y lugares ya usados.
- Varias cuentas (Efectivo, Banco…) con saldo calculado; se pueden crear más.
- Registrar ingresos y gastos con categoría, cuenta y fecha; eliminar movimientos.
- Navegar por mes: ingresos, gastos, saldo del mes y saldo total.
- Gastos por categoría y filtro por cuenta.
- Descarga de los movimientos del mes en CSV.

## Configuración
Todo se configura en la app, en **⚙ Configuración**, y se guarda en la base de datos de cada instalación:
- **General:** símbolo de moneda y clave del Atajo de Apple Pay (ver, copiar, regenerar).
- **Tarjetas y cuentas:** agregar, renombrar, últimos 4 dígitos, categoría por defecto de cada tarjeta, archivar o eliminar.
- **Categorías:** crear, renombrar, ocultar o eliminar.
- **Reglas automáticas:** palabras que asignan una categoría a las compras automáticas.

Archivos opcionales (no se suben a git): `.env` con `API_TOKEN` como clave inicial, y `config/tarjetas.json` para importar tarjetas la primera vez (ver `config/tarjetas.example.json`).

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
| GET/PUT | `/api/config` | Moneda, clave del Atajo y estado del arranque guiado |
| POST | `/api/config/token` | Regenera la clave del Atajo |
| GET/POST | `/api/cuentas` | Lista (`?todas=1` incluye archivadas) / crea cuentas y tarjetas |
| PUT/DELETE | `/api/cuentas/{id}` | Edita, archiva o elimina |
| GET/POST | `/api/categorias` | Lista / crea categorías |
| PUT/DELETE | `/api/categorias/{id}` | Renombra, oculta o elimina |
| GET/POST | `/api/palabras` | Reglas palabra → categoría |
| DELETE | `/api/palabras/{id}` | Quita una regla |
| GET/POST | `/api/movimientos?mes=AAAA-MM&cuenta=ID` | Lista / crea movimientos |
| DELETE | `/api/movimientos/{id}` | Elimina un movimiento |
| PUT | `/api/movimientos/{id}` | Corrige `categoria_id`, `comercio` o `lugar` (solo los campos enviados) |
| GET | `/api/sugerencias` | Comercios y lugares ya usados, para autocompletar |
| POST | `/api/apple-pay` | Registra una compra (`comercio`, `monto`, `tarjeta`); requiere cabecera `X-Token` |
| GET | `/api/resumen?mes=AAAA-MM` | Totales del mes y gasto por categoría |
| GET | `/api/exportar.csv?mes=AAAA-MM` | Exporta el mes a CSV |

Variables de entorno: `PORT` (8080), `DB_PATH` (`data/cuentas.db`), `API_TOKEN` (opcional, clave inicial), `TARJETAS_FILE` (opcional, importación inicial).

## Pruebas
    go test ./...
