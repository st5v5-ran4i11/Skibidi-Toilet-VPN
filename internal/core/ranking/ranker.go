package ranking

import (
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/model"
	"sort"
)

type NodeRanker struct{}

func (NodeRanker) Rank(results []model.FinalResult) {
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		if results[i].Latency != results[j].Latency {
			return results[i].Latency < results[j].Latency
		}
		if results[i].Node.TCPDelay != results[j].Node.TCPDelay {
			return results[i].Node.TCPDelay < results[j].Node.TCPDelay
		}
		return results[i].Node.Host+":"+results[i].Node.Port < results[j].Node.Host+":"+results[j].Node.Port
	})
}
