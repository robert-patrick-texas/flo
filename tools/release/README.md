# Making a release

`release.py` builds, signs, tags and publishes a release of flo on GitHub. **Only the maintainer runs it.** It is the tool
of [vakr](https://github.com/robert-patrick-texas/vakr/tree/main/tools/release) with the same code, and its page there explains
each key and step. The names in its comments, such as QG-011, are those of vakr. What is special to flo is in
[`release.toml`](release.toml).

## Steps

1. Write the section of the version in `CHANGELOG.md`, with each paragraph and each item on one line: GitHub shows a
   line break for each newline. It begins with a summary of one to three sentences. Then come New, Changed, Fixed and
   Additional Notes, without the empty ones.
2. Set `VERSION`, and commit. Then run `make e2e`, `make published-test` and `make night-speed` on that commit: GitHub has none of the three.
3. Rehearse. This builds and checks everything, and changes nothing outside `dist/`:

   ```sh
   uv run tools/release/release.py --dry-run
   ```

4. Push the commit and wait until its checks pass. A change of `VERSION` starts all of them. When the last commit
   changed only texts that no test reads, GitHub starts none, and the release stops. Then start them by hand:

   ```sh
   gh workflow run ci.yml && gh workflow run package.yml
   ```

   The release stops until `CI` and `Package` both passed on the commit. To look yourself:
   `gh run list --commit "$(git rev-parse HEAD)"`. Then:

   ```sh
   uv run tools/release/release.py
   ```

Put `manual-update-required` in the notes when a person must be there for the update. The daily timer then leaves the
release, and every later one.

## What a release holds

| File | What it is |
|---|---|
| `flo_<version>_amd64.deb` | The package |
| `flo-sbom.cdx.json` | What is inside it, in the form CycloneDX. [`sbom`](sbom/main.go) reads the Go modules from the programs in the package, and the npm packages from the lock file |
| `SHA256SUMS`, `SHA256SUMS.sig` | The checksums, and their signature. `flo self-update` installs nothing without both |

## The key

The private key is an SSH key at `~/.config/flo-release/release_ed25519`, with a passphrase. To make it:

```sh
ssh-keygen -t ed25519 -C flo-release -f ~/.config/flo-release/release_ed25519
```

The public one goes into `packaging/release-signers`, as one line. The package brings that file to each server:

```
flo-release namespaces="flo-release" ssh-ed25519 AAAA...
```

To change the key, add the new line and sign that release with the old key. Take the old line out in a later release.

## Older dependencies

A release stops while a dependency has a newer version that was out before the release commit. One that came out later waits for the next release, and the
check names it. So commit first, and then run the long tests on that commit. When the newer version fails the tests, write the reason in
[`held.toml`](held.toml), and name the dependency under Additional Notes.

## Tests

```sh
uv run --no-project --python 3.15 --with pytest pytest -p no:cacheprovider --import-mode=importlib tools/release
go test ./tools/release/...
```
