#!/usr/bin/env python3
"""Refuse a commit that contains a private word.

The list is private-words.txt in the folder above the repository, so it is never
committed. One entry a line; case does not matter; # starts a comment.

  word or phrase   matches as whole words
  prefix*          matches anything that starts with it, such as a host name or 10.1.
  re:pattern       a Python regular expression

Usage: check_private.py staged | message FILE | all
Exit status: 0 clean, 1 refused.
"""
import os
import re
import subprocess
import sys


def git(*args):
    done = subprocess.run(["git", *args], capture_output=True, check=True)
    return done.stdout.decode("utf-8", "replace")


def list_path():
    # The common directory, so that a worktree finds the same list.
    common = git("rev-parse", "--path-format=absolute", "--git-common-dir").strip()
    return os.path.join(os.path.dirname(os.path.dirname(common)), "private-words.txt")


def load(path):
    rules = []
    with open(path, encoding="utf-8") as file:
        for number, line in enumerate(file, 1):
            entry = line.split(" #")[0].strip()
            if not entry or entry.startswith("#"):
                continue
            if entry.startswith("re:"):
                pattern = entry[3:]
            elif entry.endswith("*"):
                pattern = r"(?<![0-9A-Za-z])" + re.escape(entry[:-1])
            else:
                pattern = r"(?<![0-9A-Za-z])" + re.escape(entry) + r"(?![0-9A-Za-z])"
            rules.append((number, re.compile(pattern, re.IGNORECASE)))
    return rules


def staged():
    """Yield (place, text) for each staged file name and each added line."""
    names = git("diff", "--cached", "--name-only", "--diff-filter=ACMRT", "-z").split("\0")
    for name in filter(None, names):
        yield "file name " + name, name
        # --text shows the content of files that git treats as binary.
        diff = git("diff", "--cached", "--text", "--unified=0", "--no-color",
                   "--no-ext-diff", "--no-textconv", "--", ":(top,literal)" + name)
        in_hunk = False
        for line in diff.split("\n"):
            if line.startswith("@@"):
                in_hunk = True
            elif in_hunk and line.startswith("+"):
                yield name, line[1:]


def everything():
    for name in filter(None, git("ls-files", "-z", "--full-name", ":/").split("\0")):
        yield "file name " + name, name
        for line in git("show", ":" + name).split("\n"):
            yield name, line


def main(args):
    path = list_path()
    if not os.path.exists(path):
        needed = subprocess.run(["git", "config", "--type=bool", "flo.requirePrivateWords"],
                                capture_output=True, text=True).stdout.strip() == "true"
        if needed:
            print(f"refused: the list of private words is missing: {path}", file=sys.stderr)
        return 1 if needed else 0
    rules = load(path)
    if not rules:
        print(f"warning: {path} has no entries, so nothing was checked", file=sys.stderr)
        return 0
    if args[0] == "message":
        with open(args[1], encoding="utf-8", errors="replace") as file:
            source = [("commit message", line) for line in file if not line.startswith("#")]
    else:
        source = staged() if args[0] == "staged" else everything()
    # Name the place and the list's line, not the word: this output may be copied.
    found = sorted({(place, number) for place, text in source
                    for number, rule in rules if rule.search(text)})
    for place, number in found:
        print(f"refused: {place} matches line {number} of private-words.txt", file=sys.stderr)
    return 1 if found else 0


if __name__ == "__main__":
    if len(sys.argv) < 2 or sys.argv[1] not in ("staged", "message", "all"):
        sys.exit(__doc__)
    sys.exit(main(sys.argv[1:]))
