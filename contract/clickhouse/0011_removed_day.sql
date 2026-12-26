-- Days of flow records that flod removed before their time, because the disk was too full (retention.disk_percent).
-- The summaries of such a day stay. A record of it that arrives late goes at the next clean-up. So the records of a
-- day that stands here are gone or are only a few: an answer comes from the summaries, or says that they are missing.
CREATE TABLE IF NOT EXISTS removed_day
(
    day Date,
    removed DateTime('UTC'),
    disk_percent UInt8
)
ENGINE = ReplacingMergeTree
ORDER BY day
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;
