package app.cityrace.android.race

import app.cityrace.offline.MotionSegment

/** The contract's `Activity` values, from what Android's activity recognition reports. */
object MotionActivity {
    const val STATIONARY = "stationary"
    const val WALKING = "walking"
    const val RUNNING = "running"
    const val CYCLING = "cycling"
    const val AUTOMOTIVE = "automotive"
    const val UNKNOWN = "unknown"

    // DetectedActivity types of Google Play services.
    private const val IN_VEHICLE = 0
    private const val ON_BICYCLE = 1
    private const val ON_FOOT = 2
    private const val STILL = 3
    private const val WALKING_TYPE = 7
    private const val RUNNING_TYPE = 8

    /**
     * The activity and confidence of one recognition result. [candidates] are its (type, percent)
     * pairs. "On foot" is the sum of walking and running, so when it leads, the likelier of the
     * two is what the racer is doing; with neither named it is walking.
     */
    fun pick(candidates: List<Pair<Int, Int>>): Pair<String, String> {
        val top = candidates.maxByOrNull { it.second } ?: return UNKNOWN to "low"
        if (top.first == ON_FOOT) {
            val gait = candidates.filter { it.first == WALKING_TYPE || it.first == RUNNING_TYPE }.maxByOrNull { it.second }
            return if (gait == null) WALKING to confidence(top.second) else name(gait.first) to confidence(gait.second)
        }
        return name(top.first) to confidence(top.second)
    }

    private fun name(type: Int): String = when (type) {
        IN_VEHICLE -> AUTOMOTIVE
        ON_BICYCLE -> CYCLING
        ON_FOOT, WALKING_TYPE -> WALKING
        RUNNING_TYPE -> RUNNING
        STILL -> STATIONARY
        else -> UNKNOWN // tilting, unknown, and whatever a later Play services adds
    }

    /** Play services gives a percentage; the contract wants low, medium or high. */
    fun confidence(percent: Int): String = when {
        percent >= HIGH_PERCENT -> "high"
        percent >= MEDIUM_PERCENT -> "medium"
        else -> "low"
    }

    private const val HIGH_PERCENT = 75
    private const val MEDIUM_PERCENT = 50
}

/**
 * Turns "the racer is now walking / running / ..." readings into the segments the server judges
 * the map's movement rules from. Times are milliseconds on the race clock.
 *
 * A segment cannot be changed once sent (the server keys it by its start), so a long stretch goes
 * out as a chain of segments that touch; the server joins those again. A segment is never
 * stretched over a silence: if no reading came for [staleMs], it ends at the last reading.
 */
class MotionTracker(private val flushMs: Long = 30_000, private val staleMs: Long = 120_000) {
    private data class Open(val activity: String, val confidence: String, val startMs: Long)

    private var open: Open? = null
    private var lastReadingMs = 0L

    /** A new reading. Returns the segments that are finished and ready to store. */
    fun onActivity(activity: String, confidence: String, nowMs: Long): List<MotionSegment> {
        val current = open
        val finished =
            if (current != null && current.activity == activity && current.confidence == confidence && nowMs - lastReadingMs <= staleMs) {
                lastReadingMs = nowMs
                return tick(nowMs)
            } else {
                close(nowMs)
            }
        lastReadingMs = nowMs
        open = if (activity == MotionActivity.UNKNOWN) null else Open(activity, confidence, nowMs)
        return finished
    }

    /** Time passed without a new reading: sends on what has been going for a while. */
    fun tick(nowMs: Long): List<MotionSegment> {
        val current = open ?: return emptyList()
        if (nowMs - lastReadingMs > staleMs) return close(nowMs)
        if (nowMs - current.startMs < flushMs) return emptyList()
        open = current.copy(startMs = nowMs)
        return listOf(MotionSegment(current.startMs, nowMs, current.activity, current.confidence))
    }

    /** Ends whatever is going, at [nowMs] or at the last reading when that is long ago. */
    fun close(nowMs: Long): List<MotionSegment> {
        val current = open ?: return emptyList()
        open = null
        val end = if (nowMs - lastReadingMs > staleMs) lastReadingMs else nowMs
        return if (end > current.startMs) listOf(MotionSegment(current.startMs, end, current.activity, current.confidence)) else emptyList()
    }
}
