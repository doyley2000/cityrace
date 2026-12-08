package app.cityrace.engine

import java.security.MessageDigest
import java.text.Normalizer
import java.util.Locale
import kotlin.math.abs

/**
 * Answer normalisation and hashing, as defined once in `map-schema.json#/$defs/AnswerSpec`
 * (executable spec: `scripts/reference_impl.py`). Bundles carry `hex(sha256(salt + normalize(answer)))`,
 * never plaintext, so this must agree with the server on every vector in
 * `contracts/examples/answer-normalization-vectors.json`.
 */
object Answers {
    private val dashes = codePoints("-‐‑‒–—―−")
    private val punctuation = codePoints(".,!?:;'\"`()‘’“”")
    private val articles = listOf("a ", "an ", "the ")
    private val numeric = Regex("-?[0-9]+(\\.[0-9]+)?")

    private fun codePoints(s: String): Set<Int> = s.codePoints().toArray().toSet()

    // Unicode White_Space plus the ASCII separators U+001C..U+001F, like Python's \s.
    private fun isSpace(cp: Int): Boolean = Character.isWhitespace(cp) || Character.isSpaceChar(cp) || cp == 0x85

    /**
     * NFKC, full lowercase, dashes to spaces, punctuation removed, whitespace collapsed and trimmed;
     * with [stripArticles], one leading "a ", "an " or "the " is removed.
     */
    fun normalize(answer: String, stripArticles: Boolean = true): String {
        val text = Normalizer.normalize(answer, Normalizer.Form.NFKC).lowercase(Locale.ROOT)
        val out = StringBuilder()
        var space = false // a pending single space between words
        var i = 0
        while (i < text.length) {
            val cp = text.codePointAt(i)
            i += Character.charCount(cp)
            when {
                cp in dashes || isSpace(cp) -> space = out.isNotEmpty()

                cp in punctuation -> Unit

                else -> {
                    if (space) {
                        out.append(' ')
                        space = false
                    }
                    out.appendCodePoint(cp)
                }
            }
        }
        val result = out.toString()
        if (stripArticles) {
            articles.firstOrNull { result.startsWith(it) }?.let { return result.substring(it.length) }
        }
        return result
    }

    /** `hex(sha256(utf8(salt + normalize(answer))))`, the form answers take in a bundle. */
    fun hash(salt: String, answer: String, stripArticles: Boolean = true): String {
        val digest = MessageDigest.getInstance("SHA-256").digest((salt + normalize(answer, stripArticles)).toByteArray(Charsets.UTF_8))
        return digest.joinToString("") { "%02x".format(it) }
    }

    /**
     * The number a racer typed, or null when it is not one. Numeric answers do not go through
     * [normalize] (it would delete the decimal point): NFKC, whitespace and thousands commas
     * removed, one trailing "." dropped, then `-?digits(.digits)?`. Any Unicode decimal digit counts.
     */
    fun numericValue(given: String): Double? {
        val text = Normalizer.normalize(given, Normalizer.Form.NFKC)
        val out = StringBuilder()
        var i = 0
        while (i < text.length) {
            val cp = text.codePointAt(i)
            i += Character.charCount(cp)
            when {
                isSpace(cp) || cp == ','.code -> Unit
                Character.isDigit(cp) -> out.append(Character.digit(cp, 10))
                else -> out.appendCodePoint(cp)
            }
        }
        val s = out.toString().removeSuffix(".")
        return if (numeric.matches(s)) s.toDoubleOrNull() else null
    }

    /** Whether [given] is a number within [tolerance] of [expected]. */
    fun numericMatch(given: String, expected: Double, tolerance: Double): Boolean {
        val value = numericValue(given) ?: return false
        return abs(value - expected) <= tolerance + 1e-9
    }
}
