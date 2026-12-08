/// The race rules: answers, geofences, team check-in and scoring.
///
/// Pure Swift with no UIKit and no I/O, mirroring `backend/internal/engine` and Android's
/// `:core:race-engine`. It must pass the shared vectors in `contracts/examples` (CLAUDE.md §6):
/// see ``Answers``, ``Geo``, ``Scoring``, ``Race`` and ``Grading``.
public enum RaceEngineInfo {
    /// The map schema major version this engine understands.
    public static let schemaMajorVersion = 1
}
