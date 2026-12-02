package testutil

import (
	"os"
	"slices"
	"time"
)

// LoadFactor multiplies each speed limit in normal mode.
const LoadFactor = 4

var strictSpeed = os.Getenv("G9T_SPEED") == "strict"

// SpeedLimit returns the limit to apply. It is d with G9T_SPEED=strict, and LoadFactor times d otherwise.
func SpeedLimit(d time.Duration) time.Duration {
	if strictSpeed {
		return d
	}
	return LoadFactor * d
}

// Median returns the median of ds. It does not change ds.
func Median(ds []time.Duration) time.Duration {
	s := slices.Clone(ds)
	slices.Sort(s)
	return s[len(s)/2]
}

// Best runs measure up to runs times and returns the smallest result. It stops at the first result that is within limit.
func Best(runs int, limit time.Duration, measure func() time.Duration) time.Duration {
	best := time.Duration(-1)
	for range runs {
		if d := measure(); best < 0 || d < best {
			best = d
		}
		if best <= limit {
			break
		}
	}
	return best
}
