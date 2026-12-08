package app.cityrace.engine

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.DynamicTest.dynamicTest
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.TestFactory

class AnswersTest {
    private val vectors = Vectors.example("answer-normalization-vectors.json")

    @TestFactory
    fun normalize(): List<DynamicTest> {
        val cases = vectors.objects("normalize")
        assertTrue(cases.size >= 25)
        return cases.mapIndexed { i, v ->
            dynamicTest("$i ${v["note"]}") {
                assertEquals(v.string("expected"), Answers.normalize(v.string("input"), v.bool("strip_articles")))
            }
        }
    }

    @TestFactory
    fun hash(): List<DynamicTest> = vectors.objects("hash").mapIndexed { i, v ->
        dynamicTest("$i ${v["answer"]}") {
            assertEquals(v.string("expected_sha256"), Answers.hash(v.string("salt"), v.string("answer"), v.bool("strip_articles")))
        }
    }

    @TestFactory
    fun numeric(): List<DynamicTest> = vectors.objects("numeric").mapIndexed { i, v ->
        dynamicTest("$i ${v["input"]}") {
            assertEquals(
                v.bool("expected_match"),
                Answers.numericMatch(v.string("input"), v.double("expected_value"), v.double("tolerance"))
            )
        }
    }

    @Test
    fun `whitespace of every kind separates words`() {
        assertEquals("a b c d e", Answers.normalize("a b c\u001Cd\u0085e", stripArticles = false))
        assertEquals("", Answers.normalize(" -— . ", stripArticles = true))
    }

    @Test
    fun `only one leading article is removed`() {
        assertEquals("the end", Answers.normalize("The The End"))
        assertEquals("an apple", Answers.normalize("An apple", stripArticles = false))
        assertEquals("a", Answers.normalize("a"))
    }

    @Test
    fun `characters outside the basic plane survive`() {
        assertEquals("🗽 liberty", Answers.normalize("🗽 Liberty!"))
    }

    /** Python, Go, Swift and Java must agree on Greek: a word-final capital sigma lowercases to "ς". */
    @Test
    fun `lowercase follows the final sigma rule`() {
        assertEquals("οδος", Answers.normalize("ΟΔΟΣ"))
        assertEquals("σας", Answers.normalize("ΣΑΣ."))
        assertEquals("σ", Answers.normalize("Σ"))
        assertEquals("οδος σοφιας", Answers.normalize("ΟΔΟΣ ΣΟΦΙΑΣ"))
        assertEquals("i\u0307stanbul", Answers.normalize("\u0130stanbul"))
        assertEquals("strasse ß", Answers.normalize("STRASSE ẞ"))
    }

    @Test
    fun `numbers in other scripts and shapes`() {
        assertEquals(42.0, Answers.numericValue("٤٢"))
        assertEquals(12.5, Answers.numericValue("１２.５"))
        assertEquals(-1000.0, Answers.numericValue(" -1,000. "))
        assertNull(Answers.numericValue("1.2.3"))
        assertNull(Answers.numericValue(""))
        assertNull(Answers.numericValue("+4"))
        assertFalse(Answers.numericMatch("4½", 4.0, 0.0))
    }
}
