"""Tests for the gate that keeps a release from old dependencies."""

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
