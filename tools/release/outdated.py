# /// script
# requires-python = ">=3.15"
# dependencies = []
# ///
"""Stop a release while a dependency has a newer version, unless held.toml says why it stays, or while CI or Package did not pass.

It reads what `make outdated` prints: a line "module v1 -> v2" for Go, and the table of npm. release.py sees a check that failed, but not
that one of the two workflows never ran on the commit.
"""

import json
import subprocess
import sys
import tomllib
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
    late = waiting(result.stdout, held)
    try:
        good, checks = tested()
    except (OSError, subprocess.CalledProcessError) as exc:
        good, checks = False, f"GitHub does not say whether CI and Package passed: {one_line(getattr(exc, 'stderr', '') or str(exc))}"
    print("\n".join(late))
    print(f"{len(late)} have a newer version" if late else "everything is at its newest version", checks, sep="; ")
    return 1 if late or not good else 0


if __name__ == "__main__":
    sys.exit(main())
