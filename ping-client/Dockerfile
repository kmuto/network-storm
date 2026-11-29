FROM debian:trixie-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends iproute2 iputils-ping snmp ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY docker-entrypoint.sh /usr/local/bin/ping-client-entrypoint
RUN chmod +x /usr/local/bin/ping-client-entrypoint

ENTRYPOINT ["/usr/local/bin/ping-client-entrypoint"]
