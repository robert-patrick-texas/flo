package query

// RoutersThatCount gives the routers that count the traffic of each site. These are the ones that Coverage.Silent can name, so a
// site is silent when it names all of them. Those of a site behind a firewall belong to another site.
func (q *Querier) RoutersThatCount() map[uint32][]uint32 { return q.current().counters }
