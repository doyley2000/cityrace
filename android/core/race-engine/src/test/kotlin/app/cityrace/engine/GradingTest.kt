package app.cityrace.engine

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class GradingTest {
    private fun spec(vararg answers: String, tolerance: Double = 0.0, strip: Boolean? = null): AnswerSpec =
        AnswerSpec(answers.map { Answers.hash("salt", it, strip ?: true) }, "salt", strip, tolerance)

    private fun question(format: String, spec: AnswerSpec?): Challenge = Challenge(type = "question", answerFormat = format, answer = spec)

    @Test
    fun `free text is graded against the hashes`() {
        val ch = question("free_text", spec("Croton Aqueduct"))
        assertEquals(Grade.CORRECT, Grading.grade(ch, "the croton-aqueduct!"))
        assertEquals(Grade.WRONG, Grading.grade(ch, "erie canal"))
        assertEquals(Grade.WRONG, Grading.grade(ch, ""))
        assertEquals(Grade.WRONG, Grading.grade(question("free_text", null), "anything"))
        // An empty answer never matches, even if an accepted answer normalises to nothing.
        assertEquals(Grade.WRONG, Grading.grade(question("free_text", spec("?!")), "..."))
    }

    @Test
    fun `articles count when the map says so`() {
        val ch = question("free_text", spec("The Lake", strip = false))
        assertEquals(Grade.CORRECT, Grading.grade(ch, "the lake"))
        assertEquals(Grade.WRONG, Grading.grade(ch, "lake"))
    }

    @Test
    fun `multiple choice hashes the choice id`() {
        val ch = question("multiple_choice", spec("patience-fortitude"))
        assertEquals(Grade.CORRECT, Grading.grade(ch, choiceId = "patience-fortitude"))
        assertEquals(Grade.WRONG, Grading.grade(ch, choiceId = "truth-beauty"))
        assertEquals(Grade.WRONG, Grading.grade(ch, answerText = "patience-fortitude"))
    }

    @Test
    fun `numeric answers`() {
        val exact = question("numeric", spec("4", "four"))
        assertEquals(Grade.CORRECT, Grading.grade(exact, "4"))
        assertEquals(Grade.CORRECT, Grading.grade(exact, " 4.0 "))
        assertEquals(Grade.CORRECT, Grading.grade(exact, "04"))
        assertEquals(Grade.CORRECT, Grading.grade(exact, "Four"))
        assertEquals(Grade.WRONG, Grading.grade(exact, "5"))
        assertEquals(Grade.WRONG, Grading.grade(exact, "4.5"))
        assertEquals(Grade.WRONG, Grading.grade(exact, "five"))

        val close = question("numeric", spec("4", tolerance = 0.5))
        assertEquals(Grade.CORRECT, Grading.grade(close, "4"))
        assertEquals(Grade.PENDING, Grading.grade(close, "4.2"))
        assertEquals(Grade.PENDING, Grading.grade(close, "40"))
        assertEquals(Grade.WRONG, Grading.grade(close, "lots"))
    }

    @Test
    fun `photos pass and future types play their fallback`() {
        assertEquals(Grade.CORRECT, Grading.grade(Challenge(type = "photo")))
        assertEquals(Grade.WRONG, Grading.grade(Challenge(type = "hologram")))
        val future = Challenge(type = "hologram", fallback = question("free_text", spec("atlas")))
        assertEquals(Grade.CORRECT, Grading.grade(future, "Atlas"))
        val clue = Challenge(type = "clue_deduction", answer = spec("croton"))
        assertEquals(Grade.CORRECT, Grading.grade(clue, "Croton"))
    }

    /** Every plaintext answer of the seed map is accepted by the hashes in the example bundle built from it. */
    @Test
    fun `the example bundle accepts the seed map's answers`() {
        val bundle = MapDefinition.parse(Vectors.text("examples/nyc-midtown-to-the-park.bundle.json"))
        val seed = Json.parseToJsonElement(Vectors.text("../docs/seed-maps/nyc-midtown-to-the-park.json"))
        var graded = 0
        for (stop in seed.jsonObject.objects("stops")) {
            val challenge = stop.obj("challenge")
            val answers = challenge["answer"]?.jsonObject?.list("accepted_answers") ?: continue
            val played = bundle.stops.single { it.id == stop.string("id") }.challenge
            for (answer in answers.map { it.jsonPrimitive.content }) {
                val grade =
                    if (challenge["answer_format"]?.jsonPrimitive?.content == "multiple_choice") {
                        Grading.grade(played, choiceId = answer)
                    } else {
                        Grading.grade(played, answerText = answer)
                    }
                assertEquals(Grade.CORRECT, grade, "${stop.string("id")}: $answer")
                graded++
            }
            assertEquals(Grade.WRONG, Grading.grade(played, answerText = "definitely not it", choiceId = "definitely-not-it"))
        }
        assertTrue(graded >= 7, "graded only $graded answers")
    }
}
