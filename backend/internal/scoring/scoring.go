// Package scoring holds the time arithmetic of ADR-0003: raw elapsed time
// comes from the device monotonic clock, adjusted time adds penalties and
// subtracts bonuses, and ties are broken per the map's tie_breaker.
package scoring

// RawSeconds is the elapsed time of a race that finished at finishedMs on the
// device monotonic clock (whole seconds, rounded down).
func RawSeconds(finishedMs int64) int { return int(finishedMs / 1000) }

// Adjusted is the leaderboard time: raw + penalties - bonuses, never negative.
func Adjusted(rawSeconds, penaltySeconds, bonusSeconds int) int {
	return max(0, rawSeconds+penaltySeconds-bonusSeconds)
}

// Result is what ranking compares.
type Result struct {
	AdjustedSeconds int
	PenaltySeconds  int
	FinishedAtUnix  int64
}

// Less reports whether a ranks ahead of b. Lower adjusted time wins. Ties go
// to fewer penalty seconds (tieBreaker "fewest_penalties", the default) and
// then to the earlier finish; "earliest_finish" skips the penalty comparison.
func Less(a, b Result, tieBreaker string) bool {
	if a.AdjustedSeconds != b.AdjustedSeconds {
		return a.AdjustedSeconds < b.AdjustedSeconds
	}
	if tieBreaker != "earliest_finish" && a.PenaltySeconds != b.PenaltySeconds {
		return a.PenaltySeconds < b.PenaltySeconds
	}
	return a.FinishedAtUnix < b.FinishedAtUnix
}
