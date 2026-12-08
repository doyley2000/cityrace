package app.cityrace.engine

import kotlin.math.max

/** Time arithmetic for results and leaderboards. The server's numbers are authoritative; these match them. */
object Scoring {
    /** Whole seconds from the start to the finish, from the monotonic clock (ADR-0003). */
    fun rawSeconds(finishedMs: Long): Int = (finishedMs / 1000).toInt()

    /** Raw time plus penalties minus bonuses, never below zero. */
    fun adjusted(rawSeconds: Int, penaltySeconds: Int, bonusSeconds: Int): Int = max(0, rawSeconds + penaltySeconds - bonusSeconds)

    data class Result(val adjustedSeconds: Int, val penaltySeconds: Int, val finishedAtUnix: Long)

    /**
     * Leaderboard order: lower adjusted time first; ties go to fewer penalties unless [tieBreaker]
     * is `earliest_finish`, then to the earlier finish.
     */
    fun less(a: Result, b: Result, tieBreaker: String): Boolean {
        if (a.adjustedSeconds != b.adjustedSeconds) return a.adjustedSeconds < b.adjustedSeconds
        if (tieBreaker != "earliest_finish" && a.penaltySeconds != b.penaltySeconds) return a.penaltySeconds < b.penaltySeconds
        return a.finishedAtUnix < b.finishedAtUnix
    }
}
