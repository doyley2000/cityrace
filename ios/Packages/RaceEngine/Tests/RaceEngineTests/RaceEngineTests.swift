import Testing

@testable import RaceEngine

@Test func schemaVersion() {
    #expect(RaceEngineInfo.schemaMajorVersion == 1)
}
