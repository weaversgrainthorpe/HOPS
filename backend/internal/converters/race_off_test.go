//go:build !race

package converters

// raceSlowdown scales growthCheck's time limit (1 without the race detector).
const raceSlowdown = 1
