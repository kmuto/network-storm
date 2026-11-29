FROM debian:trixie-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends iproute2 ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY docker-entrypoint.sh /usr/local/bin/saba-client-entrypoint
RUN chmod +x /usr/local/bin/saba-client-entrypoint

ENTRYPOINT ["/usr/local/bin/saba-client-entrypoint"]
