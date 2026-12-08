import Testing

@testable import LocationKit

private struct ScriptedSource: LocationSource {
    let script: [LocationFix]

    func fixes() -> AsyncStream<LocationFix> {
        AsyncStream { continuation in
            for fix in script { continuation.yield(fix) }
            continuation.finish()
        }
    }
}

@Test func aScriptedSourceReplaysItsFixes() async {
    let script = [
        LocationFix(lat: 40.75272, lng: -73.97722, accuracyM: 5, monotonicMs: 1_000),
        LocationFix(lat: 40.7531, lng: -73.9817, accuracyM: 12, speedMps: 1.4, monotonicMs: 61_000),
    ]
    var seen: [LocationFix] = []
    for await fix in ScriptedSource(script: script).fixes() { seen.append(fix) }
    #expect(seen == script)
}
