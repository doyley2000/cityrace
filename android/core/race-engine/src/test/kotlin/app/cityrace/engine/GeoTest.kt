package app.cityrace.engine

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.DynamicTest.dynamicTest
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.TestFactory

class GeoTest {
    private val vectors = Vectors.example("geofence-vectors.json")
    private val tolerance = vectors.double("tolerance_m")
    private val factor = vectors.double("accuracy_slack_factor")
    private val maxSlack = vectors.double("max_accuracy_slack_m")

    @Test
    fun `earth radius is the shared constant`() {
        assertEquals(vectors.double("earth_radius_m"), Geo.EARTH_RADIUS_M)
    }

    @TestFactory
    fun circle(): List<DynamicTest> = vectors.objects("circle").map { v ->
        dynamicTest(v.string("note")) {
            val fix = v.obj("fix")
            val want = v.obj("expected")
            val got = Geo.circle(v.obj("centre").point(), v.double("radius_m"), fix.point(), fix.double("accuracy_m"), factor, maxSlack)
            assertEquals(want.double("distance_m"), got.distanceM, tolerance)
            assertEquals(want.double("effective_radius_m"), got.effectiveRadiusM, tolerance)
            assertEquals(want.bool("inside"), got.inside)
        }
    }

    @TestFactory
    fun polygon(): List<DynamicTest> = vectors.objects("polygon").map { v ->
        dynamicTest(v.string("note")) {
            val fix = v.obj("fix")
            val want = v.obj("expected")
            val got = Geo.polygon(v.objects("ring").map { it.point() }, fix.point(), fix.double("accuracy_m"), factor, maxSlack)
            assertEquals(want.bool("inside_ring"), got.insideRing)
            assertEquals(want.double("distance_to_edge_m"), got.distanceToEdgeM, tolerance)
            assertEquals(want.double("slack_m"), got.slackM, tolerance)
            assertEquals(want.bool("inside"), got.inside)
        }
    }

    @TestFactory
    fun manualCheckin(): List<DynamicTest> = vectors.objects("manual_checkin").map { v ->
        dynamicTest(v.string("note")) {
            val want = v.obj("expected")
            val fixes = v.objects("fixes").map { Geo.TimedFix(it.point(), it.long("t_ms")) }
            val got =
                Geo.manualCheckin(
                    v.obj("stop").point(),
                    fixes,
                    v.long("now_ms"),
                    v.double("max_distance_m"),
                    v.long("lookback_seconds").toInt()
                )
            val best = want.nullableDouble("best_distance_m")
            if (best == null) assertNull(got.bestDistanceM) else assertEquals(best, got.bestDistanceM!!, tolerance)
            assertEquals(want.bool("allowed"), got.allowed)
        }
    }

    @Test
    fun `degenerate polygons are never inside`() {
        val here = Point(40.0, -73.0)
        assertFalse(Geo.polygon(emptyList(), here, 5.0, 0.5, 40.0).inside)
        assertFalse(Geo.polygon(listOf(here), here, 5.0, 0.5, 40.0).inside)
        // A ring that is a single repeated point is a dot: only the slack can reach it.
        assertTrue(Geo.polygon(listOf(here, here), here, 5.0, 0.5, 40.0).inside)
    }

    @Test
    fun `antipodes do not overflow`() {
        assertEquals(Math.PI * Geo.EARTH_RADIUS_M, Geo.haversine(Point(0.0, 0.0), Point(0.0, 180.0)), 1.0)
    }
}
