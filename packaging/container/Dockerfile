# The server that the tests of the package install flo on: Ubuntu 26.04 with systemd, and a part of the apt repositories of
# Ubuntu, PostgreSQL and ClickHouse on its own disk, with their real signatures. packaging/tests/run.sh builds it with
# --network host and runs it with --network none.
#
# The newer version of each database is the newest that its repository has at the build, because flo setup takes that one.
# When a repository no longer has an older version, the build stops: raise CH_OLD or PG_OLD, here and in the tests.
FROM ubuntu:26.04 AS mirror
ARG CH_OLD=26.8.66.20 PG_OLD=19.0-1.pgdg26.04+1
RUN cp /var/lib/dpkg/status /clean-status \
    && apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends python3 ca-certificates curl openssl
COPY fetch.py sets.txt /
RUN python3 -I /fetch.py indexes
ADD https://www.postgresql.org/media/keys/ACCC4CF8.asc /srv/keys/postgresql.asc
ADD https://packages.clickhouse.com/rpm/lts/repodata/repomd.xml.key /srv/keys/clickhouse.asc
RUN chmod 0755 /srv/keys && chmod 0644 /srv/keys/* \
    && printf 'Types: deb\nURIs: https://apt.postgresql.org/pub/repos/apt\nSuites: resolute-pgdg\nComponents: main\nSigned-By: /srv/keys/postgresql.asc\n' > /etc/apt/sources.list.d/pgdg.sources \
    && printf 'Types: deb\nURIs: https://packages.clickhouse.com/deb\nSuites: lts\nComponents: main\nSigned-By: /srv/keys/clickhouse.asc\n' > /etc/apt/sources.list.d/clickhouse.sources \
    && apt-get update \
    && new=$(apt-cache madison clickhouse-server | awk -v line="${CH_OLD%.*.*}." 'index($3, line) == 1 {print $3}' | sort -V | tail -1) \
    && sed -i "s/OLDCH/$CH_OLD/g; s/NEWCH/${new:?}/g; s/OLDPG/$PG_OLD/g" /sets.txt \
    && python3 -I /fetch.py packages /clean-status /sets.txt
RUN mkdir /srv/mirror-tls && cd /srv/mirror-tls \
    && openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj '/CN=Test mirror CA' -keyout ca.key -out ca.pem \
    && openssl req -newkey rsa:2048 -nodes -subj '/CN=mirror' -keyout key.pem -out req.pem \
    && printf 'subjectAltName=DNS:apt.postgresql.org,DNS:packages.clickhouse.com,DNS:www.postgresql.org' > ext \
    && openssl x509 -req -in req.pem -CA ca.pem -CAkey ca.key -days 3650 -extfile ext -out cert.pem

FROM ubuntu:26.04
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get dist-upgrade -y \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        ca-certificates curl dbus needrestart python3 systemd systemd-sysv unattended-upgrades \
    && rm -rf /var/lib/apt/lists/* /usr/sbin/policy-rc.d
COPY --from=mirror /srv/mirror /srv/mirror
COPY --from=mirror /srv/mirror-tls /srv/mirror-tls
COPY --from=mirror /srv/keys /srv/keys
COPY mirror.py /srv/mirror.py
COPY test-mirror.service /etc/systemd/system/
# Docker's own apt settings turn off the nightly update and delete each downloaded package.
# A server has none of them.
RUN rm -f /etc/apt/apt.conf.d/docker-*
RUN cp /srv/mirror-tls/ca.pem /usr/local/share/ca-certificates/test-mirror.crt && update-ca-certificates \
    && systemctl enable test-mirror.service
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
