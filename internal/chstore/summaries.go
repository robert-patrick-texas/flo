package chstore

import (
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread"
)

// summaryPieces makes the rows of the nine summaries. Each table by hour has the columns of the finer one.
func summaryPieces(b *spool.Batch, s *spread.Summaries) [][]piece {
	return [][]piece{
		interfacePieces("interface_1m", s.Interface1m, b), interfacePieces("interface_1h", s.Interface1h, b),
		sitePieces("site_pair_1m", s.SitePair1m, b), sitePieces("site_pair_1h", s.SitePair1h, b),
		rangePieces("range_pair_5m", s.RangePair5m, b), rangePieces("range_pair_1h", s.RangePair1h, b),
		outsidePieces("outside_5m", s.Outside5m, b), outsidePieces("outside_1h", s.Outside1h, b),
		hostPieces("host_5m", s.Host5m, b),
	}
}

func interfacePieces(name string, rows []spread.Row[spread.Interface], b *spool.Batch) []piece {
	type row = spread.Row[spread.Interface]
	return summary(name, rows, b, func(k *spread.Interface) uint32 { return k.Time }, func(c *columns[row]) {
		c.u32("router", func(r *row) uint32 { return r.Key.Router })
		c.u32("interface", func(r *row) uint32 { return r.Key.Interface })
		c.u8("direction", func(r *row) uint8 { return uint8(r.Key.Direction) })
		c.u16("category", func(r *row) uint16 { return r.Key.Category })
		c.u8("dscp", func(r *row) uint8 { return r.Key.DSCP })
	})
}

func sitePieces(name string, rows []spread.Row[spread.SitePair], b *spool.Batch) []piece {
	type row = spread.Row[spread.SitePair]
	return summary(name, rows, b, func(k *spread.SitePair) uint32 { return k.Time }, func(c *columns[row]) {
		c.u32("src_site", func(r *row) uint32 { return r.Key.SrcSite })
		c.u32("dst_site", func(r *row) uint32 { return r.Key.DstSite })
		c.u16("category", func(r *row) uint16 { return r.Key.Category })
		c.u8("initiator", func(r *row) uint8 { return uint8(r.Key.Initiator) })
	})
}

func rangePieces(name string, rows []spread.Row[spread.RangePair], b *spool.Batch) []piece {
	type row = spread.Row[spread.RangePair]
	return summary(name, rows, b, func(k *spread.RangePair) uint32 { return k.Time }, func(c *columns[row]) {
		c.u32("src_range", func(r *row) uint32 { return r.Key.SrcRange })
		c.u32("dst_range", func(r *row) uint32 { return r.Key.DstRange })
		c.u32("src_site", func(r *row) uint32 { return r.Key.SrcSite })
		c.u32("dst_site", func(r *row) uint32 { return r.Key.DstSite })
		c.u8("src_scope", func(r *row) uint8 { return uint8(r.Key.SrcScope) })
		c.u8("dst_scope", func(r *row) uint8 { return uint8(r.Key.DstScope) })
		c.u8("src_class", func(r *row) uint8 { return uint8(r.Key.SrcClass) })
		c.u8("dst_class", func(r *row) uint8 { return uint8(r.Key.DstClass) })
		c.u16("category", func(r *row) uint16 { return r.Key.Category })
		c.u8("initiator", func(r *row) uint8 { return uint8(r.Key.Initiator) })
	})
}

func outsidePieces(name string, rows []spread.Row[spread.Outside], b *spool.Batch) []piece {
	type row = spread.Row[spread.Outside]
	return summary(name, rows, b, func(k *spread.Outside) uint32 { return k.Time }, func(c *columns[row]) {
		c.u8("mark", func(r *row) uint8 { return uint8(r.Key.Mark) })
		c.u32("site", func(r *row) uint32 { return r.Key.Site })
		c.u8("direction", func(r *row) uint8 { return uint8(r.Key.Direction) })
		c.u32("provider", func(r *row) uint32 { return r.Key.Provider })
		c.u32("asn", func(r *row) uint32 { return r.Key.AS })
		c.u16("category", func(r *row) uint16 { return r.Key.Category })
	})
}

func hostPieces(name string, rows []spread.Row[spread.Host], b *spool.Batch) []piece {
	type row = spread.Row[spread.Host]
	return summary(name, rows, b, func(k *spread.Host) uint32 { return k.Time }, func(c *columns[row]) {
		c.u32("site", func(r *row) uint32 { return r.Key.Site })
		c.u32("far_site", func(r *row) uint32 { return r.Key.FarSite })
		c.ip("host", func(r *row) netip.Addr { return r.Key.Host })
		c.u8("direction", func(r *row) uint8 { return uint8(r.Key.Direction) })
	})
}
