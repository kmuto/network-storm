FROM python:3.12-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends libpcap0.8 \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /work/ping
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
COPY sim_ping.py /work/ping/
COPY docker-entrypoint.sh /usr/local/bin/sim-ping-entrypoint
RUN chmod +x /usr/local/bin/sim-ping-entrypoint

ENTRYPOINT ["/usr/local/bin/sim-ping-entrypoint"]
