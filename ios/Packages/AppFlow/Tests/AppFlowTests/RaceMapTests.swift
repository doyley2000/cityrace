import CityRaceAPI
import Foundation
import RaceEngine
import Testing

@testable import AppFlow

@Test func theMapShowsOnlyStopsThatAreNoLongerLocked() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    var view = await session.display
    #expect(view.pins.map(\.id) == ["grand-central-clock"])
    let first = try #require(view.pins.first)
    #expect(first.title == "The Information Booth Clock")
    #expect(first.lat == 40.75272)
    #expect(first.lng == -73.97722)
    #expect(first.state == .visible)
    #expect(first.current)
    #expect(first.radiusM > 0)

    try await harness.arrive(session, harness.clockStop)
    view = try await session.answer(text: "four")
    // The stop that is done stays on the map; the next one appears; the rest stay hidden.
    #expect(view.pins.map(\.state) == [.completed, .visible])
    #expect(view.pins.map(\.current) == [false, true])
    #expect(view.pins[1].title == "The Library Lions")
}

@Test func teammatesOnTheMapAreThoseWhoShareAPosition() {
    let now = Date(timeIntervalSince1970: 1_800_000_000)
    func pin(_ age: TimeInterval) -> Pin {
        Pin(lat: 40.7531, lng: -73.9817, accuracyM: 10, capturedAt: now.addingTimeInterval(-age))
    }
    var team = TeamDisplay()
    team.teammates = [
        Teammate(userID: "sam", name: "sam", presence: "online", pin: pin(20)),
        Teammate(userID: "ola", name: " Ola", presence: "online", pin: pin(300)),
        Teammate(userID: "kim", name: "Kim", presence: "offline", pin: pin(30)),
        Teammate(userID: "lee", name: "Lee", presence: "paused", pin: pin(30)),
        Teammate(userID: "ada", name: "Ada", presence: "online"),
        Teammate(userID: "anon", name: "", presence: "stale", pin: pin(10)),
    ]
    let pins = RaceMap.teammates(team, now: now)
    #expect(pins.map(\.id) == ["sam", "ola", "kim", "anon"])
    #expect(pins.map(\.initial) == ["S", "O", "K", "?"])
    #expect(pins.map(\.faded) == [false, true, true, true])
    #expect(pins[0].lat == 40.7531)
    #expect(pins[0].lng == -73.9817)
}
