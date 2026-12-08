#!/usr/bin/env python3
"""Validate CityRace contracts and seed maps.

Checks:
  1. contracts/map-schema.json and contracts/realtime.json are valid JSON Schema 2020-12.
  2. Every docs/seed-maps/*.json validates against map-schema.json (authoring form).
  3. Semantic rules JSON Schema cannot express (unique ids, dangling references, route rules).
  4. The bundle transform (plaintext answers -> salted hashes) produces a document that
     still validates (bundle form), and is written to contracts/examples/ for client devs.
  5. contracts/examples/realtime/*.json validate against realtime.json.
  6. Shared vectors (answer normalisation, geofence) match scripts/reference_impl.py, and scoring
     scenarios match scripts/reference_engine.py.

Usage: python3 scripts/validate_contracts.py   (requires: pip install jsonschema)
OpenAPI is linted separately: npx @redocly/cli lint contracts/api.yaml
"""
from __future__ import annotations

import copy
import hashlib
import json
import math
import sys
from pathlib import Path

from jsonschema import Draft202012Validator
from jsonschema.validators import validator_for

import reference_engine
import reference_impl as ref

ROOT = Path(__file__).resolve().parent.parent
CONTRACTS = ROOT / "contracts"
SEEDS = ROOT / "docs" / "seed-maps"
EXAMPLES = CONTRACTS / "examples"

errors: list[str] = []


def fail(msg: str) -> None:
    errors.append(msg)


def load(path: Path):
    with path.open() as f:
        return json.load(f)


def check_schema(path: Path) -> Draft202012Validator:
    schema = load(path)
    cls = validator_for(schema)
    cls.check_schema(schema)
    print(f"ok   schema  {path.relative_to(ROOT)}")
    return cls(schema, format_checker=cls.FORMAT_CHECKER)


def validate_doc(v: Draft202012Validator, doc, label: str) -> bool:
    errs = sorted(v.iter_errors(doc), key=lambda e: list(e.absolute_path))
    for e in errs:
        loc = "/".join(str(p) for p in e.absolute_path) or "<root>"
        fail(f"{label}: {loc}: {e.message[:300]}")
    return not errs


# ---------- semantic checks (mirrored by backend/internal/mapdef validation) ----------

def semantic_checks(doc: dict, label: str) -> None:
    stops = doc["stops"]
    stop_ids = [s["id"] for s in stops]
    asset_ids = {a["id"] for a in doc.get("assets", [])}

    dupes = {i for i in stop_ids if stop_ids.count(i) > 1}
    if dupes:
        fail(f"{label}: duplicate stop ids {sorted(dupes)}")
    asset_list = [a["id"] for a in doc.get("assets", [])]
    if len(asset_list) != len(asset_ids):
        fail(f"{label}: duplicate asset ids")

    def need_asset(ref: str, where: str) -> None:
        if ref not in asset_ids:
            fail(f"{label}: {where} references unknown asset '{ref}'")

    if cover := doc["map"].get("cover_asset_id"):
        need_asset(cover, "map.cover_asset_id")

    route = doc["route"]
    for key in ("first_stop_id", "last_stop_id"):
        if key in route and route[key] not in stop_ids:
            fail(f"{label}: route.{key} '{route[key]}' is not a stop")
    required = [s for s in stops if not s.get("optional")]
    if route["mode"] == "linear" and len(required) != len(stops):
        fail(f"{label}: linear routes cannot contain optional stops")
    if "required_stop_count" in route and route["required_stop_count"] > len(required):
        fail(f"{label}: required_stop_count exceeds non-optional stops")

    team = doc["rules"]["team"]
    if team.get("min_size", 1) > team.get("max_size", 6):
        fail(f"{label}: rules.team.min_size > max_size")

    for s in stops:
        where = f"stops[{s['id']}]"
        for card_list in ("arrival_cards", "completion_cards"):
            for c in s.get(card_list, []):
                if "asset_id" in c:
                    need_asset(c["asset_id"], f"{where}.{card_list}")
        ch = s["challenge"]
        if ref := ch.get("reference_asset_id"):
            need_asset(ref, f"{where}.challenge.reference_asset_id")
        if ch["type"] == "question" and ch.get("answer_format") == "multiple_choice":
            choice_ids = {c["id"] for c in ch["choices"]}
            for a in ch["answer"].get("accepted_answers", []):
                if a not in choice_ids:
                    fail(f"{where}: multiple_choice answer '{a}' is not a choice id")
        for dep in ch.get("uses_answers_from_stop_ids", []):
            if dep not in stop_ids:
                fail(f"{where}: uses_answers_from_stop_ids '{dep}' unknown")
        for dep in s.get("reveal_after_stop_ids", []):
            if dep not in stop_ids or dep == s["id"]:
                fail(f"{where}: reveal_after_stop_ids '{dep}' invalid")
        gf = s.get("geofence", {})
        if gf.get("shape") == "polygon":
            ring = gf["polygon"]
            if ring[0] != ring[-1]:
                fail(f"{where}: polygon ring must be closed (first == last)")
        if ar := s.get("ar_anchor"):
            for k in ("model_asset_id", "script_asset_id", "voice_asset_id"):
                if k in ar["character"]:
                    need_asset(ar["character"][k], f"{where}.ar_anchor.character.{k}")
            if "image_target_asset_id" in ar:
                need_asset(ar["image_target_asset_id"], f"{where}.ar_anchor")


# ---------- bundle transform (normalisation lives in reference_impl.py) ----------

def answer_hash(salt: str, answer: str, strip_articles: bool) -> str:
    return ref.answer_hash(salt, answer, strip_articles)


def to_bundle(doc: dict) -> dict:
    out = copy.deepcopy(doc)
    for s in out["stops"]:
        _hash_challenge(s["challenge"], s["id"])
    for a in out.get("assets", []):
        key = a.pop("storage_key", None)
        if key:
            a["uri"] = f"https://assets.example.invalid/{key}?X-Amz-Expires=86400"
    return out


def _hash_challenge(ch: dict, stop_id: str) -> None:
    spec = ch.get("answer")
    if spec and "accepted_answers" in spec:
        # Deterministic salt in the example only; the server uses crypto/rand per publish.
        salt = hashlib.sha256(f"example-salt:{stop_id}".encode()).hexdigest()[:24]
        strip = spec.get("strip_articles", True)
        hashes = sorted({answer_hash(salt, a, strip) for a in spec.pop("accepted_answers")})
        spec["accepted_answer_hashes"] = hashes
        spec["salt"] = salt
    if fb := ch.get("fallback_challenge"):
        _hash_challenge(fb, stop_id)


# ---------- shared vectors ----------

def _close(a, b, tol: float) -> bool:
    if a is None or b is None:
        return a is b
    return math.isclose(a, b, abs_tol=tol)


def check_vectors() -> None:
    p = EXAMPLES / "answer-normalization-vectors.json"
    v = load(p)
    for c in v["normalize"]:
        got = ref.normalize(c["input"], c["strip_articles"])
        if got != c["expected"]:
            fail(f"{p.name}: normalize({c['input']!r}) = {got!r}, vector says {c['expected']!r}")
    for c in v["hash"]:
        if ref.answer_hash(c["salt"], c["answer"], c["strip_articles"]) != c["expected_sha256"]:
            fail(f"{p.name}: hash mismatch for {c['answer']!r}")
    for c in v["numeric"]:
        if ref.numeric_match(c["input"], c["expected_value"], c["tolerance"]) != c["expected_match"]:
            fail(f"{p.name}: numeric_match({c['input']!r}) mismatch")
    print(f"ok   vectors {p.relative_to(ROOT)}  ({len(v['normalize'])} normalize, {len(v['hash'])} hash, {len(v['numeric'])} numeric)")

    p = EXAMPLES / "geofence-vectors.json"
    g = load(p)
    tol, f, m = g["tolerance_m"], g["accuracy_slack_factor"], g["max_accuracy_slack_m"]
    n = 0
    for c in g["circle"]:
        got = ref.circle_check(c["centre"], c["radius_m"], c["fix"], f, m)
        n += 1
        exp = c["expected"]
        if got["inside"] != exp["inside"] or not _close(got["distance_m"], exp["distance_m"], tol) \
                or not _close(got["effective_radius_m"], exp["effective_radius_m"], tol):
            fail(f"{p.name}: circle '{c['note']}' got {got}")
    for c in g["polygon"]:
        got = ref.polygon_check(c["ring"], c["fix"], f, m)
        n += 1
        exp = c["expected"]
        if got["inside"] != exp["inside"] or got["inside_ring"] != exp["inside_ring"] \
                or not _close(got["distance_to_edge_m"], exp["distance_to_edge_m"], tol):
            fail(f"{p.name}: polygon '{c['note']}' got {got}")
    for c in g["manual_checkin"]:
        got = ref.manual_checkin_allowed(c["stop"], c["fixes"], c["now_ms"], c["max_distance_m"], c["lookback_seconds"])
        n += 1
        if got["allowed"] != c["expected"]["allowed"] or not _close(got["best_distance_m"], c["expected"]["best_distance_m"], tol):
            fail(f"{p.name}: manual_checkin '{c['note']}' got {got}")
    print(f"ok   vectors {p.relative_to(ROOT)}  ({n} cases)")

    p = EXAMPLES / "scoring-scenarios.json"
    v = load(p)
    names = [sc["name"] for sc in v["scenarios"]]
    if len(set(names)) != len(names):
        fail(f"{p.name}: duplicate scenario names")
    for sc in v["scenarios"]:
        got = reference_engine.run_scenario(sc)
        if got != sc["expected"]:
            fail(f"{p.name}: scenario {sc['name']!r} does not match scripts/reference_engine.py")
    print(f"ok   vectors {p.relative_to(ROOT)}  ({len(names)} scenarios)")


def main() -> int:
    map_v = check_schema(CONTRACTS / "map-schema.json")
    rt_v = check_schema(CONTRACTS / "realtime.json")

    seeds = sorted(SEEDS.glob("*.json"))
    if not seeds:
        fail("no seed maps found in docs/seed-maps/")
    for path in seeds:
        label = str(path.relative_to(ROOT))
        doc = load(path)
        if validate_doc(map_v, doc, label):
            semantic_checks(doc, label)
            bundle = to_bundle(doc)
            if validate_doc(map_v, bundle, f"{label} (bundle form)"):
                if "accepted_answers" in json.dumps(bundle):
                    fail(f"{label}: bundle still contains plaintext answers")
                out = EXAMPLES / f"{path.stem}.bundle.json"
                out.write_text(json.dumps(bundle, indent=2, ensure_ascii=False) + "\n")
                print(f"ok   seed    {label}  (+ bundle form -> {out.relative_to(ROOT)})")

    for path in sorted((EXAMPLES / "realtime").glob("*.json")):
        label = str(path.relative_to(ROOT))
        if validate_doc(rt_v, load(path), label):
            print(f"ok   message {label}")

    # Negative fixtures must FAIL validation, proving the schema actually constrains.
    for path in sorted((EXAMPLES / "invalid").glob("*.json")):
        label = str(path.relative_to(ROOT))
        target = rt_v if path.name.startswith("realtime-") else map_v
        if not list(target.iter_errors(load(path))):
            fail(f"{label}: expected validation failure but document was accepted")
        else:
            print(f"ok   reject  {label}")

    check_vectors()

    if errors:
        print("\nFAILED:", file=sys.stderr)
        for e in errors:
            print(f"  - {e}", file=sys.stderr)
        return 1
    print("\nAll contract checks passed.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
