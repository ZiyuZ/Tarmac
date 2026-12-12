import json
import os
import sys
import threading
import unittest
from decimal import Decimal
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from tempfile import TemporaryDirectory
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
        self.assertEqual(payload, {"phase": "val", "metrics": {"epoch": 3, "loss": 0.42}})
        self.assertIsInstance(payload["metrics"]["epoch"], int)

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
        self.assertEqual(len(_Handler.received), 5)
        self.assertEqual({item[0] for item in _Handler.received}, {"/report"})
        self.assertEqual({item[1] for item in _Handler.received}, {"application/json"})
        bodies = [item[2] for item in _Handler.received]
        self.assertEqual(
            bodies[0],
            {
                "step": 3,
                "percent": 50,
                "message": "half",
                "metrics": {"loss": 1.5},
                "phase": "train",
            },
        )
        self.assertEqual(bodies[1], {"step": 2, "percent": 25.0})
        self.assertEqual(
            bodies[2],
            {"step": 4, "metrics": {"val/AP": 0.5, "fps": 10}, "phase": "train"},
        )
        self.assertEqual(
            bodies[3], {"metrics": {"val/AP": 0.6, "loss": 0.2}, "phase": "summary"}
        )
        self.assertEqual(bodies[4], {"step": 5, "message": "done"})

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
        with self.assertRaises(ValueError):
            reporter.progress(total=10)
        with self.assertRaises(ValueError):
            reporter.progress(percent=5, step=1, total=10)
        with self.assertRaises(ValueError):
            reporter.progress(step=1, total=0)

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
