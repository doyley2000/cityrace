import Foundation
import Testing

@testable import CityRaceAPI

private let at = Date(timeIntervalSince1970: 1_796_731_200)  // 2026-12-08T12:00:00Z
private let frameID = "0193a5b0-0000-7000-8000-000000000001"

/// An example frame of `contracts/examples/realtime`, found from this source file.
private func example(_ name: String) throws -> String {
    var url = URL(fileURLWithPath: #filePath)
    for _ in 0..<6 { url.deleteLastPathComponent() }
    url = url.appendingPathComponent("contracts/examples/realtime").appendingPathComponent(name)
    return String(decoding: try Data(contentsOf: url), as: UTF8.self)
}

private func server(_ type: String, _ payload: String, seq: Int? = nil) -> String {
    let sequence = seq.map { "\"seq\":\($0)," } ?? ""
    return
        #"{"v":1,"type":"\#(type)","id":"\#(frameID)","ts":"2026-12-08T12:00:00Z",\#(sequence)"payload":\#(payload)}"#
}

@Test func theContractsSnapshotExampleGivesEachTeammatesPresenceAndPin() throws {
    let frame = try #require(RealtimeCodec.decode(try example("04-pin-snapshot.json")))
    #expect(frame.seq == 41)
    guard case .snapshot(let members) = frame.event else {
        Issue.record("expected a snapshot, got \(frame.event)")
        return
    }
    #expect(members.map(\.displayName) == ["Chris", "Sam"])
    #expect(members.map(\.presence) == ["online", "offline"])
    #expect(members[0].pin?.lat == 40.75298)
    #expect(members[1].pin == nil)
}

@Test func teamEventsOnlySayThatTheRaceChangedBecauseSyncIsTheSourceOfTruth() throws {
    let progress = RealtimeCodec.decode(try example("03-team-checkin-progress.json"))
    #expect(progress == RealtimeFrame(seq: 42, event: .raceChanged(type: "team.checkin_progress")))
    let state = server(
        "race.state", #"{"race_id":"r","status":"finished","completed_stop_ids":[],"penalty_seconds":0}"#, seq: 7)
    #expect(RealtimeCodec.decode(state) == RealtimeFrame(seq: 7, event: .raceChanged(type: "race.state")))
}

@Test func theServersOwnFramesAreReadTheWayItWritesThem() {
    let welcome = server(
        "session.welcome",
        #"{"race_id":"r","team_id":null,"user_id":"u","server_time":"2026-12-08T12:00:00Z","#
            + #""heartbeat_interval_seconds":25,"pin_min_interval_seconds":5,"seq":3,"replay":"none"}"#
    )
    #expect(RealtimeCodec.decode(welcome)?.event == .welcome(heartbeatSeconds: 25, pinMinIntervalSeconds: 5))
    let moved = server(
        "pin.updated",
        #"{"user_id":"u2","pin":{"lat":40.7,"lng":-73.9,"accuracy_m":12,"captured_at":"2026-12-08T12:00:00Z"}}"#)
    let pin = Pin(lat: 40.7, lng: -73.9, accuracyM: 12, capturedAt: at)
    #expect(RealtimeCodec.decode(moved)?.event == .pinUpdated(userID: "u2", pin: pin))
    let gone = server(
        "member.presence", #"{"user_id":"u2","presence":"offline","last_seen_at":"2026-12-08T12:00:00Z"}"#)
    #expect(RealtimeCodec.decode(gone)?.event == .presence(userID: "u2", presence: "offline"))
    let notice = server(
        "movement.notice", #"{"user_id":"u2","activity":"cycling","action":"time_penalty","penalty_seconds":300}"#)
    #expect(
        RealtimeCodec.decode(notice)?.event
            == .movementNotice(userID: "u2", activity: "cycling", action: "time_penalty", penaltySeconds: 300))
    let error = server("error", #"{"code":"rate_limited","message":"too fast","retryable":true}"#)
    #expect(RealtimeCodec.decode(error)?.event == .failure(code: "rate_limited", message: "too fast"))
}

@Test func framesThisBuildDoesNotKnowAreIgnored() {
    #expect(RealtimeCodec.decode(server("team.cheer", #"{"emoji":"tada"}"#)) == nil)
    #expect(RealtimeCodec.decode(server("pong", #"{"server_time":"2026-12-08T12:00:00Z"}"#)) == nil)
    #expect(RealtimeCodec.decode("not json") == nil)
    #expect(RealtimeCodec.decode(#"{"v":1,"type":"pin.updated","payload":{"user_id":"u2"}}"#) == nil)
}

@Test func whatTheAppSendsHasTheShapeOfTheContractsExamples() throws {
    let device = DeviceInfo(deviceID: "0193a5b0-0000-7000-8000-00000000d0d0", platform: "ios", appVersion: "1.0")
    let hello = RealtimeCodec.hello(id: frameID, at: at, raceID: "race-1", lastSeq: 41, device: device)
    #expect(
        hello
            == #"{"id":"\#(frameID)","payload":{"client":{"app_version":"1.0","#
            + #""device_id":"0193a5b0-0000-7000-8000-00000000d0d0","platform":"ios"},"last_seq":41,"race_id":"race-1"},"#
            + #""ts":"2026-12-08T12:00:00Z","type":"session.hello","v":1}"#
    )
    func keys(_ text: String) throws -> Set<String> {
        let object = try #require(try JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any])
        return Set(object.keys)
    }
    #expect(try keys(example("01-session-hello.json")) == keys(hello))
    #expect(
        !RealtimeCodec.hello(id: frameID, at: at, raceID: "race-1", lastSeq: nil, device: device).contains("last_seq"))

    let pin = Pin(lat: 40.75301, lng: -73.98155, accuracyM: 22.5, speedMps: 1.3, capturedAt: at)
    #expect(
        RealtimeCodec.pinUpdate(id: frameID, at: at, pin: pin)
            == #"{"id":"\#(frameID)","payload":{"accuracy_m":22.5,"captured_at":"2026-12-08T12:00:00Z","lat":40.75301,"#
            + #""lng":-73.98155,"speed_mps":1.3},"ts":"2026-12-08T12:00:00Z","type":"pin.update","v":1}"#
    )
    #expect(
        RealtimeCodec.ping(id: frameID, at: at)
            == #"{"id":"\#(frameID)","payload":{},"ts":"2026-12-08T12:00:00Z","type":"ping","v":1}"#)
    #expect(
        RealtimeCodec.pinPause(id: frameID, at: at, paused: true)
            == #"{"id":"\#(frameID)","payload":{"paused":true},"ts":"2026-12-08T12:00:00Z","type":"pin.pause","v":1}"#)
}
