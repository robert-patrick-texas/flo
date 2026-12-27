# /// script
# requires-python = ">=3.15"
# dependencies = []
# ///
"""Stop a release while a dependency has a newer version, unless held.toml says why it stays.

It reads what `make outdated` prints: a line "module v1 -> v2" for Go, and the table of npm.
"""

import subprocess
import sys
import tomllib
from pathlib import Path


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


def main() -> int:
    """Print what waits, and return 1 when there is any."""
    exceptions = tomllib.loads(Path(__file__).with_name("held.toml").read_text(encoding="utf-8"))
    held = {entry["item"] for entry in exceptions.get("exception", [])}
    result = subprocess.run(["make", "--silent", "outdated"], capture_output=True, text=True, check=False)
    if result.returncode != 0:
        print(f"make outdated failed: {result.stderr.strip()[-500:]}")
        return 1
    late = waiting(result.stdout, held)
    print("\n".join(late))
    print(f"{len(late)} have a newer version" if late else "everything is at its newest version")
    return 1 if late else 0


if __name__ == "__main__":
    sys.exit(main())
