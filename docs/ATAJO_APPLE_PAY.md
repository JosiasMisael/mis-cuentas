# Registro automático de compras con Apple Pay

Cada vez que pagas con una tarjeta de Wallet, un Atajo del iPhone envía la compra a la app. La app la guarda en la tarjeta correcta, la categoriza y actualiza el panel sin que hagas nada.

Solo se registran los pagos hechos **con Apple Pay**. Las compras con la tarjeta física o en línea sin Apple Pay se anotan a mano.

## 1. Que el iPhone pueda llegar a la app

La app corre en tu Mac, en el puerto 8005. Hay dos formas de alcanzarla desde el iPhone:

- **Tailscale (recomendado):** instala Tailscale en el Mac y en el iPhone con la misma cuenta. El iPhone verá el Mac por su dirección de Tailscale (`100.x.y.z`) desde cualquier lugar, sin abrir nada a internet.
- **Solo en casa:** usa la IP local del Mac (por ejemplo `192.168.1.20`). El Atajo solo funcionará con tu Wi-Fi.

El Mac debe estar encendido y con Docker corriendo para recibir las compras.

## 2. Token secreto

En la app, abre **⚙ Configuración → General → Atajo de Apple Pay** y copia la clave; el Atajo la envía en la cabecera `X-Token`. Sin esa clave, la app rechaza la petición. Si la regeneras, actualízala también en el Atajo.

## 3. Crear el Atajo

1. Abre **Atajos** → pestaña **Automatización** → **+** → **Transacción**.
2. En **Tarjeta**, elige todas tus tarjetas de Wallet. En **Categoría** deja todas. Toca **Siguiente**.
3. Marca **Ejecutar inmediatamente** (para que no pida confirmación) y desactiva **Notificar al ejecutar**.
4. Añade la acción **Obtener contenido de URL**:
   - **URL:** `http://<dirección-del-Mac>:8005/api/apple-pay`
   - **Método:** `POST`
   - **Cabeceras:** `X-Token` = tu token; `Content-Type` = `application/json`
   - **Cuerpo de la solicitud:** JSON con estos campos. Toca el valor de cada uno y elige la variable de la transacción:

| Campo | Variable de la transacción |
| --- | --- |
| `comercio` | **Comerciante** (Merchant) |
| `monto` | **Cantidad** (Amount) |
| `tarjeta` | **Tarjeta o pase** (Card or Pass) |

5. Guarda. En la siguiente compra con Apple Pay, la app la registrará sola.

Si en tu versión de iOS las variables tienen otro nombre, elige las equivalentes: comercio, importe y tarjeta usada.

## 4. Cómo la app reconoce la tarjeta

Busca primero los últimos 4 dígitos en el texto de `tarjeta` y luego el nombre de la tarjeta de Wallet. Si no la reconoce, la compra queda en **Tarjeta sin asignar** para que no se pierda.

## 5. Probar sin gastar

Desde la terminal del Mac (cambia el token):

    curl -X POST http://localhost:8005/api/apple-pay \
      -H "X-Token: TU_TOKEN" -H "Content-Type: application/json" \
      -d '{"comercio":"SHELL Zona 10","monto":"Q 215.50","tarjeta":"Ficohsa Gasolina"}'

Debe responder con la tarjeta y la categoría asignadas, y el movimiento aparece en el panel. Puedes borrarlo con la ×.
