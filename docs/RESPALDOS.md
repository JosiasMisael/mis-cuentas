# Respaldos de la base de datos

La app guarda sola una copia completa de la base de datos (`cuentas.db`) y borra las más antiguas.

## Qué hace

- Al arrancar hace un respaldo si el último tiene más de 24 horas (o si no hay ninguno). Después hace uno cada 24 horas.
- Cada copia se hace con `VACUUM INTO`, que es consistente aunque la app esté en uso, y se **verifica** (integridad y tablas) antes de darla por buena. Una copia dañada nunca se queda con nombre de respaldo.
- Se guardan en `/data/respaldos/` (dentro del mismo volumen de la base), con nombre `cuentas-AAAAMMDD-HHMMSS.db` (hora UTC) y permisos `600`.
- Se conservan las 14 más recientes. La poda solo toca archivos con ese nombre exacto.
- Si un respaldo falla (disco lleno, por ejemplo) se registra en el log y se reintenta en 15 minutos como máximo. La app sigue funcionando.
- Al apagar la app (`docker stop`) espera a que termine un respaldo en curso.

## Configuración (variables de entorno)

| Variable | Por defecto | Significado |
| --- | --- | --- |
| `RESPALDO_DIR` | `respaldos/` junto a la base | Carpeta donde se guardan |
| `RESPALDO_CADA` | `24h` | Cada cuánto (`6h`, `12h`…, mínimo `1m`); `off` o `0` lo desactiva |
| `RESPALDO_CONSERVAR` | `14` | Cuántos respaldos se conservan (mínimo 1) |

Un valor inválido hace que la app no arranque y diga cuál es el error, en vez de quedarse sin respaldos sin avisar.

## Importante: el respaldo vive en el mismo volumen

Protege contra errores (un borrado, una migración mala, una base dañada). **No protege si se pierde el volumen o el equipo.** Copia de vez en cuando los respaldos a otro lugar:

```sh
# Copiar el respaldo más reciente a tu computadora
docker cp cuentas:/data/respaldos/. ./copia-de-respaldos/
```

Los respaldos tienen tus datos financieros: guárdalos como guardas tu base (no los subas a git ni a la nube sin cifrar).

## Cómo ver los respaldos

```sh
docker exec cuentas ls -l /data/respaldos
docker logs cuentas 2>&1 | grep respaldo
```

## Cómo restaurar

Con la app **detenida**, para que nadie escriba mientras se reemplaza la base. Cambia `ARCHIVO` por el respaldo que quieras (por ejemplo `cuentas-20261215-014915.db`).

```sh
docker compose stop cuentas

# El nombre del volumen sale de `docker volume ls` (aquí: cuentas-go_cuentas-datos)
docker run --rm -v cuentas-go_cuentas-datos:/data alpine sh -c '
  set -e
  cp /data/cuentas.db /data/cuentas.db.antes-de-restaurar   # por si te arrepientes
  rm -f /data/cuentas.db-wal /data/cuentas.db-shm
  cp /data/respaldos/ARCHIVO /data/cuentas.db
  chown 10001:10001 /data/cuentas.db
  chmod 600 /data/cuentas.db
'

docker compose up -d
```

Comprueba que volvió bien:

```sh
curl http://localhost:8005/healthz        # {"estado":"ok"}
```

Si no era el respaldo que querías, repite el proceso con otro archivo, o vuelve atrás con `cuentas.db.antes-de-restaurar`.

Al arrancar, la app aplica sola las migraciones pendientes: un respaldo de una versión anterior se actualiza sin pérdida. Una base de una versión **más nueva** que la app se rechaza con un mensaje claro.

## Probar que se puede restaurar

Un respaldo que nunca se ha restaurado no es una garantía. Para comprobarlo sin tocar la base real, levanta una copia en otro puerto:

```sh
D=$(mktemp -d) && docker cp cuentas:/data/respaldos/ARCHIVO "$D/cuentas.db"
chmod 777 "$D" && chmod 666 "$D/cuentas.db"
docker run --rm -p 8015:8080 -e RESPALDO_CADA=off -e TARJETAS_FILE=/nada.json -v "$D":/data cuentas:local
# en otra terminal: curl http://localhost:8015/api/cuentas
```
