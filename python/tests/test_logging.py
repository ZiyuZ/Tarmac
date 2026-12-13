import io
import json
import sys
import unittest
from contextlib import redirect_stdout
from pathlib import Path

if not sys.flags.isolated:  # Keep -I tests on the installed package.
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import tarmac_job as job


class LoggingTests(unittest.TestCase):
    def test_structured_and_plain(self):
        fields = {"level": 3, "message": "detail", "epoch": 2}
        output = io.StringIO()
        with redirect_stdout(output):
            print("plain")
            job.log("start")
            job.log("进度\n报告", fields, level="warning", logger="train")
        plain, first, second = output.getvalue().splitlines()
        self.assertEqual(plain, "plain")
        start, warning = json.loads(first), json.loads(second)
        self.assertEqual(start["tarmac_log"], 1)
        self.assertEqual(start["logger"], "job")
        self.assertEqual(start["level"], "INFO")
        self.assertEqual(start["message"], "start")
        self.assertEqual(warning["logger"], "train")
        self.assertEqual(warning["level"], "WARNING")
        self.assertEqual(warning["message"], "进度\n报告")
        self.assertEqual(warning["fields"], fields)

    def test_non_finite_field_does_not_swallow_the_log(self):
        output = io.StringIO()
        with redirect_stdout(output):
            job.log("bad value", {"loss": float("nan")})
        record = json.loads(output.getvalue())
        self.assertEqual(record["message"], "bad value")
        self.assertIn("unserializable", record["fields"])
