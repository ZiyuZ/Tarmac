"""Tarmac Python SDK for runtime context, shared resources, and job reporting.

Import the objects your script needs:

- ``from tarmac import job`` for this job's identity, output paths, and reporting
- ``from tarmac import runtime`` for host node, project, GPU count, and temp dir
- ``from tarmac import resources`` for shared datasets and caches on the node
- ``from tarmac import LogHandler`` to bridge Python's ``logging`` module

Reports are queued in order. Use ``job.flush()`` when you need delivery
confirmation.
"""

from __future__ import annotations

import atexit
import http.client
import json
import logging
import math
import numbers
import os
import sys
import threading
import time
from collections import deque
from collections.abc import Iterable, Iterator, Mapping, Sized
from datetime import datetime, timezone
from decimal import Decimal
from enum import Enum
from pathlib import Path
from typing import TypeVar
from urllib.parse import urlsplit

__version__ = "0.13.0"

__all__ = [
    "Job",
    "LogHandler",
    "Resources",
    "Runtime",
    "__version__",
    "job",
    "resources",
    "runtime",
]

_TIMEOUT = 2.0
_MAX_BATCH = 64
_MAX_COUNT = (1 << 53) - 1
_T = TypeVar("_T")


def _optional_dir(name: str) -> Path | None:
    # A missing directory env var must never turn into the current directory.
    value = os.getenv(name)
    return Path(value) if value and value.strip() else None


def _parse_nonneg_int(raw: str | None) -> int:
    if raw is None or not raw.strip():
        return 0
    try:
        value = int(raw.strip())
    except ValueError:
        return 0
    return max(0, value)


def _validate_resource_name(name: str) -> str:
    name = _text(name, "resource name")
    if name in (".", "..") or "/" in name or "\\" in name:
        raise ValueError("expected a top-level resource name")
    return name


def _subpath(base: Path, name: str, label: str) -> Path:
    path = (base / name).resolve()
    if (
        not name
        or Path(name).is_absolute()
        or base.resolve() not in path.parents
    ):
        raise ValueError(f"expected a relative {label} path inside {label}_dir")
    path.parent.mkdir(parents=True, exist_ok=True)
    return path


def _path_map(raw: str, env_name: str) -> dict[str, Path]:
    if not raw.strip():
        return {}
    try:
        paths = json.loads(raw)
    except json.JSONDecodeError as exc:
        raise ValueError(f"{env_name} must be a JSON object") from exc
    if not isinstance(paths, dict) or any(
        not isinstance(name, str)
        or not name.strip()
        or not isinstance(path, str)
        or not Path(path).is_absolute()
        for name, path in paths.items()
    ):
        raise ValueError(f"{env_name} must map names to absolute paths")
    return {name: Path(path) for name, path in paths.items()}


def _resource_paths(raw: str) -> dict[str, Path]:
    return _path_map(raw, "TARMAC_RESOURCES")


def _parse_digits(raw: str | None) -> int:
    if raw is None or not raw.strip():
        return 6
    try:
        value = int(raw.strip())
    except ValueError:
        return 6
    return max(0, value)


def _parse_number(value: float) -> int | float | None:
    """Validate numeric type; return None for non-finite floats instead of raising."""
    if isinstance(value, (bool, str, bytes)):
        raise TypeError("expected a numeric value")
    if isinstance(value, numbers.Integral):
        return int(value)
    converted = float(value)
    if not math.isfinite(converted):
        return None
    return converted


def _number(value: float) -> int | float:
    parsed = _parse_number(value)
    if parsed is None:
        raise ValueError("values must be finite")
    return parsed


def _text(value: str, name: str) -> str:
    if not isinstance(value, str) or not value.strip():
        raise ValueError(f"{name} must be non-empty text")
    return value


def _config_default(value: object) -> object:
    if isinstance(value, os.PathLike):
        return os.fspath(value)
    if isinstance(value, Enum):
        return value.value
    if isinstance(value, (set, frozenset)):
        return list(value)
    if isinstance(value, Decimal):
        converted = float(value)
        if not math.isfinite(converted):
            raise ValueError("config values must be finite")
        return converted
    if isinstance(value, numbers.Integral) and not isinstance(value, bool):
        return int(value)
    if isinstance(value, numbers.Real) and not isinstance(value, bool):
        converted = float(value)
        if not math.isfinite(converted):
            raise ValueError("config values must be finite")
        return converted
    raise TypeError(f"Object of type {type(value).__name__} is not JSON serializable")


def _count(value: int, name: str, minimum: int = 0) -> int:
    if isinstance(value, bool) or not isinstance(value, numbers.Integral):
        raise ValueError(
            f"{name} must be an integer between {minimum} and {_MAX_COUNT}"
        )
    integer = int(value)
    if not minimum <= integer <= _MAX_COUNT:
        raise ValueError(
            f"{name} must be an integer between {minimum} and {_MAX_COUNT}"
        )
    return integer


class _KeepAlivePoster:
    """Persistent direct HTTP/HTTPS connection to the worker, bypassing proxies."""

    def __init__(self) -> None:
        self._lock = threading.Lock()
        self._conn: http.client.HTTPConnection | None = None
        self._cached_url = ""
        self._scheme = ""
        self._host = ""
        self._port: int | None = None
        self._target = ""

    def reset(self) -> None:
        with self._lock:
            self._close_locked()

    def _close_locked(self) -> None:
        if self._conn is not None:
            try:
                self._conn.close()
            except Exception:  # noqa: BLE001
                pass
            self._conn = None

    def _ensure_parsed_locked(self, target_url: str) -> None:
        if target_url == self._cached_url and self._host:
            return
        self._close_locked()
        parsed = urlsplit(target_url)
        if parsed.scheme not in ("http", "https") or not parsed.hostname:
            raise ValueError(f"invalid TARMAC_REPORT_URL: {target_url!r}")
        self._cached_url = target_url
        self._scheme = parsed.scheme
        self._host = parsed.hostname
        self._port = parsed.port
        path = parsed.path or "/"
        self._target = f"{path}?{parsed.query}" if parsed.query else path

    def _connect_locked(self, timeout: float) -> http.client.HTTPConnection:
        if self._conn is None:
            cls = (
                http.client.HTTPSConnection
                if self._scheme == "https"
                else http.client.HTTPConnection
            )
            self._conn = cls(self._host, self._port, timeout=timeout)
        return self._conn

    def post(self, target_url: str, body: bytes, timeout: float) -> bool:
        with self._lock:
            self._ensure_parsed_locked(target_url)
            headers = {
                "Content-Type": "application/json",
                "Connection": "keep-alive",
            }
            for attempt in range(2):
                conn = self._connect_locked(timeout)
                try:
                    conn.request("POST", self._target, body=body, headers=headers)
                    resp = conn.getresponse()
                    resp.read()
                    if resp.will_close:
                        self._close_locked()
                    return 200 <= resp.status < 300
                except (
                    http.client.HTTPException,
                    OSError,
                ):
                    self._close_locked()
                    if attempt == 1:
                        raise
        return False


class _Outbox:
    """One sender per process. Keep queued bytes stable even if callers mutate inputs."""

    def __init__(self, owner: Job, capacity: int = 64):
        self._owner = owner
        self.capacity = capacity
        self.reset()

    def reset(self) -> None:
        # A forked child inherits the parent's pending data but no sender thread.
        self.ready = threading.Condition()
        self.pending: deque[tuple[tuple | None, bytes]] = deque()
        self.started = self.busy = self.failed = False
        self._owner._poster.reset()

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
            if len(self.pending) >= self.capacity:
                # Never stall the training loop when the report queue is saturated.
                self.failed = True
                return False
            self.pending.append((key, body))
            self.ready.notify_all()
            return True

    def _run(self) -> None:
        while True:
            with self.ready:
                self.ready.wait_for(lambda: self.pending)
                if self._owner._batch_enabled and len(self.pending) > 1:
                    batch: list[bytes] = []
                    while self.pending and len(batch) < _MAX_BATCH:
                        _, item = self.pending.popleft()
                        batch.append(item)
                    body = b"[" + b",".join(batch) + b"]"
                else:
                    _, body = self.pending.popleft()
                self.busy = True
                self.ready.notify_all()
            try:
                ok = self._owner._post(body)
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


class Runtime:
    """Execution environment exposed by the Tarmac worker."""

    def __init__(self) -> None:
        self.node_id = os.getenv("TARMAC_NODE_ID", "").strip()
        self.project = os.getenv("TARMAC_PROJECT", "").strip()
        self.gpus = _parse_nonneg_int(os.getenv("TARMAC_GPUS"))
        self.tmp_dir = _optional_dir("TARMAC_TMPDIR")
        self.enabled = bool(
            os.getenv("TARMAC_REPORT_URL", "").strip()
            or os.getenv("TARMAC_JOB_ID", "").strip()
        )


class Resources:
    """Datasets and shared caches visible on the current execution node."""

    def __init__(self) -> None:
        self.project_dir = _optional_dir("TARMAC_PROJECT_RESOURCES_DIR")
        self.shared_dir = _optional_dir("TARMAC_RESOURCES_DIR")
        self._paths = _resource_paths(os.getenv("TARMAC_RESOURCES", ""))

    def path(self, name: str) -> Path:
        """Look up an exact top-level resource name. Missing names raise KeyError."""
        name = _validate_resource_name(name)
        try:
            return self._paths[name]
        except KeyError:
            raise KeyError(
                f"resource {name!r} is missing from TARMAC_RESOURCES"
            ) from None

    def get(self, name: str, default: Path | None = None) -> Path | None:
        """Look up a top-level resource name, returning default if absent."""
        name = _validate_resource_name(name)
        return self._paths.get(name, default)

    def names(self) -> tuple[str, ...]:
        """Return visible top-level resource names in sorted order."""
        return tuple(sorted(self._paths))

    def __getitem__(self, name: str) -> Path:
        return self.path(name)

    def __contains__(self, name: object) -> bool:
        return isinstance(name, str) and name in self._paths

    def __len__(self) -> int:
        return len(self._paths)

    def __iter__(self) -> Iterator[str]:
        return iter(self.names())


class Job:
    """Active Tarmac job context bound to this process's worker environment."""

    def __init__(self) -> None:
        self.job_id = os.getenv("TARMAC_JOB_ID", "")
        self.job_name = os.getenv("TARMAC_JOB_NAME", "")
        self.batch_id = os.getenv("TARMAC_BATCH_ID", "")
        self.execution_id = os.getenv("TARMAC_EXECUTION_ID", "")
        self.attempt = _parse_nonneg_int(os.getenv("TARMAC_ATTEMPT"))
        self.output_dir = Path(os.getenv("TARMAC_OUTPUT_DIR") or ".")
        self.artifacts_dir = Path(
            os.getenv("TARMAC_ARTIFACTS_DIR") or self.output_dir / "artifacts"
        )
        self._deps = _path_map(os.getenv("TARMAC_DEPS", ""), "TARMAC_DEPS")
        self._url = os.getenv("TARMAC_REPORT_URL", "").strip()
        self.enabled = bool(self._url)
        self._report_digits = (
            _parse_digits(os.getenv("TARMAC_REPORT_DIGITS")) if self.enabled else 0
        )
        self._batch_enabled = os.getenv("TARMAC_REPORT_BATCH", "").strip() == "1"
        self._position = threading.local()
        self._poster = _KeepAlivePoster()
        self._outbox = _Outbox(self)

    def _report_number(self, value: int | float) -> int | float:
        """Use the precision selected at dispatch without rounding integer counters."""
        if not self._report_digits or isinstance(value, int) or value.is_integer():
            return value
        return float(format(value, f".{self._report_digits}g"))

    def _measurements(self, values: Mapping[str, float]) -> dict[str, int | float]:
        if not isinstance(values, Mapping):
            raise TypeError("expected a mapping of metric names to numbers")
        if not values:
            raise ValueError("expected at least one metric")
        cleaned: dict[str, int | float] = {}
        skipped: list[str] = []
        for k, v in values.items():
            name = _text(k, "metric name")
            parsed = _parse_number(v)
            if parsed is None:
                skipped.append(name)
                continue
            cleaned[name] = self._report_number(parsed)
        if skipped:
            print(
                f"Tarmac skipped non-finite metric value(s): {', '.join(skipped)}",
                file=sys.stderr,
            )
        return cleaned

    def _post(self, body: bytes) -> bool:
        return self._poster.post(self._url, body, _TIMEOUT)

    def _send(self, payload: dict[str, object], key: tuple | None = None) -> bool:
        if not payload:
            raise ValueError("nothing to report")
        body = json.dumps(payload, allow_nan=False, separators=(",", ":")).encode()
        return self.enabled and self._outbox.put(key, body)

    def _finish(self) -> None:
        if not self.flush(timeout=5):
            print("Tarmac could not deliver all queued reports", file=sys.stderr)
        self._poster.reset()

    def config(self, values: Mapping[str, object]) -> bool:
        """Replace the run configuration with an arbitrary JSON object."""
        if not isinstance(values, Mapping) or any(
            not isinstance(k, str) for k in values
        ):
            raise TypeError("config must be a JSON object with string keys")
        body = json.dumps(
            {"config": dict(values)},
            allow_nan=False,
            separators=(",", ":"),
            default=_config_default,
        ).encode()
        return self.enabled and self._outbox.put(None, body)

    def progress(self, stage: str, current: int, total: int | None = None) -> bool:
        """Report completed units in a named stage, e.g. job.progress("Epoch 4/10", 5, 20).

        Keep stage fixed within a loop. Changing it resets ETA and stall timing.
        Report each loop's actual count, even when the percentage drops. A stage
        can reach 100% while the job runs. Omit total for an open-ended counter.
        """
        stage = _text(stage, "stage").strip()
        count = _count(current, "current")
        payload: dict[str, object] = {"stage": stage, "current": count}
        norm_total: int | None = None
        if total is not None:
            norm_total = _count(total, "total", max(1, count))
            payload["total"] = norm_total
        # Preserve the first sample (possibly a checkpoint), resets and completion.
        entering = getattr(self._position, "stage", None) != stage
        self._position.stage = stage
        key = (
            None
            if entering or count == 0 or count == norm_total
            else (stage, norm_total)
        )
        return self._send(payload, key)

    def message(self, text: str) -> bool:
        """Append a status message to the job's history."""
        return self._send({"message": _text(text, "message")})

    def track(
        self,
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
            total = _count(total, "total", initial)

        def update(size: int | None) -> None:
            self.progress(stage, completed, size)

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
            if (
                first
                or getattr(self._position, "stage", None) != stage
                or now - last_time >= min_interval
            ):
                update(total)
                last_time, first = now, False
        if completed > initial:
            update(max(total or 0, completed))

    def metrics(
        self,
        values: Mapping[str, float],
        *,
        step: float | None = None,
        phase: str | None = None,
    ) -> bool:
        """Record one measurement, e.g. job.metrics({"epoch": 2, "loss": 0.4}).

        Non-finite float values (NaN/Inf) are skipped with a stderr warning so
        transient numerical instability never crashes a training run.
        """
        cleaned = self._measurements(values)
        payload: dict[str, object] = {}
        if phase is not None:
            payload["phase"] = _text(phase, "phase").strip()
        if step is not None:
            parsed_step = _parse_number(step)
            if parsed_step is None:
                print("Tarmac skipped report with non-finite step", file=sys.stderr)
                return False
            payload["step"] = self._report_number(parsed_step)
        if not cleaned:
            return False
        payload["metrics"] = cleaned
        return self._send(payload)

    def result(
        self,
        values: Mapping[str, float] | None = None,
        *,
        conclusion: str | None = None,
    ) -> bool:
        """Record final numbers, a written conclusion or both in one request."""
        if values is None and conclusion is None:
            raise ValueError("nothing to report")
        payload: dict[str, object] = {}
        if conclusion is not None:
            payload["conclusion"] = _text(conclusion, "conclusion")
        if values is not None:
            cleaned = self._measurements(values)
            if cleaned:
                payload["metrics"] = cleaned
                payload["phase"] = "summary"
        if not payload:
            return False
        return self._send(payload)

    def output(self, name: str) -> Path:
        """Return a path inside the job output directory, creating parent folders."""
        return _subpath(self.output_dir, name, "output")

    def artifact(self, name: str) -> Path:
        """Return a path inside the artifact directory, creating parent folders."""
        return _subpath(self.artifacts_dir, name, "artifact")

    def dep_output(self, name: str) -> Path:
        """Look up an upstream dependency job's output directory on this node."""
        name = _text(name, "dependency name")
        try:
            return self._deps[name]
        except KeyError:
            raise KeyError(
                f"dependency {name!r} is missing from TARMAC_DEPS (must be a succeeded dependency on this node)"
            ) from None

    def dep_names(self) -> tuple[str, ...]:
        """Return upstream dependency names whose outputs are available on this node."""
        return tuple(sorted(self._deps))

    def log(
        self,
        message: str,
        fields: Mapping[str, object] | None = None,
        *,
        level: str = "INFO",
        logger: str = "job",
    ) -> None:
        """Emit one structured log record to stdout."""
        if fields is not None and not isinstance(fields, Mapping):
            raise TypeError("expected a mapping of log fields")
        record: dict[str, object] = {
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

    def flush(self, timeout: float | None = None) -> bool:
        """Wait for queued reports. Return False offline, on timeout or delivery failure.

        A completed flush clears earlier failures. A timeout leaves pending work intact.
        """
        if timeout is not None:
            timeout = _number(timeout)
            if timeout < 0:
                raise ValueError("timeout cannot be negative")
        return self.enabled and self._outbox.flush(timeout)


runtime = Runtime()
resources = Resources()
job = Job()


class LogHandler(logging.Handler):
    """Bridge Python's standard logging module into Tarmac structured logs."""

    def emit(self, record: logging.LogRecord) -> None:
        try:
            text = record.getMessage().strip()
            if not text:
                return
            fields = getattr(record, "tarmac_fields", None)
            if not isinstance(fields, Mapping):
                fields = None
            job.log(
                text,
                fields=fields,
                level=record.levelname,
                logger=record.name or "job",
            )
        except Exception:  # noqa: BLE001
            self.handleError(record)


if job.enabled:
    if hasattr(os, "register_at_fork"):
        os.register_at_fork(after_in_child=job._outbox.reset)
    atexit.register(job._finish)
