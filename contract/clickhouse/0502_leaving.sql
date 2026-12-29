-- Whether the router metered the record as it left. The mark does not say so: such a record counts where the interface that it came in by is
-- measured as the traffic leaves (docs/DECISIONS.md, D-66). Before this column, each such record got the mark extra, and besides it only one
-- with an amount that cannot be: model.Record.Impossible, which stands here in SQL. So the rows of before follow from what is stored. A test
-- compares the two. Nearly every value is 0, so the column takes next to no space.
ALTER TABLE flow ADD COLUMN IF NOT EXISTS leaving UInt8 DEFAULT mark = 4 AND NOT (bytes > 0 AND packets > 0 AND (bytes < packets OR intDivOrZero(bytes, packets) > 131072)) CODEC(ZSTD(1)) AFTER mark;
