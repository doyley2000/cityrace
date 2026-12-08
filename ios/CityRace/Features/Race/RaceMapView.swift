import AppFlow
import MapKit
import RaceEngine
import SwiftUI

/// The race on a map: the stops the racer may know about, the racer, and the teammates who share
/// their position. It only draws; what is on it is decided in `AppFlow` (`RaceDisplay.pins`, `RaceMap`).
struct RaceMapView: View {
    let pins: [StopPin]
    let teammates: [TeammatePin]

    /// `.automatic` frames everything on the map until the racer moves the map themselves.
    @State private var camera: MapCameraPosition = .automatic

    var body: some View {
        Map(position: $camera) {
            UserAnnotation()
            // Where the stop in play unlocks.
            ForEach(pins.filter { $0.current && $0.radiusM > 0 }) { pin in
                MapCircle(center: Self.coordinate(pin.lat, pin.lng), radius: pin.radiusM)
                    .foregroundStyle(Color.accentColor.opacity(0.15))
                    .stroke(Color.accentColor, lineWidth: 1)
            }
            ForEach(pins) { pin in
                Marker(pin.title, systemImage: Self.symbol(pin), coordinate: Self.coordinate(pin.lat, pin.lng))
                    .tint(Self.tint(pin))
            }
            ForEach(teammates) { mate in
                Annotation(mate.name, coordinate: Self.coordinate(mate.lat, mate.lng)) {
                    Text(mate.initial)
                        .font(.caption.bold())
                        .foregroundStyle(.white)
                        .frame(width: 28, height: 28)
                        .background(Circle().fill(Color.indigo))
                        .overlay(Circle().stroke(.white, lineWidth: 2))
                        .opacity(mate.faded ? 0.45 : 1)
                }
            }
        }
        .mapControls {
            MapUserLocationButton()
            MapCompass()
            MapScaleView()
        }
        .frame(height: 260)
        .clipShape(RoundedRectangle(cornerRadius: 12))
        // A new stop in play: frame the whole race again, wherever the racer had moved the map to.
        .onChange(of: pins.first(where: \.current)?.id) {
            camera = .automatic
        }
        .accessibilityLabel("Map of the race")
    }

    private static func coordinate(_ lat: Double, _ lng: Double) -> CLLocationCoordinate2D {
        CLLocationCoordinate2D(latitude: lat, longitude: lng)
    }

    private static func symbol(_ pin: StopPin) -> String {
        switch pin.state {
        case .completed: "checkmark"
        case .skipped: "forward.fill"
        case .unlocked: "questionmark"
        case .visible, .locked: "flag.fill"
        }
    }

    private static func tint(_ pin: StopPin) -> Color {
        switch pin.state {
        case .completed: .green
        case .skipped: .gray
        case .locked: .gray.opacity(0.6)  // still to come: greyed
        case .unlocked, .visible: pin.current ? .accentColor : .orange
        }
    }
}
