package ranking

import "sort"

type ResourceStat struct {
	Name         string
	Successes    int
	Failures     int
	AvgLatencyMs float64
}
type ResourceRanker struct{}

func (ResourceRanker) Rank(stats []ResourceStat) {
	sort.SliceStable(stats, func(i, j int) bool {
		ri := ratio(stats[i])
		rj := ratio(stats[j])
		if ri != rj {
			return ri > rj
		}
		return stats[i].AvgLatencyMs < stats[j].AvgLatencyMs
	})
}
func ratio(s ResourceStat) float64 {
	total := s.Successes + s.Failures
	if total == 0 {
		return 0
	}
	return float64(s.Successes) / float64(total)
}
