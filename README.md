# flo

A NetFlow monitoring and analytics tool.

**Status:** ready to install: one server with a collector, a command line and a web interface. flo is tested with made-up flows, and no real router has sent flows to it yet. So begin with a few routers.

## Start here

These pages are also [a website](https://robert-patrick-texas.github.io/flo/).

- [Install flo](docs/operations/install.md) on an Ubuntu server. Then tell it about [your sites](docs/operations/organizations.md) and [your routers](docs/operations/routers.md).
- [See it](docs/screenshots/README.md): screenshots of the main pages and dashboards, in three themes.
- [Use flo](docs/guide/README.md): the first steps, each page, and a demo network to try it with.
- [Update it](docs/operations/update.md), and [back it up](docs/operations/backup.md).

## Releases

Each release is on [GitHub](https://github.com/robert-patrick-texas/flo/releases), and the maintainer signs its list of checksums. `flo self-update` installs nothing
without that signature. For the first installation, [check it yourself](docs/operations/install.md#1-get-the-package). The key has this fingerprint:

```
SHA256:HU+9tHTIY2kneSHXt6rjEkQCbPssCUAsTwoJhQDi05s
```

## Aims

- **Works with the other tools.** flo works beside [hirdir](https://github.com/robert-patrick-texas/hirdir) (inventory), [vakr](https://github.com/robert-patrick-texas/vakr) (performance and
  reachability), [sunstone](https://github.com/robert-patrick-texas/sunstone) (network maps) and [karvi](https://github.com/robert-patrick-texas/karvi)
  (commands across a fleet). It covers what those
  tools don't.
- **Fast.** flo is written in Go.
- **Counts once.** Several routers report the same flow. flo keeps every record and counts
  the flow once, where it enters the network.

[Decisions and open questions](docs/DECISIONS.md) · [Build plan](docs/BUILD-PLAN.md) · [Design](docs/design/README.md)

## License

[Apache License 2.0](LICENSE).
