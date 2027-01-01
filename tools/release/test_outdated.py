"""Tests for the gate that keeps a release from old dependencies, and from a commit that CI or Package never saw."""

import json
import subprocess

import outdated
import pytest
from outdated import waiting

OUTPUT = """\
github.com/jackc/pgx/v5 v5.14.0 -> v5.15.0
Package     Current  Wanted  Latest  Location                 Depended by
typescript  6.0.3    6.0.3   7.0.2   node_modules/typescript  web
vite        8.4.6    8.4.6   8.4.7   node_modules/vite        web
svelte      MISSING  5.63.0  5.63.0  -                        web
"""


def test_only_what_is_not_held_stops_a_release() -> None:
    """A held dependency passes, and every other newer version stops the release."""
    assert [line.split()[0] for line in waiting(OUTPUT, {"typescript"})] == ["github.com/jackc/pgx/v5", "vite"]
    assert waiting("", {"typescript"}) == []


GO = {
    "github.com/jackc/pgx/v5": {"v5.14.0": "2026-11-01T00:00:00Z", "v5.15.0": "2027-01-02T10:00:00Z", "v5.16.0-rc.1": "2026-12-01T00:00:00Z"},
    "golang.org/x/net": {"v0.59.0": "2026-12-01T00:00:00Z", "v0.60.0": "2027-01-01T17:59:59Z"},
    "example.com/late": {"v1.0.0": "2026-11-01T00:00:00Z", "v1.1.0": "2026-12-01T00:00:00Z", "v1.10.0": "2027-01-02T00:00:00Z"},
}
NPM = {
    "created": "2020-01-01T00:00:00.000Z",
    "8.4.5": "2026-12-10T00:00:00.000Z",
    "8.4.6": "2026-12-20T00:00:00.000Z",
    "9.0.0-beta.1": "2026-12-21T00:00:00.000Z",
    "8.4.7": "2027-01-01T18:00:01.000Z",
}


@pytest.mark.parametrize(
    ("outdated_lines", "code", "words"),
    [
        ("github.com/jackc/pgx/v5 v5.14.0 -> v5.15.0", 0, "everything was at its newest version; for the next release: github.com/jackc/pgx/v5; passed"),
        ("vite        8.4.6    8.4.6   8.4.7   node_modules/vite        web", 0, "for the next release: vite"),
        # Old already before the commit. That a still newer one came out after it changes nothing.
        ("vite        8.4.5    8.4.5   8.4.7   node_modules/vite        web", 1, "1 have a newer version; passed"),
        ("example.com/late v1.0.0 -> v1.10.0", 1, "1 have a newer version; passed"),
        ("golang.org/x/net v0.59.0 -> v0.60.0", 1, "1 have a newer version; passed"),
        ("golang.org/x/net v0.59.0 -> v0.60.0\ngithub.com/jackc/pgx/v5 v5.14.0 -> v5.15.0", 1, "1 have a newer version; for the next release: github.com/jackc/pgx/v5"),
        ("markdown-it-py v4.0.0 -> v4.1.0", 1, "1 have a newer version"),  # nobody says when it came out
        ("example.com/gone v1.0.0 -> v1.1.0", 1, "1 have a newer version"),
    ],
)
def test_a_version_from_after_the_commit_waits_for_the_next_release(
    monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str], outdated_lines: str, code: int, words: str
) -> None:
    """One from before the commit stops the release, and so does one whose time is not known."""

    def said(*command: str) -> str:
        if command[:2] == ("git", "log"):
            return "2027-01-01T13:00:00-05:00"
        if command[0] == "npm":
            return json.dumps(NPM)
        path, _, version = command[-1].partition("@")
        if path not in GO:
            raise subprocess.CalledProcessError(1, "go")
        return json.dumps({"Time": GO[path][version]}) if version else " ".join([path, *GO[path]])

    monkeypatch.setattr(outdated, "said", said)
    monkeypatch.setattr(outdated, "tested", lambda: (True, "passed"))
    monkeypatch.setattr(subprocess, "run", lambda *_, **__: subprocess.CompletedProcess((), 0, stdout=outdated_lines, stderr=""))
    assert outdated.main() == code
    assert words in capsys.readouterr().out.splitlines()[-1]


@pytest.mark.parametrize(
    ("pushed", "runs", "good", "words"),
    [
        ("origin/main", {"CI": "success", "Package": "success", "Pages": "success"}, True, "CI and Package passed"),
        ("origin/main", {"CI": "success", "Pages": "success"}, False, "Package did not pass on this commit"),
        ("origin/main", {"CI": "", "Package": "failure"}, False, "CI and Package did not pass on this commit"),
        ("origin/main", {}, False, "CI and Package did not pass on this commit"),
        ("", None, True, "this commit is not pushed"),  # a rehearsal: GitHub is not asked
    ],
)
def test_both_workflows_passed(monkeypatch: pytest.MonkeyPatch, pushed: str, runs: dict[str, str] | None, *, good: bool, words: str) -> None:
    """A commit goes only when CI and Package both passed on it. Before the push that is only said."""

    def said(*command: str) -> str:
        if command[0] == "gh":
            assert runs is not None
            assert "0123abc" in command
            return json.dumps([{"workflowName": name, "conclusion": how} for name, how in runs.items()])
        return "0123abc" if command[1] == "rev-parse" else pushed

    monkeypatch.setattr(outdated, "said", said)
    is_good, told = outdated.tested()
    assert is_good is good
    assert words in told


@pytest.mark.parametrize(
    ("answer", "code", "words"),
    [
        ((True, "both passed"), 0, "everything is at its newest version; both passed"),
        ((False, "one did not"), 1, "everything is at its newest version; one did not"),
        (FileNotFoundError("no gh"), 1, "GitHub does not say whether CI and Package passed: no gh"),
        (
            subprocess.CalledProcessError(1, "gh", stderr="Sign in first.\n\nOr set GH_TOKEN.\n"),
            1,
            "GitHub does not say whether CI and Package passed: Sign in first. Or set GH_TOKEN.",
        ),
    ],
)
def test_the_answer_of_github_stops_a_release(
    monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str], answer: tuple[bool, str] | Exception, code: int, words: str
) -> None:
    """With every dependency at its newest version, what GitHub says decides. No answer stops the release too."""

    def tested() -> tuple[bool, str]:
        if isinstance(answer, Exception):
            raise answer
        return answer

    monkeypatch.setattr(outdated, "tested", tested)
    monkeypatch.setattr(subprocess, "run", lambda *_, **__: subprocess.CompletedProcess((), 0, stdout="", stderr=""))
    assert outdated.main() == code
    assert words in capsys.readouterr().out.splitlines()[-1]


def test_a_failure_of_make_is_one_line(monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]) -> None:
    """release.py shows the last line alone, so that line says what failed."""
    monkeypatch.setattr(subprocess, "run", lambda *_, **__: subprocess.CompletedProcess((), 2, stdout="", stderr="no network\nmake: *** Error 1\n"))
    assert outdated.main() == 1
    assert capsys.readouterr().out.splitlines() == ["make outdated failed: no network make: *** Error 1"]
