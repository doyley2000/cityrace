package app.cityrace.android.flow

/** The words and numbers of the result and leaderboard screens, kept apart from Compose so they are tested. */
object ResultText {
    val DIVISIONS = listOf("solo" to "Solo", "team" to "Teams")
    val PERIODS = listOf("all_time" to "All time", "month" to "Month", "week" to "Week", "day" to "Today")

    /** 3725 seconds as "1:02:05". */
    fun clock(seconds: Int): String {
        val total = seconds.coerceAtLeast(0)
        return "%d:%02d:%02d".format(total / 3600, total % 3600 / 60, total % 60)
    }

    /** The line above the time: the rank, or why there is none. */
    fun headline(rank: Int?, eligible: Boolean): String = when {
        rank != null -> "Finished, rank $rank"
        eligible -> "Finished"
        else -> "Finished, not ranked"
    }

    /** "0:12:40 (+0:04:10)": the time to a stop, and from the stop before it. */
    fun split(elapsedSeconds: Int, splitSeconds: Int?): String =
        if (splitSeconds == null) clock(elapsedSeconds) else "${clock(elapsedSeconds)} (+${clock(splitSeconds)})"

    /** "4 racers, +90 s penalties", or null when there is nothing to add to a leaderboard row. */
    fun detail(memberCount: Int?, penaltySeconds: Int?): String? = listOfNotNull(
        memberCount?.takeIf { it > 1 }?.let { "$it racers" },
        penaltySeconds?.takeIf { it > 0 }?.let { "+$it s penalties" }
    ).joinToString(", ").ifEmpty { null }
}
