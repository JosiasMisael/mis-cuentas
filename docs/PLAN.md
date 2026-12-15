# Plan de Mis Cuentas

Actualizado: 14 de diciembre de 2026.

**Objetivo:** que los gastos lleguen solos a la app (Apple Pay, correo del banco, estados de cuenta) y que la app diga cómo va el mes y qué hacer, con el mínimo trabajo manual. Hoy la usa una sola persona; debe quedar preparada para convertirse en SaaS más adelante.

## Estado por fase

| Fase | Qué entrega | Estado |
| --- | --- | --- |
| 0. Base | API en Go, SQLite, interfaz web, Docker, CSV | Hecha |
| 1. Apple Pay | Endpoint con clave, tarjetas, categorización automática | Hecha; falta activar el Atajo en el iPhone |
| 2. Datos limpios | Comercio, lugar, medio de pago, correcciones que se recuerdan | Hecha |
| 3. Configuración | Moneda, tarjetas, cuentas, categorías, reglas y clave desde la app; arranque guiado | Hecha |
| **4. Verificación** | Primera ejecución real: build, pruebas con SQLite, prueba del Atajo | Casi hecha; solo falta el Atajo en el iPhone |
| 5. Preparación SaaS | `usuario_id` en las tablas y fuentes de datos como conectores | Hecha |
| 6. Estadísticas | Periodos, top de comercios y lugares, comparaciones | Pendiente |
| 7. Correo: alertas | Compras leídas del correo del banco, sin duplicar Apple Pay | Pendiente |
| 8. Gastos fijos | Suscripciones y pagos recurrentes que se registran solos | Pendiente |
| 9. Estados de cuenta | Subida manual y descarga automática por correo; cuadre | Pendiente |
| 10. Rendimiento de tarjetas | Cashback, puntos y qué tarjeta conviene | Pendiente |
| 11. SaaS | Usuarios, contraseñas, Postgres, despliegue | Futuro |

Mejoras de arquitectura (sin cambio visible), hechas el 14 de diciembre de 2026:

- [x] Transacciones (`enTx`) en las operaciones de varios pasos; un duplicado concurrente se responde como duplicado, no como error.
- [x] Migraciones versionadas con `PRAGMA user_version`.
- [x] Cadena de reconocimiento: cada regla de categorización es un paso independiente y ordenado.
- [x] Repositorios por tabla con el filtro por usuario centralizado; una prueba impide SQL fuera de ellos.
- [x] `/healthz`: responde 200 si la base contesta en 2 segundos y 503 si no; el `HEALTHCHECK` de Docker lo usa.
- [x] Respaldos automáticos de la base (diarios, verificados, con poda) y simulacro de restauración; ver `docs/RESPALDOS.md`.
- [ ] Dividir `nuevoServidor` en grupos de rutas.

En paralelo: actividad de UNIR (fork de `cicd-pr-unir`, rama `ejercicio`, workflow de CI, pull request, capturas e informe).

## Fase 4. Verificación (lo primero)

Las pruebas que usan la base de datos nunca se han ejecutado: el entorno donde se escribió el código no podía descargar el driver de SQLite. Solo se comprobó que compila, `go vet`, las pruebas sin base de datos, las consultas SQL sueltas y la interfaz contra un servidor simulado.

- [x] `docker compose up --build` termina sin errores (el Dockerfile corre `go vet` y `go test`).
- [x] Corregir lo que falle en `go test ./...` (14 de diciembre de 2026: `go vet` y `go test` pasan con el driver real de SQLite; no hubo nada que corregir).
- [x] La app abre y conserva los datos al reiniciar (comprobado con `curl` en un contenedor aparte; falta mirarla a ojo en el navegador).
- [x] Configuración (comprobada por API; falta recorrerla en la interfaz): cambiar moneda, agregar y archivar una tarjeta, crear una categoría y una regla.
- [x] Probar `/api/apple-pay` con el `curl` de `docs/ATAJO_APPLE_PAY.md`.
- [ ] Activar el Atajo en el iPhone (Tailscale o Wi-Fi de casa) y hacer una compra real.

## Fase 5. Preparación SaaS (pequeña, conviene hacerla pronto)

- [x] Tabla `usuarios` con un único usuario y columna `usuario_id` en cuentas, categorías, movimientos, reglas, palabras clave y ajustes (las tablas viejas se reconstruyen en una transacción; probado con una base vieja con datos y con una copia de la base real).
- [x] Todas las consultas filtran por `usuario_id` (hoy siempre el mismo); `Store.ParaUsuario` y `NuevoUsuario` permiten probar el aislamiento.
- [x] Interfaz común de "conector" (`connector.go`) con el origen y una referencia externa (`origen_ref`) guardados en cada movimiento; una referencia ya registrada no se duplica.
- [x] Sin cambios visibles para el usuario.

## Fase 6. Estadísticas

- [ ] Selector de periodo: mes, trimestre, semestre, año y rango propio.
- [ ] Comparación contra el periodo anterior.
- [ ] Top de comercios, de categorías y de lugares (centros comerciales o tiendas).
- [ ] Gasto por tarjeta y por medio de pago.
- [ ] Evolución mes a mes en gráfica, promedio diario y días de mayor gasto.
- [ ] Gastos pequeños y repetidos.

## Fase 7. Correo: alertas de compra

Necesita: autorización para leer el Gmail y un correo de ejemplo por banco.

- [ ] Conexión de solo lectura al correo, configurable desde la app.
- [ ] Lector por banco (Ficohsa, BI, Promerica, G&T, Cuscatlán, BAC), activable uno a uno.
- [ ] Extrae monto, comercio, tarjeta y fecha.
- [ ] No duplica lo que ya llegó por Apple Pay (misma tarjeta, monto y fecha cercana).
- [ ] Registro de correos procesados y de los que no se pudieron leer.

## Fase 8. Gastos fijos

- [ ] Definir un gasto recurrente (monto, día, cuenta, categoría).
- [ ] Se registra solo en su fecha y se puede pausar.
- [ ] Aviso de suscripciones detectadas en los movimientos.

## Fase 9. Estados de cuenta y cuadre

Necesita: un estado de cuenta de ejemplo por banco (con datos sensibles tachados), su formato y si el PDF lleva contraseña.

- [ ] Subida manual del archivo por tarjeta y mes.
- [ ] Descarga automática del adjunto desde el correo, donde el banco lo envíe.
- [ ] Lector por banco (Excel o CSV primero, PDF después).
- [ ] Cuadre: coinciden, faltan en la app, sobran en la app, difieren en monto.
- [ ] El dato del banco es el oficial; lo cuadrado queda marcado como conciliado.
- [ ] Total del periodo contra el total del estado de cuenta.

## Fase 10. Rendimiento de tarjetas

Necesita: las condiciones de cada tarjeta (porcentajes, topes, vigencia, puntos o millas y su valor).

- [ ] Reglas de recompensa por tarjeta, configurables.
- [ ] Retorno estimado por tarjeta y periodo.
- [ ] Qué tarjeta conviene por categoría.
- [ ] Comparación con lo acreditado en el estado de cuenta.

## Fase 11. SaaS (futuro)

Registro e inicio de sesión, aislamiento por usuario, Postgres, cifrado y respaldos, verificación de Google para leer correos de terceros, despliegue y cobros. No se empieza hasta que las fases 4 a 10 funcionen para un usuario.

## Qué hace falta del dueño

1. Ejecutar la fase 4 y pasar los errores que salgan.
2. Autorizar la lectura del Gmail para las alertas y los estados de cuenta.
3. Un estado de cuenta de ejemplo por banco.
4. Las condiciones de recompensas de cada tarjeta.
5. Usuario de GitHub, enlace del fork y de la pull request para la actividad de UNIR.
