package checker

import (
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/core/ranking"
	"time"
)

// CalculateScore is kept as a compatibility facade while scoring lives in Core Ranking.
func CalculateScore(latency time.Duration) int { return ranking.CalculateScore(latency) }
