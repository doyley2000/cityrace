import Foundation
import Testing

@testable import OfflineStore

@Test func outboxEventsAreIdentifiedByTheirEventID() {
    let id = UUID()
    let event = OutboxEvent(id: id, raceID: UUID(), monotonicMs: 1_500, payload: Data("{}".utf8))
    #expect(event.id == id)
    #expect(event == event)
}
