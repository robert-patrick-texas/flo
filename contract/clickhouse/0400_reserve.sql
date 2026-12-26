-- Space that flod gives up when the disk of ClickHouse is full. ClickHouse needs some free space to remove a partition: without
-- this table a full disk stays full. The engine is StripeLog, because its files can go without a new one.
CREATE TABLE IF NOT EXISTS reserve
(
    filler String
)
ENGINE = StripeLog;
