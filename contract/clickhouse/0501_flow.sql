-- The columns of a flow record that nearly every question about hosts, services and conversations reads. LZ4 is faster to read than ZSTD, and a
-- record of generated flows takes about 5 bytes more on the disk: 5 GB for a billion records. As in 0500, only new and joined parts get it.
ALTER TABLE flow MODIFY COLUMN src_addr CODEC(LZ4), MODIFY COLUMN dst_addr CODEC(LZ4), MODIFY COLUMN src_port CODEC(LZ4), MODIFY COLUMN dst_port CODEC(LZ4),
    MODIFY COLUMN src_site CODEC(LZ4), MODIFY COLUMN dst_site CODEC(LZ4), MODIFY COLUMN router CODEC(LZ4), MODIFY COLUMN bytes CODEC(LZ4), MODIFY COLUMN packets CODEC(LZ4),
    MODIFY COLUMN start CODEC(Delta, LZ4), MODIFY COLUMN end CODEC(Delta, LZ4), MODIFY COLUMN exported CODEC(Delta, LZ4), MODIFY COLUMN received CODEC(Delta, LZ4);
