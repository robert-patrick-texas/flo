# What the spool promises

The spool is a folder on the disk of the collector (`spool.directory`). Each flow goes there first, and then to the flow
database. It stays until the database has it. The measures of the routers go the same way.

## The way of a flow

1. **Put.** `flod` writes the flow, with its facts, to the batch that is being filled. When `Put` returns, the flow survives
   the end of `flod`, also by a kill. The numbers of the lists of providers go into the batch too. So a batch that is stored
   later, or again, gives the same rows, whatever happened to the settings.
2. **Flush.** Once a second the spool flushes that file to disk.
3. **Seal.** The batch ends when it has `spool.batch_records` flows, or after `spool.batch_time`. While the database is
   behind, only the size counts: a few large batches are stored faster than many small ones. A sealed batch never changes.
4. **Store.** Batches go to each database in the order of their numbers, one at a time. A batch is 10 tables. Each insert
   holds one table and one partition, and the database stores it whole or not at all. The measures of the batch go after all of
   them: a minute is never called complete while its flows wait.
5. **Cursor.** The file `cursor-<database>` holds the number of the last batch that a database has.
6. **Clean up.** A stored batch stays for a day, in a quarter of `spool.max_size` at most, for `flo spool replay` and for a
   database that lost its newest data. It goes earlier when flows need the space.

## What can go wrong

| What happens | What the spool does |
|---|---|
| `flod` is killed | The next start seals the batch that was being filled. It cuts off a flow that was half written: `Put` had not returned |
| `flod` is killed while a batch is on its way | The next start asks each table and partition for the batch, and sends what is missing |
| The database does not answer, or an answer is lost | Flows wait. After 1 to 5 seconds the spool stops the inserts that still run, asks what is there, and goes on |
| The database lost batches that it had, in one table or in all | The spool sees it at the next start or error, goes back as far as it keeps them, and says so. For each table it looks at the 5 batches after the last one that the table has. When the batches that the spool keeps do not reach back far enough, the coverage of the minutes until the first of them is 0, and the fault says from when on the flows are there. The flows have the facts of their arrival again. The file `sent-again` remembers from when on, so `flo-worker` begins each correction once more that was done since then |
| The spool is full | `Put` refuses new flows with `ErrSpoolFull`, and `flod` counts them for each router. Flows that wait are never given up. One twentieth of the space is kept for the measures that say so |
| The disk is full | The same, and the fault names the disk |
| The disk refuses for another reason | `Put` gives the error, and a fault says why flows are given up |
| A file is damaged | What can be read is stored, also behind the damage. A fault says how many flows are lost, or how many bytes when the damage hides the number. The coverage of its minutes falls by the share that is lost, for every site: nobody knows whose flows they were. The file `losses-<database>` remembers it for measures that come later |
| `flod` may not open a file | It waits, and all batches after it. A fault says what to do. `flod` starts and takes new flows all the same |
| A file comes from a newer `flod` that this one cannot read | It waits, and all batches after it. A fault says to install the newer release again. New flows are still taken |
| `node.collector` changes | Waiting batches keep the number that they were written with |
| The folder is new or older than the database | A new batch number is above every number in the database. When that does not answer, the numbers go on from the time in ms |
| A folder comes back after `flod` used another one | The flows that wait in it take new numbers and are stored. A batch that the database has is not stored again. One batch may have been on its way when `flod` ended: when nobody can tell, it is not sent, and a fault says how many flows can be missing |

## A replay

`flo spool replay` moves the cursor back, and the way begins again at step 4. A batch that a table has is not stored in it
again. The measures of a batch are sent only when the database has no later batch with flows. Else a replay would put
back the old coverage of a time that `flo-worker` has corrected. What a replay sends does not count as waiting, and says
nothing about the time until a flow is searchable.

## Loss of power

**Nobody has tested this.** It is what the settings cover:

- **The spool:** the last second of flows can be lost, and what the kernel held for `flod`. The counters of `flod` go to disk after the
  flows that they count, so the sequence numbers show that loss. A batch is always flushed before it goes to
  a database. The disk must keep what it says it has flushed.
- **ClickHouse:** every table that gets a batch has `fsync_after_insert` and `fsync_part_directory`. So the files of an insert, and their
  folder, are on disk before the server answers and the cursor moves.
- **Not covered: merges.** ClickHouse does not flush a merged part. It keeps the parts that it was made of for 8 minutes
  (`old_parts_lifetime`), and Linux writes data to disk within about 30 seconds. So the old parts are there when a new one is broken.
- **`interface_counter`** is not flushed. `flo-worker` can read those counters again.

## The files

A name says all that `flo spool status` needs: `<number>-<flows>-<ms of the first flow>.batch`. `<number>.open` is the batch that is
being filled. Only the user of `flod` can read them. A file has a head with its format, and then frames with a checksum each. A flow takes about 81 bytes: 100,000 a second
are 29 GB an hour.

**The release before must read what this one leaves.** So a new field goes at the end of a flow on disk, and nothing else changes. When
that is not possible: `needs` in `file.go` goes up one release after `format`. `testdata/format-1.batch` is read by a test in
every later release.
