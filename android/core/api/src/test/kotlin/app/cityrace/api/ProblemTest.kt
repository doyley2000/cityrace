package app.cityrace.api

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class ProblemTest {
    @Test
    fun `decodes a problem and ignores fields it does not know`() {
        val body =
            """
            {"type":"about:blank","title":"Not Found","status":404,"code":"not_found",
             "instance":"/v1/races/x","request_id":"req-1","errors":[{"path":"/a"}]}
            """.trimIndent()
        val problem = CityRaceJson.decodeFromString<Problem>(body)
        assertEquals(404, problem.status)
        assertEquals("not_found", problem.code)
        assertEquals("req-1", problem.requestId)
        assertNull(problem.detail)
    }

    @Test
    fun `leaves absent optional fields out when encoding`() {
        val json = CityRaceJson.encodeToString(Problem.serializer(), Problem(title = "Conflict", status = 409, code = "conflict"))
        assertEquals("""{"title":"Conflict","status":409,"code":"conflict"}""", json)
    }
}
