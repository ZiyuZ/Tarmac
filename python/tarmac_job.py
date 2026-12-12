"""Report progress and metrics to a Tarmac worker using only the standard library.

Module-level reports return True when queued. Use flush() to check delivery.
Reporter.from_env() sends synchronously and supports strict transport errors.
"""

from __future__ import annotations

import atexit
import json
import logging
import math
import os
import shutil
import sys
import threading
import time
from collections import deque
from collections.abc import Callable, Iterable, Iterator, Mapping, Sized
from dataclasses import dataclass, field
from datetime import datetime, timezone
from http.client import HTTPException
from pathlib import Path
from typing import TypeVar
from urllib.request import ProxyHandler, Request, build_opener

__all__ = [
    "LogFormatter",
    "Reporter",
    "artifact",
    "artifacts_dir",
    "batch_id",
    "conclusion",
    "config",
    "enabled",
    "flush",
    "get_logger",
    "job_id",
    "job_name",
    "log",
    "message",
    "metrics",
    "output_dir",
    "progress",
    "report",
    "save_artifact",
    "save_json",
    "save_text",
    "summary",
    "track",
]

# The worker runs on the job host. Never send its execution URL via HTTP_PROXY.
_http = build_opener(ProxyHandler({}))
_T = TypeVar("_T")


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
    """Synchronous reports return True on delivery. In strict mode failures raise."""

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

    def save_text(self, name: str, text: str) -> Path:
        """Write a UTF-8 text artifact and return its path."""
        path = self.artifact(name)
        path.write_text(text, encoding="utf-8")
        return path

    def save_json(self, name: str, value: object) -> Path:
        """Write a JSON artifact. Reject invalid values before opening the file."""
        text = json.dumps(value, ensure_ascii=False, indent=2, allow_nan=False)
        return self.save_text(name, text + "\n")

    def save_artifact(self, source: str | Path, name: str | None = None) -> Path:
        """Copy an existing file, keeping its filename unless name is supplied."""
        src = Path(source)
        dest = self.artifact(src.name if name is None else name)
        if not dest.exists() or not src.samefile(dest):
            shutil.copyfile(src, dest)
        return dest

    def report(
        self,
        *,
        step: float | None = None,
        percent: float | None = None,
        message: str | None = None,
        metrics: Mapping[str, float] | None = None,
        phase: str | None = None,
        config: Mapping[str, object] | None = None,
        conclusion: str | None = None,
    ) -> bool:
        """Validate supplied fields before sending or queuing an immutable snapshot."""
        payload = {}
        if step is not None:
            payload["step"] = _number(step)
        if percent is not None:
            payload["percent"] = _number(percent)
            if not 0 <= payload["percent"] <= 100:
                raise ValueError("percent must be between 0 and 100")
        for key, text in (("message", message), ("conclusion", conclusion)):
            if text is not None:
                if not isinstance(text, str) or not text.strip():
                    raise ValueError(f"{key} must be non-empty text")
                payload[key] = text
        if config is not None:
            if not isinstance(config, Mapping) or any(
                not isinstance(k, str) for k in config
            ):
                raise TypeError("config must be a JSON object with string keys")
            payload["config"] = dict(config)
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
        body = json.dumps(payload, allow_nan=False, separators=(",", ":")).encode()
        if not self.enabled:
            if self.strict:
                raise RuntimeError("TARMAC_REPORT_URL is unset")
            return False
        return self._dispatch(payload, body)

    def _dispatch(self, payload: dict, body: bytes) -> bool:
        return self._post(body)

    def _post(self, body: bytes) -> bool:
        try:
            request = Request(
                self.report_url,
                data=body,
                headers={"Content-Type": "application/json"},
            )
            with _http.open(request, timeout=self.timeout) as response:
                return 200 <= response.status < 300
        except (OSError, HTTPException, ValueError):
            if self.strict:
                raise
            return False

    def config(self, mapping: Mapping[str, object]) -> bool:
        """Replace the run configuration with a complete JSON object."""
        return self.report(config=mapping)

    def conclusion(self, text: str) -> bool:
        """Set the human-readable conclusion for the current execution."""
        return self.report(conclusion=text)

    def message(self, text: str, *, step: float | None = None) -> bool:
        """Record a stage transition."""
        return self.report(message=text, step=step)

    def progress(
        self,
        percent: float | None = None,
        *,
        step: float | None = None,
        epoch: float | None = None,
        total: float | None = None,
    ) -> bool:
        """Report a percentage (0–100), a step, or an epoch.

        Pair either coordinate with percent, or supply total to compute it.
        Epochs use the same metrics.epoch field as metrics(epoch=...).
        """
        if step is not None and epoch is not None:
            raise ValueError("supply either step or epoch")
        if total is not None:
            total = _number(total)
            count = step if step is not None else epoch
            if total <= 0 or count is None or percent is not None:
                raise ValueError(
                    "total must be positive and requires step or epoch without percent"
                )
            percent = _number(count) / total * 100
        return self.report(
            percent=percent,
            step=step,
            metrics={"epoch": epoch} if epoch is not None else None,
        )

    def track(
        self,
        iterable: Iterable[_T],
        *,
        total: int | None = None,
        unit: str | None = None,
        min_interval: float = 1.0,
    ) -> Iterator[_T]:
        """Report completed iterations, optionally as one-based epoch or step.

        With no unit, supply total or a sized iterable for percent only.
        The first and last completed items bypass the interval in seconds.
        """
        if unit not in (None, "epoch", "step"):
            raise ValueError("unit must be 'epoch', 'step' or None")
        min_interval = _number(min_interval)
        if min_interval < 0:
            raise ValueError("min_interval cannot be negative")
        if total is None and isinstance(iterable, Sized):
            total = len(iterable)
        if total is not None and (type(total) is not int or total < 0):
            raise ValueError("total must be a non-negative integer")
        if total is None and unit is None:
            raise ValueError("supply total or unit for unsized iterables")

        def update(count: int) -> None:
            self.progress(
                percent=min(count / total * 100, 100) if total else None,
                step=count if unit == "step" else None,
                epoch=count if unit == "epoch" else None,
            )

        completed = last_reported = 0
        last_time = 0.0
        for item in iterable:
            if total == 0:
                raise ValueError("total must be positive for non-empty iterables")
            yield item
            completed += 1
            # Only normal exhaustion can produce 100%, even if total was too low.
            if total is not None and completed >= total:
                continue
            now = time.monotonic()
            if not last_reported or now - last_time >= min_interval:
                update(completed)
                last_time, last_reported = now, completed
        if completed > last_reported:
            update(completed)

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


class _Outbox:
    """One sender per process. Keep queued bytes stable even if callers mutate inputs."""

    def __init__(self, capacity: int = 64):
        self.capacity = capacity
        self.reset()

    def reset(self) -> None:
        # A forked child inherits the parent's pending data but no sender thread.
        self.ready = threading.Condition()
        self.pending: deque[tuple[tuple | None, bytes]] = deque()
        self.started = self.busy = self.failed = False

    def put(
        self,
        post: Callable[[bytes], bool],
        key: tuple | None,
        body: bytes,
        timeout: float,
    ) -> bool:
        with self.ready:
            if not self.started:
                thread = threading.Thread(
                    target=self._run, args=(post,), name="tarmac-reports", daemon=True
                )
                try:
                    thread.start()
                except RuntimeError:
                    self.failed = True
                    return False
                self.started = True

            # Never move a progress report past a measurement or a phase change.
            if key is not None and self.pending and self.pending[-1][0] == key:
                self.pending[-1] = (key, body)
                return True
            if not self.ready.wait_for(
                lambda: len(self.pending) < self.capacity, timeout
            ):
                self.failed = True
                return False
            self.pending.append((key, body))
            self.ready.notify_all()
            return True

    def _run(self, post: Callable[[bytes], bool]) -> None:
        while True:
            with self.ready:
                self.ready.wait_for(lambda: self.pending)
                _, body = self.pending.popleft()
                self.busy = True
                self.ready.notify_all()
            try:
                ok = post(body)
            except Exception:  # noqa: BLE001 - isolate failures at the thread boundary
                # A single transport error must not strand later reports.
                ok = False
            with self.ready:
                self.failed |= not ok
                self.busy = False
                self.ready.notify_all()

    def flush(self, timeout: float | None) -> bool:
        with self.ready:
            if not self.ready.wait_for(
                lambda: not self.pending and not self.busy, timeout
            ):
                return False
            success = not self.failed
            self.failed = False
            return success


@dataclass(frozen=True)
class _BackgroundReporter(Reporter):
    outbox: _Outbox = field(
        default_factory=_Outbox, init=False, repr=False, compare=False
    )

    def _dispatch(self, payload: dict, body: bytes) -> bool:
        key = None
        if (
            payload.keys() <= {"percent", "step", "phase"}
            and payload.get("percent") != 100
        ):
            key = (payload.get("phase"), "percent" in payload, "step" in payload)
        return self.outbox.put(self._post, key, body, self.timeout)


_default = _BackgroundReporter.from_env()
job_id, job_name, batch_id = _default.job_id, _default.job_name, _default.batch_id
output_dir, artifacts_dir = _default.output_dir, _default.artifacts_dir
enabled = _default.enabled
report = _default.report
config = _default.config
conclusion = _default.conclusion
progress = _default.progress
track = _default.track
message = _default.message
metrics = _default.metrics
summary = _default.summary
artifact = _default.artifact
save_json = _default.save_json
save_text = _default.save_text
save_artifact = _default.save_artifact


def flush(timeout: float | None = None) -> bool:
    """Wait for queued reports. Return False offline, on timeout or delivery failure.

    A completed flush clears earlier failures. A timeout leaves pending work intact.
    """
    if timeout is not None:
        timeout = _number(timeout)
        if timeout < 0:
            raise ValueError("timeout cannot be negative")
    return enabled and _default.outbox.flush(timeout)


def _finish() -> None:
    if not flush(timeout=5):
        print("Tarmac could not deliver all queued reports", file=sys.stderr)


if enabled:
    if hasattr(os, "register_at_fork"):
        os.register_at_fork(after_in_child=_default.outbox.reset)
    atexit.register(_finish)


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
