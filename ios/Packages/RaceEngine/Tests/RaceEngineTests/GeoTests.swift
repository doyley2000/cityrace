import Testing

@testable import RaceEngine

@Suite struct GeoTests {
    let vectors: JSONValue
    let tolerance: Double
    let factor: Double
    let maxSlack: Double

    init() throws {
        vectors = try Vectors.example("geofence-vectors.json")
        tolerance = try #require(vectors["tolerance_m"].double)
        factor = try #require(vectors["accuracy_slack_factor"].double)
        maxSlack = try #require(vectors["max_accuracy_slack_m"].double)
    }

    private func close(_ got: Double, _ want: JSONValue) -> Bool {
        guard let want = want.double else { return false }
        return abs(got - want) <= tolerance
    }

    @Test func earthRadiusIsTheSharedConstant() {
        #expect(vectors["earth_radius_m"].double == Geo.earthRadiusM)
    }

    @Test func circleVectors() {
        let cases = vectors["circle"].items
        #expect(cases.count >= 6)
        for v in cases {
            let fix = v["fix"]
            let want = v["expected"]
            let got = Geo.circle(
                centre: v["centre"].point, radiusM: v["radius_m"].double ?? .nan, fix: fix.point,
                accuracyM: fix["accuracy_m"].double ?? .nan, factor: factor, maxSlackM: maxSlack)
            #expect(close(got.distanceM, want["distance_m"]), "\(v["note"].string)")
            #expect(close(got.effectiveRadiusM, want["effective_radius_m"]), "\(v["note"].string)")
            #expect(got.inside == want["inside"].bool, "\(v["note"].string)")
        }
    }

    @Test func polygonVectors() {
        let cases = vectors["polygon"].items
        #expect(cases.count >= 4)
        for v in cases {
            let fix = v["fix"]
            let want = v["expected"]
            let got = Geo.polygon(
                ring: v["ring"].items.map(\.point), fix: fix.point, accuracyM: fix["accuracy_m"].double ?? .nan,
                factor: factor, maxSlackM: maxSlack)
            #expect(got.insideRing == want["inside_ring"].bool, "\(v["note"].string)")
            #expect(close(got.distanceToEdgeM, want["distance_to_edge_m"]), "\(v["note"].string)")
            #expect(close(got.slackM, want["slack_m"]), "\(v["note"].string)")
            #expect(got.inside == want["inside"].bool, "\(v["note"].string)")
        }
    }

    @Test func manualCheckinVectors() {
        let cases = vectors["manual_checkin"].items
        #expect(cases.count >= 4)
        for v in cases {
            let want = v["expected"]
            let fixes = v["fixes"].items.map { Geo.TimedFix(point: $0.point, tMs: Int64($0["t_ms"].double ?? 0)) }
            let got = Geo.manualCheckin(
                stop: v["stop"].point, fixes: fixes, nowMs: Int64(v["now_ms"].double ?? 0),
                maxDistanceM: v["max_distance_m"].double ?? .nan,
                lookbackSeconds: Int(v["lookback_seconds"].double ?? 0))
            if let best = got.bestDistanceM {
                #expect(close(best, want["best_distance_m"]), "\(v["note"].string)")
            } else {
                #expect(want["best_distance_m"] == .null, "\(v["note"].string)")
            }
            #expect(got.allowed == want["allowed"].bool, "\(v["note"].string)")
        }
    }

    @Test func degeneratePolygonsAreNeverInside() {
        let here = Point(lat: 40, lng: -73)
        #expect(!Geo.polygon(ring: [], fix: here, accuracyM: 5, factor: 0.5, maxSlackM: 40).inside)
        #expect(!Geo.polygon(ring: [here], fix: here, accuracyM: 5, factor: 0.5, maxSlackM: 40).inside)
        // A ring that is a single repeated point is a dot: only the slack can reach it.
        #expect(Geo.polygon(ring: [here, here], fix: here, accuracyM: 5, factor: 0.5, maxSlackM: 40).inside)
    }

    @Test func antipodesDoNotOverflow() {
        let half = Geo.haversine(Point(lat: 0, lng: 0), Point(lat: 0, lng: 180))
        #expect(abs(half - .pi * Geo.earthRadiusM) < 1)
    }
}
