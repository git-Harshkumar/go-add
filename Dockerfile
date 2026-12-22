# Build stage: a static binary, so the runtime image needs no libc and no Go.
FROM golang:1.26-alpine AS build

WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/server .

# Runtime stage: minimal image, non-root.
FROM alpine:3.22

RUN adduser -D -H -u 10001 app
COPY --from=build /out/server /usr/local/bin/server

USER 10001:10001
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/server"]
