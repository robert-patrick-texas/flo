# /// script
# requires-python = ">=3.15"
# dependencies = []
# ///
"""Run the tests that a change needs, side by side, and say what was left out and why.

`make ready` runs this before a push. GitHub tests every push in full, so here only what differs from the newest origin/main has to run.
For Go that is exact: Go's own cache knows each file that a test was built from or has read. For the other parts, the paths below say it.
A path that no list here names runs everything. What a part leaves out, GitHub runs for the push, and end to end runs at night.

    ready.py            what the change needs
    ready.py --list     only say what would run
    ready.py --all      every part, and nothing from the cache
    ready.py --night    the same, with the race detector, and what GitHub does not run
"""

import argparse
import fnmatch
import os
import signal
import subprocess
import sys
import time
from collections.abc import Callable, Iterable
from dataclasses import dataclass
from pathlib import Path

LOGS = Path("bin/ready")
PATIENCE = 240  # seconds that stopped tests have to remove their containers


@dataclass(frozen=True)
class Part:
    """One group of tests, how many processors it keeps busy, the paths that it depends on, and who runs it when it is left out here."""

    command: str
    cpus: int = 1
    paths: tuple[str, ...] = ()  # none: it always runs. A folder ends with /
    packages: tuple[str, ...] = ()  # Go programs: their source counts as paths too
    otherwise: str = "GitHub runs it for the push"


def databases(name: str, number: int) -> Part:
    """Give one of the five parts of tools/db-part.sh, with a place of its own."""
    return Part(f'make test-db RACE="$RACE" LANE="$LANE-{name}" PORT=$((PORT + {2 * number})) PKG="$(tools/db-part.sh {name})"', 24)


GO_MODULE = ("go.mod", "go.sum")
INSTALLED = tuple(f"internal/{x}/" for x in ("setup", "update", "backup", "doctor", "healthcheck", "migrate", "config"))
PACKAGES = LOGS / "packages"
# The longest first: what begins last decides when it ends.
PARTS = {
    "self-update": Part(
        "FLO_SKIP_WEB=1 internal/update/pt14/run.sh",
        4,
        ("packaging/", "contract/", "cmd/flo-worker/main.go", *(f"internal/{x}" for x in ("update/", "migrate/", "setup/", "chstore/store.go", "model/settings.go", "spool/file.go")), *GO_MODULE),
    ),
    "package": Part(
        f"FLO_TEST_PACKAGES={PACKAGES} packaging/tests/run.sh", 12, ("packaging/", "contract/", "testdata/", "cmd/", "docs/operations/", "web/e2e-server/", "web/e2e-demo/", *GO_MODULE, *INSTALLED)
    ),
    "end to end": Part(
        "make e2e LANE=$LANE PORT=$((PORT + 20))",
        24,
        ("testdata/", "tests/", "contract/", "docs/design/requirements.md", *GO_MODULE),
        ("./cmd/flo", "./cmd/flod", "./cmd/flogen", "./internal/api", "./internal/demo", "./tests/rig"),
        "the night and each release run it",
    ),
    "db-questions": databases("questions", 0),
    "browser": Part("web/e2e/run.sh --workers 16", 16, ("web/", "contract/", *GO_MODULE), ("./tools/mockapi",)),
    "db-storage": databases("storage", 1),
    "db-api": databases("api", 2),
    "check": Part("RACE=-race make check", 16),
    "db-demo": databases("demo", 3),
    "db-others": databases("others", 4),
    "web": Part("make web-static", 4),  # always: its tests read Go files, scenarios and guides too
    "docs": Part("make docs docs-test SITE=bin/ready/site"),
    "release": Part("make release-test ready-test"),
}
# What GitHub does not run, beside end to end. Only the night has them: they take long, or need the Internet.
NIGHT = {
    "published": Part("FLO_SKIP_WEB=1 packaging/tests/published/run.sh", 4),
    "outage": Part("make outage LANE=$LANE PORT=$((PORT + 30))", 8),
}
# Files that no part has to name: a test reads them (Go's cache sees that), they are text, or a person runs them.
QUIET = ("*.md", "docs/", "internal/", "cmd/", "tests/", "testdata/", "tools/release/", "tools/ready/", "tools/md2html/", "githooks/", "LICENSE", "VERSION", *GO_MODULE)


def holds(patterns: Iterable[str], path: str) -> bool:
    """Say whether one of the patterns names the path."""
    return any(path.startswith(p) if p.endswith("/") else fnmatch.fnmatch(path, p) for p in patterns)


def chosen(changed: list[str], sources: Callable[[tuple[str, ...]], set[str]]) -> dict[str, str]:
    """Give each part that has to run, with the reason. sources gives the folders of Go programs."""
    named = [p for part in PARTS.values() for p in part.paths]
    for path in changed:
        if not holds(named, path) and not holds(QUIET, path):
            return dict.fromkeys(PARTS, f"{path} changed, and it can matter to everything")
    out = {}
    for name, part in PARTS.items():
        if not part.paths:
            out[name] = "always. Go takes what is unchanged from its cache"
            continue
        folders = sources(part.packages) if part.packages else set()
        hit = next((p for p in changed if holds(part.paths, p) or not p.endswith("_test.go") and any(p.startswith(f"{f}/") for f in folders)), None)
        if hit:
            out[name] = f"{hit} changed"
    return out


def said(*command: str) -> list[str]:
    """Give the lines that a command prints."""
    return subprocess.run(command, check=True, capture_output=True, text=True).stdout.splitlines()


def changes(base: str) -> list[str]:
    """Give the paths that differ from the newest commit that this tree and base share, committed or not."""
    since = said("git", "merge-base", "HEAD", base)[0]
    return sorted({*said("git", "diff", "--name-only", "--no-renames", since), *said("git", "ls-files", "--others", "--exclude-standard")})


def folders(packages: tuple[str, ...]) -> set[str]:
    """Give the folders of this module that the packages are built from."""
    here = f"{Path.cwd()}/"
    return {line.removeprefix(here) for line in said("go", "list", "-deps", "-f", "{{.Dir}}", *packages) if line.startswith(here)}


def build(parts: Iterable[str], env: dict[str, str]) -> bool:
    """Build what the parts share, before they start: they would be in each other's way. The packages come first, because their pages are others."""
    steps = [["make", "--no-print-directory", "web-build", "build"]]
    if "package" in parts:
        PACKAGES.mkdir(parents=True, exist_ok=True)
        steps = [["packaging/tests/packages.sh", str(PACKAGES)], *steps]
    return all(subprocess.run(step, check=False, stdout=subprocess.DEVNULL, env=env).returncode == 0 for step in steps)


def run(parts: list[str], env: dict[str, str]) -> list[str]:
    """Run the parts side by side, as many as the processors carry, and give those that failed. A log for each stands in bin/ready."""
    began, room, waiting = time.monotonic(), (os.cpu_count() or 1) * 5 // 4, list(parts)
    running: dict[str, subprocess.Popen[bytes]] = {}
    failed = []
    every = PARTS | NIGHT

    def stop(number: int, _frame: object) -> None:
        for p in running.values():
            os.killpg(p.pid, signal.SIGTERM)  # each removes its own containers
        for p in running.values():
            p.wait(PATIENCE)
        sys.exit(128 + number)

    for number in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        signal.signal(number, stop)
    while waiting or running:
        for name in list(waiting):
            if running and sum(every[x].cpus for x in running) + every[name].cpus > room:
                continue  # a smaller one behind it can still fit
            waiting.remove(name)
            with (LOGS / f"{name.replace(' ', '-')}.log").open("w") as log:
                running[name] = subprocess.Popen(["bash", "-uo", "pipefail", "-c", every[name].command], stdout=log, stderr=subprocess.STDOUT, env=env, start_new_session=True)
        for name, p in list(running.items()):
            if p.poll() is not None:
                del running[name]
                print(f"{'good' if p.returncode == 0 else 'FAILED':6} {name:12} at {time.monotonic() - began:5.0f} s", flush=True)
                if p.returncode:
                    failed.append(name)
        time.sleep(0.2)
    return failed


def main() -> int:
    """Read the options, run, and give the exit status."""
    args = argparse.ArgumentParser(description="Run the tests that a change needs")
    args.add_argument("--all", action="store_true", help="every part, and nothing from the cache")
    args.add_argument("--night", action="store_true", help="the same with the race detector, and what GitHub does not run")
    args.add_argument("--list", action="store_true", help="only say what would run")
    args.add_argument("--base", default="origin/main", help="what GitHub has tested (default: origin/main)")
    options = args.parse_args()
    every = PARTS | NIGHT if options.night else PARTS
    parts = dict.fromkeys(every, "asked for") if options.all or options.night else chosen(changes(options.base), folders)
    for name, part in every.items():
        print(f"{'run' if name in parts else 'leave'}: {name}: {parts.get(name) or 'none of its own files changed. ' + part.otherwise}", flush=True)
    if options.list:
        return 0
    # The night has names and ports of its own, so that it is not in the way of a run by day.
    env = {"LANE": "night", "PORT": "19800"} if options.night else {"LANE": "ready", "PORT": "19700"}
    env |= os.environ | {"RACE": "-race" if options.night else ""}
    if options.night:
        env |= {"FLO_TEST_OUTAGE": "10m", "FLO_TEST_SLOW": "1"}
    if options.all or options.night:
        env["GOFLAGS"] = f"{env.get('GOFLAGS', '')} -count=1".strip()
    LOGS.mkdir(parents=True, exist_ok=True)
    if not build(parts, env):
        print("FAILED the build")
        return 1
    failed = run(list(parts), env)
    for name in failed:
        log = LOGS / f"{name.replace(' ', '-')}.log"
        print(f"\n{name}: the end of {log}\n" + "\n".join(log.read_text(errors="replace").splitlines()[-25:]))
    print("\nAll of it is good." if not failed else f"\nFailed: {', '.join(failed)}")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
