"""Check the shared fixtures without scheduling connections."""
import json
import unittest
from pathlib import Path


REQUIRED = """
link-wifi link-cellular reconnect-wifi reconnect-cellular sole-failure pending
early-exhaustion link-tunnel reconnect-tunnel direct-only empty early-win ports
duplicate-dns duplicate-ip no-welcome inclusive outside held-exhaustion held-loss
silent-tunnel wrong-direct wrong-tunnel wrong-only terminal change-held change-race
change-open change-wait disconnect disconnect-wait retry-reset retry-round manual
lost-claim
""".split()

INPUT = "open welcome authenticated fail pin revoked drop".split()
CONTROL = "change retry stop".split()
RESULT = "start fail pin revoked timeout cancel close drop win claim".split()
ROUND = "wait cancelWait restart stop untrusted idle".split()


def unique_object(items):
    obj = dict(items)
    if len(items) != len(obj):
        raise ValueError("duplicate key")
    return obj


class Cases(unittest.TestCase):
    def setUp(self):
        path = Path(__file__).with_name("cases.json")
        data = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=unique_object)
        self.assertEqual(set(data), {"version", "cases"})
        self.assertIs(type(data["version"]), int)
        self.assertEqual(data["version"], 1)
        self.assertIsInstance(data["cases"], list)
        self.rows = {row["id"]: row for row in data["cases"]}
        self.assertEqual(len(data["cases"]), len(self.rows))

    def test_inventory(self):
        self.assertFalse(set(REQUIRED) - self.rows.keys())
        for mode in ("link", "reconnect"):
            wifi = self.rows[mode + "-wifi"]
            cellular = self.rows[mode + "-cellular"]
            self.assertEqual(wifi["input"]["mode"], mode)
            self.assertEqual(wifi["input"]["network"], "wifi")
            self.assertEqual(dict(wifi["input"], network="cellular"), cellular["input"])
            self.assertEqual(wifi["expected"], cellular["expected"])
            self.assertEqual([(e["ms"], e["candidate"]) for e in wifi["expected"]
                              if e["op"] == "start"], [(0, "a"), (250, "b"), (400, "t"), (500, "c")])
        waits = [e["delay"] for e in self.rows["retry-reset"]["expected"] if e["op"] == "wait"]
        self.assertEqual(waits, [500, 1000, 2000, 4000, 8000, 10000, 10000, 500])
        for name, arrival, winner in (("inclusive", 750, "a"), ("outside", 751, "t")):
            row = self.rows[name]
            self.assertEqual([(e["ms"], e["candidate"]) for e in row["input"]["events"]
                              if e["op"] == "welcome"], [(600, "t"), (arrival, "a")])
            self.assertEqual([(e["ms"], e["candidate"]) for e in row["expected"]
                              if e["op"] == "win"], [(750, winner)])

    def test_rows(self):
        for name, row in self.rows.items():
            with self.subTest(case=name):
                self.assertRegex(name, r"^[a-z][a-z0-9-]*$")
                self.assertEqual(set(row), {"id", "input", "expected"})
                source = row["input"]
                self.assertEqual(set(source), {"mode", "network", "direct", "app",
                                               "tunnel", "until", "events"})
                self.assertIn(source["mode"], ("link", "reconnect"))
                self.assertIn(source["network"], ("wifi", "cellular"))
                self.assertIs(type(source["tunnel"]), bool)
                self.assertIs(type(source["until"]), int)
                self.assertIsInstance(source["direct"], list)
                self.assertLessEqual(len(source["direct"]), 8)
                endpoints = source["direct"].copy()
                if source["mode"] == "link":
                    self.assertIsNone(source["app"])
                    self.assertTrue(endpoints or source["tunnel"])
                    self.assertLessEqual(len({ep["port"] for ep in endpoints}), 1)
                if source["app"] is not None:
                    endpoints.append(source["app"])
                ids = set()
                for ep in endpoints:
                    self.assertEqual(set(ep), {"id", "host", "port"})
                    self.assertRegex(ep["id"], r"^[a-su-z]$")
                    self.assertNotIn(ep["id"], ids)
                    ids.add(ep["id"])
                    self.assertRegex(ep["host"], r"^[a-zA-Z0-9.:-]{1,253}$")
                    self.assertIs(type(ep["port"]), int)
                    self.assertIn(ep["port"], range(1, 65536))
                if source["tunnel"]:
                    ids.add("t")
                self.check_events(source["events"], source["until"], ids, INPUT, CONTROL)
                self.check_events(row["expected"], source["until"], ids, RESULT, ROUND)
                self.check_trace(source, row["expected"])

    def check_events(self, events, until, ids, targeted, global_ops):
        self.assertIsInstance(events, list)
        previous = 0
        for e in events:
            self.assertIs(type(e["ms"]), int)
            self.assertTrue(previous <= e["ms"] <= until)
            previous = e["ms"]
            self.assertIs(type(e["round"]), int)
            self.assertGreater(e["round"], 0)
            fields = {"round", "ms", "op"}
            if e["op"] in targeted:
                fields.add("candidate")
                self.assertIn(e["candidate"], ids)
            else:
                self.assertIn(e["op"], global_ops)
                if e["op"] == "wait":
                    fields.add("delay")
                    self.assertIs(type(e["delay"]), int)
                    self.assertGreater(e["delay"], 0)
            self.assertEqual(set(e), fields)

    def check_trace(self, source, trace):
        # Index observations only. Never infer launches or choices from inputs.
        def index(events):
            result = {}
            for e in events:
                key = (e["round"], e.get("candidate"), e["op"])
                self.assertNotIn(key, result)
                result[key] = e["ms"]
            return result

        signals = index(source["events"])
        effects = index(trace)
        rounds = sorted({r for r, _, _ in effects})
        self.assertTrue(rounds)
        self.assertEqual(rounds, list(range(1, len(rounds) + 1)))
        origins = {1: 0}
        for e in trace:
            r, ms = e["round"], e["ms"]
            if e["op"] == "restart":
                origins[r + 1] = ms
            if e["op"] == "wait":
                due = ms + e["delay"]
                if (r, None, "cancelWait") in effects:
                    cancelled = effects[r, None, "cancelWait"]
                    self.assertTrue(ms <= cancelled < due)
                    self.assertIn(cancelled, [effects.get((r, None, op)) for op in ("restart", "stop")])
                elif due <= source["until"]:
                    origins[r + 1] = due
        self.assertEqual(sorted(origins), rounds)
        for r, origin in origins.items():
            self.assertEqual(min(ms for (n, _, op), ms in effects.items()
                                 if n == r and op in ("start", "idle")), origin)
        winners = set()
        for (r, c, op), ms in effects.items():
            if c is None:
                continue
            self.assertLessEqual(effects[r, c, "start"], ms)
            if op in ("pin", "fail", "revoked", "drop"):
                self.assertEqual(signals[r, c, op], ms)
            if op == "start":
                exits = [k for k in ("cancel", "pin", "fail", "revoked", "timeout", "win")
                         if (r, c, k) in effects]
                if not exits:
                    # A held tunnel has already finished greeting.
                    self.assertEqual(c, "t")
                    self.assertLessEqual(signals[r, c, "welcome"], effects[r, c, "close"])
                self.assertLessEqual(len(exits), 1)
            if op == "win":
                self.assertNotIn(r, winners)
                winners.add(r)
                self.assertTrue(any(signals.get((r, c, k), ms + 1) <= ms
                                    for k in ("welcome", "authenticated")))
                if source["mode"] == "link":
                    self.assertEqual(effects[r, c, "claim"], ms)
            if op == "claim":
                self.assertEqual(source["mode"], "link")
                self.assertEqual(effects[r, c, "win"], ms)
            if op == "close":
                self.assertTrue(any(signals.get((r, c, k), ms + 1) <= ms
                                    for k in ("open", "welcome", "authenticated")))
        self.assertLessEqual(sum(op == "claim" for _, _, op in effects), 1)
        for (r, c, op), ms in signals.items():
            self.assertIn(r, rounds)
            if c is None:
                self.assertEqual(effects[r, None, "stop" if op == "stop" else "restart"], ms)
                continue
            self.assertLessEqual(effects[r, c, "start"], ms)
            if op in ("open", "welcome", "authenticated") and (
                (r, c, "win") not in effects or (r, c, "drop") in effects or r < rounds[-1]
            ):
                self.assertIn((r, c, "close"), effects)


if __name__ == "__main__":
    unittest.main()
