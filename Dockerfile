# Etapa 1: compilar y probar (la imagen no se construye si fallan las pruebas)
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY . .
RUN go mod tidy && go vet ./... && go test ./...
RUN CGO_ENABLED=0 go build -o /cuentas .

# Etapa 2: imagen final pequeña, sin Go
FROM alpine:3.23
# Parches de seguridad publicados después de la imagen base
RUN apk upgrade --no-cache && adduser -D -u 10001 app && mkdir /data && chown app /data
USER app
COPY --from=build /cuentas /cuentas
ENV PORT=8080 DB_PATH=/data/cuentas.db
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=3s --retries=3 \
  CMD wget -qO- http://localhost:8080/api/categorias >/dev/null || exit 1
ENTRYPOINT ["/cuentas"]
