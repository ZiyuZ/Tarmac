import json
import os
import subprocess
import sys
import threading
import unittest
from decimal import Decimal
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from tempfile import TemporaryDirectory
from textwrap import dedent
from typing import ClassVar
from unittest.mock import patch

if not sys.flags.isolated:  # Keep -I tests on the installed package.
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import tarmac_job


class _Handler(BaseHTTPRequestHandler):
    received: ClassVar[list] = []

    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        type(self).received.append(
            (self.path, self.headers["Content-Type"], json.loads(body))
        )
        self.send_response(204)
        self.end_headers()

    def log_message(self, *args):
        pass


class TarmacJobTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = HTTPServer(("127.0.0.1", 0), _Handler)
        cls.thread = threading.Thread(target=cls.server.serve_forever, daemon=True)
        cls.thread.start()
        cls.url = f"http://127.0.0.1:{cls.server.server_port}/report"

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()
        cls.thread.join()

    def setUp(self):
        _Handler.received.clear()

    def test_from_env(self):
        with TemporaryDirectory() as tmp:
            env = {
                "TARMAC_REPORT_URL": "  http://worker/report  ",
                "TARMAC_JOB_ID": "job-1",
                "TARMAC_JOB_NAME": "train",
                "TARMAC_BATCH_ID": "batch-1",
                "TARMAC_OUTPUT_DIR": tmp,
            }
            with patch.dict(os.environ, env, clear=True):
                reporter = tarmac_job.Reporter.from_env(timeout=5, strict=True)
            self.assertEqual(reporter.report_url, "http://worker/report")
            self.assertEqual(
                (reporter.job_id, reporter.job_name, reporter.batch_id),
                ("job-1", "train", "batch-1"),
            )
            self.assertEqual(
                (reporter.output_dir, reporter.artifacts_dir),
                (Path(tmp), Path(tmp) / "artifacts"),
            )
            self.assertEqual(
                (reporter.timeout, reporter.strict, reporter.enabled), (5, True, True)
            )
            env["TARMAC_ARTIFACTS_DIR"] = "custom"
            with patch.dict(os.environ, env, clear=True):
                self.assertEqual(
                    tarmac_job.Reporter.from_env().artifacts_dir, Path("custom")
                )
        with patch.dict(os.environ, {}, clear=True):
            defaults = tarmac_job.Reporter.from_env()
            self.assertEqual(defaults.output_dir, Path("."))
            self.assertEqual(defaults.artifacts_dir, Path("artifacts"))
            self.assertFalse(defaults.enabled)

    def test_epoch_is_a_coordinate_without_an_invented_step(self):
        reporter = tarmac_job.Reporter(report_url=self.url, strict=True)
        self.assertTrue(reporter.metrics(phase="val", epoch=3, loss=0.42))
        payload = _Handler.received.pop()[2]
        self.assertEqual(
            payload, {"phase": "val", "metrics": {"epoch": 3, "loss": 0.42}}
        )
        self.assertIsInstance(payload["metrics"]["epoch"], int)

    def test_epoch_progress(self):
        reporter = tarmac_job.Reporter(report_url=self.url, strict=True)
        self.assertTrue(reporter.progress(epoch=0))
        self.assertTrue(reporter.progress(epoch=1, total=8))
        self.assertTrue(reporter.progress(epoch=2, percent=30))
        self.assertEqual(
            [body for _, _, body in _Handler.received],
            [
                {"metrics": {"epoch": 0}},
                {"metrics": {"epoch": 1}, "percent": 12.5},
                {"metrics": {"epoch": 2}, "percent": 30},
            ],
        )

    def test_reports_to_local_worker(self):
        reporter = tarmac_job.Reporter(report_url=self.url, timeout=5)
        self.assertTrue(
            reporter.report(
                step=3, percent=50, message="half", metrics={"loss": 1.5}, phase="train"
            )
        )
        self.assertTrue(reporter.progress(step=2, total=8))
        self.assertTrue(reporter.metrics({"val/AP": 0.5}, step=4, fps=10))
        self.assertTrue(reporter.summary({"val/AP": 0.6}, loss=0.2))
        self.assertTrue(reporter.message("done", step=5))
        for path, content_type, _ in _Handler.received:
            self.assertEqual((path, content_type), ("/report", "application/json"))
        self.assertEqual(
            [body for _, _, body in _Handler.received],
            [
                {
                    "step": 3,
                    "percent": 50,
                    "message": "half",
                    "metrics": {"loss": 1.5},
                    "phase": "train",
                },
                {"step": 2, "percent": 25.0},
                {"step": 4, "metrics": {"val/AP": 0.5, "fps": 10}, "phase": "train"},
                {"metrics": {"val/AP": 0.6, "loss": 0.2}, "phase": "summary"},
                {"step": 5, "message": "done"},
            ],
        )

    def test_metrics_preserve_integers_in_json(self):
        reporter = tarmac_job.Reporter(report_url=self.url)
        count = 2**53 + 1  # Not exactly representable as a float.
        self.assertTrue(reporter.metrics(step=7, count=count, lr=Decimal("1.25e-7")))
        body = _Handler.received[0][2]
        self.assertIs(type(body["step"]), int)
        self.assertIs(type(body["metrics"]["count"]), int)
        self.assertEqual(body["metrics"], {"count": count, "lr": 1.25e-7})

    def test_disabled_and_strict(self):
        reporter = tarmac_job.Reporter()
        self.assertFalse(reporter.enabled)
        self.assertFalse(reporter.report(step=1))
        with self.assertRaises(RuntimeError):
            tarmac_job.Reporter(strict=True).report(step=1)
        bad_url = tarmac_job.Reporter(report_url="not-a-url")
        self.assertFalse(bad_url.report(step=1))
        with self.assertRaises(ValueError):
            tarmac_job.Reporter(report_url="not-a-url", strict=True).report(step=1)

    def test_parameter_validation(self):
        reporter = tarmac_job.Reporter()
        for kwargs in (
            {},
            {"step": True},
            {"step": float("nan")},
            {"percent": -1},
            {"percent": 101},
            {"message": " "},
            {"metrics": {}},
            {"metrics": {" ": 1}},
            {"metrics": {"loss": False}},
            {"metrics": {"loss": float("inf")}},
            {"step": 1, "phase": ""},
        ):
            with (
                self.subTest(kwargs=kwargs),
                self.assertRaises((TypeError, ValueError)),
            ):
                reporter.report(**kwargs)
        for kwargs in (
            {"total": 10},
            {"percent": 5, "step": 1, "total": 10},
            {"step": 1, "total": 0},
            {"step": 0, "epoch": 0},
            {"step": 1, "epoch": 1, "total": 10},
            {"percent": 5, "epoch": 1, "total": 10},
            {"epoch": 1, "total": 0},
            {"epoch": 3, "total": 2},
            {"epoch": float("nan")},
        ):
            with self.subTest(kwargs=kwargs), self.assertRaises(ValueError):
                reporter.progress(**kwargs)
        with self.assertRaises(TypeError):
            reporter.progress(epoch=True)

    def test_artifact_paths(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            reporter = tarmac_job.Reporter(
                output_dir=root, artifacts_dir=root / "artifacts"
            )
            path = reporter.artifact("nested/run.txt")
            self.assertEqual(
                path, (root / "artifacts" / "nested" / "run.txt").resolve()
            )
            self.assertTrue(path.parent.is_dir())
            for name in ("", "/tmp/out", "../escape"):
                with self.subTest(name=name), self.assertRaises(ValueError):
                    reporter.artifact(name)

    def test_config_and_conclusion(self):
        reporter = tarmac_job.Reporter(report_url=self.url, strict=True)
        config = {"name": "实验", "data": [1, 0.01, None, {"p": True}]}
        self.assertTrue(reporter.config(config))
        self.assertTrue(reporter.config({}))
        self.assertTrue(reporter.report(conclusion="Run 1\nOK", metrics={"f1": 1}))
        self.assertTrue(reporter.conclusion("完成"))
        self.assertEqual(
            [body for _, _, body in _Handler.received],
            [
                {"config": config},
                {"config": {}},
                {"conclusion": "Run 1\nOK", "metrics": {"f1": 1}},
                {"conclusion": "完成"},
            ],
        )
        offline = tarmac_job.Reporter()
        for bad in ({"x": float("nan")}, {1: "x"}, [], {"key": object()}):
            with self.subTest(config=bad), self.assertRaises((TypeError, ValueError)):
                offline.config(bad)
        with self.assertRaises(ValueError):
            offline.conclusion("  ")

    def test_track_coordinates_and_throttling(self):
        reporter = tarmac_job.Reporter(report_url=self.url, strict=True)
        items = ["a", "b"]
        self.assertEqual(list(reporter.track(items)), items)
        self.assertEqual(
            list(reporter.track(iter(items), unit="epoch", total=2)), items
        )
        self.assertEqual(
            list(reporter.track(iter(range(10)), unit="step", min_interval=3600)),
            list(range(10)),
        )
        self.assertEqual(list(reporter.track([])), [])
        # An underestimated total cannot produce 100% before normal exhaustion.
        self.assertEqual(list(reporter.track(items, unit="epoch", total=1)), items)
        self.assertEqual(
            [body for _, _, body in _Handler.received],
            [
                {"percent": 50},
                {"percent": 100},
                {"percent": 50, "metrics": {"epoch": 1}},
                {"percent": 100, "metrics": {"epoch": 2}},
                {"step": 1},
                {"step": 10},
                {"percent": 100, "metrics": {"epoch": 2}},
            ],
        )
        for options in (
            {"total": True},
            {"total": 0},
            {"total": -1},
            {"unit": "guess"},
            {"min_interval": -1},
        ):
            with self.subTest(options=options), self.assertRaises(ValueError):
                list(reporter.track(items, **options))
        with self.assertRaises(ValueError):
            list(reporter.track(iter(items)))

    def test_interrupted_track_does_not_finish(self):
        reporter = tarmac_job.Reporter(report_url=self.url, strict=True)
        for item in reporter.track(range(2), min_interval=0):
            if item == 0:
                self.assertEqual(_Handler.received, [])
            else:
                break
        with self.assertRaises(RuntimeError):
            for _ in reporter.track(range(1)):
                raise RuntimeError("body failed")

        def truncated_source():
            yield 1
            raise RuntimeError("source failed before exhaustion")

        with self.assertRaises(RuntimeError):
            list(reporter.track(truncated_source(), total=1))
        self.assertEqual([body for _, _, body in _Handler.received], [{"percent": 50}])

    def test_save_artifacts_offline(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            reporter = tarmac_job.Reporter(artifacts_dir=root / "artifacts")
            data = {"曲线": [1, 2, 3]}
            saved = reporter.save_json("results/chart.json", data)
            self.assertEqual(json.loads(saved.read_text(encoding="utf-8")), data)
            with self.assertRaises(ValueError):
                reporter.save_json("results/chart.json", {"nan": float("nan")})
            self.assertEqual(json.loads(saved.read_text(encoding="utf-8")), data)
            text = reporter.save_text("nested/out.txt", "完成")
            self.assertEqual(text.read_text(encoding="utf-8"), "完成")
            original = root / "example.bin"
            original.write_bytes(b"\0\xff")
            copy = reporter.save_artifact(original)
            self.assertEqual(copy.read_bytes(), original.read_bytes())
            self.assertEqual(reporter.save_artifact(copy), copy)
            self.assertEqual(
                reporter.save_artifact(original, "nested/copy"), text.parent / "copy"
            )
            with self.assertRaises(ValueError):
                reporter.save_artifact(original, "../escape")

    def run_job(self, script, url=None):
        # Exercise the real module-level reporter with its own import and exit hooks.
        module_dir = str(Path(tarmac_job.__file__).parent)
        setup = f"import sys; sys.path.insert(0, {module_dir!r}); import tarmac_job as job\n"
        result = subprocess.run(
            [sys.executable, "-I", "-c", setup + dedent(script)],
            env={**os.environ, "TARMAC_REPORT_URL": self.url if url is None else url},
            capture_output=True,
            text=True,
            timeout=12,
            check=False,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        return result.stderr

    def test_background_coalesces_only_progress_and_flushes_at_exit(self):
        self.run_job("""
            import threading
            entered, release = threading.Event(), threading.Event()
            send = job.Reporter._post
            def delayed(self, body):
                entered.set()
                assert release.wait(4)
                return send(self, body)
            job.Reporter._post = delayed
            assert job.message("start")
            assert entered.wait(2)
            config = {"layers": [3]}
            assert job.config(config)
            config["layers"].append(5)
            for i in range(1, 1000):
                assert job.progress(step=i)
            for i in range(1, 5):
                assert job.progress(epoch=i, total=4)
            for i in range(3):
                assert job.metrics(step=i, loss=i)
            assert job.progress(100)
            assert job.progress(1)
            assert job.report(phase="val", percent=2)
            assert job.summary(loss=0)
            assert not job.flush(timeout=0)
            release.set()
            assert job.flush(timeout=4)
            assert job.conclusion("atexit")
        """)
        self.assertEqual(
            [body for _, _, body in _Handler.received],
            [
                {"message": "start"},
                {"config": {"layers": [3]}},
                {"step": 999},
                *[{"metrics": {"epoch": i}, "percent": i * 25} for i in range(1, 5)],
                *[
                    {"step": i, "metrics": {"loss": i}, "phase": "train"}
                    for i in range(3)
                ],
                {"percent": 100},
                {"percent": 1},
                {"phase": "val", "percent": 2},
                {"phase": "summary", "metrics": {"loss": 0}},
                {"conclusion": "atexit"},
            ],
        )

    def test_offline_and_transport_errors(self):
        self.run_job(
            """
            import threading
            assert not job.enabled and not job.config({})
            assert not job.conclusion("done") and not job.flush()
            assert list(job.track(range(3))) == [0, 1, 2]
            assert all(t.name != "tarmac-reports" for t in threading.enumerate())
        """,
            url="",
        )
        self.run_job(
            """
            assert job.enabled and job.summary(score=3)
            assert not job.flush(timeout=3)
            assert job.flush(timeout=0)
        """,
            url="not-a-url",
        )

    @unittest.skipUnless(hasattr(os, "fork"), "requires fork")
    def test_fork_starts_fresh_outbox(self):
        self.run_job("""
            import os, threading
            parent = os.getpid()
            entered, release = threading.Event(), threading.Event()
            send = job.Reporter._post
            def delayed(self, body):
                if os.getpid() == parent:
                    entered.set()
                    assert release.wait(5)
                return send(self, body)
            job.Reporter._post = delayed
            assert job.message("parent") and entered.wait(2)
            assert job.summary(loss=5)
            child = os.fork()
            if not child:
                os._exit(0 if job.message("child") and job.flush(timeout=3) else 1)
            _, status = os.waitpid(child, 0)
            release.set()
            assert status == 0 and job.flush(timeout=3)
        """)
        self.assertEqual(
            [body for _, _, body in _Handler.received],
            [
                {"message": "child"},
                {"message": "parent"},
                {"phase": "summary", "metrics": {"loss": 5}},
            ],
        )

    def test_saturation_is_bounded_and_visible_to_caller(self):
        self.run_job("""
            import threading
            entered, release = threading.Event(), threading.Event()
            def delayed(self, body):
                entered.set()
                return release.wait(3)
            job.Reporter._post = delayed
            reporter = job._BackgroundReporter(report_url="http://fake", timeout=0.05)
            assert reporter.message("sending") and entered.wait(1)
            for index in range(reporter.outbox.capacity):
                assert reporter.metrics(step=index, loss=0.5)
            assert not reporter.summary(loss=0)
            release.set()
            assert not reporter.outbox.flush(2)
            assert reporter.outbox.flush(0)
        """)
