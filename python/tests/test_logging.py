import io
import json
import logging
import sys
import unittest
from contextlib import redirect_stdout
from pathlib import Path

if not sys.flags.isolated:  # Keep -I tests on the installed package.
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import tarmac_job as job


class LoggingTests(unittest.TestCase):
    def test_structured_and_plain(self):
        output = io.StringIO()
        original = list(logging.root.handlers)
        with redirect_stdout(output):
            print("plain")
            job.log("进度\n报告", level="warning", step=3)
            logger = job.get_logger("train")
            logger.info("loss %.1f", 0.3, extra={"fields": {"epoch": 5}})
            try:
                raise ValueError("oops")
            except ValueError:
                logger.exception("failed")
            job.log("bad value", loss=float("nan"))
        self.assertEqual(original, logging.root.handlers)
        plain, *records = output.getvalue().splitlines()
        self.assertEqual(plain, "plain")
        warning, info, error, bad = map(json.loads, records)
        self.assertEqual(warning["level"], "WARNING")
        self.assertEqual(warning["message"], "进度\n报告")
        self.assertEqual(warning["fields"], {"step": 3})
        self.assertEqual(info["logger"], "train")
        self.assertEqual(info["fields"], {"epoch": 5})
        self.assertEqual(info["message"], "loss 0.3")
        self.assertEqual(info["tarmac_log"], 1)
        self.assertIn("ValueError: oops", error["message"])
        self.assertIn("unserializable", bad["fields"])
