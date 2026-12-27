-- Days whose records a rebuild has corrected, and their totals not yet. It writes the day down right before it puts the records in place, with
-- the time whose totals follow, and takes the partition away when they are right. So a row stays when a rebuild fails or is killed half
-- way: each answer about that time says so, and the next rebuild of the day makes all of its totals again.
CREATE TABLE IF NOT EXISTS half_day
(
    day UInt32 COMMENT 'the partition of flow, such as 20261214',
    begin DateTime('UTC'),
    end DateTime('UTC')
)
ENGINE = MergeTree
PARTITION BY day
ORDER BY begin
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;
