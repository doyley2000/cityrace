/// One position fix.
public struct LocationFix: Sendable, Equatable {
    public let lat: Double
    public let lng: Double
    /// Horizontal accuracy radius in meters.
    public let accuracyM: Double
    /// Meters per second, when the device reports it.
    public let speedMps: Double?
    /// Milliseconds on the device's monotonic clock since the race started (ADR-0003).
    public let monotonicMs: Int64

    public init(lat: Double, lng: Double, accuracyM: Double, speedMps: Double? = nil, monotonicMs: Int64) {
        self.lat = lat
        self.lng = lng
        self.accuracyM = accuracyM
        self.speedMps = speedMps
        self.monotonicMs = monotonicMs
    }
}

/// Where position fixes come from. The app codes against this so race logic can be tested with a
/// scripted source; the CoreLocation and CoreMotion implementation arrives in I5.
public protocol LocationSource: Sendable {
    /// Fixes while a race is running. The stream ends when the consumer stops iterating.
    func fixes() -> AsyncStream<LocationFix>
}
