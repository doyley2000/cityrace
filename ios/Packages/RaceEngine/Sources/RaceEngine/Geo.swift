import Foundation

/// A WGS 84 position in degrees.
public struct Point: Codable, Sendable, Equatable {
    public var lat: Double
    public var lng: Double

    public init(lat: Double = 0, lng: Double = 0) {
        self.lat = lat
        self.lng = lng
    }
}

/// Geofence math (executable spec: `scripts/reference_impl.py`; vectors:
/// `contracts/examples/geofence-vectors.json`). Distances are in meters.
public enum Geo {
    /// Mean Earth radius; every platform uses this value so distances agree.
    public static let earthRadiusM = 6_371_008.8

    private static func rad(_ degrees: Double) -> Double { degrees * .pi / 180 }

    /// Great-circle distance between two points.
    public static func haversine(_ a: Point, _ b: Point) -> Double {
        let p1 = rad(a.lat)
        let p2 = rad(b.lat)
        let dp = p2 - p1
        let dl = rad(b.lng - a.lng)
        let h = sin(dp / 2) * sin(dp / 2) + cos(p1) * cos(p2) * sin(dl / 2) * sin(dl / 2)
        return 2 * earthRadiusM * asin(min(1, h.squareRoot()))
    }

    /// How far a geofence is widened for a fix of the given accuracy.
    public static func slack(accuracyM: Double, factor: Double, maxSlackM: Double) -> Double {
        min(accuracyM * factor, maxSlackM)
    }

    public struct CircleResult: Sendable, Equatable {
        public let distanceM: Double
        public let effectiveRadiusM: Double
        public let inside: Bool
    }

    /// A fix is inside a circular geofence when it is within the radius plus the slack (inclusive).
    public static func circle(
        centre: Point, radiusM: Double, fix: Point, accuracyM: Double, factor: Double, maxSlackM: Double
    ) -> CircleResult {
        let distance = haversine(centre, fix)
        let effective = radiusM + slack(accuracyM: accuracyM, factor: factor, maxSlackM: maxSlackM)
        return CircleResult(distanceM: distance, effectiveRadiusM: effective, inside: distance <= effective)
    }

    public struct PolygonResult: Sendable, Equatable {
        public let insideRing: Bool
        public let distanceToEdgeM: Double
        public let slackM: Double
        public let inside: Bool
    }

    /// A fix is inside a polygon geofence when it is in the closed `ring` (even-odd rule on an
    /// equirectangular projection around the mean vertex) or within the slack of its nearest edge.
    public static func polygon(
        ring: [Point], fix: Point, accuracyM: Double, factor: Double, maxSlackM: Double
    ) -> PolygonResult {
        let s = slack(accuracyM: accuracyM, factor: factor, maxSlackM: maxSlackM)
        let n = ring.count - 1
        guard n >= 1 else {
            return PolygonResult(insideRing: false, distanceToEdgeM: .infinity, slackM: s, inside: false)
        }
        let lat0 = ring[..<n].reduce(0) { $0 + $1.lat } / Double(n)
        let lng0 = ring[..<n].reduce(0) { $0 + $1.lng } / Double(n)
        let k = cos(rad(lat0))
        func project(_ p: Point) -> (x: Double, y: Double) {
            (earthRadiusM * rad(p.lng - lng0) * k, earthRadiusM * rad(p.lat - lat0))
        }
        let p = project(fix)
        var inside = false
        var edge = Double.infinity
        for i in 0..<n {
            let a = project(ring[i])
            let b = project(ring[i + 1])
            if (a.y > p.y) != (b.y > p.y) && p.x < (b.x - a.x) * (p.y - a.y) / (b.y - a.y) + a.x {
                inside.toggle()
            }
            edge = min(edge, segmentDistance(p, a, b))
        }
        return PolygonResult(insideRing: inside, distanceToEdgeM: edge, slackM: s, inside: inside || edge <= s)
    }

    private static func segmentDistance(
        _ p: (x: Double, y: Double), _ a: (x: Double, y: Double), _ b: (x: Double, y: Double)
    ) -> Double {
        let dx = b.x - a.x
        let dy = b.y - a.y
        if dx == 0 && dy == 0 { return hypot(p.x - a.x, p.y - a.y) }
        let t = max(0, min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / (dx * dx + dy * dy)))
        return hypot(p.x - (a.x + t * dx), p.y - (a.y + t * dy))
    }

    /// A fix with the monotonic time it was taken at.
    public struct TimedFix: Sendable, Equatable {
        public let point: Point
        public let tMs: Int64

        public init(point: Point, tMs: Int64) {
            self.point = point
            self.tMs = tMs
        }
    }

    public struct ManualCheckinResult: Sendable, Equatable {
        /// Nil when no fix falls in the lookback window.
        public let bestDistanceM: Double?
        public let allowed: Bool
    }

    /// The "I'm Here" fallback: allowed when the closest fix of the last `lookbackSeconds` is
    /// within `maxDistanceM` of the stop.
    public static func manualCheckin(
        stop: Point, fixes: [TimedFix], nowMs: Int64, maxDistanceM: Double, lookbackSeconds: Int
    ) -> ManualCheckinResult {
        let from = nowMs - Int64(lookbackSeconds) * 1000
        let best = fixes.filter { $0.tMs >= from && $0.tMs <= nowMs }.map { haversine(stop, $0.point) }.min()
        return ManualCheckinResult(bestDistanceM: best, allowed: best.map { $0 <= maxDistanceM } ?? false)
    }
}
