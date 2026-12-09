//go:build !race

package findings

// raceOn: the race detector slows every run several times over, so timings
// are reported but not held to the 50 ms budget.
const raceOn = false
