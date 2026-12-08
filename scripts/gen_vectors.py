#!/usr/bin/env python3
"""Regenerate contracts/examples/*-vectors.json from curated inputs + scripts/reference_impl.py.

Inputs live here; expected outputs come from the reference implementation.
`make contracts` re-runs the reference implementation over the committed files and fails on any
difference, so edit inputs here, run `python3 scripts/gen_vectors.py`, and commit both.
"""
from __future__ import annotations

import json
from pathlib import Path

import reference_engine as engine
import reference_impl as ref
import scoring_scenarios

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "contracts" / "examples"

# Stops from the NYC seed map, reused so vectors look like real play.
GC = {"lat": 40.75272, "lng": -73.97722}     # grand-central-clock
NYPL = {"lat": 40.75310, "lng": -73.98170}   # nypl-lions
BETHESDA_RING = [
    {"lat": 40.77450, "lng": -73.97160},
    {"lat": 40.77450, "lng": -73.97000},
    {"lat": 40.77330, "lng": -73.97000},
    {"lat": 40.77330, "lng": -73.97160},
    {"lat": 40.77450, "lng": -73.97160},
]

NORMALIZE_INPUTS = [
    ("Croton", True, "simple word"),
    ("  croton   aqueduct ", True, "trim and collapse spaces"),
    ("The Croton Aqueduct", True, "leading article stripped"),
    ("The Croton Aqueduct", False, "article kept when strip_articles=false"),
    ("the the", True, "only ONE leading article removed"),
    ("Theodore", True, "article must be a whole word"),
    ("An Apple", True, "'an' article"),
    ("a", True, "lone article is not followed by a space, so kept"),
    ("Old-Croton", True, "ASCII hyphen becomes a space"),
    ("Old—Croton", True, "em dash becomes a space"),
    ("Patience’s", True, "smart apostrophe (iOS default) removed"),
    ("Patience's", True, "ASCII apostrophe removed: equals the smart-quote case"),
    ("“Fortitude!”", True, "smart double quotes and ! removed"),
    ("Fortitude.", True, "trailing period removed"),
    ("St. Patrick's", True, "period and apostrophe removed"),
    ("Café", True, "accents are KEPT (NFKC does not strip them)"),
    ("CAFÉ", True, "combining accent composed by NFKC to match precomposed"),
    ("ＣＲＯＴＯＮ", True, "full-width letters folded by NFKC"),
    ("Ⅳ", True, "Roman numeral IV folded to 'iv' by NFKC"),
    ("4", True, "digit"),
    ("Four", True, "number word is a different answer than the digit"),
    ("Patience\tand\nFortitude", True, "tabs and newlines are whitespace"),
    ("(Atlas)", True, "parentheses removed"),
    ("", True, "empty input"),
    ("!!!", True, "punctuation only normalises to empty"),
]

HASH_INPUTS = [
    ("k3Jf9QzX0pLm2Vw8", "Croton", True),
    ("k3Jf9QzX0pLm2Vw8", "  the CROTON. ", True),
    ("k3Jf9QzX0pLm2Vw8", "croton aqueduct", True),
    ("Zq81_aYb-77TtRrPp", "patience-fortitude", True),
    ("Zq81_aYb-77TtRrPp", "Café", True),
]

NUMERIC_INPUTS = [
    ("4", 4, 0), ("four", 4, 0), (" 4. ", 4, 0), ("4.0", 4, 0), ("3.9", 4, 0.1),
    ("3.8", 4, 0.1), ("-12", -12, 0), ("1,000", 1000, 0), ("1e3", 1000, 0),
]

CIRCLE_INPUTS = [
    ("fix on the pin", GC, 60, {"lat": 40.75272, "lng": -73.97722, "accuracy_m": 5}),
    ("~50 m north, good accuracy: inside", GC, 60, {"lat": 40.75317, "lng": -73.97722, "accuracy_m": 8}),
    ("~70 m north, 10 m accuracy: inside only thanks to 5 m slack", GC, 66, {"lat": 40.75335, "lng": -73.97722, "accuracy_m": 10}),
    ("~90 m east, urban-canyon 120 m accuracy: slack capped at 40 m -> inside", GC, 60, {"lat": 40.75272, "lng": -73.97616, "accuracy_m": 120}),
    ("~120 m east, 120 m accuracy: capped slack is not enough -> outside", GC, 60, {"lat": 40.75272, "lng": -73.97580, "accuracy_m": 120}),
    ("NYPL lions from Grand Central clock: far outside", NYPL, 60, {"lat": 40.75272, "lng": -73.97722, "accuracy_m": 5}),
]

POLYGON_INPUTS = [
    ("centre of Bethesda Terrace box", {"lat": 40.77390, "lng": -73.97080, "accuracy_m": 10}),
    ("just outside north edge (~6 m), 20 m accuracy -> slack 10 m -> inside", {"lat": 40.77455, "lng": -73.97080, "accuracy_m": 20}),
    ("~30 m outside west edge, 20 m accuracy -> outside", {"lat": 40.77390, "lng": -73.97196, "accuracy_m": 20}),
    ("~30 m outside west edge, 200 m accuracy -> slack capped 40 m -> inside", {"lat": 40.77390, "lng": -73.97196, "accuracy_m": 200}),
]

MANUAL_INPUTS = [
    ("best recent fix 200 m away -> allowed", 300, 120,
     [{"t_ms": 590_000, "lat": 40.75452, "lng": -73.97722}], 600_000),
    ("only fix is 400 m away -> refused", 300, 120,
     [{"t_ms": 595_000, "lat": 40.75632, "lng": -73.97722}], 600_000),
    ("close fix is too old (outside lookback) -> refused", 300, 120,
     [{"t_ms": 400_000, "lat": 40.75280, "lng": -73.97722}, {"t_ms": 598_000, "lat": 40.75632, "lng": -73.97722}], 600_000),
    ("no fixes at all -> refused", 300, 120, [], 600_000),
]

FACTOR, MAX_SLACK = 0.5, 40


def r(x):
    return None if x is None else round(x, 2)


def main() -> None:
    norm = {
        "description": "Answer normalisation vectors. Spec: scripts/reference_impl.py normalize(); "
                       "map-schema.json #/$defs/AnswerSpec.",
        "normalize": [
            {"input": i, "strip_articles": s, "expected": ref.normalize(i, s), "note": n}
            for i, s, n in NORMALIZE_INPUTS
        ],
        "hash": [
            {"salt": salt, "answer": a, "strip_articles": s, "expected_sha256": ref.answer_hash(salt, a, s)}
            for salt, a, s in HASH_INPUTS
        ],
        "numeric": [
            {"input": i, "expected_value": e, "tolerance": t, "expected_match": ref.numeric_match(i, e, t)}
            for i, e, t in NUMERIC_INPUTS
        ],
    }
    geo = {
        "description": "Geofence vectors. Spec: scripts/reference_impl.py. Numbers must match within "
                       "tolerance_m; booleans exactly.",
        "earth_radius_m": ref.EARTH_RADIUS_M,
        "tolerance_m": 0.5,
        "accuracy_slack_factor": FACTOR,
        "max_accuracy_slack_m": MAX_SLACK,
        "circle": [],
        "polygon": [],
        "manual_checkin": [],
    }
    for note, centre, radius, fix in CIRCLE_INPUTS:
        out = ref.circle_check(centre, radius, fix, FACTOR, MAX_SLACK)
        geo["circle"].append({"note": note, "centre": centre, "radius_m": radius, "fix": fix,
                              "expected": {k: (r(v) if isinstance(v, float) else v) for k, v in out.items()}})
    for note, fix in POLYGON_INPUTS:
        out = ref.polygon_check(BETHESDA_RING, fix, FACTOR, MAX_SLACK)
        geo["polygon"].append({"note": note, "ring": BETHESDA_RING, "fix": fix,
                               "expected": {k: (r(v) if isinstance(v, float) else v) for k, v in out.items()}})
    for note, maxd, look, fixes, now in MANUAL_INPUTS:
        out = ref.manual_checkin_allowed(GC, fixes, now, maxd, look)
        geo["manual_checkin"].append({"note": note, "stop": GC, "max_distance_m": maxd, "lookback_seconds": look,
                                      "now_ms": now, "fixes": fixes,
                                      "expected": {"best_distance_m": r(out["best_distance_m"]), "allowed": out["allowed"]}})

    scoring = {
        "description": "Race engine scenarios. Spec: scripts/reference_engine.py (read its docstring first). "
                       "Apply `events` in order to a race over `map` with racers `users`; every verdict in "
                       "`expected.results` and the whole end state must match exactly. `refresh` entries are "
                       "re-evaluation ticks, not wire events, and have no verdict.",
        "scenarios": [{**sc, "expected": engine.run_scenario(sc)} for sc in scoring_scenarios.build()],
    }

    for name, doc in (("answer-normalization-vectors.json", norm), ("geofence-vectors.json", geo),
                      ("scoring-scenarios.json", scoring)):
        (OUT / name).write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n")
        print("wrote", (OUT / name).relative_to(ROOT))


if __name__ == "__main__":
    main()
