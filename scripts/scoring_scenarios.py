"""Inputs for contracts/examples/scoring-scenarios.json. Expected outputs come from reference_engine."""
from __future__ import annotations

GC = {"lat": 40.75272, "lng": -73.97722}      # grand-central-clock
NYPL = {"lat": 40.75310, "lng": -73.98170}    # nypl-lions
BRYANT = {"lat": 40.75360, "lng": -73.98340}  # bryant-park
ROCK = {"lat": 40.75870, "lng": -73.97870}    # rockefeller
PLAZA = {"lat": 40.77390, "lng": -73.97080}   # bethesda terrace, inside the ring below
RING = [{"lat": 40.77450, "lng": -73.97160}, {"lat": 40.77450, "lng": -73.97000},
        {"lat": 40.77330, "lng": -73.97000}, {"lat": 40.77330, "lng": -73.97160},
        {"lat": 40.77450, "lng": -73.97160}]


def at(p, north_m=0.0, acc=10):
    return {"lat": round(p["lat"] + north_m / 111_195.0, 6), "lng": p["lng"], "accuracy_m": acc}


def stop(sid, loc, **kw):
    return {"id": sid, "location": loc, "challenge": {"type": "question"}, **kw}


def rules(scoring=None, verification=None, team=None):
    return {"scoring": {"time_limit_seconds": 7200, **(scoring or {})},
            "verification": {"geofence_radius_m": 60, **(verification or {})},
            "team": {"checkin_rule": "all_active_members", **(team or {})}}


def linear(stops, **kw):
    return {"route": {"mode": "linear"}, "rules": rules(**kw), "stops": stops}


def nonlinear(stops, route=None, **kw):
    return {"route": {"mode": "nonlinear", **(route or {})}, "rules": rules(**kw), "stops": stops}


class Script:
    """Builds an event list with readable one-liners and sequential event ids."""

    def __init__(self, user="u1"):
        self.events, self.user, self.n = [], user, 0

    def _add(self, t, ms, user=None, **kw):
        self.n += 1
        ev = {"event_id": f"e{self.n:02d}", "type": t, "user": user or self.user, "monotonic_ms": ms}
        ev.update({k: v for k, v in kw.items() if v is not None})
        self.events.append(ev)
        return self

    def unlock(self, ms, sid, fix, method="geofence", user=None, **kw):
        return self._add("stop_unlocked", ms, user, stop_id=sid, method=method, fix=fix, **kw)

    def answer(self, ms, sid, correct=True, user=None, **kw):
        return self._add("challenge_attempt", ms, user, stop_id=sid, correct=correct, **kw)

    def hint(self, ms, sid, index, user=None):
        return self._add("hint_used", ms, user, stop_id=sid, hint_index=index)

    def skip(self, ms, sid, user=None):
        return self._add("stop_skipped", ms, user, stop_id=sid)

    def finish(self, ms, user=None):
        return self._add("race_finished", ms, user)

    def ack(self, ms, user=None):
        return self._add("movement_warning_ack", ms, user, activity="automotive")

    def refresh(self, ms, **kw):
        self.events.append({"type": "refresh", "monotonic_ms": ms, **kw})
        return self


THREE = [stop("a", GC), stop("b", NYPL), stop("c", BRYANT)]
HINTS = [{"applies_to": "navigation"}, {"applies_to": "challenge", "penalty_seconds": 45}, {"applies_to": "challenge"}]
U2 = ["u1", "u2"]
U3 = ["u1", "u2", "u3"]

SCENARIOS = [
    ("linear-solo-clean", "Clean linear run: no penalties, adjusted = raw.", linear(THREE), ["u1"],
     Script().unlock(60_000, "a", at(GC)).answer(90_000, "a")
     .unlock(400_000, "b", at(NYPL, 40)).answer(430_000, "b")
     .unlock(700_000, "c", at(BRYANT)).answer(745_000, "c").finish(745_999)),

    ("linear-solo-penalties", "Wrong answers and hints add time. A hint is charged once; a per-hint penalty "
     "overrides the map default; a navigation hint works before unlock, a challenge hint does not.",
     linear([stop("a", GC, hints=HINTS), stop("b", NYPL)], scoring={"wrong_answer_penalty_seconds": 20}), ["u1"],
     Script().hint(10_000, "a", 0).hint(11_000, "a", 1).unlock(60_000, "a", at(GC))
     .hint(70_000, "a", 1).hint(71_000, "a", 1).hint(72_000, "a", 2).hint(73_000, "a", 3)
     .answer(80_000, "a", False).answer(85_000, "a", False).answer(90_000, "a")
     .ack(100_000).unlock(300_000, "b", at(NYPL)).answer(330_000, "b").finish(331_000)),

    ("linear-order-and-geofence", "Rejections: stop out of order, unknown stop, attempt before unlock, fix "
     "outside the geofence, geofence unlock without a fix. Accuracy slack rescues a poor fix.",
     linear(THREE), ["u1"],
     Script().unlock(10_000, "b", at(NYPL)).unlock(11_000, "zz", at(GC)).answer(12_000, "a")
     .unlock(13_000, "a", at(GC, 75)).unlock(14_000, "a", None).unlock(15_000, "a", at(GC, 75, acc=40))
     .unlock(16_000, "a", at(GC)).answer(20_000, "a").answer(21_000, "a").hint(22_000, "a", 0)
     .unlock(23_000, "a", at(GC)).finish(24_000)),

    ("manual-checkin", "The I'm Here fallback: one penalty per stop, refused when too far, when the stop "
     "disables it, or when a photo is required and missing.",
     linear([stop("a", GC), stop("b", NYPL, geofence={"manual_checkin": {"enabled": False}}),
             stop("c", BRYANT, geofence={"radius_m": 30, "manual_checkin": {"require_photo": True, "max_distance_m": 150}})],
            scoring={"manual_checkin_penalty_seconds": 90}), ["u1"],
     Script().unlock(10_000, "a", at(GC, 400), "manual").unlock(11_000, "a", None, "manual")
     .unlock(12_000, "a", at(GC, 250), "manual").unlock(13_000, "a", at(GC, 250), "manual").answer(20_000, "a")
     .unlock(100_000, "b", at(NYPL, 100), "manual").unlock(110_000, "b", at(NYPL)).answer(120_000, "b")
     .unlock(200_000, "c", at(BRYANT, 100), "manual").unlock(201_000, "c", at(BRYANT, 160), "manual", evidence_media_id="m1")
     .unlock(202_000, "c", at(BRYANT, 100), "manual", evidence_media_id="m1").answer(210_000, "c").finish(211_000)),

    ("skips", "Skip a visible stop and an unlocked stop; the third skip is over max_skips.",
     linear(THREE + [stop("d", ROCK)], scoring={"max_skips": 2, "skip_penalty_seconds": 300}), ["u1"],
     Script().skip(5_000, "b").skip(10_000, "a").unlock(60_000, "b", at(NYPL)).skip(70_000, "b")
     .skip(80_000, "c").unlock(90_000, "c", at(BRYANT)).answer(95_000, "c")
     .unlock(200_000, "d", at(ROCK)).answer(210_000, "d").skip(211_000, "d").finish(212_000)),

    ("skips-disabled", "allow_skip = false refuses every skip.", linear(THREE, scoring={"allow_skip": False}), ["u1"],
     Script().skip(5_000, "a").unlock(6_000, "a", at(GC)).skip(7_000, "a").answer(8_000, "a")),

    ("attempts-exhausted", "max_attempts caps graded attempts; the player then skips.",
     linear([stop("a", GC, challenge={"type": "question", "max_attempts": 2}), stop("b", NYPL)]), ["u1"],
     Script().unlock(10_000, "a", at(GC)).answer(20_000, "a", False).answer(30_000, "a", False)
     .answer(40_000, "a").skip(50_000, "a").unlock(100_000, "b", at(NYPL)).answer(110_000, "b").finish(111_500)),

    ("after-finish-and-time-limit", "Nothing counts after the finish, or after the time limit on the device clock.",
     linear([stop("a", GC), stop("b", NYPL)], scoring={"time_limit_seconds": 600}), ["u1"],
     Script().unlock(10_000, "a", at(GC)).answer(20_000, "a").unlock(600_001, "b", at(NYPL))
     .unlock(599_000, "b", at(NYPL)).answer(600_000, "b").finish(600_000).hint(600_000, "b", 0).finish(600_000).ack(600_000)),

    ("nonlinear-required-count", "Any order, 2 of 3 required stops, an optional bonus stop; bonus is subtracted.",
     nonlinear(THREE + [stop("bonus", ROCK, optional=True, bonus_seconds=240)], route={"required_stop_count": 2}), ["u1"],
     Script().unlock(60_000, "c", at(BRYANT)).answer(70_000, "c").finish(71_000)
     .unlock(300_000, "bonus", at(ROCK)).answer(310_000, "bonus", False).answer(320_000, "bonus").finish(321_000)
     .unlock(500_000, "a", at(GC)).answer(510_000, "a").finish(512_345)),

    ("nonlinear-pins-and-reveal", "first_stop_id and last_stop_id gate the route; reveal_after hides a stop "
     "until its prerequisites are done. A skipped stop counts as done.",
     nonlinear([stop("a", GC), stop("b", NYPL), stop("c", BRYANT, reveal_after_stop_ids=["b"]), stop("z", ROCK)],
               route={"first_stop_id": "b", "last_stop_id": "z"}), ["u1"],
     Script().unlock(10_000, "a", at(GC)).unlock(20_000, "b", at(NYPL)).unlock(21_000, "c", at(BRYANT))
     .unlock(22_000, "z", at(ROCK)).skip(30_000, "b").unlock(100_000, "c", at(BRYANT)).answer(110_000, "c")
     .unlock(120_000, "z", at(ROCK)).unlock(200_000, "a", at(GC)).answer(210_000, "a").finish(211_000)
     .unlock(300_000, "z", at(ROCK)).answer(310_000, "z").finish(310_500)),

    ("zero-floor", "A bonus larger than the elapsed time floors adjusted time at zero.",
     nonlinear([stop("a", GC), stop("bonus", NYPL, optional=True, bonus_seconds=3600)]), ["u1"],
     Script().unlock(10_000, "bonus", at(NYPL)).answer(20_000, "bonus").unlock(100_000, "a", at(GC))
     .answer(110_000, "a").finish(120_000)),

    ("polygon-and-photo", "Polygon geofence with accuracy slack; a photo challenge needs its media_id.",
     linear([stop("plaza", PLAZA, geofence={"shape": "polygon", "polygon": RING}, challenge={"type": "photo"})]), ["u1"],
     Script().unlock(10_000, "plaza", at(PLAZA, 100, acc=10)).unlock(11_000, "plaza", at(PLAZA, 80, acc=40))
     .answer(20_000, "plaza").answer(21_000, "plaza", media_id="m1").finish(22_000)),

    ("team-any-member", "any_member: one check-in unlocks for the team; anyone answers; a late check-in is harmless.",
     linear([stop("a", GC), stop("b", NYPL)], team={"checkin_rule": "any_member"}), U2,
     Script().unlock(10_000, "a", at(GC), user="u2").answer(20_000, "a", False, user="u1").answer(25_000, "a", user="u2")
     .unlock(26_000, "a", at(GC), user="u1").unlock(100_000, "b", at(NYPL), user="u1").unlock(101_000, "b", at(NYPL), user="u2")
     .answer(110_000, "b", user="u1").finish(111_000, user="u2")),

    ("team-all-active", "all_active_members: the stop stays visible until everyone has checked in, is nearby, "
     "or has gone inactive. The manual penalty is charged once per stop.",
     linear(THREE, scoring={"manual_checkin_penalty_seconds": 60}), U3,
     Script().unlock(10_000, "a", at(GC), user="u1").answer(11_000, "a", user="u1")
     .unlock(12_000, "a", at(GC, 200), "manual", user="u2").unlock(13_000, "a", at(GC, 200), "manual", user="u3")
     .answer(20_000, "a", user="u3")
     .unlock(100_000, "b", at(NYPL), user="u1").unlock(101_000, "b", at(NYPL), user="u2", nearby_user_ids=["u3"])
     .answer(110_000, "b", user="u3")
     .unlock(200_000, "c", at(BRYANT), user="u1").unlock(201_000, "c", at(BRYANT), user="u2")
     .refresh(500_000).refresh(900_000, active_user_ids=["u1", "u2"])
     .answer(910_000, "c", user="u1", active_user_ids=["u1", "u2"]).finish(911_000, user="u1")),

    ("team-quorum", "quorum 0.5 of three active racers needs two; of two active racers needs one.",
     linear([stop("a", GC), stop("b", NYPL)], team={"checkin_rule": "quorum", "quorum_fraction": 0.5}), U3,
     Script().unlock(10_000, "a", at(GC), user="u1").answer(11_000, "a", user="u1")
     .unlock(12_000, "a", at(GC), user="u3").answer(20_000, "a", user="u1")
     .unlock(100_000, "b", at(NYPL), user="u2", active_user_ids=["u2", "u3"]).answer(110_000, "b", user="u2")
     .finish(111_000, user="u3")),

    ("team-each-member", "challenge_answered_by = each_member: every active racer must pass; attempts are "
     "counted per racer; a racer who goes inactive no longer blocks the stop.",
     linear([stop("a", GC, challenge={"type": "question", "max_attempts": 2}), stop("b", NYPL)],
            team={"checkin_rule": "any_member", "challenge_answered_by": "each_member"}), U2,
     Script().unlock(10_000, "a", at(GC), user="u1").answer(20_000, "a", False, user="u1").answer(21_000, "a", False, user="u2")
     .answer(22_000, "a", user="u1").answer(23_000, "a", user="u1").unlock(24_000, "b", at(NYPL), user="u1")
     .answer(25_000, "a", user="u2").unlock(100_000, "b", at(NYPL), user="u1").answer(110_000, "b", user="u1")
     .finish(111_000, user="u1").refresh(800_000, active_user_ids=["u1"]).finish(801_000, user="u1")),
]


def build() -> list[dict]:
    return [{"name": n, "note": note, "map": m, "users": users, "events": s.events} for n, note, m, users, s in SCENARIOS]
