//go:build !race

package discovery

// raceSlowdown scales TestProxyPairsBoundedOnCraftedFiles' time limit (1 without the race detector).
const raceSlowdown = 1

// raceAllocation scales the same test's memory limit (1 without the race detector).
const raceAllocation = 1
