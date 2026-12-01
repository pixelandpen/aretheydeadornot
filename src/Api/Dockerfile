FROM golang:1.24-alpine AS build
WORKDIR /src

COPY src/Api/go.mod src/Api/go.sum* ./
RUN go mod download

COPY src/Api/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/aretheydeadornot-api ./cmd/api

FROM alpine:3.21 AS runtime
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 app
WORKDIR /app

COPY --from=build /out/aretheydeadornot-api /app/aretheydeadornot-api
EXPOSE 8080
USER app
ENTRYPOINT ["/app/aretheydeadornot-api"]
