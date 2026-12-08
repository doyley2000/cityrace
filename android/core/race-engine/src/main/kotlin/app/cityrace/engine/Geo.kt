package app.cityrace.engine

import kotlin.math.asin
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin
import kotlin.math.sqrt
import kotlinx.serialization.Serializable

/** A WGS 84 position in degrees. */
@Serializable
data class Point(val lat: Double = 0.0, val lng: Double = 0.0)

/**
 * Geofence math (executable spec: `scripts/reference_impl.py`; vectors:
 * `contracts/examples/geofence-vectors.json`). Distances are in meters.
 */
object Geo {
    /** Mean Earth radius; every platform uses this value so distances agree. */
    const val EARTH_RADIUS_M = 6_371_008.8

    private fun rad(degrees: Double): Double = degrees * Math.PI / 180

    /** Great-circle distance between two points. */
    fun haversine(a: Point, b: Point): Double {
        val p1 = rad(a.lat)
        val p2 = rad(b.lat)
        val dp = p2 - p1
        val dl = rad(b.lng - a.lng)
        val h = sin(dp / 2) * sin(dp / 2) + cos(p1) * cos(p2) * sin(dl / 2) * sin(dl / 2)
        return 2 * EARTH_RADIUS_M * asin(min(1.0, sqrt(h)))
    }

    /** How far a geofence is widened for a fix of the given accuracy. */
    fun slack(accuracyM: Double, factor: Double, maxSlackM: Double): Double = min(accuracyM * factor, maxSlackM)

    data class CircleResult(val distanceM: Double, val effectiveRadiusM: Double, val inside: Boolean)

    /** A fix is inside a circular geofence when it is within the radius plus the slack (inclusive). */
    fun circle(centre: Point, radiusM: Double, fix: Point, accuracyM: Double, factor: Double, maxSlackM: Double): CircleResult {
        val distance = haversine(centre, fix)
        val effective = radiusM + slack(accuracyM, factor, maxSlackM)
        return CircleResult(distance, effective, distance <= effective)
    }

    data class PolygonResult(val insideRing: Boolean, val distanceToEdgeM: Double, val slackM: Double, val inside: Boolean)

    /**
     * A fix is inside a polygon geofence when it is in the closed [ring] (even-odd rule on an
     * equirectangular projection around the mean vertex) or within the slack of its nearest edge.
     */
    fun polygon(ring: List<Point>, fix: Point, accuracyM: Double, factor: Double, maxSlackM: Double): PolygonResult {
        val s = slack(accuracyM, factor, maxSlackM)
        val n = ring.size - 1
        if (n < 1) return PolygonResult(false, Double.POSITIVE_INFINITY, s, false)
        val lat0 = ring.take(n).sumOf { it.lat } / n
        val lng0 = ring.take(n).sumOf { it.lng } / n
        val k = cos(rad(lat0))

        fun x(p: Point): Double = EARTH_RADIUS_M * rad(p.lng - lng0) * k

        fun y(p: Point): Double = EARTH_RADIUS_M * rad(p.lat - lat0)

        val px = x(fix)
        val py = y(fix)
        var inside = false
        var edge = Double.POSITIVE_INFINITY
        for (i in 0 until n) {
            val ax = x(ring[i])
            val ay = y(ring[i])
            val bx = x(ring[i + 1])
            val by = y(ring[i + 1])
            if ((ay > py) != (by > py) && px < (bx - ax) * (py - ay) / (by - ay) + ax) inside = !inside
            edge = min(edge, segmentDistance(px, py, ax, ay, bx, by))
        }
        return PolygonResult(inside, edge, s, inside || edge <= s)
    }

    private fun segmentDistance(px: Double, py: Double, ax: Double, ay: Double, bx: Double, by: Double): Double {
        val dx = bx - ax
        val dy = by - ay
        if (dx == 0.0 && dy == 0.0) return hypot(px - ax, py - ay)
        val t = max(0.0, min(1.0, ((px - ax) * dx + (py - ay) * dy) / (dx * dx + dy * dy)))
        return hypot(px - (ax + t * dx), py - (ay + t * dy))
    }

    /** A fix with the monotonic time it was taken at. */
    data class TimedFix(val point: Point, val tMs: Long)

    /** [bestDistanceM] is null when no fix falls in the lookback window. */
    data class ManualCheckinResult(val bestDistanceM: Double?, val allowed: Boolean)

    /**
     * The "I'm Here" fallback: allowed when the closest fix of the last [lookbackSeconds] is within
     * [maxDistanceM] of the stop.
     */
    fun manualCheckin(stop: Point, fixes: List<TimedFix>, nowMs: Long, maxDistanceM: Double, lookbackSeconds: Int): ManualCheckinResult {
        val from = nowMs - lookbackSeconds * 1000L
        val best = fixes.filter { it.tMs in from..nowMs }.minOfOrNull { haversine(stop, it.point) }
        return ManualCheckinResult(best, best != null && best <= maxDistanceM)
    }
}
