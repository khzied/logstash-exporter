#!/usr/bin/env bash
# Runs the image next to a real Logstash and checks what it reports while
# Logstash is running, stopped and started again.
# Pipeline "main" (memory queue) reads 200 lines and drops the 20 that end in 0.
# Pipeline "pq" (persisted queue, dead letter queue) reads 100 lines.
# Usage: e2e.sh <image> <logstash version>
set -euo pipefail
image=$1 version=$2
id=lsx-e2e-$$
dir=$(mktemp -d)
trap 'docker rm -f $id-ls $id-ex >/dev/null 2>&1 || true; docker network rm $id >/dev/null 2>&1 || true; rm -r "$dir"' EXIT

mkdir "$dir/logs" "$dir/cfg"
for i in $(seq 200); do echo "line $i"; done > "$dir/logs/main.log"
for i in $(seq 100); do echo "line $i"; done > "$dir/logs/pq.log"
cat > "$dir/cfg/logstash.yml" <<'YML'
api.http.host: 0.0.0.0
api.http.port: 9600
YML
cat > "$dir/cfg/pipelines.yml" <<'YML'
- pipeline.id: main
  path.config: /cfg/main.conf
- pipeline.id: pq
  path.config: /cfg/pq.conf
  queue.type: persisted
  queue.max_bytes: 64mb
  dead_letter_queue.enable: true
YML
cat > "$dir/cfg/main.conf" <<'CONF'
input { file { id => "logs" path => "/logs/main.log" start_position => "beginning" sincedb_path => "/dev/null" } }
filter {
  grok { id => "parse" match => { "message" => "line %{NUMBER:n:int}" } }
  if [message] =~ /0$/ { drop { id => "drop_tens" } }
}
output { file { id => "out" path => "/tmp/main.out" } }
CONF
cat > "$dir/cfg/pq.conf" <<'CONF'
input { file { id => "logs_pq" path => "/logs/pq.log" start_position => "beginning" sincedb_path => "/dev/null" } }
output { file { id => "out_pq" path => "/tmp/pq.out" } }
CONF
chmod -R a+rX "$dir"

docker network create "$id" >/dev/null
docker run -d --name "$id-ex" --network "$id" -p 127.0.0.1::9198 --read-only --cap-drop ALL \
  "$image" -logstash.endpoint "http://$id-ls:9600" -logstash.timeout 3s >/dev/null
url=http://$(docker port "$id-ex" 9198/tcp)/metrics

await() { # description, exact metric line, seconds to wait (default 60)
  for _ in $(seq "${3:-60}"); do
    if curl -fsS "$url" 2>/dev/null | grep -Fx "$2" >/dev/null; then echo "ok: $1"; return; fi
    sleep 1
  done
  echo "FAILED: $1 (no line '$2')"; curl -sS "$url" | grep -v '^#' || true; docker logs "$id-ls" 2>&1 | tail -5; exit 1
}
has() { # description, extended regular expression matching a whole metric line
  if curl -fsS "$url" | grep -Ex "$2" >/dev/null; then echo "ok: $1"; else
    echo "FAILED: $1 (no line matching '$2')"; curl -sS "$url" | grep -v '^#' || true; exit 1
  fi
}
count() { curl -fsS "$url" | grep -c "^$1[{ ]" || true; }

await "up 0 before logstash starts" 'logstash_up 0'
docker run -d --name "$id-ls" --network "$id" -e LS_JAVA_OPTS="-Xms256m -Xmx256m" \
  -v "$dir/cfg/logstash.yml:/usr/share/logstash/config/logstash.yml:ro" \
  -v "$dir/cfg/pipelines.yml:/usr/share/logstash/config/pipelines.yml:ro" \
  -v "$dir/cfg:/cfg:ro" -v "$dir/logs:/logs:ro" "docker.elastic.co/logstash/logstash:$version" >/dev/null
await "up 1 once logstash runs" 'logstash_up 1' 300
await "main: 200 events in" 'logstash_node_pipeline_events_in_total{pipeline="main"} 200' 120
await "main: 180 events out" 'logstash_node_pipeline_events_out_total{pipeline="main"} 180'
await "pq: 100 events out" 'logstash_node_pipeline_events_out_total{pipeline="pq"} 100'
await "grok matched 200 lines" 'logstash_node_plugin_matches_total{pipeline="main",plugin="grok",plugin_id="parse",plugin_type="filter"} 200'
await "drop received 20 events" 'logstash_node_plugin_events_in_total{pipeline="main",plugin="drop",plugin_id="drop_tens",plugin_type="filter"} 20'
await "input sent 200 events" 'logstash_node_plugin_events_out_total{pipeline="main",plugin="file",plugin_id="logs",plugin_type="input"} 200'
await "persisted queue capacity" 'logstash_node_queue_max_size_bytes{pipeline="pq"} 6.7108864e+07'
await "pipelines loaded without failure" 'logstash_node_pipeline_reloads_total{pipeline="main",result="failure"} 0'
has "persisted queue size" 'logstash_node_queue_size_bytes\{pipeline="pq"\} [0-9.e+]+'
has "dead letter queue size" 'logstash_node_dead_letter_queue_size_bytes\{pipeline="pq"\} [0-9.e+]+'
has "jvm info" 'logstash_info_jvm\{.+\} 1'
has "logstash version" "logstash_info_node\\{version=\"${version//./\\.}\"\\} 1"
[ "$(count logstash_node_queue_events)" = 1 ] || { echo "FAILED: queue metrics for the memory queue"; exit 1; }
echo "ok: no queue metrics for the memory queue"

# Optional series: reported by some Logstash versions only. Printed for the
# compatibility table in the README.
echo "info: flow series $(count logstash_node_pipeline_flow), queue push duration $(count logstash_node_pipeline_queue_push_duration_seconds_total)," \
  "dlq max size $(count logstash_node_dead_letter_queue_max_size_bytes), dlq dropped $(count logstash_node_dead_letter_queue_dropped_events_total)," \
  "dlq expired $(count logstash_node_dead_letter_queue_expired_events_total)"

docker stop "$id-ls" >/dev/null
await "up 0 after logstash stops" 'logstash_up 0'
docker start "$id-ls" >/dev/null
await "up 1 after logstash restarts" 'logstash_up 1' 300

docker stop "$id-ex" >/dev/null
code=$(docker inspect -f '{{.State.ExitCode}}' "$id-ex")
[ "$code" = 0 ] || { echo "FAILED: exit code $code on SIGTERM"; exit 1; }
echo "ok: clean exit on SIGTERM"
