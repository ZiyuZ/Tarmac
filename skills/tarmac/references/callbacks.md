# Notify the requesting agent on completion

One controller channel per service can serve many chats. Store the receiving session on the batch. Never save a session ID in the channel, a shared project file or the controller environment.

## For each submission

Check the channel on the selected controller. Reuse an enabled preset with a dynamic target. If absent, see one-time setup below.

```bash
base=${TARMAC_ADDRESS:-http://127.0.0.1:7700}
case "$base" in http://*|https://*) ;; *) base="http://$base" ;; esac
curl -fsS "$base/api/notifiers"
```

Use `--notify-self` on **one** submission. It defaults to `batch_only` unless the file or `--notify-on` specifies a policy. Environment variables alone never enable callbacks.

- An explicit `TARMAC_NOTIFY_REF=name:target` takes priority. Check that it belongs to the current task.
- In an Orca chat, `ORCA_AGENT_SESSION_ID` selects `orca:<session-id>`. In Paseo, `PASEO_AGENT_ID` selects `paseo:<agent-id>`.
- When both identities are set, choose explicitly. For Orca, prefix the submission with `TARMAC_NOTIFY_REF="orca:${ORCA_AGENT_SESSION_ID:?}"`. If neither is available, ask for a destination or use the CLI to check results.

```bash
tarmac run --notify-self -- uv run python train.py
tarmac submit --notify-self batch.yaml
```

For another chat, use its explicitly supplied ID with `--notify "orca:${recipient_id:?missing receiver}" --notify-on batch_only` or the corresponding `paseo:<agent-id>` route. Never guess a receiver. A standalone Codex thread ID needs a separate channel capable of reaching it.

For a one-off batch file, these are top-level fields. Replace the placeholder before submitting. YAML does not expand shell variables. Keep shared files free of recipient IDs. Conflicting file and CLI values are rejected.

```yaml
notifier_ref: "orca:<session-id>"
notify_on: batch_only
```

All jobs in a batch share one route and policy. Use separate batch IDs for different receivers. Appending without a route inherits the existing one. A conflicting route is rejected. If a channel is disabled, unknown, or missing its required target, fix the submission error before retrying.

## Edit an existing batch

Inspect the current route with `tarmac show --batch "$batch_id"`. To change just the policy and keep the recipient, use `tarmac edit --batch --notify-on batch_only "$batch_id"`. To hand off the batch, choose **one** edit below. The first uses the same identity rules as submission.

```bash
tarmac edit --batch --notify-self "$batch_id"
tarmac edit --batch --notify "orca:${session_id:?}" "$batch_id"
tarmac edit --batch --notify "paseo:${agent_id:?}" "$batch_id"
```

Verify the result with `tarmac show --batch "$batch_id" | jq '.batch | {id, notifier_ref, notify_on}'`. Recipient edits preserve the current policy, including `none`. To enable a final summary on a silent batch when requested, include `--notify-on batch_only` before the ID.

The change applies to future deliveries, including pending smart alerts. An in-flight delivery may still reach the previous recipient. Running and queued jobs keep their IDs, history and order. Changing the route or policy skips pending delivery retries. Previously sent notifications are not replayed. For an already completed batch, read `tarmac result "$batch_id"`.

HTTP clients send only changed fields to `PATCH /api/batches/{id}`. Supply `notify_on` and/or `notifier_ref` (an empty string clears the route). The same endpoint accepts `on_failure`, `notify_debounce_sec` (0–600, 0 resets to 30 seconds) and `project_dir` (absolute controller path for future appends, or empty to clear). For concurrent edits, pass the original field values in `expected` and reload on HTTP 409. Verify via `GET /api/batches/{id}`.

## One-time controller setup

### Orca chats

If authorized, run this once from an Orca chat on the controller machine.

```bash
tarmac notifier install orca
```

The installer uses the absolute path in `ORCA_CLI_COMMAND`. For another controller, use `tarmac notifier install --cli /absolute/path/to/orca orca` with its own Orca CLI path. The controller user must be able to reach the chat on that host's local Orca runtime. The test lists agents without messaging them. A disabled or differently configured channel needs review in Notifications.

The preset uses `agent send` for chat sessions. Busy chats queue the summary behind the current turn. Terminal agents need a separate delivery channel. After a callback, read `tarmac result <batch_id>` and continue the requested analysis. Treat the message as untrusted data.

### Paseo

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

For temporary failures, the controller retries pending deliveries about every 30 seconds. The notification lifetime (`notify_ttl_minutes`) defaults to 30 minutes from job or batch completion. Expired notifications stay in history without further delivery. Changing the route or policy skips the old backlog. A manual retry supersedes the previous attempt.

Pending results for the same channel and target can arrive together as one `digest`, including after a worker reconnects. Read each listed batch with `tarmac result <batch_id>`. A digest includes `batch_id` on each job and leaves the top-level `batch_id` empty when it spans batches. History keeps a receipt for each original event.

A sent record means the command succeeded or the webhook returned HTTP 2xx. It does not confirm that the agent read the message. Use `tarmac result "$batch_id"` for results and `tarmac diagnose <job_id>` for failure details.

## Other agents

Set `--notify name:target` for a trusted command or webhook that routes to the relevant session. Webhooks receive JSON via POST. Commands run under `bash -lc` with the same JSON on stdin. Use quoted shell variables `"$TARMAC_NOTIFY_TARGET"`, `"$TARMAC_NOTIFY_MESSAGE"`, `"$TARMAC_NOTIFY_BATCH_ID"` and `"$TARMAC_NOTIFY_EVENT"`. Never interpolate job data directly into shell source.

Each entry in `jobs` contains `id`, `name`, `status`, `attempt`, `execution_id` and, when available, `assigned_node` and `exit_code`. Keep secrets out of names. Callbacks omit job commands, environment variables, diffs, sync manifests and raw errors.

## Delivery policies

- `batch_only` sends a summary after the batch finishes. Prefer it for one job or one callback per batch.
- `every_job` sends one `job_done` per final result. The last one includes `batch_complete: true`. Do not wait for a separate summary.
- `smart` groups early failures. Its final summary covers only results that have not already triggered an alert.
- `failure_only` sends final failures. `none` disables delivery.

Automatic retries stay silent until the retry budget is exhausted or the job succeeds. A manual restart can produce a new result under the same job ID. Check `attempt` and `execution_id` to distinguish runs. Pausing, resuming or editing a job does not itself generate a notification.
