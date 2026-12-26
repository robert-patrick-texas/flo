# The shared format that flo reads

This folder is a copy, word for word, of three things from
[netops-contract](https://github.com/robert-patrick-texas/netops-contract): `contract/`,
`tools/contract.py` and `LICENSE.md`.

**The copy is contract 1.4.1, tag `v1.4.1`, commit `7b43bb6`.** It is still a draft there.
hirdir writes its inventory in this format, and `flo-worker` reads it (P-02).

- **Don't edit the copy.** Change the format in netops-contract, then copy all three again
  and write the new commit here.
- **No build fetches anything from netops-contract.** flo's tests read the examples in
  `contract/examples/`.
- One package reads it, `internal/imports`, so a change of the format touches one place.
- Ignore a field that you don't know. Missing means "not said": never zero, and never deleted.
