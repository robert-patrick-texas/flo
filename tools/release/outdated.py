# /// script
# requires-python = ">=3.15"
# dependencies = []
# ///
"""Stop a release while a dependency has a newer version, unless held.toml says why it stays, or while CI or Package did not pass.

A version that came out after the release commit stops nothing: no test ran with it, so the next release takes it (docs/DECISIONS.md, D-90).

It reads what `make outdated` prints: a line "module v1 -> v2" for Go, and the table of npm. release.py sees a check that failed, but not
that one of the two workflows never ran on the commit.
"""

import json
import subprocess
import sys
import tomllib
from collections.abc import Iterable
from datetime import datetime
from pathlib import Path

WORKFLOWS = ("CI", "Package")


def waiting(output: str, held: set[str]) -> list[str]:
    """Give the lines of `make outdated` whose dependency is not held.

    npm also lists each package that is not installed here. That one is late only when the lock file wants an older one.
    """
    late = []
    for line in output.splitlines():
        words = line.split()
        if not words or words[0] in held | {"Package"} or (words[1] == "MISSING" and words[2] == words[3]):
            continue
        late.append(line)
    return late


def said(*command: str) -> str:
    """Give what a command prints."""
    return subprocess.run(command, capture_output=True, text=True, check=True).stdout.strip()


def number(version: str) -> tuple[int, ...] | None:
    """Give a version as numbers, or None for a preview, which nobody takes."""
    parts = version.removeprefix("v").split(".")
    return tuple(int(p) for p in parts) if all(p.isdecimal() for p in parts) else None


def newer(versions: Iterable[str], current: str) -> list[str]:
    """Give the versions after the one in use."""
    return [v for v in versions if (n := number(v)) and n > (number(current) or ())]


def published(line: str) -> datetime | None:
    """Give when the first version that is newer than the one in use came out, by a line of `make outdated`. None: nobody says so.

    The first one counts, and not the newest: a dependency can be old for weeks, and get one more version an hour after the commit. The time of a Go
    module is that of its commit, which can be earlier. A version then stops a release that it need not stop, and never the other way round.
    """
    words = line.split()
    try:
        if "->" not in words:
            times = json.loads(said("npm", "view", words[0], "time", "--json"))
            return min(datetime.fromisoformat(times[v]) for v in newer(times, words[1] if words[1] != "MISSING" else words[2]))
        if "/" in words[0]:
            after = newer(said("go", "list", "-m", "-versions", words[0]).split()[1:], words[1])
            return min(datetime.fromisoformat(json.loads(said("go", "list", "-m", "-json", f"{words[0]}@{v}"))["Time"]) for v in after)
    except (OSError, subprocess.CalledProcessError, ValueError, KeyError):
        pass
    return None


def one_line(text: str) -> str:
    """Put what a program says into one line, because release.py shows the last line alone."""
    return " ".join(text.split())[-500:]


def tested() -> tuple[bool, str]:
    """Tell whether CI and Package let this commit go, and what to say of them. A commit that is not pushed has a rehearsal: it goes on."""
    commit = said("git", "rev-parse", "HEAD")
    if not said("git", "branch", "--remotes", "--contains", commit):
        return True, "CI and Package did not run yet, because this commit is not pushed"
    runs = json.loads(said("gh", "run", "list", "--commit", commit, "--limit", "100", "--json", "workflowName,conclusion"))
    passed = {run["workflowName"] for run in runs if run["conclusion"] == "success"}
    late = [name for name in WORKFLOWS if name not in passed]
    if late:
        return False, f"{' and '.join(late)} did not pass on this commit, see step 4 of tools/release/README.md"
    return True, "CI and Package passed"


def main() -> int:
    """Print what stops a release, and return 1 when there is any."""
    exceptions = tomllib.loads(Path(__file__).with_name("held.toml").read_text(encoding="utf-8"))
    held = {entry["item"] for entry in exceptions.get("exception", [])}
    result = subprocess.run(["make", "--silent", "outdated"], capture_output=True, text=True, check=False)
    if result.returncode != 0:
        print(f"make outdated failed: {one_line(result.stderr)}")
        return 1
    late, later = [], []
    for line in waiting(result.stdout, held):
        out = published(line)
        (later if out and out > datetime.fromisoformat(said("git", "log", "-1", "--format=%cI")) else late).append(line)
    try:
        good, checks = tested()
    except (OSError, subprocess.CalledProcessError) as exc:
        good, checks = False, f"GitHub does not say whether CI and Package passed: {one_line(getattr(exc, 'stderr', '') or str(exc))}"
    print("\n".join([*late, *(f"{line} (for the next release: it came out after this commit)" for line in later)]))
    state = f"{len(late)} have a newer version" if late else "everything was at its newest version" if later else "everything is at its newest version"
    print(state, *([f"for the next release: {', '.join(line.split()[0] for line in later)}"] if later else []), checks, sep="; ")
    return 1 if late or not good else 0


if __name__ == "__main__":
    sys.exit(main())
