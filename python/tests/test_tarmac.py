import json
import os
import subprocess
import sys
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from tempfile import TemporaryDirectory
from textwrap import dedent
from unittest.mock import patch

if not sys.flags.isolated:  # Keep -I tests on the installed package.
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import tarmac


class _Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        if (
            self.path != "/report"
            or self.headers.get_content_type() != "application/json"
        ):
            self.send_error(400)
            return
        body = self.rfile.read(int(self.headers["Content-Length"]))
        self.server.received.append(json.loads(body))
        self.send_response(204)
        self.end_headers()

    def log_message(self, *args):
        pass


class TarmacTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = HTTPServer(("127.0.0.1", 0), _Handler)
        thread = threading.Thread(target=cls.server.serve_forever, daemon=True)
        thread.start()
        cls.addClassCleanup(thread.join)
        cls.addClassCleanup(cls.server.server_close)
        cls.addClassCleanup(cls.server.shutdown)

    def setUp(self):
        self.server.received = []

    def run_job(self, script, **env):
        # Import once per process to exercise environment parsing, fork and exit hooks.
        module_dir = str(Path(tarmac.__file__).parent)
        setup = (
            f"import sys; sys.path.insert(0, {module_dir!r}); import tarmac as job\n"
        )
        base = {k: v for k, v in os.environ.items() if not k.startswith("TARMAC_")}
        base["TARMAC_REPORT_URL"] = (
            f" http://127.0.0.1:{self.server.server_port}/report "
        )
        result = subprocess.run(
            [sys.executable, "-I", "-c", setup + dedent(script)],
            env={**base, **env},
            check=False,
            capture_output=True,
            text=True,
            timeout=12,
        )
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_protocol_and_metadata(self):
        self.run_job(
            """
            from pathlib import Path
            from types import MappingProxyType
            assert job.enabled
            assert (job.job_id, job.job_name, job.batch_id) == ("j", "train", "b")
            assert job.output_dir == Path("out") and job.artifacts_dir == Path("custom")
            from decimal import Decimal
            assert job.config({})
            assert job.progress(25, label="Epoch 1/4")
            assert job.message("已完成检查")
            assert job.metrics(MappingProxyType({"epoch": 1, "count": 2**53 + 1, "lr": Decimal("1e-7")}))
            assert job.metrics({"loss": 0.2, "AP@1s": 0.1}, phase="val", step=2)
            assert job.result({"score": 1}, conclusion="完成")
            assert job.flush(timeout=4)
            """,
            TARMAC_JOB_ID="j",
            TARMAC_JOB_NAME="train",
            TARMAC_BATCH_ID="b",
            TARMAC_OUTPUT_DIR="out",
            TARMAC_ARTIFACTS_DIR="custom",
        )
        self.assertEqual(
            self.server.received,
            [
                {"config": {}},
                {"percent": 25, "label": "Epoch 1/4"},
                {"message": "已完成检查"},
                {
                    "phase": "train",
                    "metrics": {"epoch": 1, "count": 2**53 + 1, "lr": 1e-7},
                },
                {"step": 2, "metrics": {"loss": 0.2, "AP@1s": 0.1}, "phase": "val"},
                {"phase": "summary", "metrics": {"score": 1}, "conclusion": "完成"},
            ],
        )
        self.assertIs(type(self.server.received[3]["metrics"]["count"]), int)

    def test_report_precision_on_the_wire(self):
        self.run_job("""
            values = {"epoch": 0.25007303534910896, "loss": 0.6871535181999207,
                      "lr": 1.23456789e-7, "count": 12345678}
            assert job.metrics(values, step=1.23456789)
            assert job.config({"loss": values["loss"]})
            assert job.progress(100 / 3, label="Training")
            assert job.progress(99.99999999)
            assert job.progress(100)
            assert job.result({"offset": -0.12345678}, conclusion="score 0.12345678")
            assert job.flush()
        """)
        self.assertEqual(
            self.server.received,
            [
                {
                    "phase": "train",
                    "step": 1.23457,
                    "metrics": {
                        "epoch": 0.250073,
                        "loss": 0.687154,
                        "lr": 1.23457e-7,
                        "count": 12345678,
                    },
                },
                {"config": {"loss": 0.6871535181999207}},
                {"percent": 33.3333, "label": "Training"},
                {"percent": 99.9999},
                {"percent": 100},
                {
                    "phase": "summary",
                    "metrics": {"offset": -0.123457},
                    "conclusion": "score 0.12345678",
                },
            ],
        )

    def test_precision_from_worker(self):
        for digits, expected in [(0, 1.23456789), (3, 1.23), (8, 1.2345679)]:
            self.run_job(
                'assert job.metrics({"loss": 1.23456789})',
                TARMAC_REPORT_DIGITS=str(digits),
            )
            self.assertEqual(self.server.received[-1]["metrics"]["loss"], expected)

    def test_resource_paths(self):
        self.run_job(
            """
            from pathlib import Path
            assert job.project_resources_dir == Path("/data/project files")
            assert job.resources_dir == Path("/data/shared")
            assert job.resource("imagenet") / "train" == Path("/mnt/data/图像 v1/train").absolute()
            assert job.resource("labels.csv") == Path("/data/shared/labels.csv").absolute()
            assert "resource" in job.__all__
            assert not job.enabled
            """,
            TARMAC_PROJECT_RESOURCES_DIR="/data/project files",
            TARMAC_RESOURCES_DIR="/data/shared",
            TARMAC_RESOURCES=json.dumps(
                {
                    "imagenet": str(Path("/mnt/data/图像 v1").absolute()),
                    "labels.csv": str(Path("/data/shared/labels.csv").absolute()),
                }
            ),
            TARMAC_REPORT_URL="",
        )
        self.run_job(
            """
            assert job.project_resources_dir is None
            assert job.resources_dir is None
            try:
                job.resource("dataset")
            except KeyError as exc:
                assert "dataset" in str(exc) and "TARMAC_RESOURCES" in str(exc)
            else:
                raise AssertionError("missing resource did not raise")
            """,
            TARMAC_RESOURCES_DIR="",
        )

    def test_offline_and_artifact_paths(self):
        with TemporaryDirectory() as tmp:
            self.run_job(
                """
                import threading
                assert not job.enabled and not job.progress(1) and not job.flush()
                assert not job.message("offline")
                assert all(t.name != "tarmac-reports" for t in threading.enumerate())
                assert job.artifacts_dir == job.output_dir / "artifacts"
                path = job.artifact("nested/run.txt")
                assert path == (job.artifacts_dir / "nested/run.txt").resolve()
                assert path.parent.is_dir()
                for name in ("", str(path), "../escape"):
                    try:
                        job.artifact(name)
                    except ValueError:
                        continue
                    raise AssertionError(name)
                """,
                TARMAC_REPORT_URL="",
                TARMAC_OUTPUT_DIR=tmp,
            )

    def test_transport_failure_is_observed_once(self):
        self.run_job(
            """
            assert job.message("queued")
            assert not job.flush(timeout=3)
            assert job.flush(timeout=0)
            """,
            TARMAC_REPORT_URL="not-a-url",
        )

    def test_coalescing_snapshots_and_exit_flush(self):
        self.run_job("""
            import threading
            entered, release = threading.Event(), threading.Event()
            send = job._post
            def delayed(body):
                entered.set()
                assert release.wait(4)
                return send(body)
            job._post = delayed
            assert job.message("start") and entered.wait(2)
            config = {"layers": [3, None, True]}
            assert job.config(config)
            config["layers"].append(5)
            for i in range(1000):
                assert job.progress(label=f"Chunk {i}")
            for i in range(3):
                assert job.progress(i, label=f"Frame {i}")
            assert job.message("checkpoint")
            assert job.message("checkpoint")
            assert job.progress(3, label="Frame 3")
            for i in range(2):
                assert job.metrics({"loss": i})
            for percent in (100, 1):
                assert job.progress(percent)
            assert job.progress(2, label="eval")
            assert not job.flush(timeout=0)
            release.set()
            assert job.flush(timeout=4)
            assert job.result(conclusion="atexit")
        """)
        self.assertEqual(
            self.server.received,
            [
                {"message": "start"},
                {"config": {"layers": [3, None, True]}},
                {"label": "Chunk 999"},
                {"percent": 2, "label": "Frame 2"},
                {"message": "checkpoint"},
                {"message": "checkpoint"},
                {"percent": 3, "label": "Frame 3"},
                {"phase": "train", "metrics": {"loss": 0}},
                {"phase": "train", "metrics": {"loss": 1}},
                {"percent": 100},
                {"percent": 1},
                {"label": "eval", "percent": 2},
                {"conclusion": "atexit"},
            ],
        )

    @unittest.skipUnless(hasattr(os, "fork"), "requires fork")
    def test_fork_starts_fresh_outbox(self):
        self.run_job("""
            import os, threading
            parent = os.getpid()
            entered, release = threading.Event(), threading.Event()
            send = job._post
            def delayed(body):
                if os.getpid() == parent:
                    entered.set()
                    assert release.wait(5)
                return send(body)
            job._post = delayed
            assert job.message("parent") and entered.wait(2)
            assert job.progress(5)
            child = os.fork()
            if not child:
                ok = job.message("child") and job.flush(timeout=3)
                os._exit(0 if ok else 1)
            _, status = os.waitpid(child, 0)
            release.set()
            assert status == 0 and job.flush(timeout=3)
        """)
        self.assertEqual(
            self.server.received,
            [
                {"message": "child"},
                {"message": "parent"},
                {"percent": 5},
            ],
        )

    def test_saturation_is_bounded_and_visible_to_caller(self):
        self.run_job("""
            import threading
            entered, release = threading.Event(), threading.Event()
            def delayed(body):
                entered.set()
                return release.wait(3)
            job._post = delayed
            job._TIMEOUT = 0.05
            assert job.message("sending") and entered.wait(1)
            for i in range(job._outbox.capacity):
                assert job.metrics({"index": i})
            assert not job.result(conclusion="overflow")
            release.set()
            assert not job.flush(timeout=2)
            assert job.flush(timeout=0)
        """)

    def test_final_numbers_or_text_alone(self):
        self.run_job("""
            assert job.result({"score": 0.4})
            assert job.result(conclusion="done")
        """)
        self.assertEqual(
            self.server.received,
            [{"phase": "summary", "metrics": {"score": 0.4}}, {"conclusion": "done"}],
        )


class InputTests(unittest.TestCase):
    @patch.object(tarmac, "_resources", {"imagenet": Path("/datasets/imagenet")})
    def test_resource_requires_root_name(self):
        with self.assertRaisesRegex(KeyError, "ImageNet"):
            tarmac.resource("ImageNet")
        for name in ("", " ", ".", "..", "data/train", r"data\train", "/data"):
            with self.assertRaises(ValueError):
                tarmac.resource(name)

    def test_invalid_resource_paths(self):
        for raw in (
            "{",
            "[]",
            '{"dataset": null}',
            '{"dataset": ""}',
            '{"dataset": "local"}',
        ):
            with self.assertRaisesRegex(ValueError, "TARMAC_RESOURCES"):
                tarmac._resource_paths(raw)

    def test_invalid_config(self):
        for bad in ({"x": float("nan")}, {1: "x"}, [], {"key": object()}):
            with self.subTest(config=bad), self.assertRaises((TypeError, ValueError)):
                tarmac.config(bad)

    def test_progress_validation(self):
        for kwargs in (
            {},
            {"percent": float("nan")},
            {"percent": -1},
            {"percent": 101},
            {"percent": 100.0000001},
            {"label": " "},
            {"percent": 50, "label": ""},
        ):
            with self.subTest(kwargs=kwargs), self.assertRaises(ValueError):
                tarmac.progress(**kwargs)
        for bad in (True, "12"):
            with self.subTest(percent=bad), self.assertRaises(TypeError):
                tarmac.progress(bad)
        for bad in ("", "  ", None, 1):
            with self.subTest(message=bad), self.assertRaises(ValueError):
                tarmac.message(bad)

    def test_metric_validation(self):
        for values in ({}, {" ": 1}, {"loss": False}, {"loss": float("inf")}, [1]):
            with (
                self.subTest(values=values),
                self.assertRaises((TypeError, ValueError)),
            ):
                tarmac.metrics(values)
        with self.assertRaises(ValueError):
            tarmac.metrics({"loss": 1}, phase=" ")
        with self.assertRaises(TypeError):
            tarmac.metrics(None, step=1)
        with self.assertRaises(TypeError):
            tarmac.metrics({"loss": 1}, extra=2)

    @patch.object(tarmac._outbox, "put")
    @patch.object(tarmac, "enabled", True)
    def test_result_validation_precedes_delivery(self, put):
        for kwargs in (
            {},
            {"values": {}},
            {"conclusion": "  "},
            {"values": {"f1": 1}, "conclusion": "  "},
            {"values": {"f1": float("nan")}, "conclusion": "invalid"},
        ):
            with self.subTest(kwargs=kwargs), self.assertRaises(ValueError):
                tarmac.result(**kwargs)
        put.assert_not_called()


class TrackingTests(unittest.TestCase):
    def setUp(self):
        self.sent = []
        sending = patch.object(
            tarmac, "_send", lambda data, *args: self.sent.append(data)
        )
        sending.start()
        self.addCleanup(sending.stop)

    def test_track_labels_and_throttling(self):
        items = ["a", "b"]
        self.assertEqual(list(tarmac.track(items)), items)
        self.assertEqual(list(tarmac.track(iter(items), unit="Epoch", total=2)), items)
        self.assertEqual(
            list(tarmac.track(iter(range(10)), unit="文件", min_interval=3600)),
            list(range(10)),
        )
        self.assertEqual(list(tarmac.track([])), [])
        # An underestimated total cannot produce 100% before normal exhaustion.
        self.assertEqual(list(tarmac.track(items, unit="Epoch", total=1)), items)
        self.assertEqual(
            self.sent,
            [
                {"percent": 50},
                {"percent": 100},
                {"percent": 50, "label": "Epoch 1/2"},
                {"percent": 100, "label": "Epoch 2/2"},
                {"label": "文件 1"},
                {"label": "文件 10"},
                {"percent": 100, "label": "Epoch 2/2"},
            ],
        )
        for options in (
            {"total": True},
            {"total": 0},
            {"total": -1},
            {"unit": "  "},
            {"unit": 5},
            {"min_interval": -1},
        ):
            with self.subTest(options=options), self.assertRaises(ValueError):
                list(tarmac.track(items, **options))
        with self.assertRaises(ValueError):
            list(tarmac.track(iter(items)))

    def test_interrupted_track_does_not_finish(self):
        for item in tarmac.track(range(2), min_interval=0):
            if item == 0:
                self.assertEqual(self.sent, [])
            else:
                break
        with self.assertRaises(RuntimeError):
            for _ in tarmac.track(range(1)):
                raise RuntimeError("body failed")

        def truncated_source():
            yield 1
            raise RuntimeError("source failed before exhaustion")

        with self.assertRaises(RuntimeError):
            list(tarmac.track(truncated_source(), total=1))
        self.assertEqual(self.sent, [{"percent": 50}])
