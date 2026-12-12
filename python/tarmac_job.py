"""Report progress and metrics to a Tarmac worker using only the standard library.

The module-level helpers read the environment at import time. Use
Reporter.from_env() for a fresh snapshot or strict transport errors.
"""

from __future__ import annotations

import json
import logging
import math
import os
import sys
from collections.abc import Mapping
from dataclasses import dataclass, field
from datetime import datetime, timezone
from http.client import HTTPException
from pathlib import Path
from urllib.request import ProxyHandler, Request, build_opener

__all__ = [
    "LogFormatter",
    "Reporter",
    "artifact",
    "artifacts_dir",
    "batch_id",
    "enabled",
    "get_logger",
    "job_id",
    "job_name",
    "log",
    "message",
    "metrics",
    "output_dir",
    "progress",
    "report",
    "summary",
]

# The worker runs on the job host. Never send its execution URL via HTTP_PROXY.
_http = build_opener(ProxyHandler({}))


def _number(value: float) -> int | float:
    if isinstance(value, (bool, str, bytes)):
        raise TypeError("expected a numeric value")
    if isinstance(value, int):
        return value
    value = float(value)
    if not math.isfinite(value):
        raise ValueError("values must be finite")
    return value


@dataclass(frozen=True)
class Reporter:
    report_url: str = field(default="", repr=False)
    job_id: str = ""
    job_name: str = ""
    batch_id: str = ""
    output_dir: Path = Path(".")
    artifacts_dir: Path = Path("artifacts")
    timeout: float = 2.0
    strict: bool = False

    @classmethod
    def from_env(cls, *, timeout: float = 2.0, strict: bool = False) -> Reporter:
        """Load job metadata. With no worker, output defaults to the current directory."""
        output = Path(os.getenv("TARMAC_OUTPUT_DIR") or ".")
        return cls(
            report_url=os.getenv("TARMAC_REPORT_URL", "").strip(),
            job_id=os.getenv("TARMAC_JOB_ID", ""),
            job_name=os.getenv("TARMAC_JOB_NAME", ""),
            batch_id=os.getenv("TARMAC_BATCH_ID", ""),
            output_dir=output,
            artifacts_dir=Path(
                os.getenv("TARMAC_ARTIFACTS_DIR") or output / "artifacts"
            ),
            timeout=timeout,
            strict=strict,
        )

    @property
    def enabled(self) -> bool:
        return bool(self.report_url)

    def artifact(self, name: str) -> Path:
        """Return a path inside the artifact directory, creating parent folders."""
        path = (self.artifacts_dir / name).resolve()
        if (
            not name
            or Path(name).is_absolute()
            or self.artifacts_dir.resolve() not in path.parents
        ):
            raise ValueError("expected a relative artifact path inside artifacts_dir")
        path.parent.mkdir(parents=True, exist_ok=True)
        return path

    def report(
        self,
        *,
        step: float | None = None,
        percent: float | None = None,
        message: str | None = None,
        metrics: Mapping[str, float] | None = None,
        phase: str | None = None,
    ) -> bool:
        """POST only supplied fields. Invalid inputs raise; delivery failures return False."""
        payload = {}
        if step is not None:
            payload["step"] = _number(step)
        if percent is not None:
            payload["percent"] = _number(percent)
            if not 0 <= payload["percent"] <= 100:
                raise ValueError("percent must be between 0 and 100")
        if message is not None:
            if not isinstance(message, str) or not message.strip():
                raise ValueError("message must be non-empty text")
            payload["message"] = message
        if metrics is not None:
            if not metrics or any(
                not isinstance(k, str) or not k.strip() for k in metrics
            ):
                raise ValueError("metrics must have non-empty names")
            payload["metrics"] = {k: _number(v) for k, v in metrics.items()}
        if not payload:
            raise ValueError("nothing to report")
        if phase is not None:
            if not isinstance(phase, str) or not phase.strip():
                raise ValueError("phase must be non-empty text")
            payload["phase"] = phase.strip()
        if not self.enabled:
            if self.strict:
                raise RuntimeError("TARMAC_REPORT_URL is unset")
            return False
        try:
            request = Request(
                self.report_url,
                data=json.dumps(payload).encode(),
                headers={"Content-Type": "application/json"},
            )
            with _http.open(request, timeout=self.timeout) as response:
                return 200 <= response.status < 300
        except (OSError, HTTPException, ValueError):
            if self.strict:
                raise
            return False

    def message(self, text: str, *, step: float | None = None) -> bool:
        """Record a stage transition."""
        return self.report(message=text, step=step)

    def progress(
        self,
        percent: float | None = None,
        *,
        step: float | None = None,
        total: float | None = None,
    ) -> bool:
        """Send percentage (0–100), step, or compute percentage from step and total."""
        if total is not None:
            total = _number(total)
            if total <= 0 or step is None or percent is not None:
                raise ValueError("total requires step, a positive total and no percent")
            percent = _number(step) / total * 100
        return self.report(percent=percent, step=step)

    def metrics(
        self,
        values: Mapping[str, float] | None = None,
        *,
        step: float | None = None,
        phase: str = "train",
        **named: float,
    ) -> bool:
        """Send one point. Use epoch=n per pass or step=n per optimizer update.

        Use the same name with phase="train" and phase="val" to compare
        measurements. A mapping supports names like "AP@1s".
        """
        return self.report(metrics={**(values or {}), **named}, step=step, phase=phase)

    def summary(
        self, values: Mapping[str, float] | None = None, **named: float
    ) -> bool:
        """Record final values for the summary cards and batch comparison."""
        return self.report(metrics={**(values or {}), **named}, phase="summary")


_default = Reporter.from_env()
job_id, job_name, batch_id = _default.job_id, _default.job_name, _default.batch_id
output_dir, artifacts_dir = _default.output_dir, _default.artifacts_dir
enabled = _default.enabled
report = _default.report
progress = _default.progress
message = _default.message
metrics = _default.metrics
summary = _default.summary
artifact = _default.artifact


class LogFormatter(logging.Formatter):
    """One versioned JSON record per line, also usable on an existing handler."""

    def format(self, record: logging.LogRecord) -> str:
        message = record.getMessage()
        if record.exc_info:
            message += "\n" + self.formatException(record.exc_info)
        if record.stack_info:
            message += "\n" + self.formatStack(record.stack_info)
        data = {
            "tarmac_log": 1,
            "time": datetime.fromtimestamp(record.created, timezone.utc).isoformat(
                timespec="milliseconds"
            ),
            "level": record.levelname,
            "logger": record.name,
            "message": message,
        }
        fields = getattr(record, "fields", None)
        if fields:
            data["fields"] = fields
        try:
            return json.dumps(data, ensure_ascii=False, allow_nan=False, default=str)
        except (TypeError, ValueError, RecursionError):
            # A non-finite training value must not suppress the entire log.
            data["fields"] = {"unserializable": repr(fields)}
            return json.dumps(data, ensure_ascii=False)


def get_logger(name: str = "job", *, level: int | str = logging.INFO) -> logging.Logger:
    """Return an isolated structured stdout logger. Does not change the root logger."""
    logger = logging.Logger(name, level=level)  # noqa: LOG001 - intentionally isolated
    handler = logging.StreamHandler(sys.stdout)
    handler.setFormatter(LogFormatter())
    logger.addHandler(handler)
    return logger


def log(message: str, *, level: str = "INFO", **fields: object) -> None:
    """Emit a structured log to stdout, independent of the HTTP report endpoint."""
    record = logging.LogRecord("job", logging.INFO, "", 0, message, (), None)
    record.levelname = level.upper()
    record.fields = fields
    print(_formatter.format(record), flush=True)


_formatter = LogFormatter()
