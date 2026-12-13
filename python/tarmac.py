"""Report a job's progress and results using the environment set by Tarmac.

Reports are queued in order. Use flush() when you need delivery confirmation.
"""

from __future__ import annotations

import atexit
import json
import math
import os
import sys
import threading
import time
from collections import deque
from collections.abc import Iterable, Iterator, Mapping, Sized
from datetime import datetime, timezone
from pathlib import Path
from typing import TypeVar
from urllib.request import ProxyHandler, Request, build_opener

__all__ = [
    "artifact",
    "artifacts_dir",
    "batch_id",
    "config",
    "enabled",
    "flush",
    "job_id",
    "job_name",
    "log",
    "metrics",
    "output_dir",
    "progress",
    "result",
    "track",
]

job_id = os.getenv("TARMAC_JOB_ID", "")
job_name = os.getenv("TARMAC_JOB_NAME", "")
batch_id = os.getenv("TARMAC_BATCH_ID", "")
output_dir = Path(os.getenv("TARMAC_OUTPUT_DIR") or ".")
artifacts_dir = Path(os.getenv("TARMAC_ARTIFACTS_DIR") or output_dir / "artifacts")
_url = os.getenv("TARMAC_REPORT_URL", "").strip()
enabled = bool(_url)

# The endpoint is local to the worker. Never forward it to an HTTP proxy.
_http = build_opener(ProxyHandler({}))
_TIMEOUT = 2.0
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


def _text(value: str, name: str) -> str:
    if not isinstance(value, str) or not value.strip():
        raise ValueError(f"{name} must be non-empty text")
    return value


def _measurements(values: Mapping[str, float]) -> dict:
    if not isinstance(values, Mapping):
        raise TypeError("expected a mapping of metric names to numbers")
    if not values:
        raise ValueError("expected at least one metric")
    return {_text(k, "metric name"): _number(v) for k, v in values.items()}


def config(values: Mapping[str, object]) -> bool:
    """Replace the run configuration with an arbitrary JSON object."""
    if not isinstance(values, Mapping) or any(not isinstance(k, str) for k in values):
        raise TypeError("config must be a JSON object with string keys")
    return _send({"config": dict(values)})


def progress(
    percent: float | None = None,
    *,
    step: float | None = None,
    epoch: float | None = None,
    total: float | None = None,
    message: str | None = None,
) -> bool:
    """Update the stage, percentage (0–100), step or epoch.

    Pair either coordinate with percent, or supply total to compute it.
    An epoch uses the same field as metrics({"epoch": n, ...}).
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
    payload = {}
    if percent is not None:
        payload["percent"] = _number(percent)
        if not 0 <= payload["percent"] <= 100:
            raise ValueError("percent must be between 0 and 100")
    if message is not None:
        payload["message"] = _text(message, "message")
    if step is not None:
        payload["step"] = _number(step)
    if epoch is not None:
        payload["metrics"] = {"epoch": _number(epoch)}
    # Only adjacent counters of the same kind may replace one another.
    key = None
    if message is None and epoch is None and payload.get("percent") != 100:
        key = (percent is not None, step is not None)
    return _send(payload, key)


def track(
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
        progress(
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
    values: Mapping[str, float], *, step: float | None = None, phase: str = "train"
) -> bool:
    """Record one measurement, e.g. metrics({"epoch": 2, "loss": 0.4})."""
    payload = {"metrics": _measurements(values), "phase": _text(phase, "phase").strip()}
    if step is not None:
        payload["step"] = _number(step)
    return _send(payload)


def result(
    values: Mapping[str, float] | None = None, *, conclusion: str | None = None
) -> bool:
    """Record final numbers, a written conclusion or both in one request."""
    payload = {}
    if values is not None:
        payload.update(metrics=_measurements(values), phase="summary")
    if conclusion is not None:
        payload["conclusion"] = _text(conclusion, "conclusion")
    return _send(payload)


def artifact(name: str) -> Path:
    """Return a path inside the artifact directory, creating parent folders."""
    path = (artifacts_dir / name).resolve()
    if (
        not name
        or Path(name).is_absolute()
        or artifacts_dir.resolve() not in path.parents
    ):
        raise ValueError("expected a relative artifact path inside artifacts_dir")
    path.parent.mkdir(parents=True, exist_ok=True)
    return path


def log(
    message: str,
    fields: Mapping[str, object] | None = None,
    *,
    level: str = "INFO",
    logger: str = "job",
) -> None:
    """Emit one structured log record to stdout."""
    if fields is not None and not isinstance(fields, Mapping):
        raise TypeError("expected a mapping of log fields")
    record = {
        "tarmac_log": 1,
        "time": datetime.now(timezone.utc).isoformat(timespec="milliseconds"),
        "level": _text(level, "level").strip().upper(),
        "logger": _text(logger, "logger"),
        "message": _text(message, "message"),
    }
    if fields:
        record["fields"] = dict(fields)
    try:
        line = json.dumps(record, ensure_ascii=False, allow_nan=False, default=str)
    except (TypeError, ValueError, RecursionError):
        # Non-finite training values must not suppress the log.
        record["fields"] = {"unserializable": repr(fields)}
        line = json.dumps(record, ensure_ascii=False)
    print(line, flush=True)


def _post(body: bytes) -> bool:
    request = Request(_url, data=body, headers={"Content-Type": "application/json"})
    with _http.open(request, timeout=_TIMEOUT) as response:
        return 200 <= response.status < 300


def _send(payload: dict, key: tuple | None = None) -> bool:
    if not payload:
        raise ValueError("nothing to report")
    body = json.dumps(payload, allow_nan=False, separators=(",", ":")).encode()
    return enabled and _outbox.put(key, body)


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

    def put(self, key: tuple | None, body: bytes) -> bool:
        with self.ready:
            if not self.started:
                thread = threading.Thread(
                    target=self._run, name="tarmac-reports", daemon=True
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
                lambda: len(self.pending) < self.capacity, _TIMEOUT
            ):
                self.failed = True
                return False
            self.pending.append((key, body))
            self.ready.notify_all()
            return True

    def _run(self) -> None:
        while True:
            with self.ready:
                self.ready.wait_for(lambda: self.pending)
                _, body = self.pending.popleft()
                self.busy = True
                self.ready.notify_all()
            try:
                ok = _post(body)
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


_outbox = _Outbox()


def flush(timeout: float | None = None) -> bool:
    """Wait for queued reports. Return False offline, on timeout or delivery failure.

    A completed flush clears earlier failures. A timeout leaves pending work intact.
    """
    if timeout is not None:
        timeout = _number(timeout)
        if timeout < 0:
            raise ValueError("timeout cannot be negative")
    return enabled and _outbox.flush(timeout)


def _finish() -> None:
    if not flush(timeout=5):
        print("Tarmac could not deliver all queued reports", file=sys.stderr)


if enabled:
    if hasattr(os, "register_at_fork"):
        os.register_at_fork(after_in_child=_outbox.reset)
    atexit.register(_finish)
