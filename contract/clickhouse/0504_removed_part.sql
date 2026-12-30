-- Parts of the flow records and of the summaries that went before their time: because of a limit of the disk, or because a person asked for it.
-- A part is written down before it goes. What arrives late for it goes at the next clean-up. So the table that lost it is whole only from
-- until on.
CREATE TABLE IF NOT EXISTS removed_part
(
    table LowCardinality(String),
    partition UInt32 COMMENT 'such as 20261214 for a day, and 202612 for a month',
    until DateTime('UTC') COMMENT 'the first moment after the part. When it went by a clock that was ahead, before it was over: the next hour by the right clock',
    removed DateTime('UTC'),
    why LowCardinality(String) COMMENT 'limit or person'
)
ENGINE = ReplacingMergeTree
ORDER BY (table, partition)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;
-- removed_day stays as it is, and flo writes nothing to it any more. An update that fails goes back to a version that needs it, and that writes
-- there which days it removes. So flod takes over what this table lacks at each start (internal/chstore, olderDays), and not once in this file.
