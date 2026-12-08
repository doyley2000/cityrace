import Foundation
import Testing

@testable import CityRaceAPI

@Test func decodesAProblemAndIgnoresUnknownFields() throws {
    let body = """
        {"type":"https://cityrace.app/problems/not-found","title":"Not found","status":404,"code":"not_found",
         "request_id":"req-1","something_new":true}
        """
    let problem = try CityRaceJSON.decoder().decode(Problem.self, from: Data(body.utf8))
    #expect(problem.code == "not_found")
    #expect(problem.status == 404)
    #expect(problem.requestID == "req-1")
    #expect(problem.detail == nil)
}

@Test func typeDefaultsToAboutBlank() throws {
    let body = #"{"title":"Conflict","status":409,"code":"conflict"}"#
    let problem = try CityRaceJSON.decoder().decode(Problem.self, from: Data(body.utf8))
    #expect(problem.type == "about:blank")
}

@Test func aProblemWithoutACodeIsRejected() {
    let body = #"{"title":"Conflict","status":409}"#
    #expect(throws: DecodingError.self) {
        try CityRaceJSON.decoder().decode(Problem.self, from: Data(body.utf8))
    }
}
