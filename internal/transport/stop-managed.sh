# Linux workers put each job in its own process group. Killing the worker
# alone would leave its jobs running while their replacements start.
set -euo pipefail
pid=$1
addr=$2
exe=$3
verify_worker() {
  local actual
  actual=$(readlink "/proc/$pid/exe")
  [[ $actual == "$exe" || $actual == "$exe (deleted)" ]]
  local -a args
  mapfile -d '' -t args <"/proc/$pid/cmdline"
  [[ ${args[1]} == worker && ${args[2]} == --listen && ${args[3]} == "$addr" ]]
}
verify_worker
# Freeze dispatch while enumerating children. Resume if verification fails.
kill -STOP "$pid"
trap 'kill -CONT "$pid" 2>/dev/null || true' EXIT
for ((i=0; i<100; i++)); do
  state=$(awk '/^State:/ {print $2}' "/proc/$pid/status")
  [[ $state == T ]] && break
  sleep 0.02
done
[[ $state == T ]]
verify_worker
groups=$(ps -eo ppid=,pid=,pgid= | awk -v parent="$pid" '$1==parent && $2==$3 {print $3}')
for group in $groups; do
  kill -KILL -- "-$group" 2>/dev/null || ! kill -0 -- "-$group" 2>/dev/null
done
if [[ -n $groups ]]; then
  for ((i=0; i<100; i++)); do
    live=$(ps -eo pgid=,stat= | awk -v ids="$groups" 'BEGIN {split(ids,a); for (i in a) g[a[i]]=1} ($1 in g) && $2 !~ /^[ZX]/ {print $1}')
    [[ -z $live ]] && break
    sleep 0.05
  done
  [[ -z $live ]] || { echo 'job process group still active' >&2; exit 1; }
fi
kill -KILL "$pid"
trap - EXIT
for ((i=0; i<100; i++)); do
  [[ ! -e /proc/$pid/exe ]] && exit 0
  sleep 0.05
done
exit 1
