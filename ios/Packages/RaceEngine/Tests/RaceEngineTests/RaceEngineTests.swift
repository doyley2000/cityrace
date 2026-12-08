import Testing

@testable import RaceEngine

@Test func schemaVersion() {
    #expect(RaceEngine.schemaMajorVersion == 1)
}
