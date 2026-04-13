# syntax=docker/dockerfile:1

FROM golang:1.25-alpine AS build
WORKDIR /src

RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/go-checkout ./cmd/go-checkout

FROM alpine:3.20
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /out/go-checkout /app/go-checkout
COPY db/migrations /app/db/migrations
ENV MIGRATIONS_PATH=/app/db/migrations
ENTRYPOINT ["/app/go-checkout"]
