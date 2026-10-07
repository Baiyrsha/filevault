# Builds every TeamVault binary into one image; docker-compose picks the
# entrypoint per service.
FROM golang:1.26-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o /out/ \
    ./auth-service ./file-service ./version-service \
    ./team-service ./conflict-service ./audit-service ./gateway

FROM alpine:3.22
RUN adduser -D -u 10001 app \
    && mkdir -p /data/storage && chown -R app:app /data
COPY --from=build /out/ /usr/local/bin/
COPY --chown=app:app frontend/ /app/frontend/
USER app
WORKDIR /data

EXPOSE 50051 50052 50053 50054 50055 50056 8080
