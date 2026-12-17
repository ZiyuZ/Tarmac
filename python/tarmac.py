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
    "message",
    "metrics",
    "output_dir",
    "progress",
    "project_resources_dir",
    "resource",
    "resources_dir",
    "result",
    "track",
]


def _resource_dir(name: str) -> Path | None:
    # A missing resource root must never turn into the current directory.
    value = os.getenv(name)
    return Path(value) if value and value.strip() else None


def _resource_paths(raw: str) -> dict[str, Path]:
    if not raw.strip():
        return {}
    try:
        paths = json.loads(raw)
    except json.JSONDecodeError as exc:
        raise ValueError("TARMAC_RESOURCES must be a JSON object") from exc
    if not isinstance(paths, dict) or any(
        not name.strip() or not isinstance(path, str) or not Path(path).is_absolute()
        for name, path in paths.items()
    ):
        raise ValueError("TARMAC_RESOURCES must map names to absolute paths")
    return {name: Path(path) for name, path in paths.items()}


job_id = os.getenv("TARMAC_JOB_ID", "")
job_name = os.getenv("TARMAC_JOB_NAME", "")
batch_id = os.getenv("TARMAC_BATCH_ID", "")
output_dir = Path(os.getenv("TARMAC_OUTPUT_DIR") or ".")
artifacts_dir = Path(os.getenv("TARMAC_ARTIFACTS_DIR") or output_dir / "artifacts")
project_resources_dir = _resource_dir("TARMAC_PROJECT_RESOURCES_DIR")
resources_dir = _resource_dir("TARMAC_RESOURCES_DIR")
_resources = _resource_paths(os.getenv("TARMAC_RESOURCES", ""))
_url = os.getenv("TARMAC_REPORT_URL", "").strip()
enabled = bool(_url)
_report_digits = int(os.getenv("TARMAC_REPORT_DIGITS", "6")) if enabled else 0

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


def _report_number(value: int | float) -> int | float:
    """Use the precision selected at dispatch without rounding integer counters."""
    if not _report_digits or isinstance(value, int) or value.is_integer():
        return value
    return float(format(value, f".{_report_digits}g"))


def _text(value: str, name: str) -> str:
    if not isinstance(value, str) or not value.strip():
        raise ValueError(f"{name} must be non-empty text")
    return value


def _measurements(values: Mapping[str, float]) -> dict:
    if not isinstance(values, Mapping):
        raise TypeError("expected a mapping of metric names to numbers")
    if not values:
        raise ValueError("expected at least one metric")
    return {
        _text(k, "metric name"): _report_number(_number(v)) for k, v in values.items()
    }


def config(values: Mapping[str, object]) -> bool:
    """Replace the run configuration with an arbitrary JSON object."""
    if not isinstance(values, Mapping) or any(not isinstance(k, str) for k in values):
        raise TypeError("config must be a JSON object with string keys")
    return _send({"config": dict(values)})


_MAX_COUNT = (1 << 53) - 1


def _count(value: int, name: str, minimum: int = 0) -> int:
    if type(value) is not int or not minimum <= value <= _MAX_COUNT:
        raise ValueError(
            f"{name} must be an integer between {minimum} and {_MAX_COUNT}"
        )
    return value


_position = threading.local()


def progress(stage: str, current: int, total: int | None = None) -> bool:
    """Report completed units in a named stage, e.g. progress("Epoch 4/10", 5, 20).

    Keep stage fixed within a loop. Changing it resets ETA and stall timing.
    Report each loop's actual count, even when the percentage drops. A stage
    can reach 100% while the job runs. Omit total for an open-ended counter.
    """
    stage = _text(stage, "stage").strip()
    payload = {"stage": stage, "current": _count(current, "current")}
    if total is not None:
        payload["total"] = _count(total, "total", max(1, current))
    # Preserve the first sample (possibly a checkpoint), resets and completion.
    entering = getattr(_position, "stage", None) != stage
    _position.stage = stage
    key = None if entering or current == 0 or current == total else (stage, total)
    return _send(payload, key)


def message(text: str) -> bool:
    """Append a status message to the job's history."""
    return _send({"message": _text(text, "message")})


def track(
    iterable: Iterable[_T],
    *,
    stage: str,
    total: int | None = None,
    initial: int = 0,
    min_interval: float = 1.0,
) -> Iterator[_T]:
    """Track a stage from initial completed units, yielding only the supplied items.

    Use one stable name per loop. Nested loops can each start at zero.
    On resume, pass the remaining items. An explicit total includes initial.
    For unsized streams the count alone is shown until exhaustion.
    """
    stage = _text(stage, "stage").strip()
    completed = _count(initial, "initial")
    min_interval = _number(min_interval)
    if min_interval < 0:
        raise ValueError("min_interval cannot be negative")
    if total is None and isinstance(iterable, Sized):
        total = initial + len(iterable)
    if total is not None:
        _count(total, "total", initial)

    def update(size: int | None) -> None:
        progress(stage, completed, size)

    # Show this stage even while waiting for the first item (e.g. a data loader).
    if total != initial:
        update(total)
    first = True
    last_time = 0.0
    for item in iterable:
        if total == initial:
            raise ValueError("total must exceed initial for non-empty iterables")
        yield item
        completed += 1
        # Do not signal completion before the iterator ends normally.
        if total is not None and completed >= total:
            continue
        now = time.monotonic()
        # A nested loop may have temporarily taken over the bar.
        if first or _position.stage != stage or now - last_time >= min_interval:
            update(total)
            last_time, first = now, False
    if completed > initial:
        update(max(total or 0, completed))


def metrics(
    values: Mapping[str, float], *, step: float | None = None, phase: str | None = None
) -> bool:
    """Record one measurement, e.g. metrics({"epoch": 2, "loss": 0.4})."""
    payload = {"metrics": _measurements(values)}
    if phase is not None:
        payload["phase"] = _text(phase, "phase").strip()
    if step is not None:
        payload["step"] = _report_number(_number(step))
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


def resource(name: str) -> Path:
    """Look up an exact top-level resource name. Missing names raise KeyError."""
    _text(name, "resource name")
    if name in (".", "..") or "/" in name or "\\" in name:
        raise ValueError("expected a top-level resource name")
    try:
        return _resources[name]
    except KeyError:
        raise KeyError(f"resource {name!r} is missing from TARMAC_RESOURCES") from None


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

            # Never move a progress report past a measurement or a stage change.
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
