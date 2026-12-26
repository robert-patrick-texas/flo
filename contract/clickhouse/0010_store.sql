-- What flod measures is flushed to disk before the server answers, as the flows are. Else a loss of power takes minutes
-- of coverage that the spool counts as stored, and a page shows a gap where no flow is missing.
ALTER TABLE router_1m MODIFY SETTING fsync_after_insert = 1, fsync_part_directory = 1;
ALTER TABLE coverage_1m MODIFY SETTING fsync_after_insert = 1, fsync_part_directory = 1;
ALTER TABLE collector_1m MODIFY SETTING fsync_after_insert = 1, fsync_part_directory = 1;
ALTER TABLE sender_1m MODIFY SETTING fsync_after_insert = 1, fsync_part_directory = 1;
ALTER TABLE router_state MODIFY SETTING fsync_after_insert = 1, fsync_part_directory = 1;
ALTER TABLE router_event MODIFY SETTING fsync_after_insert = 1, fsync_part_directory = 1;
ALTER TABLE router_interface MODIFY SETTING fsync_after_insert = 1, fsync_part_directory = 1;
