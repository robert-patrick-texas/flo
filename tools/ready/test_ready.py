"""Tests of the choice of what runs. The choice is what can hide a fault, so each rule has a case."""

import subprocess
import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parent))

import ready

ALWAYS = {name for name, part in ready.PARTS.items() if not part.paths}
TOP = Path(__file__).resolve().parents[2]


@pytest.fixture(autouse=True)
def _in_the_repository(monkeypatch):
    monkeypatch.chdir(TOP)


def parts(*changed: str) -> set[str]:
    return set(ready.chosen(list(changed), ready.folders)) - ALWAYS


@pytest.mark.parametrize(
    ("path", "want"),
    [
        ("docs/guide/insight.md", set()),
        ("CHANGELOG.md", set()),
        ("internal/query/path_test.go", set()),
        ("internal/query/path.go", {"end to end"}),
        ("internal/api/path_routes.go", {"end to end"}),
        ("internal/cli/top.go", {"end to end"}),
        ("tests/rig/rig.go", {"end to end"}),
        ("docs/design/requirements.md", {"end to end"}),
        ("docs/operations/install.md", {"package"}),
        ("web/e2e-demo/pages.spec.ts", {"browser", "package"}),
        ("internal/spool/file.go", {"self-update", "end to end"}),
        ("internal/model/fields.go", {"browser", "end to end"}),
        ("internal/mockapi/mock.go", {"browser"}),
        ("web/src/app.html", {"browser"}),
        ("internal/update/check.go", {"package", "self-update", "end to end"}),
        ("contract/openapi/path.yaml", {"browser", "package", "self-update", "end to end"}),
        ("go.sum", {"browser", "package", "self-update", "end to end"}),
    ],
)
def test_a_change_runs_what_it_reaches(path, want):
    assert parts(path) == want


@pytest.mark.parametrize("path", ["Makefile", "tools/ch-test.xml", "tools/with-databases.sh", ".github/workflows/ci.yml", "a-new-folder/x"])
def test_what_no_part_names_runs_everything(path):
    assert set(ready.chosen(["docs/README.md", path], ready.folders)) == set(ready.PARTS)


def test_nothing_changed_runs_only_what_always_runs():
    assert parts() == set()


def test_each_program_of_a_part_is_there():
    """A folder that got another name would never be found again, and its part never run."""
    for part in ready.PARTS.values():
        for path in (*part.paths, *part.packages):
            assert (TOP / path).exists(), path


def test_the_changes_are_those_of_commits_and_of_the_tree(tmp_path, monkeypatch):
    def git(*args: str) -> None:
        subprocess.run(["git", "-c", "user.name=T", "-c", "user.email=t@example.com", *args], check=True, capture_output=True, cwd=tmp_path)

    git("init", "-b", "main")
    for name in ("kept", "changed", "renamed", "gone"):
        (tmp_path / name).write_text(name * 50)
    git("add", "."), git("commit", "-m", "1"), git("branch", "base")
    git("mv", "renamed", "renamed-since"), git("commit", "-m", "2")
    (tmp_path / "changed").write_text("x"), (tmp_path / "gone").unlink(), (tmp_path / "new").write_text("x")
    monkeypatch.chdir(tmp_path)
    assert ready.changes("base") == ["changed", "gone", "new", "renamed", "renamed-since"]


def test_only_as_many_parts_run_as_the_processors_carry(tmp_path, monkeypatch, capsys):
    """Two small ones go side by side, and one that is too large for what is left waits for them. One too large for the host runs alone."""
    def part(cpus: int) -> ready.Part:
        return ready.Part(f"echo start {cpus} >>{tmp_path}/order; sleep 0.5; echo end {cpus} >>{tmp_path}/order; exit {int(cpus == 1)}", cpus)

    monkeypatch.setattr(ready, "LOGS", tmp_path)
    monkeypatch.setattr(ready, "PARTS", {"small": part(1), "large": part(99), "other": part(2)})
    monkeypatch.setattr("os.cpu_count", lambda: 4)
    assert ready.run(["small", "large", "other"], {}) == ["small"]
    order = (tmp_path / "order").read_text().splitlines()
    assert set(order[:2]) == {"start 1", "start 2"}
    assert order[-2:] == ["start 99", "end 99"]
    assert "FAILED small" in capsys.readouterr().out
