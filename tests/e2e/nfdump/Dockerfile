# nfdump, to compare its numbers with those of flod (PT-11). It runs without a network.
FROM ubuntu:26.04
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends nfdump && rm -rf /var/lib/apt/lists/*
COPY compare.sh /compare.sh
CMD ["/compare.sh"]
