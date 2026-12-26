# flo

A NetFlow monitoring and analytics tool.

**Status:** designed, with no code yet. The first release will be a [pilot](docs/PILOT.md): one server with a collector, a command line and a web interface.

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
