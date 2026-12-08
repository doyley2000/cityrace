package app.cityrace.android.race

import app.cityrace.engine.StopState
import app.cityrace.offline.MotionSegment
import java.io.File
import java.time.Instant
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * Plays the seed map's bundle (`contracts/examples/nyc-midtown-to-the-park.bundle.json`): four
 * stops in a line, a numeric question, a multiple choice, a photo and a clue deduction.
 */
class RaceSessionTest {
    private val document = File(
        System.getProperty("cityrace.contracts") ?: "../../contracts",
        "examples/nyc-midtown-to-the-park.bundle.json"
    ).readText()
    private val outbox = MemoryOutbox()
    private val crumbs = MemoryBreadcrumbs()
    private val motion = MemoryMotion()
    private val states = MemoryRaceStates()
    private var now = 0L
    private var ids = 0

    private val clock = at(40.75272, -73.97722)
    private val lions = at(40.7531, -73.9817)
    private val atlas = at(40.75898, -73.97738)
    private val angel = at(40.77396, -73.97085)

    private fun at(lat: Double, lng: Double) = Position(lat, lng, 8.0, Instant.parse("2026-12-08T12:00:00Z"))

    private fun open(users: List<String> = listOf("me")): RaceSession = runBlocking {
        RaceSession.open(
            raceId = "race-1",
            me = "me",
            users = users,
            document = document,
            stores = RaceStores(outbox, states, crumbs, motion),
            clock = { now },
            wallClock = { Instant.parse("2026-12-08T12:00:00Z").plusMillis(now) },
            newId = { "event-${++ids}" }
        )
    }

    /** Stands at [position] long enough for the dwell time of every stop. */
    private fun RaceSession.arrive(position: Position) = runBlocking {
        onPosition(position)
        now += 6_000
        onPosition(position)
    }

    private fun payload(index: Int): JsonObject = Json.parseToJsonElement(outbox.events[index].payload).jsonObject

    private fun JsonObject.text(key: String): String = getValue(key).jsonPrimitive.content

    private val RaceSession.view: RaceView get() = state.value

    @Test
    fun `a fresh race shows the way to the first stop and nothing else`() {
        val view = open().view
        assertEquals("Midtown to the Park", view.title)
        assertEquals(listOf(StopState.VISIBLE, StopState.LOCKED, StopState.LOCKED, StopState.LOCKED), view.stops.map { it.state })
        val current = view.current!!
        assertEquals("The Information Booth Clock", current.title)
        assertTrue(current.clue!!.startsWith("Start where a million commuters"))
        assertFalse(current.unlocked)
        assertNull(current.challenge)
        assertNull(current.distanceM)
        assertEquals(600, view.skipPenaltySeconds)
        assertEquals(14_400, view.timeLimitSeconds)
        assertTrue(outbox.events.isEmpty())
    }

    @Test
    fun `staying at a stop unlocks it and walking through does not`() = runBlocking {
        val session = open()
        session.onPosition(clock)
        assertFalse(session.view.current!!.unlocked)
        assertEquals(0, session.view.current!!.distanceM)

        now += 2_000
        session.onPosition(lions) // walked away before the three seconds were up
        now += 2_000
        session.onPosition(clock)
        assertFalse(session.view.current!!.unlocked)

        now += 3_000
        session.onPosition(clock)
        val current = session.view.current!!
        assertTrue(current.unlocked)
        assertEquals("You are here. The challenge is open.", session.view.message)
        val challenge = current.challenge!!
        assertEquals("numeric", challenge.answerFormat)
        assertEquals(3, challenge.attemptsLeft)
        assertTrue(challenge.prompt.startsWith("Count them"))

        val event = payload(0)
        assertEquals("stop_unlocked", event.text("type"))
        assertEquals("geofence", event.text("method"))
        assertEquals("grand-central-clock", event.text("stop_id"))
        assertEquals(7_000, event.getValue("monotonic_ms").jsonPrimitive.long)
        assertEquals("2026-12-08T12:00:07Z", event.text("occurred_at"))
        assertEquals(8.0, event.getValue("location").jsonObject.getValue("accuracy_m").jsonPrimitive.content.toDouble())
        assertEquals(1, session.view.unsynced)
    }

    @Test
    fun `the map shows only stops that are no longer locked`() = runBlocking {
        val session = open()
        assertEquals(listOf("grand-central-clock"), session.view.pins.map { it.id })
        val first = session.view.pins.first()
        assertEquals("The Information Booth Clock", first.title)
        assertEquals(40.75272, first.lat)
        assertEquals(-73.97722, first.lng)
        assertEquals(StopState.VISIBLE, first.state)
        assertTrue(first.current)
        assertTrue(first.radiusM > 0)
        assertNull(session.view.position)

        session.arrive(clock)
        assertEquals(clock, session.view.position)
        session.answer(text = "four")
        // The stop that is done stays on the map; the next one appears; the rest stay hidden.
        assertEquals(listOf(StopState.COMPLETED, StopState.VISIBLE), session.view.pins.map { it.state })
        assertEquals(listOf(false, true), session.view.pins.map { it.current })
        assertEquals("The Library Lions", session.view.pins[1].title)
    }

    @Test
    fun `a route that reveals itself shows the stops to come, greyed, and a secret one does not`() = runBlocking {
        // The seed route is secret: "next_only".
        val secret = open().view
        assertEquals(listOf(false, true, true, true), secret.stops.map { it.hidden })
        assertFalse(RaceContent.parse(document).showsUpcoming)

        // The same map with the schema's default, "reveal: all".
        val open = "\"reveal\": \"next_only\""
        assertTrue(open in document)
        val revealed =
            RaceSession.open(
                raceId = "race-2",
                me = "me",
                users = listOf("me"),
                document = document.replace(open, "\"reveal\": \"all\""),
                stores = RaceStores(MemoryOutbox(), MemoryRaceStates(), MemoryBreadcrumbs(), MemoryMotion()),
                clock = { now },
                wallClock = { Instant.parse("2026-12-08T12:00:00Z") },
                newId = { "event-${++ids}" }
            ).state.value
        assertTrue(revealed.stops.none { it.hidden })
        assertEquals(4, revealed.pins.size)
        assertEquals(listOf(StopState.VISIBLE, StopState.LOCKED, StopState.LOCKED, StopState.LOCKED), revealed.pins.map { it.state })
        assertEquals("Angel of the Waters", revealed.pins.last().title)
        assertEquals("#bdbdbd", RaceMap.color(revealed.pins.last()))
        // Showing a stop does not open it: only the first can be played.
        assertEquals("grand-central-clock", revealed.current!!.id)

        // No route section at all means the defaults: linear, everything shown.
        assertTrue(RaceContent.parse("""{"stops": []}""").showsUpcoming)
        assertFalse(RaceContent.parse("""{"route": {"mode": "nonlinear"}, "stops": []}""").showsUpcoming)
    }

    @Test
    fun `what the phone says the racer is doing is kept as motion segments until the race ends`() = runBlocking {
        val session = open()
        assertTrue(session.view.recordsMotion)
        now = 2_000
        session.onActivity("walking", "high")
        now = 20_000
        session.onActivity("running", "medium")
        assertEquals(listOf(MotionSegment(2_000, 20_000, "walking", "high")), motion.segments)

        // Positions keep the open segment moving on, also when no new reading arrives.
        now = 45_000
        session.onPosition(lions)
        now = 55_000
        session.onPosition(lions)
        assertEquals(MotionSegment(20_000, 55_000, "running", "medium"), motion.segments.last())
        assertEquals(2, motion.segments.size)

        // Past the map's time limit nothing more is recorded: the open segment ends at the limit.
        val limit = session.view.timeLimitSeconds * 1000L
        now = limit - 10_000
        session.onActivity("running", "medium")
        now = limit + 5_000
        session.onActivity("cycling", "high")
        now = limit + 60_000
        session.onActivity("cycling", "high")
        session.onPosition(lions)
        assertEquals(MotionSegment(limit - 10_000, limit, "running", "medium"), motion.segments.last())
        assertTrue(motion.segments.none { it.activity == "cycling" })
    }

    @Test
    fun `a wrong answer costs time and the right one opens the next stop`() = runBlocking {
        val session = open()
        session.arrive(clock)
        session.answer(text = "five")
        assertEquals("Not quite. 30 seconds added.", session.view.message)
        assertEquals(30, session.view.penaltySeconds)
        assertEquals(2, session.view.current!!.challenge!!.attemptsLeft)

        now += 1_000
        session.answer(text = " Four ")
        assertEquals("Correct!", session.view.message)
        assertEquals(
            listOf(StopState.COMPLETED, StopState.VISIBLE, StopState.LOCKED, StopState.LOCKED),
            session.view.stops.map {
                it.state
            }
        )
        assertEquals("The Library Lions", session.view.current!!.title)

        val wrong = payload(1)
        assertEquals("challenge_attempt", wrong.text("type"))
        assertEquals(1, wrong.getValue("attempt").jsonPrimitive.int)
        assertEquals("five", wrong.text("answer_text"))
        assertEquals("incorrect", wrong.text("client_verdict"))
        val right = payload(2)
        assertEquals(2, right.getValue("attempt").jsonPrimitive.int)
        assertEquals("Four", right.text("answer_text"))
        assertEquals("correct", right.text("client_verdict"))
    }

    @Test
    fun `a stop tells its story on arrival and gives its reward when it is done`() = runBlocking {
        val session = open()
        // Nothing of the story is shown on the way there.
        assertTrue(session.view.current!!.arrival.isEmpty())
        assertNull(session.view.reward)

        session.arrive(clock)
        val audio = session.view.current!!.arrival.single()
        assertEquals(StoryCard.AUDIO, audio.type)
        assertEquals("Listen: a ceiling full of backwards stars", audio.heading)
        assertEquals("audio-grand-central-intro", audio.assetId)
        assertEquals("audio/mp4", audio.mimeType)
        assertTrue(audio.description!!.startsWith("Welcome to Grand Central Terminal"))
        assertFalse(audio.autoplay)

        // A wrong answer earns nothing; the right one brings the stop's completion cards.
        session.answer(text = "five")
        assertNull(session.view.reward)
        now += 1_000
        session.answer(text = "4")
        val reward = session.view.reward!!
        assertEquals("grand-central-clock", reward.stopId)
        assertEquals(StoryCard.TEXT, reward.cards.single().type)
        assertTrue(reward.cards.single().body!!.startsWith("Each face is made of opal"))
        // It stays while the racer walks on, and survives nothing else: a reopened race shows none.
        now += 1_000
        session.onPosition(at(40.7530, -73.9790))
        assertEquals(reward, session.view.reward)
        assertNull(open().view.reward)

        // Arriving at the next stop puts its story in the place of the last reward.
        session.arrive(lions)
        assertNull(session.view.reward)
        assertEquals("Guardians of the stacks", session.view.current!!.arrival.single().heading)

        // The racer can also put a reward away.
        now += 1_000
        session.answer(choiceId = "patience-fortitude")
        assertEquals("nypl-lions", session.view.reward!!.stopId)
        session.dismissReward()
        assertNull(session.view.reward)

        // A skipped stop gives nothing.
        now += 1_000
        session.skip()
        assertNull(session.view.reward)
    }

    @Test
    fun `cards this build cannot show are left out`() {
        val content = RaceContent.parse(
            """
            {"map": {"default_locale": "en-US"},
             "assets": [{"id": "pic", "kind": "image", "mime_type": "image/jpeg", "alt_text": {"en-US": "A lion."}}],
             "stops": [{"id": "s1", "title": "One", "challenge": {"type": "photo"},
               "arrival_cards": [
                 {"type": "image", "asset_id": "pic", "caption": {"en-US": "Patience"}},
                 {"type": "hologram", "asset_id": "pic"},
                 {"type": "text"},
                 {"type": "audio", "asset_id": "gone", "autoplay": true}
               ]}]}
            """.trimIndent()
        )
        assertEquals(
            listOf(
                StoryCard(StoryCard.IMAGE, null, "Patience", "pic", "image/jpeg", "A lion."),
                // An asset the bundle does not list still makes a card; it just has no file to show.
                StoryCard(StoryCard.AUDIO, null, null, "gone", null, null, autoplay = true)
            ),
            content.stops.single().arrival
        )
        assertTrue(content.stops.single().completion.isEmpty())
    }

    @Test
    fun `running out of attempts leaves only the skip`() = runBlocking {
        val session = open()
        session.arrive(clock)
        repeat(3) { session.answer(text = "9") }
        assertEquals(0, session.view.current!!.challenge!!.attemptsLeft)
        session.answer(text = "4")
        assertEquals("No attempts left on this stop.", session.view.message)
        assertEquals(4, outbox.events.size) // the refused attempt was not recorded

        session.skip()
        assertEquals("Stop skipped.", session.view.message)
        assertEquals(StopState.SKIPPED, session.view.stops[0].state)
        assertEquals(90 + 600, session.view.penaltySeconds)
        assertNull(session.view.skipPenaltySeconds) // one skip per race on this map
        assertEquals("stop_skipped", payload(4).text("type"))
    }

    @Test
    fun `a hint for the challenge waits for the stop and is paid for once`() = runBlocking {
        val session = open()
        val before = session.view.current!!.hints.single()
        assertFalse(before.available)
        assertNull(before.text)
        assertEquals(60, before.penaltySeconds)
        session.useHint(0)
        assertEquals("That hint is for the challenge. Reach the stop first.", session.view.message)
        assertEquals(0, session.view.penaltySeconds)

        session.arrive(clock)
        session.useHint(0)
        session.useHint(0)
        val hint = session.view.current!!.hints.single()
        assertEquals("Walk all the way around the booth before you answer.", hint.text)
        assertEquals(60, session.view.penaltySeconds)
        assertEquals(2, outbox.events.size) // the second tap recorded nothing
        assertEquals("hint_used", payload(1).text("type"))
        assertEquals(0, payload(1).getValue("hint_index").jsonPrimitive.int)
    }

    @Test
    fun `I am here works near the stop, at its price, and not from far away`() = runBlocking {
        val session = open()
        session.onPosition(at(40.7600, -73.9772)) // 800 m north
        assertNull(session.view.current!!.manualCheckinPenaltySeconds)
        session.checkInManually()
        assertEquals("You are too far from this stop to check in by hand.", session.view.message)
        assertTrue(outbox.events.isEmpty())

        now += 200_000 // more than the stop's lookback: that far-away fix no longer matters
        session.onPosition(at(40.7540, -73.9772)) // 140 m away, outside the 75 m geofence
        assertEquals(60, session.view.current!!.manualCheckinPenaltySeconds)
        session.checkInManually()
        assertTrue(session.view.current!!.unlocked)
        assertEquals(60, session.view.penaltySeconds)
        val event = payload(0)
        assertEquals("manual", event.text("method"))
        assertTrue(event.getValue("distance_m").jsonPrimitive.int in 130..150)
    }

    @Test
    fun `a whole race ends with the finish and the clock stops`() = runBlocking {
        val session = open()
        session.arrive(clock)
        session.answer(text = "4")
        now += 600_000
        session.arrive(lions)
        assertEquals(4, session.view.current!!.challenge!!.choices.size)
        session.answer(choiceId = "patience-fortitude")
        now += 600_000
        session.arrive(atlas)
        assertEquals("photo", session.view.current!!.challenge!!.type)
        session.answer() // a photo challenge needs a photo
        assertEquals(StopState.UNLOCKED, session.view.stops[2].state)
        session.answer(mediaId = "0193a5b0-0000-7000-8000-00000000aaaa")
        now += 900_000
        session.arrive(angel)
        assertEquals(3, session.view.current!!.challenge!!.clues.size)
        session.answer(text = "The Croton Aqueduct")

        val view = session.view
        assertEquals("Correct. You have finished!", view.message)
        assertNull(view.current)
        val finish = view.finish!!
        assertEquals(2_124, finish.rawSeconds)
        assertEquals(Finish(2_124, 0, 0, 2_124), finish)
        // Events never share a millisecond: unlock, answer, finish.
        assertEquals(2_124_002, session.elapsedMs())
        now += 60_000
        assertEquals(2_124_002, session.elapsedMs())

        assertEquals(
            listOf(
                "stop_unlocked", "challenge_attempt", "stop_unlocked", "challenge_attempt", "stop_unlocked",
                "challenge_attempt", "stop_unlocked", "challenge_attempt", "race_finished"
            ),
            outbox.events.indices.map { payload(it).text("type") }
        )
        assertEquals("0193a5b0-0000-7000-8000-00000000aaaa", payload(5).text("media_id"))
        assertEquals("bethesda-angel", payload(8).text("final_stop_id"))

        session.skip() // nothing happens after the finish
        assertEquals(9, outbox.events.size)
    }

    @Test
    fun `a race in play survives the app being killed`() = runBlocking {
        val first = open()
        first.arrive(clock)
        first.answer(text = "7")
        first.useHint(0)

        val again = open()
        // The last position is not kept: the map waits for a new one.
        assertNull(again.view.position)
        assertEquals(first.view.copy(message = null, current = null, position = null), again.view.copy(current = null))
        assertEquals(90, again.view.penaltySeconds)
        val current = again.view.current!!
        assertTrue(current.unlocked)
        assertEquals(2, current.challenge!!.attemptsLeft)
        assertNotNull(current.hints.single().text)
    }

    @Test
    fun `the server's snapshot wins once it has seen everything`() = runBlocking {
        val session = open()
        session.arrive(clock)
        session.answer(text = "4")
        // The server graded the answer as wrong (say the map's answer was corrected after the bundle was made).
        val snapshot =
            """
            {"id":"race-1","status":"in_progress","started_at":"2026-12-08T12:00:00Z","penalty_seconds":30,"bonus_seconds":0,
             "stops":[
              {"stop_id":"grand-central-clock","state":"unlocked","unlocked_at":"2026-12-08T12:00:06Z","unlock_method":"geofence",
               "attempts":1,"hints_used":0,"penalty_seconds":30,"checkin_satisfied_user_ids":["me"]},
              {"stop_id":"nypl-lions","state":"locked","attempts":0,"hints_used":0,"penalty_seconds":0},
              {"stop_id":"atlas-rockefeller","state":"locked","attempts":0,"hints_used":0,"penalty_seconds":0},
              {"stop_id":"bethesda-angel","state":"locked","attempts":0,"hints_used":0,"penalty_seconds":0}],
             "penalties":[{"id":"p1","reason":"wrong_answer","seconds":30,"stop_id":"grand-central-clock","user_id":"me","source_event_id":"event-2"}]}
            """.trimIndent()

        session.reconcile(snapshot) // two events are still in the outbox: the snapshot is older than they are
        assertEquals(StopState.COMPLETED, session.view.stops[0].state)

        outbox.settleAll()
        session.reconcile(snapshot, listOf(app.cityrace.offline.RejectedEvent("event-2", "invalid_payload")))
        val view = session.view
        assertEquals(listOf(StopState.UNLOCKED, StopState.LOCKED, StopState.LOCKED, StopState.LOCKED), view.stops.map { it.state })
        assertEquals(30, view.penaltySeconds)
        assertEquals(2, view.current!!.challenge!!.attemptsLeft)
        assertEquals(0, view.unsynced)
        assertTrue(view.message!!.startsWith("The server did not accept everything"))
        assertEquals(30, open().view.penaltySeconds) // and it is what a restart sees
    }

    @Test
    fun `a team mate's progress arrives with the snapshot`() = runBlocking {
        val session = open(users = listOf("me", "sam"))
        session.arrive(clock)
        assertEquals("Checked in. Waiting for your team.", session.view.message)
        assertTrue(session.view.current!!.waitingForTeam)
        assertFalse(session.view.current!!.unlocked)

        outbox.settleAll()
        session.reconcile(
            """
            {"status":"in_progress","started_at":"2026-12-08T12:00:00Z","bonus_seconds":0,"penalties":[],
             "stops":[{"stop_id":"grand-central-clock","state":"unlocked","unlocked_at":"2026-12-08T12:00:20Z","unlock_method":"team_rule",
               "attempts":0,"hints_used":0,"penalty_seconds":0,"checkin_satisfied_user_ids":["me","sam"]}]}
            """.trimIndent()
        )
        assertTrue(session.view.current!!.unlocked)
        assertNotNull(session.view.current!!.challenge)
    }

    @Test
    fun `a finish the server refused is sent again`() = runBlocking {
        val session = open()
        for ((position, answer) in listOf(clock to "4", lions to "", atlas to "", angel to "croton")) {
            session.arrive(position)
            session.answer(text = answer, choiceId = "patience-fortitude", mediaId = "0193a5b0-0000-7000-8000-00000000aaaa")
        }
        assertNotNull(session.view.finish)
        assertEquals(9, outbox.events.size)
        outbox.settleAll()
        now += 30_000
        val stops = listOf("grand-central-clock", "nypl-lions", "atlas-rockefeller", "bethesda-angel")
            .joinToString(",") { """{"stop_id":"$it","state":"completed","attempts":1,"hints_used":0,"penalty_seconds":0}""" }
        session.reconcile(
            """{"status":"in_progress","started_at":"2026-12-08T12:00:00Z","bonus_seconds":0,"penalties":[],"stops":[$stops]}"""
        )
        assertEquals(10, outbox.events.size)
        assertEquals("race_finished", payload(9).text("type"))
        assertEquals(54, session.view.finish!!.rawSeconds)
        assertEquals(1, session.view.unsynced)
    }

    @Test
    fun `a race the server closed stops taking actions`() = runBlocking {
        val session = open()
        session.reconcile("""{"status":"abandoned","started_at":"2026-12-08T12:00:00Z","stops":[]}""")
        assertTrue(session.view.closed)
        assertNull(session.view.current)
        session.arrive(clock)
        assertTrue(outbox.events.isEmpty())
    }

    @Test
    fun `time runs out at the map's limit`() = runBlocking {
        val session = open()
        session.arrive(clock)
        now = 14_400_001
        session.answer(text = "4")
        assertEquals("Time is up.", session.view.message)
        assertNull(session.view.current)
        assertEquals(1, outbox.events.size)
    }

    @Test
    fun `breadcrumbs keep to the map's interval and distance`() = runBlocking {
        val session = open()
        session.onPosition(at(40.7600, -73.9772))
        now += 5_000
        session.onPosition(at(40.7610, -73.9772)) // too soon
        now += 10_000
        session.onPosition(at(40.76001, -73.9772)) // late enough but has not moved 15 m
        now += 1_000
        session.onPosition(at(40.7610, -73.9772))
        assertEquals(listOf(0L, 16_000L), crumbs.crumbs.map { it.t })
        assertEquals(8.0, crumbs.crumbs.first().acc)
    }

    @Test
    fun `a challenge from a newer schema plays its fallback`() {
        val content =
            RaceContent.parse(
                """
                {"map":{"title":"Plain title"},"stops":[{"id":"s1","title":{"es-US":"Parada","en-US":"Stop"},
                 "challenge":{"type":"vision_photo","prompt":"new","fallback_challenge":{"type":"question","prompt":"old","answer_format":"free_text"}}}]}
                """.trimIndent()
            )
        assertEquals("Plain title", content.title)
        val stop = content.stops.single()
        assertEquals("Parada", stop.title) // no default locale: the first one
        assertEquals("question", stop.challengeType)
        assertEquals("old", stop.prompt)
        assertEquals(10, content.breadcrumbIntervalSeconds)
    }

    @Test
    fun `the race clock is anchored once and then follows the monotonic clock`() {
        var monotonic = 5_000L
        val clock = AnchoredClock(startedAtMs = 1_000_000, wallNowMs = 1_090_000) { monotonic }
        assertEquals(90_000, clock.nowMs())
        monotonic += 2_500
        assertEquals(92_500, clock.nowMs())
        // A wall clock that is behind the server's start never gives a negative time.
        assertEquals(0, AnchoredClock(startedAtMs = 1_000_000, wallNowMs = 999_000) { 7L }.nowMs())
    }

    @Test
    fun `event ids are version 7 uuids in time order`() {
        val ids = List(50) { RaceSession.uuid7() }
        assertTrue(ids.all { Regex("[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}").matches(it) })
        assertEquals(50, ids.toSet().size)
        assertEquals(ids, ids.sorted())
    }
}
