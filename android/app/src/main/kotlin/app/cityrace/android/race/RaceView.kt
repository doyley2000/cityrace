package app.cityrace.android.race

import app.cityrace.engine.StopState
import java.time.Instant

/** A position reading, as the race needs it. */
data class Position(val lat: Double, val lng: Double, val accuracyM: Double, val capturedAt: Instant, val speedMps: Double? = null)

/** Everything the race screen draws. Plain values, rebuilt after every action. */
data class RaceView(
    val title: String,
    val stops: List<StopLine>,
    /** The stop in play, or null when there is none (finished, or waiting for the route to open). */
    val current: CurrentStop? = null,
    val penaltySeconds: Int = 0,
    val bonusSeconds: Int = 0,
    /** Seconds the skip button would cost, or null when skipping is not possible. */
    val skipPenaltySeconds: Int? = null,
    val timeLimitSeconds: Int = 0,
    /** Set once the race is finished on this device. */
    val finish: Finish? = null,
    /** The server ended the race (abandoned or out of time). */
    val closed: Boolean = false,
    /** Actions the server has not confirmed yet. */
    val unsynced: Int = 0,
    /** A sentence about the last action. */
    val message: String? = null,
    /** The stops the map shows: every one that is not locked any more, and the locked ones too when the route reveals them. */
    val pins: List<StopPin> = emptyList(),
    /** Where the racer was last seen, for the map. */
    val position: Position? = null,
    /** The map asks for the phone's motion activity, for its movement rules. */
    val recordsMotion: Boolean = false,
    /** What the stop just completed gives the racer to read, until they put it away. */
    val reward: Reward? = null
)

/** The completion cards of a stop the racer has just completed. */
data class Reward(val stopId: String, val title: String, val cards: List<StoryCard>)

data class StopLine(
    val id: String,
    val title: String,
    val state: StopState,
    val penaltySeconds: Int,
    /** A locked stop the map keeps secret until the racer gets to it. */
    val hidden: Boolean = false
)

data class CurrentStop(
    val id: String,
    val title: String,
    val address: String?,
    val clue: String?,
    /** The racer is at the stop and the challenge is open. */
    val unlocked: Boolean,
    /** Meters to the stop from the last position, when there is one. */
    val distanceM: Int?,
    /** This racer has checked in but the team rule is not met yet. */
    val waitingForTeam: Boolean,
    /** Seconds "I'm here" would cost, or null when it is not on offer from where the racer is. */
    val manualCheckinPenaltySeconds: Int?,
    val challenge: ChallengeView?,
    val hints: List<HintView>,
    /** The stop's story, shown once the racer is there. */
    val arrival: List<StoryCard> = emptyList()
)

data class ChallengeView(
    val type: String,
    val prompt: String,
    val answerFormat: String,
    val choices: List<Choice>,
    val clues: List<String>,
    /** Null when attempts are unlimited. */
    val attemptsLeft: Int?,
    /** This racer has answered correctly; the team rule waits for the others. */
    val passed: Boolean
)

data class HintView(
    val index: Int,
    /** The hint, once paid for. */
    val text: String?,
    val penaltySeconds: Int,
    /** A hint for the challenge cannot be bought before the stop is unlocked. */
    val available: Boolean
)

data class Finish(val rawSeconds: Int, val penaltySeconds: Int, val bonusSeconds: Int, val adjustedSeconds: Int)
