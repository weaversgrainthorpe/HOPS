//go:build race

package converters

// raceSlowdown scales growthCheck's time limit: the race detector makes this work ~10-20x slower.
const raceSlowdown = 15
