# Command line

**`flo` asks the same questions as the web pages, and gives the same numbers.** On the server, run it with
`sudo`. `flo --help` lists every command.

```
flo status                                      # is all well?
flo top apps --last 1h                          # what uses the network
flo top hosts --site S03 --last 24h             # who, at one site
flo top talkers --last 1h                       # who talks the most, in eight short lists
flo servers show Payroll                        # what flo knows of a server
flo conversations --host 198.18.3.16 --last 1h  # with whom
flo explain 198.18.3.16                         # what flo knows of an address
```

`-o csv`, `-o json` and `-o jsonl` give the answer to another program.

**The demo:** `sudo flo demo` shows the made-up network, on the command line too. Each answer then says
that it is the demo. `sudo flo demo off` ends it.

## From another computer

`flo` is one file that needs nothing else, on Linux with an amd64 processor. Copy it from the server. Do not install the package there: that is the whole server.
After an update of flo, copy it again.

```
scp flo.example.com:/opt/flo/bin/flo ~/.local/bin/
```

An admin makes a service token under **Admin, Tokens**. Put it in a file that only you can read:

```
flo top apps --server https://flo.example.com --token-file ~/.flo-token
```

## The text interface

`flo tui` is a page in the terminal that goes on by itself: the overview, the routers, rankings, and one
host or interface. The bottom line shows the keys.
