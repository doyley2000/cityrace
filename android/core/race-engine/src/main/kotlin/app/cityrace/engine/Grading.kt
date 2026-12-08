package app.cityrace.engine

import kotlin.math.abs
import kotlin.math.floor

/** The client's verdict on a challenge attempt. */
enum class Grade {
    CORRECT,
    WRONG,

    /** Cannot be decided on the device; the server grades it on sync. */
    PENDING
}

/**
 * Offline grading against the salted hashes in a bundle. The server grades every attempt again
 * from the plaintext answers when it syncs, and its verdict wins.
 */
object Grading {
    /**
     * Grades [answerText] (free text, numeric, clue deduction) or [choiceId] (multiple choice).
     *
     * Photo challenges are accepted on capture. Numeric answers with a non-zero tolerance that do
     * not match a hash are [Grade.PENDING]: a hash cannot tell how close a number is. With zero
     * tolerance a whole number is also tried in its plain form, so "4.0" and "04" match "4".
     */
    fun grade(challenge: Challenge, answerText: String = "", choiceId: String = ""): Grade {
        val played = challenge.playable
        when (played.type) {
            Challenge.QUESTION, Challenge.CLUE_DEDUCTION -> Unit
            Challenge.PHOTO -> return Grade.CORRECT
            else -> return Grade.WRONG
        }
        val spec = played.answer ?: return Grade.WRONG
        val strip = spec.stripArticles ?: true

        fun accepted(answer: String): Boolean = Answers.hash(spec.salt, answer, strip) in spec.acceptedAnswerHashes

        if (played.answerFormat == "multiple_choice") {
            return if (choiceId.isNotEmpty() && accepted(choiceId)) Grade.CORRECT else Grade.WRONG
        }
        if (Answers.normalize(answerText, strip).isNotEmpty() && accepted(answerText)) return Grade.CORRECT
        if (played.answerFormat != "numeric") return Grade.WRONG
        val value = Answers.numericValue(answerText) ?: return Grade.WRONG
        if (spec.numericTolerance > 0) return Grade.PENDING
        val whole = value == floor(value) && abs(value) < 1e15
        return if (whole && accepted(value.toLong().toString())) Grade.CORRECT else Grade.WRONG
    }
}
