import Testing

@testable import RaceEngine

@Suite struct AnswersTests {
    let vectors: JSONValue

    init() throws {
        vectors = try Vectors.example("answer-normalization-vectors.json")
    }

    @Test func normalizeVectors() {
        let cases = vectors["normalize"].items
        #expect(cases.count >= 25)
        for v in cases {
            let got = Answers.normalize(v["input"].string, stripArticles: v["strip_articles"].bool)
            #expect(got == v["expected"].string, "\(v["note"].string)")
        }
    }

    @Test func hashVectors() {
        let cases = vectors["hash"].items
        #expect(cases.count >= 5)
        for v in cases {
            let got = Answers.hash(
                salt: v["salt"].string, answer: v["answer"].string, stripArticles: v["strip_articles"].bool)
            #expect(got == v["expected_sha256"].string, "\(v["answer"].string)")
        }
    }

    @Test func numericVectors() {
        let cases = vectors["numeric"].items
        #expect(cases.count >= 9)
        for v in cases {
            let got = Answers.numericMatch(
                v["input"].string, expected: v["expected_value"].double ?? .nan, tolerance: v["tolerance"].double ?? 0)
            #expect(got == v["expected_match"].bool, "\(v["input"].string)")
        }
    }

    @Test func sha256MatchesTheStandardTestVectors() {
        #expect(sha256Hex([]) == "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
        #expect(sha256Hex(Array("abc".utf8)) == "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
        // 56 bytes: the padding spills into a second block.
        let twoBlocks = "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq"
        #expect(
            sha256Hex(Array(twoBlocks.utf8)) == "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1")
        let million = [UInt8](repeating: 0x61, count: 1_000_000)
        #expect(sha256Hex(million) == "cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0")
    }

    @Test func whitespaceOfEveryKindSeparatesWords() {
        #expect(Answers.normalize("a\u{00A0}b\u{2003}c\u{001C}d\u{0085}e", stripArticles: false) == "a b c d e")
        #expect(Answers.normalize(" -\u{2014} . ") == "")
    }

    @Test func onlyOneLeadingArticleIsRemoved() {
        #expect(Answers.normalize("The The End") == "the end")
        #expect(Answers.normalize("An apple", stripArticles: false) == "an apple")
        #expect(Answers.normalize("a") == "a")
    }

    @Test func charactersOutsideTheBasicPlaneSurvive() {
        #expect(Answers.normalize("\u{1F5FD} Liberty!") == "\u{1F5FD} liberty")
    }

    /// Python, Go and Java lowercase a word-final capital sigma to "ς"; Swift's `lowercased()` does not.
    @Test func lowercaseFollowsTheFinalSigmaRule() {
        #expect(Answers.normalize("ΟΔΟΣ") == "οδος")
        #expect(Answers.normalize("ΣΑΣ.") == "σας")
        #expect(Answers.normalize("Σ") == "σ")
        #expect(Answers.normalize("ΟΔΟΣ ΣΟΦΙΑΣ") == "οδος σοφιας")
        #expect(Answers.normalize("İstanbul") == "i\u{0307}stanbul")
        #expect(Answers.normalize("STRASSE ẞ") == "strasse ß")
    }

    @Test func numbersInOtherScriptsAndShapes() {
        #expect(Answers.numericValue("\u{0664}\u{0662}") == 42)
        #expect(Answers.numericValue("\u{FF11}\u{FF12}.\u{FF15}") == 12.5)
        #expect(Answers.numericValue(" -1,000. ") == -1000)
        #expect(Answers.numericValue("1.2.3") == nil)
        #expect(Answers.numericValue("") == nil)
        #expect(Answers.numericValue("+4") == nil)
        #expect(Answers.numericValue("-") == nil)
        #expect(Answers.numericValue(".5") == nil)
        #expect(Answers.numericValue("0x10") == nil)
        #expect(Answers.numericValue("1e3") == nil)
        #expect(!Answers.numericMatch("4\u{00BD}", expected: 4, tolerance: 0))
    }
}
