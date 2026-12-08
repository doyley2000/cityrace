import Foundation

/// Answer normalisation and hashing, as defined once in `map-schema.json#/$defs/AnswerSpec`
/// (executable spec: `scripts/reference_impl.py`).
///
/// Bundles carry `hex(sha256(salt + normalize(answer)))`, never plaintext, so this must agree with
/// the server on every vector in `contracts/examples/answer-normalization-vectors.json`.
public enum Answers {
    private static let dashes = Set("-\u{2010}\u{2011}\u{2012}\u{2013}\u{2014}\u{2015}\u{2212}".unicodeScalars)
    private static let punctuation = Set(".,!?:;'\"`()\u{2018}\u{2019}\u{201C}\u{201D}".unicodeScalars)
    private static let articles = ["a ", "an ", "the "]

    /// Unicode White_Space plus the ASCII separators U+001C..U+001F, like Python's `\s`.
    private static func isSpace(_ scalar: Unicode.Scalar) -> Bool {
        scalar.properties.isWhitespace || (0x1C...0x1F).contains(scalar.value)
    }

    /// Full Unicode lowercase with the final sigma rule, the same on every platform.
    ///
    /// `String.lowercased()` maps each scalar on its own, so it would turn a word-final capital
    /// sigma into "σ" where Python, Go and Java produce "ς".
    static func lowercase(_ text: String) -> String {
        let scalars = Array(text.unicodeScalars)
        var out = String.UnicodeScalarView()
        for (i, scalar) in scalars.enumerated() {
            if scalar == "\u{03A3}" {
                out.append(isFinalSigma(scalars, at: i) ? "\u{03C2}" : "\u{03C3}")
            } else {
                out.append(contentsOf: scalar.properties.lowercaseMapping.unicodeScalars)
            }
        }
        return String(out)
    }

    /// Unicode `Final_Sigma`: preceded by a cased letter and not followed by one, skipping
    /// case-ignorable characters on both sides.
    private static func isFinalSigma(_ scalars: [Unicode.Scalar], at index: Int) -> Bool {
        func casedNeighbour(_ indices: some Sequence<Int>) -> Bool {
            for i in indices {
                let properties = scalars[i].properties
                if properties.isCaseIgnorable { continue }
                return properties.isCased
            }
            return false
        }
        return casedNeighbour((0..<index).reversed()) && !casedNeighbour((index + 1)..<scalars.count)
    }

    /// NFKC, full lowercase, dashes to spaces, punctuation removed, whitespace collapsed and
    /// trimmed; with `stripArticles`, one leading "a ", "an " or "the " is removed.
    public static func normalize(_ answer: String, stripArticles: Bool = true) -> String {
        let text = lowercase(answer.precomposedStringWithCompatibilityMapping)
        var out = String.UnicodeScalarView()
        var space = false  // a pending single space between words
        for scalar in text.unicodeScalars {
            if dashes.contains(scalar) || isSpace(scalar) {
                space = !out.isEmpty
            } else if !punctuation.contains(scalar) {
                if space {
                    out.append(" ")
                    space = false
                }
                out.append(scalar)
            }
        }
        let result = String(out)
        if stripArticles, let article = articles.first(where: { result.hasPrefix($0) }) {
            return String(result.unicodeScalars.dropFirst(article.unicodeScalars.count))
        }
        return result
    }

    /// `hex(sha256(utf8(salt + normalize(answer))))`, the form answers take in a bundle.
    public static func hash(salt: String, answer: String, stripArticles: Bool = true) -> String {
        sha256Hex(Array((salt + normalize(answer, stripArticles: stripArticles)).utf8))
    }

    /// The number a racer typed, or nil when it is not one.
    ///
    /// Numeric answers do not go through ``normalize(_:stripArticles:)`` (it would delete the
    /// decimal point): NFKC, whitespace and thousands commas removed, one trailing "." dropped,
    /// then `-?digits(.digits)?`. Any Unicode decimal digit counts.
    public static func numericValue(_ given: String) -> Double? {
        var text = ""
        for scalar in given.precomposedStringWithCompatibilityMapping.unicodeScalars {
            if isSpace(scalar) || scalar == "," { continue }
            if scalar.properties.numericType == .decimal, let digit = scalar.properties.numericValue {
                text += String(Int(digit))
            } else {
                text.unicodeScalars.append(scalar)
            }
        }
        if text.hasSuffix(".") { text.removeLast() }
        var rest = Substring(text)
        if rest.hasPrefix("-") { rest = rest.dropFirst() }
        let parts = rest.split(separator: ".", omittingEmptySubsequences: false)
        let allDigits = { (part: Substring) in !part.isEmpty && part.utf8.allSatisfy { (0x30...0x39).contains($0) } }
        guard parts.count == 1 || parts.count == 2, parts.allSatisfy(allDigits) else { return nil }
        return Double(text)
    }

    /// Whether `given` is a number within `tolerance` of `expected`.
    public static func numericMatch(_ given: String, expected: Double, tolerance: Double) -> Bool {
        guard let value = numericValue(given) else { return false }
        return abs(value - expected) <= tolerance + 1e-9
    }
}
