package query

// RoutersThatCount gives how many routers count the traffic of each site. These are the ones that Coverage.Silent can name, so a
// site is silent when it names all of them.
func (q *Querier) RoutersThatCount() map[uint32]int64 {
	ix, n := q.current(), map[uint32]int64{}
	for _, id := range ix.countingRouters(nil) {
		n[ix.siteOfRouter(id)]++
	}
	return n
}
