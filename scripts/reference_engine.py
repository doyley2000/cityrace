"""Reference race engine: the executable spec behind contracts/examples/scoring-scenarios.json.

The engine is a pure fold. It starts from a map (route, rules, stops) and the list of racers, and applies
events one at a time IN THE ORDER GIVEN. Each event is either accepted or rejected with a SyncResponse
rejection code; a verdict is final. Backend `internal/engine`, iOS `RaceEngine` and Android
`:core:race-engine` must produce the same verdicts and the same end state for every scenario.

Stop states
  locked     not reachable yet
  visible    reachable, nobody has satisfied the check-in rule yet
  unlocked   check-in rule satisfied, challenge open
  completed  challenge passed
  skipped    skipped with the skip penalty

Reachability
  linear     the first stop that is not completed/skipped is reachable, everything after it is locked.
  nonlinear  a stop is reachable when every id in reveal_after_stop_ids is completed or skipped, AND
             (first_stop_id is unset, is this stop, or is completed/skipped), AND
             (this stop is not last_stop_id, or `required - 1` other required stops are completed/skipped).
  `required` is route.required_stop_count, or the number of non-optional stops when it is omitted.

Events (fields beyond `type`, `event_id`, `user`, `monotonic_ms`)
  stop_unlocked      stop_id, method (geofence|manual), fix {lat, lng, accuracy_m}, evidence_media_id
  challenge_attempt  stop_id, correct (the grader's verdict; grading has its own vectors), media_id
  hint_used          stop_id, hint_index
  stop_skipped       stop_id
  race_finished
  movement_warning_ack
  refresh            not a wire event: the server re-checks team rules on every sync, because a member
                     timing out can satisfy a rule without any new event. Carries `monotonic_ms`.
  Team events may carry `active_user_ids` (default: everyone) and `nearby_user_ids` (default: nobody):
  who is active, and whose latest live pin is within team.proximity_radius_m of the event's stop.

Checks, in this order; the first failure is the rejection code
  1. race already finished, or monotonic_ms > time_limit_seconds * 1000      after_finish
  2. movement_warning_ack                                                    accepted, no effect
  3. race_finished: not finishable                                           out_of_order
  4. stop_id not in the map                                                  unknown_stop
  5. stop completed or skipped: stop_unlocked                                accepted, no effect
                                anything else                                out_of_order
  6. stop locked: linear route                                               out_of_order
                  nonlinear route                                            stop_locked
  7. per type, below.

stop_unlocked
  geofence  no fix: invalid_payload. Fix outside the effective geofence (circle or polygon, with accuracy
            slack, see reference_impl): outside_geofence.
  manual    policy = stop.geofence.manual_checkin, else rules.verification.manual_checkin, else defaults.
            Disabled, no fix, fix further than max_distance_m from the stop centre, or require_photo
            without evidence_media_id: manual_not_allowed.
  The racer joins checkin_satisfied_user_ids (once). The FIRST manual check-in on a stop adds one
  `manual_checkin` penalty when manual_checkin_penalty_seconds > 0.
  A visible stop then becomes unlocked when the team rule holds (solo: always):
    counted = checked-in racers who are active, plus active racers in nearby_user_ids
    any_member          at least one counted
    all_active_members  every active racer counted
    quorum              counted >= ceil(quorum_fraction * active racers), and at least one
  unlock_method: `proximity` if someone was counted without checking in; else `team_rule` if not every
  racer checked in; else the method of the event that satisfied the rule.

challenge_attempt
  Stop not unlocked: stop_locked. Photo challenge without media_id: invalid_payload.
  max_attempts > 0 and this counter is already at max_attempts: attempts_exhausted. The counter is per
  stop, or per racer and stop when team.challenge_answered_by = each_member.
  Every graded attempt bumps the counter. Incorrect: `wrong_answer` penalty (when > 0).
  Correct: any_member completes the stop; each_member marks the racer as passed (a racer who already
  passed is accepted with no effect) and completes the stop when every active racer has passed.
  Completing an optional stop credits its bonus_seconds.

hint_used
  hint_index out of range: invalid_payload. A `challenge` hint on a stop that is not unlocked: stop_locked.
  The first use of each hint adds a `hint` penalty (hint.penalty_seconds, else hint_penalty_seconds, when
  > 0); using the same hint again is accepted with no effect.

stop_skipped
  allow_skip false, or max_skips already used: invalid_payload. Otherwise the stop becomes skipped with a
  `skip` penalty (when > 0). A skipped stop counts as done for route progress.

race_finished
  Finishable = linear: every stop completed or skipped. nonlinear: at least `required` non-optional stops
  completed or skipped, and last_stop_id (when set) completed or skipped.
  finished_ms = monotonic_ms; raw_elapsed_seconds = finished_ms // 1000;
  adjusted_elapsed_seconds = max(0, raw + penalty_seconds - bonus_seconds).

refresh
  For every reachable stop that is visible and has a check-in: re-check the team rule (nearby = nobody).
  For each_member: complete unlocked stops where every active racer has passed (and at least one has).
"""
from __future__ import annotations

import math

import reference_impl as ref

SCORING_DEFAULTS = {
    "hint_penalty_seconds": 120, "wrong_answer_penalty_seconds": 30, "skip_penalty_seconds": 600,
    "manual_checkin_penalty_seconds": 0, "allow_skip": True, "max_skips": 1,
}
VERIFICATION_DEFAULTS = {"geofence_radius_m": 60, "accuracy_slack_factor": 0.5, "max_accuracy_slack_m": 40}
MANUAL_DEFAULTS = {"enabled": True, "max_distance_m": 300, "lookback_seconds": 120, "require_photo": False}
TEAM_DEFAULTS = {"checkin_rule": "all_active_members", "quorum_fraction": 0.5, "challenge_answered_by": "any_member"}
DONE = ("completed", "skipped")


class Engine:
    def __init__(self, map_doc: dict, users: list[str]):
        self.route = map_doc["route"]
        rules = map_doc.get("rules", {})
        self.scoring = {**SCORING_DEFAULTS, **rules.get("scoring", {})}
        self.verification = {**VERIFICATION_DEFAULTS, **rules.get("verification", {})}
        self.team = {**TEAM_DEFAULTS, **rules.get("team", {})}
        self.defs = map_doc["stops"]
        self.users = list(users)
        self.stops = {s["id"]: {"stop_id": s["id"], "state": "locked", "unlock_method": None, "unlocked_ms": None,
                                "completed_ms": None, "attempts": 0, "hints_used": 0, "penalty_seconds": 0,
                                "checkin_satisfied_user_ids": []} for s in self.defs}
        self._attempts: dict[tuple, int] = {}
        self._hints: dict[str, set] = {s["id"]: set() for s in self.defs}
        self._manual: set = set()
        self._passed: dict[str, list] = {s["id"]: [] for s in self.defs}
        self.penalties: list[dict] = []
        self.bonus_seconds = 0
        self.skips = 0
        self.finished_ms = None
        self._reveal()

    # ---- route
    def _done(self, sid: str) -> bool:
        return self.stops[sid]["state"] in DONE

    def _required(self) -> int:
        return self.route.get("required_stop_count") or sum(1 for s in self.defs if not s.get("optional"))

    def _required_done(self, excluding: str | None = None) -> int:
        return sum(1 for s in self.defs if not s.get("optional") and s["id"] != excluding and self._done(s["id"]))

    def _reachable(self, i: int) -> bool:
        s = self.defs[i]
        if self.route["mode"] == "linear":
            return all(self._done(p["id"]) for p in self.defs[:i])
        if not all(self._done(d) for d in s.get("reveal_after_stop_ids", [])):
            return False
        first, last = self.route.get("first_stop_id"), self.route.get("last_stop_id")
        if first and first != s["id"] and not self._done(first):
            return False
        if last == s["id"] and self._required_done(excluding=last) < self._required() - 1:
            return False
        return True

    def _reveal(self) -> None:
        for i, s in enumerate(self.defs):
            st = self.stops[s["id"]]
            if st["state"] == "locked" and self._reachable(i):
                st["state"] = "visible"

    def finishable(self) -> bool:
        if self.route["mode"] == "linear":
            return all(self._done(s["id"]) for s in self.defs)
        last = self.route.get("last_stop_id")
        return self._required_done() >= self._required() and (not last or self._done(last))

    # ---- helpers
    def _penalty(self, reason: str, seconds: int, ev: dict, sid: str) -> None:
        if seconds > 0:
            self.penalties.append({"reason": reason, "seconds": seconds, "stop_id": sid, "user": ev.get("user"),
                                   "source_event_id": ev.get("event_id")})
            self.stops[sid]["penalty_seconds"] += seconds

    def _active(self, ev: dict) -> list[str]:
        return [u for u in self.users if u in ev.get("active_user_ids", self.users)]

    def _team_rule(self, sid: str, ev: dict, method: str | None) -> None:
        st = self.stops[sid]
        if st["state"] != "visible":
            return
        active = self._active(ev)
        checked = [u for u in active if u in st["checkin_satisfied_user_ids"]]
        counted = set(checked) | {u for u in active if u in ev.get("nearby_user_ids", [])}
        rule = self.team["checkin_rule"]
        if rule == "any_member":
            ok = len(counted) >= 1
        elif rule == "quorum":
            ok = len(counted) >= max(1, math.ceil(self.team["quorum_fraction"] * len(active) - 1e-9))
        else:
            ok = len(active) > 0 and len(counted) == len(active)
        if not ok:
            return
        st["state"], st["unlocked_ms"] = "unlocked", ev["monotonic_ms"]
        if len(counted) > len(checked):
            st["unlock_method"] = "proximity"
        elif any(u not in st["checkin_satisfied_user_ids"] for u in self.users) or method is None:
            st["unlock_method"] = "team_rule"
        else:
            st["unlock_method"] = method

    def _complete(self, sid: str, ms: int) -> None:
        st, d = self.stops[sid], next(s for s in self.defs if s["id"] == sid)
        st["state"], st["completed_ms"] = "completed", ms
        if d.get("optional"):
            self.bonus_seconds += d.get("bonus_seconds", 0)
        self._reveal()

    def _each_member_done(self, sid: str, ev: dict) -> bool:
        active = self._active(ev)
        return len(self._passed[sid]) > 0 and all(u in self._passed[sid] for u in active)

    # ---- apply
    def apply(self, ev: dict) -> str | None:
        """Returns None when accepted, else the rejection code."""
        t = ev["type"]
        if self.finished_ms is not None or ev["monotonic_ms"] > self.scoring["time_limit_seconds"] * 1000:
            return "after_finish"
        if t == "movement_warning_ack":
            return None
        if t == "refresh":
            self._refresh(ev)
            return None
        if t == "race_finished":
            if not self.finishable():
                return "out_of_order"
            self.finished_ms = ev["monotonic_ms"]
            return None
        sid = ev.get("stop_id")
        if sid not in self.stops:
            return "unknown_stop"
        st, d = self.stops[sid], next(s for s in self.defs if s["id"] == sid)
        if st["state"] in DONE:
            return None if t == "stop_unlocked" else "out_of_order"
        if st["state"] == "locked":
            return "out_of_order" if self.route["mode"] == "linear" else "stop_locked"
        return getattr(self, "_" + t)(ev, sid, st, d)

    def _stop_unlocked(self, ev, sid, st, d):
        fix, gf = ev.get("fix"), d.get("geofence", {})
        if ev["method"] == "geofence":
            if fix is None:
                return "invalid_payload"
            factor, slack = self.verification["accuracy_slack_factor"], self.verification["max_accuracy_slack_m"]
            if gf.get("shape") == "polygon":
                inside = ref.polygon_check(gf["polygon"], fix, factor, slack)["inside"]
            else:
                radius = gf.get("radius_m", self.verification["geofence_radius_m"])
                inside = ref.circle_check(d["location"], radius, fix, factor, slack)["inside"]
            if not inside:
                return "outside_geofence"
        else:
            pol = {**MANUAL_DEFAULTS, **(gf.get("manual_checkin") or self.verification.get("manual_checkin") or {})}
            if not pol["enabled"] or fix is None or (pol["require_photo"] and not ev.get("evidence_media_id")):
                return "manual_not_allowed"
            loc = d["location"]
            if ref.haversine_m(loc["lat"], loc["lng"], fix["lat"], fix["lng"]) > pol["max_distance_m"]:
                return "manual_not_allowed"
            if sid not in self._manual:
                self._manual.add(sid)
                self._penalty("manual_checkin", self.scoring["manual_checkin_penalty_seconds"], ev, sid)
        if ev["user"] not in st["checkin_satisfied_user_ids"]:
            st["checkin_satisfied_user_ids"].append(ev["user"])
        self._team_rule(sid, ev, ev["method"])
        return None

    def _challenge_attempt(self, ev, sid, st, d):
        if st["state"] != "unlocked":
            return "stop_locked"
        ch = d.get("challenge", {})
        if ch.get("type") == "photo" and not ev.get("media_id"):
            return "invalid_payload"
        each = self.team["challenge_answered_by"] == "each_member" and len(self.users) > 1
        if each and ev["user"] in self._passed[sid]:
            return None
        key = (sid, ev["user"]) if each else (sid,)
        limit = ch.get("max_attempts", 0)
        if limit > 0 and self._attempts.get(key, 0) >= limit:
            return "attempts_exhausted"
        self._attempts[key] = self._attempts.get(key, 0) + 1
        st["attempts"] += 1
        if not ev["correct"]:
            self._penalty("wrong_answer", self.scoring["wrong_answer_penalty_seconds"], ev, sid)
            return None
        if each:
            self._passed[sid].append(ev["user"])
            if not self._each_member_done(sid, ev):
                return None
        self._complete(sid, ev["monotonic_ms"])
        return None

    def _hint_used(self, ev, sid, st, d):
        hints, i = d.get("hints", []), ev["hint_index"]
        if i < 0 or i >= len(hints):
            return "invalid_payload"
        if hints[i].get("applies_to", "challenge") == "challenge" and st["state"] != "unlocked":
            return "stop_locked"
        if i not in self._hints[sid]:
            self._hints[sid].add(i)
            st["hints_used"] += 1
            self._penalty("hint", hints[i].get("penalty_seconds", self.scoring["hint_penalty_seconds"]), ev, sid)
        return None

    def _stop_skipped(self, ev, sid, st, d):
        if not self.scoring["allow_skip"] or self.skips >= self.scoring["max_skips"]:
            return "invalid_payload"
        self.skips += 1
        st["state"] = "skipped"
        self._penalty("skip", self.scoring["skip_penalty_seconds"], ev, sid)
        self._reveal()
        return None

    def _refresh(self, ev):
        tick = {**ev, "nearby_user_ids": []}
        for d in self.defs:
            st = self.stops[d["id"]]
            if st["state"] == "visible" and st["checkin_satisfied_user_ids"]:
                self._team_rule(d["id"], tick, None)
            elif st["state"] == "unlocked" and self._each_member_done(d["id"], ev):
                self._complete(d["id"], ev["monotonic_ms"])

    # ---- output
    def snapshot(self) -> dict:
        pen = sum(p["seconds"] for p in self.penalties)
        out = {
            "stops": [{k: v for k, v in self.stops[s["id"]].items() if v is not None} for s in self.defs],
            "penalties": self.penalties,
            "penalty_seconds": pen,
            "bonus_seconds": self.bonus_seconds,
            "skips_used": self.skips,
            "finished": self.finished_ms is not None,
        }
        if self.finished_ms is not None:
            raw = self.finished_ms // 1000
            out.update(finished_ms=self.finished_ms, raw_elapsed_seconds=raw,
                       adjusted_elapsed_seconds=max(0, raw + pen - self.bonus_seconds))
        return out


def run_scenario(sc: dict) -> dict:
    eng = Engine(sc["map"], sc["users"])
    results = []
    for ev in sc["events"]:
        code = eng.apply(ev)
        if ev["type"] != "refresh":
            results.append({"event_id": ev["event_id"], "result": "rejected" if code else "accepted",
                            **({"code": code} if code else {})})
    return {"results": results, **eng.snapshot()}
