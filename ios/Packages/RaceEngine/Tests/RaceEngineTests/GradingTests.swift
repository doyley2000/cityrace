import Foundation
import Testing

@testable import RaceEngine

@Suite struct GradingTests {
    private func spec(_ answers: String..., tolerance: Double = 0, strip: Bool? = nil) -> AnswerSpec {
        AnswerSpec(
            acceptedAnswerHashes: answers.map { Answers.hash(salt: "salt", answer: $0, stripArticles: strip ?? true) },
            salt: "salt", stripArticles: strip, numericTolerance: tolerance)
    }

    private func question(_ format: String, _ spec: AnswerSpec?) -> Challenge {
        Challenge(type: "question", answerFormat: format, answer: spec)
    }

    @Test func freeTextIsGradedAgainstTheHashes() {
        let challenge = question("free_text", spec("Croton Aqueduct"))
        #expect(Grading.grade(challenge, answerText: "the croton-aqueduct!") == .correct)
        #expect(Grading.grade(challenge, answerText: "erie canal") == .wrong)
        #expect(Grading.grade(challenge, answerText: "") == .wrong)
        #expect(Grading.grade(question("free_text", nil), answerText: "anything") == .wrong)
        // An empty answer never matches, even if an accepted answer normalises to nothing.
        #expect(Grading.grade(question("free_text", spec("?!")), answerText: "...") == .wrong)
    }

    @Test func articlesCountWhenTheMapSaysSo() {
        let challenge = question("free_text", spec("The Lake", strip: false))
        #expect(Grading.grade(challenge, answerText: "the lake") == .correct)
        #expect(Grading.grade(challenge, answerText: "lake") == .wrong)
    }

    @Test func multipleChoiceHashesTheChoiceID() {
        let challenge = question("multiple_choice", spec("patience-fortitude"))
        #expect(Grading.grade(challenge, choiceID: "patience-fortitude") == .correct)
        #expect(Grading.grade(challenge, choiceID: "truth-beauty") == .wrong)
        #expect(Grading.grade(challenge, answerText: "patience-fortitude") == .wrong)
    }

    @Test func numericAnswers() {
        let exact = question("numeric", spec("4", "four"))
        #expect(Grading.grade(exact, answerText: "4") == .correct)
        #expect(Grading.grade(exact, answerText: " 4.0 ") == .correct)
        #expect(Grading.grade(exact, answerText: "04") == .correct)
        #expect(Grading.grade(exact, answerText: "Four") == .correct)
        #expect(Grading.grade(exact, answerText: "5") == .wrong)
        #expect(Grading.grade(exact, answerText: "4.5") == .wrong)
        #expect(Grading.grade(exact, answerText: "five") == .wrong)

        let close = question("numeric", spec("4", tolerance: 0.5))
        #expect(Grading.grade(close, answerText: "4") == .correct)
        #expect(Grading.grade(close, answerText: "4.2") == .pending)
        #expect(Grading.grade(close, answerText: "40") == .pending)
        #expect(Grading.grade(close, answerText: "lots") == .wrong)
    }

    @Test func photosPassAndFutureTypesPlayTheirFallback() {
        #expect(Grading.grade(Challenge(type: "photo")) == .correct)
        #expect(Grading.grade(Challenge(type: "hologram")) == .wrong)
        let future = Challenge(type: "hologram", fallback: question("free_text", spec("atlas")))
        #expect(Grading.grade(future, answerText: "Atlas") == .correct)
        let clue = Challenge(type: "clue_deduction", answer: spec("croton"))
        #expect(Grading.grade(clue, answerText: "Croton") == .correct)
    }

    /// Every plaintext answer of the seed map is accepted by the hashes in the example bundle built from it.
    @Test func theExampleBundleAcceptsTheSeedMapsAnswers() throws {
        let bundle = try MapDefinition.parse(Vectors.data("contracts/examples/nyc-midtown-to-the-park.bundle.json"))
        let seed = try JSONDecoder().decode(
            JSONValue.self, from: Vectors.data("docs/seed-maps/nyc-midtown-to-the-park.json"))
        var graded = 0
        for stop in seed["stops"].items {
            let challenge = stop["challenge"]
            let answers = challenge["answer"]["accepted_answers"].items.map(\.string)
            if answers.isEmpty { continue }
            let played = try #require(bundle.stops.first { $0.id == stop["id"].string }).challenge
            for answer in answers {
                let grade =
                    challenge["answer_format"].string == "multiple_choice"
                    ? Grading.grade(played, choiceID: answer) : Grading.grade(played, answerText: answer)
                #expect(grade == .correct, "\(stop["id"].string): \(answer)")
                graded += 1
            }
            #expect(Grading.grade(played, answerText: "definitely not it", choiceID: "definitely-not-it") == .wrong)
        }
        #expect(graded >= 7)
    }
}
