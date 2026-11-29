FROM golang:1.24 AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/snmpstorm .

FROM debian:trixie-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends iproute2 ca-certificates \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /work/snmpstorm
COPY --from=builder /out/snmpstorm /usr/local/bin/snmpstorm
COPY docker-entrypoint.sh /usr/local/bin/snmpstorm-entrypoint
RUN chmod +x /usr/local/bin/snmpstorm-entrypoint

ENTRYPOINT ["/usr/local/bin/snmpstorm-entrypoint"]
