# Notify the requesting agent on completion

Choose the receiving **session** before submitting. One controller channel named `paseo` can serve many agents. Each new batch supplies its own destination as `paseo:<agent-id>`. Never save a session ID in the channel, a shared project file or the controller environment. The worker and Python SDK do not route notifications.

## For each submission

Check the channel on the selected controller. Reuse an enabled preset with a dynamic target. If absent, see one-time setup below.

```bash
base=${TARMAC_ADDRESS:-http://127.0.0.1:7700}
case "$base" in http://*|https://*) ;; *) base="http://$base" ;; esac
curl -fsS "$base/api/notifiers"
```

Choose **one** submission. For a callback to the submitting agent, `--notify-self` reads `TARMAC_NOTIFY_REF=name:target` first, then `PASEO_AGENT_ID` as `paseo:<id>`. Confirm the resolved receiver belongs to this task. Without either variable it fails before submission. The default policy for this flag is `batch_only` unless specified in the file or with `--notify-on`.

```bash
tarmac run --notify-self -- uv run python train.py
tarmac submit --notify-self batch.yaml
```

For a parent or another session, pass its explicitly supplied ID with `--notify "paseo:${recipient_id:?missing receiver}" --notify-on batch_only`. Never guess an ID. A Codex thread ID alone supplies no delivery transport. If a registered channel called `codex` can deliver to those threads, use `--notify "codex:${CODEX_THREAD_ID:?}" --notify-on batch_only` or provide `TARMAC_NOTIFY_REF="codex:${CODEX_THREAD_ID:?}"` for that invocation with `--notify-self`. Otherwise use a configured webhook or check results via CLI. Without an explicit flag, environment variables do not opt a batch into notifications.

For a one-off batch file, these are top-level fields. Replace the placeholder before submitting. YAML does not expand shell variables. Keep shared files free of recipient IDs. Conflicting file and CLI values are rejected.

```yaml
notifier_ref: "paseo:<recipient-agent-id>"
notify_on: batch_only
```

All jobs in a batch share one route and policy. Use separate batch IDs for different receivers. Appending without a route inherits the existing one. A conflicting route is rejected. If a channel is disabled, unknown, or missing its required target, fix the submission error before retrying.

## One-time controller setup

The controller user needs the `paseo` CLI connected to the daemon hosting the receiving sessions. Reuse an enabled matching preset. If absent and authorized, register this command once on an updated controller. POST is an upsert, so choose a different name if `paseo` is already used for another purpose. Use the absolute CLI path if the service has a limited PATH.

```bash
curl -fsS "$base/api/notifiers" -H 'Content-Type: application/json' -d @- <<'JSON'
{
  "name": "paseo", "kind": "command", "enabled": true,
  "config": {
    "require_target": true,
    "command_template": "if [ \"$TARMAC_NOTIFY_EVENT\" = test ]; then command -v paseo; else exec paseo send --behavior queue --no-wait -- \"${TARMAC_NOTIFY_TARGET:?missing agent ID}\" \"Tarmac notification: $TARMAC_NOTIFY_MESSAGE\"; fi"
  }
}
JSON
curl -fsS -X POST "$base/api/notifiers/paseo/test"
```

This preset's test should return `ok: true`. The test checks CLI discovery only and sends no message. Verify that the controller can access the intended Paseo daemon. There is no per-agent channel registration step.

## Verify delivery

```bash
curl -fsSG "$base/api/notifications" --data-urlencode "batch_id=${batch_id:?use the returned batch ID}"
```

The query includes archived receipts. Filter with `archived=false` or `archived=true` and page by `before_id`. On request, send `PUT /api/notifications/archive` with `{"ids":[12,13],"archived":true}` or set `archived` to false to restore. Archiving preserves delivery deduplication and does not resend the notification.

A sent record means the command succeeded or the webhook returned HTTP 2xx. It does not confirm that the agent read the message. Use `tarmac result "$batch_id"` for results and `tarmac diagnose <job_id>` for failure details.

## Other agents

Set `--notify name:target` for a trusted command or webhook that routes to the relevant session. Webhooks receive JSON via POST. Commands run under `bash -lc` with the same JSON on stdin. Use quoted shell variables `"$TARMAC_NOTIFY_TARGET"`, `"$TARMAC_NOTIFY_MESSAGE"`, `"$TARMAC_NOTIFY_BATCH_ID"` and `"$TARMAC_NOTIFY_EVENT"`. Never interpolate job data directly into shell source.

Each entry in `jobs` contains `id`, `name`, `status`, `attempt`, `execution_id` and, when available, `assigned_node` and `exit_code`. Keep secrets out of names. Callbacks omit job commands, environment variables, diffs, sync manifests and raw errors.

## Delivery policies

- `batch_only` sends a summary after the batch finishes. Prefer it for one job or one callback per batch.
- `every_job` sends a job event **and** a final batch summary.
- `smart` groups early failures and sends a summary. `failure_only` sends final failures. `none` disables delivery.
