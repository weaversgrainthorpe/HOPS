//go:build race

package discovery

// raceSlowdown scales TestProxyPairsBoundedOnCraftedFiles' time limit: 14.1 s measured under the race detector (limit 10 s without it).
const raceSlowdown = 3

// raceAllocation scales the same test's memory limit: 1,855 MB measured under the race detector (limit 260 MB without it).
const raceAllocation = 11
