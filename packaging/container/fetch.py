"""Fill /srv/mirror with a part of each apt repository, as its owner signed it.

The indexes are whole and keep their real signatures. The pool holds only the packages
that the tests install. A test then runs with no network and still checks the real keys.
"""
import concurrent.futures, hashlib, os, pathlib, re, subprocess, sys

ROOT = pathlib.Path("/srv/mirror")
UBUNTU = ["main", "restricted", "universe", "multiverse"]
SUITES = [
    ("http://archive.ubuntu.com/ubuntu", "resolute", UBUNTU),
    ("http://archive.ubuntu.com/ubuntu", "resolute-updates", UBUNTU),
    ("http://archive.ubuntu.com/ubuntu", "resolute-backports", UBUNTU),
    ("http://security.ubuntu.com/ubuntu", "resolute-security", UBUNTU),
    ("https://apt.postgresql.org/pub/repos/apt", "resolute-pgdg", ["main"]),
    ("https://packages.clickhouse.com/deb", "lts", ["main"]),
    ("https://packages.clickhouse.com/deb", "stable", ["main"]),
]


def local(url: str) -> pathlib.Path:
    return ROOT / url.split("://", 1)[1].replace("%2b", "+").replace("%3a", ":").replace("%7e", "~")


def get(url: str) -> bytes:
    # curl, not urllib: packages.clickhouse.com answers 403 to Python's downloader.
    done = subprocess.run(["curl", "-fsSL", "--retry", "3", "--max-time", "300", url], capture_output=True)
    if done.returncode:
        raise SystemExit(f"cannot fetch {url}: {done.stderr.decode().strip()}")
    return done.stdout


def indexes() -> None:
    for base, suite, components in SUITES:
        dist = f"{base}/dists/{suite}"
        release = get(f"{dist}/InRelease")
        path = local(f"{dist}/InRelease")
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(release)
        sums: dict[str, dict[str, str]] = {}
        algo = ""
        for line in release.decode().splitlines():
            if m := re.fullmatch(r"(MD5Sum|SHA1|SHA256|SHA512):\s*", line):
                algo = m[1]
            elif m := re.fullmatch(r" (\S+)\s+(\d+)\s+(\S+)", line):
                sums.setdefault(m[3], {})[algo] = m[1]
        for c in components:
            for stem in (f"{c}/binary-amd64/Packages", f"{c}/i18n/Translation-en"):
                for name in (f"{stem}.xz", f"{stem}.gz", f"{stem}.bz2"):
                    if name not in sums:
                        continue
                    body = get(f"{dist}/{name}")
                    if hashlib.sha256(body).hexdigest() != sums[name]["SHA256"]:
                        raise SystemExit(f"{dist}/{name} does not match its signed sum. Run the build again.")
                    target = local(f"{dist}/{name}")
                    target.parent.mkdir(parents=True, exist_ok=True)
                    target.write_bytes(body)
                    for a, value in sums[name].items():
                        link = target.parent / "by-hash" / a / value
                        link.parent.mkdir(parents=True, exist_ok=True)
                        if not link.exists():
                            os.link(target, link)
                    break
        print("index", dist, flush=True)


def packages(status: str, sets: list[list[str]]) -> None:
    wanted: dict[str, tuple[int, str]] = {}
    for one in sets:
        out = subprocess.run(
            ["apt-get", "-o", f"Dir::State::status={status}", "-y", "--allow-downgrades", "--print-uris", *one],
            capture_output=True, text=True)
        if out.returncode:
            raise SystemExit(f"{' '.join(one)}: {out.stderr or out.stdout}")
        found = re.findall(r"^'([^']+)' \S+ (\d+) (\S*)", out.stdout, re.M)
        print(f"{sum(int(s) for _, s, _ in found) / 1e6:8.1f} MB {len(found):4} packages  {' '.join(one)}", flush=True)
        wanted.update({u: (int(s), h) for u, s, h in found})

    def fetch(url: str) -> None:
        target = local(url)
        target.parent.mkdir(parents=True, exist_ok=True)
        body = get(url)
        if len(body) != wanted[url][0]:
            raise SystemExit(f"{url}: wrong size")
        target.write_bytes(body)

    with concurrent.futures.ThreadPoolExecutor(8) as pool:
        list(pool.map(fetch, wanted))
    print(f"{sum(s for s, _ in wanted.values()) / 1e6:.0f} MB in {len(wanted)} packages")


if __name__ == "__main__":
    if sys.argv[1] == "indexes":
        indexes()
    else:
        packages(sys.argv[2], [line.split() for line in open(sys.argv[3]) if line.strip() and line[0] != "#"])
