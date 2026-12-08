/// The client's verdict on a challenge attempt.
public enum Grade: Sendable, Equatable {
    case correct
    case wrong
    /// Cannot be decided on the device; the server grades it on sync.
    case pending
}

/// Offline grading against the salted hashes in a bundle. The server grades every attempt again
/// from the plaintext answers when it syncs, and its verdict wins.
public enum Grading {
    /// Grades `answerText` (free text, numeric, clue deduction) or `choiceID` (multiple choice).
    ///
    /// Photo challenges are accepted on capture. Numeric answers with a non-zero tolerance that do
    /// not match a hash are ``Grade/pending``: a hash cannot tell how close a number is. With zero
    /// tolerance a whole number is also tried in its plain form, so "4.0" and "04" match "4".
    public static func grade(_ challenge: Challenge, answerText: String = "", choiceID: String = "") -> Grade {
        let played = challenge.playable
        switch played.type {
        case Challenge.question, Challenge.clueDeduction: break
        case Challenge.photo: return .correct
        default: return .wrong
        }
        guard let spec = played.answer else { return .wrong }
        let strip = spec.stripArticles ?? true
        func accepted(_ answer: String) -> Bool {
            spec.acceptedAnswerHashes.contains(Answers.hash(salt: spec.salt, answer: answer, stripArticles: strip))
        }
        if played.answerFormat == "multiple_choice" {
            return !choiceID.isEmpty && accepted(choiceID) ? .correct : .wrong
        }
        if !Answers.normalize(answerText, stripArticles: strip).isEmpty && accepted(answerText) { return .correct }
        if played.answerFormat != "numeric" { return .wrong }
        guard let value = Answers.numericValue(answerText) else { return .wrong }
        if spec.numericTolerance > 0 { return .pending }
        let whole = value == value.rounded(.down) && abs(value) < 1e15
        return whole && accepted(String(Int64(value))) ? .correct : .wrong
    }
}
