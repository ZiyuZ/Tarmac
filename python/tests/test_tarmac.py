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
from tarmac import Job, LogHandler, Resources, Runtime, job, resources, runtime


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
            f"import sys; sys.path.insert(0, {module_dir!r}); import tarmac; from tarmac import job, resources, runtime\n"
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
            assert (job.execution_id, job.attempt) == ("exec-1", 2)
            assert (runtime.enabled, runtime.node_id, runtime.project, runtime.gpus) == (True, "carlaw", "vision", 2)
            assert runtime.tmp_dir == Path("/tmp/tarmac-exec-1")
            assert job.output_dir == Path("out") and job.artifacts_dir == Path("custom")
            from decimal import Decimal
            assert job.config({})
            assert job.progress(" Epoch 4/10 ", 1, 4)
            assert job.message("已完成检查")
            assert job.metrics(MappingProxyType({"epoch": 1, "count": 2**53 + 1, "lr": Decimal("1e-7")}))
            assert job.metrics({"loss": 0.2, "AP@1s": 0.1}, phase="val", step=2)
            assert job.result({"score": 1}, conclusion="完成")
            assert job.flush(timeout=4)
            """,
            TARMAC_JOB_ID="j",
            TARMAC_JOB_NAME="train",
            TARMAC_BATCH_ID="b",
            TARMAC_EXECUTION_ID="exec-1",
            TARMAC_ATTEMPT="2",
            TARMAC_NODE_ID="carlaw",
            TARMAC_PROJECT="vision",
            TARMAC_GPUS="2",
            TARMAC_TMPDIR="/tmp/tarmac-exec-1",
            TARMAC_OUTPUT_DIR="out",
            TARMAC_ARTIFACTS_DIR="custom",
        )
        self.assertEqual(
            self.server.received,
            [
                {"config": {}},
                {"stage": "Epoch 4/10", "current": 1, "total": 4},
                {"message": "已完成检查"},
                {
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
            assert job.progress("train", 1, 3)
            assert job.progress("train", 99999999, 100000000)
            assert job.progress("train", 100000000, 100000000)
            assert job.result({"offset": -0.12345678}, conclusion="score 0.12345678")
            assert job.flush()
        """)
        self.assertEqual(
            self.server.received,
            [
                {
                    "step": 1.23457,
                    "metrics": {
                        "epoch": 0.250073,
                        "loss": 0.687154,
                        "lr": 1.23457e-7,
                        "count": 12345678,
                    },
                },
                {"config": {"loss": 0.6871535181999207}},
                {"stage": "train", "current": 1, "total": 3},
                {"stage": "train", "current": 99999999, "total": 100000000},
                {"stage": "train", "current": 100000000, "total": 100000000},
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
            assert resources.project_dir == Path("/data/project files")
            assert resources.shared_dir == Path("/data/shared")
            assert resources.path("imagenet") / "train" == Path("/mnt/data/图像 v1/train").absolute()
            assert resources["labels.csv"] == Path("/data/shared/labels.csv").absolute()
            assert resources.get("labels.csv") == Path("/data/shared/labels.csv").absolute()
            assert resources.get("missing") is None
            assert resources.get("missing", Path("/fallback")) == Path("/fallback")
            assert "imagenet" in resources and "missing" not in resources
            assert resources.names() == ("imagenet", "labels.csv")
            assert list(resources) == ["imagenet", "labels.csv"]
            assert len(resources) == 2
            assert set(tarmac.__all__) == {"Job", "LogHandler", "Resources", "Runtime", "__version__", "job", "resources", "runtime"}
            assert not hasattr(tarmac, "resource")
            assert not hasattr(job, "resource")
            assert not hasattr(job, "resources_dir")
            assert not hasattr(job, "project_resources_dir")
            assert not job.enabled and not runtime.enabled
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
            from pathlib import Path
            assert job.dep_names() == ("prep", "train")
            assert job.dep_output("train") / "best.pt" == Path("/data/jobs/b/train/best.pt").absolute()
            try:
                job.dep_output("missing")
            except KeyError as exc:
                assert "missing" in str(exc) and "TARMAC_DEPS" in str(exc)
            else:
                raise AssertionError("missing dep did not raise")
            """,
            TARMAC_DEPS=json.dumps(
                {
                    "train": str(Path("/data/jobs/b/train").absolute()),
                    "prep": str(Path("/data/jobs/b/prep").absolute()),
                }
            ),
            TARMAC_REPORT_URL="",
        )
        self.run_job(
            """
            assert resources.project_dir is None
            assert resources.shared_dir is None
            assert resources.names() == () and len(resources) == 0
            assert job.dep_names() == ()
            assert runtime.node_id == "" and runtime.project == "" and runtime.gpus == 0 and runtime.tmp_dir is None
            assert job.attempt == 0 and job.execution_id == ""
            try:
                resources.path("dataset")
            except KeyError as exc:
                assert "dataset" in str(exc) and "TARMAC_RESOURCES" in str(exc)
            else:
                raise AssertionError("missing resource did not raise")
            """,
            TARMAC_RESOURCES_DIR="",
        )

    def test_offline_and_output_artifact_paths(self):
        with TemporaryDirectory() as tmp:
            self.run_job(
                """
                import threading
                assert not job.enabled and not runtime.enabled
                assert not job.progress("build", 1) and not job.flush()
                assert not job.message("offline")
                assert all(t.name != "tarmac-reports" for t in threading.enumerate())
                out_path = job.output("checkpoints/best.pt")
                assert out_path == (job.output_dir / "checkpoints/best.pt").resolve()
                assert out_path.parent.is_dir()
                assert job.artifacts_dir == job.output_dir / "artifacts"
                path = job.artifact("nested/run.txt")
                assert path == (job.artifacts_dir / "nested/run.txt").resolve()
                assert path.parent.is_dir()
                for name in ("", str(path), "../escape"):
                    for fn in (job.output, job.artifact):
                        try:
                            fn(name)
                        except ValueError:
                            continue
                        raise AssertionError((fn.__name__, name))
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
                assert job.progress("train", i, 1000)
            assert job.message("checkpoint")
            assert job.message("checkpoint")
            assert job.progress("val", 0, 1)
            assert job.progress("val", 1, 1)
            assert job.progress("train", 1000, 1000)
            assert job.progress("val", 0, 1)
            assert job.progress("Epoch 3/10", 0, 1000)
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
                {"stage": "train", "current": 0, "total": 1000},
                {"stage": "train", "current": 999, "total": 1000},
                {"message": "checkpoint"},
                {"message": "checkpoint"},
                {"stage": "val", "current": 0, "total": 1},
                {"stage": "val", "current": 1, "total": 1},
                {"stage": "train", "current": 1000, "total": 1000},
                {"stage": "val", "current": 0, "total": 1},
                {"stage": "Epoch 3/10", "current": 0, "total": 1000},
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
            assert job.progress("build", 5)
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
                {"stage": "build", "current": 5},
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
            tarmac._TIMEOUT = 0.05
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

    def test_batch_mode_sends_json_array(self):
        self.run_job(
            """
            import threading
            entered, release = threading.Event(), threading.Event()
            send = job._post
            def delayed(body):
                entered.set()
                assert release.wait(4)
                return send(body)
            job._post = delayed
            assert job.message("first") and entered.wait(2)
            assert job.metrics({"loss": 0.5}, step=1)
            assert job.metrics({"loss": 0.25}, step=2)
            release.set()
            assert job.flush(timeout=4)
            """,
            TARMAC_REPORT_BATCH="1",
        )
        self.assertEqual(
            self.server.received,
            [
                {"message": "first"},
                [
                    {"step": 1, "metrics": {"loss": 0.5}},
                    {"step": 2, "metrics": {"loss": 0.25}},
                ],
            ],
        )

    def test_empty_digits_env_does_not_crash_import(self):
        self.run_job(
            'assert job.metrics({"loss": 0.123456789}) and job.flush(timeout=4)',
            TARMAC_REPORT_DIGITS="",
        )
        self.assertEqual(self.server.received[-1]["metrics"]["loss"], 0.123457)


class InputTests(unittest.TestCase):
    def test_module_exports_only_clean_namespace(self):
        self.assertIsInstance(job, Job)
        self.assertIsInstance(resources, Resources)
        self.assertIsInstance(runtime, Runtime)
        self.assertEqual(
            set(tarmac.__all__),
            {"Job", "LogHandler", "Resources", "Runtime", "__version__", "job", "resources", "runtime"},
        )
        for legacy in ("config", "progress", "track", "metrics", "result", "message", "resource", "artifact", "log", "flush"):
            self.assertFalse(hasattr(tarmac, legacy), legacy)

    @patch.object(resources, "_paths", {"imagenet": Path("/datasets/imagenet")})
    def test_resource_requires_root_name(self):
        with self.assertRaisesRegex(KeyError, "ImageNet"):
            resources.path("ImageNet")
        with self.assertRaisesRegex(KeyError, "ImageNet"):
            _ = resources["ImageNet"]
        for name in ("", " ", ".", "..", "data/train", r"data\train", "/data"):
            with self.assertRaises(ValueError):
                resources.path(name)
            with self.assertRaises(ValueError):
                resources.get(name)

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
                job.config(bad)

    def test_progress_validation(self):
        for kwargs in (
            {"stage": " "},
            {"stage": 1},
            {"current": True},
            {"current": -1},
            {"current": float("nan")},
            {"current": 2**53},
            {"total": 0},
            {"total": 1},
        ):
            with self.subTest(kwargs=kwargs), self.assertRaises(ValueError):
                job.progress(**({"stage": "val", "current": 2} | kwargs))
        for field in ("label", "epoch", "epochs", "percent"):
            with self.subTest(field=field), self.assertRaises(TypeError):
                job.progress("val", 1, 4, **{field: 1})
        for bad in ("", "  ", None, 1):
            with self.subTest(message=bad), self.assertRaises(ValueError):
                job.message(bad)

    def test_metric_validation(self):
        for values in ({}, {" ": 1}, {"loss": False}, [1]):
            with (
                self.subTest(values=values),
                self.assertRaises((TypeError, ValueError)),
            ):
                job.metrics(values)
        with self.assertRaises(ValueError):
            job.metrics({"loss": 1}, phase=" ")
        with self.assertRaises(TypeError):
            job.metrics(None, step=1)
        with self.assertRaises(TypeError):
            job.metrics({"loss": 1}, extra=2)

    @patch.object(job._outbox, "put")
    @patch.object(job, "enabled", True)
    def test_non_finite_metrics_do_not_crash_training(self, put):
        put.return_value = True
        # Non-finite values are skipped cleanly instead of raising.
        self.assertFalse(job.metrics({"loss": float("nan")}))
        self.assertFalse(job.metrics({"loss": float("inf")}))
        self.assertFalse(job.metrics({"loss": 0.5}, step=float("nan")))
        put.assert_not_called()
        # Mixed finite + non-finite sends only the finite keys.
        self.assertTrue(job.metrics({"loss": float("nan"), "acc": 0.9}, step=1))
        put.assert_called_once()
        sent = json.loads(put.call_args.args[1])
        self.assertEqual(sent, {"step": 1, "metrics": {"acc": 0.9}})

    @patch.object(job._outbox, "put")
    @patch.object(job, "enabled", True)
    def test_integral_scalar_and_config_helpers(self, put):
        import numbers
        from enum import Enum

        class FakeNPInt(numbers.Integral):
            def __init__(self, v):
                self._v = int(v)
            def __int__(self):
                return self._v
            def __index__(self):
                return self._v
            def __add__(self, o): return int(self) + o
            def __radd__(self, o): return o + int(self)
            def __neg__(self): return -int(self)
            def __pos__(self): return +int(self)
            def __abs__(self): return abs(int(self))
            def __mul__(self, o): return int(self) * o
            def __rmul__(self, o): return o * int(self)
            def __truediv__(self, o): return int(self) / o
            def __rtruediv__(self, o): return o / int(self)
            def __floordiv__(self, o): return int(self) // o
            def __rfloordiv__(self, o): return o // int(self)
            def __mod__(self, o): return int(self) % o
            def __rmod__(self, o): return o % int(self)
            def __pow__(self, o, m=None): return pow(int(self), o, m)
            def __rpow__(self, o): return pow(o, int(self))
            def __lshift__(self, o): return int(self) << o
            def __rlshift__(self, o): return o << int(self)
            def __rshift__(self, o): return int(self) >> o
            def __rrshift__(self, o): return o >> int(self)
            def __and__(self, o): return int(self) & o
            def __rand__(self, o): return o & int(self)
            def __xor__(self, o): return int(self) ^ o
            def __rxor__(self, o): return o ^ int(self)
            def __or__(self, o): return int(self) | o
            def __ror__(self, o): return o | int(self)
            def __invert__(self): return ~int(self)
            def __trunc__(self): return int(self)
            def __floor__(self): return int(self)
            def __ceil__(self): return int(self)
            def __round__(self, n=None): return round(int(self), n)
            def __eq__(self, o): return int(self) == o
            def __lt__(self, o): return int(self) < o
            def __le__(self, o): return int(self) <= o

        class Mode(Enum):
            FAST = "fast"

        put.return_value = True
        self.assertTrue(job.progress("train", FakeNPInt(3), FakeNPInt(10)))
        self.assertTrue(job.config({"dir": Path("/tmp/run"), "mode": Mode.FAST, "step": FakeNPInt(7)}))
        self.assertEqual(put.call_count, 2)
        cfg = json.loads(put.call_args_list[1].args[1])
        self.assertEqual(cfg, {"config": {"dir": "/tmp/run", "mode": "fast", "step": 7}})

    @patch.object(job._outbox, "put")
    @patch.object(job, "enabled", True)
    def test_result_validation_precedes_delivery(self, put):
        for kwargs in (
            {},
            {"values": {}},
            {"conclusion": "  "},
            {"values": {"f1": 1}, "conclusion": "  "},
        ):
            with self.subTest(kwargs=kwargs), self.assertRaises(ValueError):
                job.result(**kwargs)
        # Non-finite result with no conclusion returns False safely; with conclusion still delivers conclusion.
        self.assertFalse(job.result({"f1": float("nan")}))
        put.assert_not_called()
        put.return_value = True
        self.assertTrue(job.result({"f1": float("nan")}, conclusion="diverged"))
        self.assertEqual(json.loads(put.call_args.args[1]), {"conclusion": "diverged"})

    def test_log_handler_and_version(self):
        import io
        import logging

        self.assertTrue(isinstance(tarmac.__version__, str) and tarmac.__version__)
        buf = io.StringIO()
        logger = logging.getLogger("tarmac.test.bridge")
        logger.setLevel(logging.INFO)
        logger.propagate = False
        handler = LogHandler()
        logger.addHandler(handler)
        try:
            with patch("sys.stdout", buf):
                logger.warning("grad norm high", extra={"tarmac_fields": {"norm": 12.5}})
        finally:
            logger.removeHandler(handler)
        parsed = json.loads(buf.getvalue().strip())
        self.assertEqual(parsed["level"], "WARNING")
        self.assertEqual(parsed["logger"], "tarmac.test.bridge")
        self.assertEqual(parsed["message"], "grad norm high")
        self.assertEqual(parsed["fields"], {"norm": 12.5})


class TrackingTests(unittest.TestCase):
    def setUp(self):
        self.sent = []
        sending = patch.object(
            job, "_send", lambda data, *args: self.sent.append(data)
        )
        sending.start()
        self.addCleanup(sending.stop)

    def test_track_resume_and_nested_validation(self):
        for item in job.track(range(3), stage="train", initial=7, min_interval=3600):
            if item in (0, 1):
                list(job.track(["a"], stage="val"))
        self.assertEqual(
            [(p["stage"], p["current"], p["total"]) for p in self.sent],
            [
                ("train", 7, 10),
                ("val", 0, 1),
                ("val", 1, 1),
                ("train", 8, 10),
                ("val", 0, 1),
                ("val", 1, 1),
                ("train", 9, 10),
                ("train", 10, 10),
            ],
        )
        self.assertTrue(all(set(p) == {"stage", "current", "total"} for p in self.sent))

    def test_track_reports_before_waiting_for_first_item(self):
        def source():
            self.assertEqual(self.sent, [{"stage": "load", "current": 0}])
            yield 1

        self.assertEqual(list(job.track(source(), stage="load")), [1])
        self.assertEqual(self.sent[-1], {"stage": "load", "current": 1, "total": 1})

    def test_track_unknown_length_and_throttling(self):
        self.assertEqual(list(job.track([], stage="empty")), [])
        self.assertEqual(self.sent, [])
        self.assertEqual(
            list(job.track(iter(range(10)), stage="export", min_interval=3600)),
            list(range(10)),
        )
        self.assertEqual(
            self.sent,
            [
                {"stage": "export", "current": 0},
                {"stage": "export", "current": 1},
                {"stage": "export", "current": 10, "total": 10},
            ],
        )
        for options in (
            {"total": True},
            {"total": 0},
            {"initial": -1},
            {"initial": 2, "total": 1},
            {"stage": "  "},
            {"min_interval": -1},
        ):
            with self.subTest(options=options), self.assertRaises(ValueError):
                list(job.track([1], **({"stage": "build"} | options)))

    def test_interrupted_track_does_not_finish(self):
        for item in job.track(range(2), stage="export", min_interval=0):
            if item == 1:
                break
        with self.assertRaises(RuntimeError):
            for _ in job.track(range(1), stage="test"):
                raise RuntimeError("body failed")

        def truncated_source():
            yield 1
            raise RuntimeError("source failed before exhaustion")

        with self.assertRaises(RuntimeError):
            list(job.track(truncated_source(), stage="test", total=1))
        self.assertEqual([p["current"] for p in self.sent], [0, 1, 0, 0])
