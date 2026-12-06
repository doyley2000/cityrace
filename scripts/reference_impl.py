"""Reference implementations of cross-platform race logic.

These are the executable spec behind contracts/examples/*-vectors.json. Go (backend),
Swift (RaceEngine), Kotlin (:core:race-engine) and TypeScript (web-admin) must produce
the same outputs for every vector. Changing behaviour here is a contract change.
"""
from __future__ import annotations

import hashlib
import math
import re
import unicodedata

# ---------------------------------------------------------------- answer normalisation
#
# 1. Unicode NFKC (folds full-width / compatibility characters; accents are kept).
# 2. Lowercase (full Unicode lowercase).
# 3. Hyphens and dashes (- U+2010..U+2015 U+2212) become a space.
# 4. Remove punctuation: . , ! ? : ; ' " ` ( ) and the typographic quotes U+2018 U+2019 U+201C U+201D.
# 5. Collapse all whitespace runs to one ASCII space; trim.
# 6. If strip_articles: remove ONE leading "a ", "an " or "the ".
#
# Smart quotes matter: iOS/Android keyboards insert U+2019 for apostrophes by default.

DASHES = "-‐‑‒–—―−"
PUNCT = ".,!?:;'\"`()‘’“”"
_DASH_RE = re.compile("[" + re.escape(DASHES) + "]")
_PUNCT_RE = re.compile("[" + re.escape(PUNCT) + "]")
_WS_RE = re.compile(r"\s+")
_ARTICLE_RE = re.compile(r"^(a|an|the) ")


def normalize(answer: str, strip_articles: bool = True) -> str:
    s = unicodedata.normalize("NFKC", answer).lower()
    s = _DASH_RE.sub(" ", s)
    s = _PUNCT_RE.sub("", s)
    s = _WS_RE.sub(" ", s).strip()
    if strip_articles:
        s = _ARTICLE_RE.sub("", s, count=1)
    return s


def answer_hash(salt: str, answer: str, strip_articles: bool = True) -> str:
    """hex(sha256(utf8(salt + normalize(answer))))"""
    return hashlib.sha256((salt + normalize(answer, strip_articles)).encode("utf-8")).hexdigest()


def numeric_match(given: str, expected: float, tolerance: float) -> bool:
    """Numeric answers are NOT run through normalize() (it would delete decimal points).
    Steps: NFKC, remove all whitespace, remove ',' thousands separators, drop one trailing '.',
    then require -?digits(.digits)? and accept |value - expected| <= tolerance."""
    s = _WS_RE.sub("", unicodedata.normalize("NFKC", given)).replace(",", "")
    if s.endswith("."):
        s = s[:-1]
    if not re.fullmatch(r"-?\d+(\.\d+)?", s):
        return False
    return abs(float(s) - expected) <= tolerance + 1e-9


# ---------------------------------------------------------------- geofence math
#
# Distances: haversine on a sphere of radius 6_371_008.8 m (IUGG mean Earth radius).
# Circle: inside iff distance(fix, centre) <= effective_radius, where
#   effective_radius = radius_m + min(accuracy_m * accuracy_slack_factor, max_accuracy_slack_m).
# Polygon: a closed ring (first == last). Project to a local equirectangular plane centred on the
#   ring's vertex mean (x = R * dlng * cos(lat0), y = R * dlat, radians). inside iff the point is
#   inside the ring (even-odd rule) OR its distance to the nearest edge <= slack, where
#   slack = min(accuracy_m * accuracy_slack_factor, max_accuracy_slack_m).
# Comparisons are inclusive. Implementations must agree with vectors to within 0.5 m.

EARTH_RADIUS_M = 6_371_008.8


def haversine_m(lat1: float, lng1: float, lat2: float, lng2: float) -> float:
    p1, p2 = math.radians(lat1), math.radians(lat2)
    dp, dl = p2 - p1, math.radians(lng2 - lng1)
    a = math.sin(dp / 2) ** 2 + math.cos(p1) * math.cos(p2) * math.sin(dl / 2) ** 2
    return 2 * EARTH_RADIUS_M * math.asin(min(1.0, math.sqrt(a)))


def slack_m(accuracy_m: float, factor: float, max_slack_m: float) -> float:
    return float(min(accuracy_m * factor, max_slack_m))


def circle_check(centre: dict, radius_m: float, fix: dict, factor: float, max_slack_m: float) -> dict:
    d = haversine_m(centre["lat"], centre["lng"], fix["lat"], fix["lng"])
    eff = radius_m + slack_m(fix["accuracy_m"], factor, max_slack_m)
    return {"distance_m": d, "effective_radius_m": eff, "inside": d <= eff}


def _project(ring: list[dict]):
    lat0 = sum(p["lat"] for p in ring[:-1]) / (len(ring) - 1)
    lng0 = sum(p["lng"] for p in ring[:-1]) / (len(ring) - 1)
    k = math.cos(math.radians(lat0))

    def proj(lat: float, lng: float) -> tuple[float, float]:
        return (EARTH_RADIUS_M * math.radians(lng - lng0) * k, EARTH_RADIUS_M * math.radians(lat - lat0))

    return proj


def _seg_dist(px, py, ax, ay, bx, by) -> float:
    dx, dy = bx - ax, by - ay
    if dx == 0 and dy == 0:
        return math.hypot(px - ax, py - ay)
    t = max(0.0, min(1.0, ((px - ax) * dx + (py - ay) * dy) / (dx * dx + dy * dy)))
    return math.hypot(px - (ax + t * dx), py - (ay + t * dy))


def polygon_check(ring: list[dict], fix: dict, factor: float, max_slack_m: float) -> dict:
    proj = _project(ring)
    pts = [proj(p["lat"], p["lng"]) for p in ring]
    px, py = proj(fix["lat"], fix["lng"])
    inside_ring = False
    for (ax, ay), (bx, by) in zip(pts, pts[1:]):
        if (ay > py) != (by > py) and px < (bx - ax) * (py - ay) / (by - ay) + ax:
            inside_ring = not inside_ring
    edge = min(_seg_dist(px, py, ax, ay, bx, by) for (ax, ay), (bx, by) in zip(pts, pts[1:]))
    s = slack_m(fix["accuracy_m"], factor, max_slack_m)
    return {
        "inside_ring": inside_ring,
        "distance_to_edge_m": edge,
        "slack_m": s,
        "inside": inside_ring or edge <= s,
    }


def manual_checkin_allowed(stop: dict, fixes: list[dict], now_ms: int, max_distance_m: float,
                           lookback_seconds: int) -> dict:
    """'I'm Here' is offered iff some fix with t_ms in [now - lookback, now] is within
    max_distance_m of the stop centre (accuracy is NOT added: the button is the fallback for bad fixes)."""
    lo = now_ms - lookback_seconds * 1000
    best = None
    for f in fixes:
        if lo <= f["t_ms"] <= now_ms:
            d = haversine_m(stop["lat"], stop["lng"], f["lat"], f["lng"])
            best = d if best is None else min(best, d)
    return {"best_distance_m": best, "allowed": best is not None and best <= max_distance_m}
