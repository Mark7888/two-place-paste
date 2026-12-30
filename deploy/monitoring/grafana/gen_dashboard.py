"""Writes the Grafana dashboard for a TwoPlacePaste relay.

    python3 gen_dashboard.py dashboards/tpp-relay.json

The JSON it writes is committed next to it, so the stack runs without Python;
edit this script, not the JSON, and run it again after a change. The metrics
it queries are described on the docs site's Monitoring page.
"""
import json
import sys

DS = {"type": "prometheus", "uid": "prometheus"}
panels, y = [], 0
pid = 0
def nid():
    global pid; pid += 1; return pid
def row(title):
    global y
    panels.append({"id": nid(), "type": "row", "title": title, "collapsed": False,
                   "gridPos": {"h": 1, "w": 24, "x": 0, "y": y}, "panels": []})
    y += 1
def stat(x, w, title, expr, unit="short", legend=None, mappings=None, thresholds=None):
    p = {"id": nid(), "type": "stat", "title": title, "datasource": DS,
         "gridPos": {"h": 4, "w": w, "x": x, "y": y},
         "targets": [{"refId": "A", "expr": expr, "instant": True, **({"legendFormat": legend} if legend else {})}],
         "options": {"reduceOptions": {"calcs": ["lastNotNull"]}, "colorMode": "value", "graphMode": "none",
                     **({"textMode": "name"} if legend == "{{version}}" else {})},
         "fieldConfig": {"defaults": {"unit": unit}, "overrides": []}}
    if mappings: p["fieldConfig"]["defaults"]["mappings"] = mappings
    if thresholds: p["fieldConfig"]["defaults"]["thresholds"] = {"mode": "absolute", "steps": thresholds}
    panels.append(p)
def ts(x, w, title, targets, unit="short", stack=False, side=False):
    panels.append({"id": nid(), "type": "timeseries", "title": title, "datasource": DS,
        "gridPos": {"h": 8, "w": w, "x": x, "y": y},
        "targets": [{"refId": chr(65+i), "expr": e, "legendFormat": l} for i, (e, l) in enumerate(targets)],
        "options": {"legend": ({"displayMode": "table", "placement": "right", "calcs": ["max"], "sortBy": "Max", "sortDesc": True} if side else {"displayMode": "list", "placement": "bottom"}), "tooltip": {"mode": "multi", "sort": "desc"}},
        "fieldConfig": {"defaults": {"unit": unit, "min": 0, "custom": {"fillOpacity": 10, "showPoints": "never",
            **({"stacking": {"mode": "normal"}} if stack else {})}}, "overrides": []}})
UPDOWN = [{"type": "value", "options": {"0": {"text": "DOWN", "color": "red"}, "1": {"text": "UP", "color": "green"}}}]
GREEN = [{"color": "green", "value": None}]

row("Overview")
stat(0, 4, "Version", 'tpp_build_info', legend="{{version}}", thresholds=[{"color": "blue", "value": None}])
stat(4, 3, "Metrics", 'up{job="tpp"}', mappings=UPDOWN)
stat(7, 3, "Redis", 'tpp_redis_up', mappings=UPDOWN)
stat(10, 3, "Uptime", 'time() - process_start_time_seconds{job="tpp"}', unit="s", thresholds=GREEN)
stat(13, 4, "Devices online", 'tpp_ws_devices_online', thresholds=GREEN)
stat(17, 3, "Groups online", 'tpp_ws_groups_online', thresholds=GREEN)
stat(20, 4, "Sockets open", 'tpp_ws_connections', thresholds=GREEN)
y += 4

row("Traffic")
ts(0, 12, "Device requests by type", [('sum by (type) (rate(tpp_ws_messages_total[$__rate_interval]))', "{{type}}")], unit="reqps", side=True)
ts(12, 12, "Device requests answered with an error", [('sum by (type, result) (rate(tpp_ws_messages_total{result!="ok"}[$__rate_interval]))', "{{type}}: {{result}}")], unit="reqps", side=True)
y += 8
ts(0, 12, "Request handling time, p95", [('histogram_quantile(0.95, sum by (type, le) (rate(tpp_ws_message_duration_seconds_bucket[$__rate_interval])))', "{{type}}")], unit="s", side=True)
ts(12, 12, "Connections and pairings", [
    ('sum(rate(tpp_ws_connections_opened_total[$__rate_interval]))', "connections opened"),
    ('sum(rate(tpp_ws_connections_closed_total[$__rate_interval]))', "connections closed"),
    ('sum by (result) (rate(tpp_pairings_total[$__rate_interval]))', "pairings {{result}}")], unit="ops")
y += 8
ts(0, 12, "HTTP requests by route", [('sum by (route, code) (rate(tpp_http_requests_total[$__rate_interval]))', "{{route}} {{code}}")], unit="reqps", side=True)
ts(12, 12, "HTTP time, p95", [('histogram_quantile(0.95, sum by (route, le) (rate(tpp_http_request_duration_seconds_bucket[$__rate_interval])))', "{{route}}")], unit="s", side=True)
y += 8

row("Entries")
ts(0, 8, "Entries stored by path", [('sum by (path) (rate(tpp_entries_put_total[$__rate_interval]))', "{{path}}")], unit="ops", stack=True)
ts(8, 8, "Encrypted bytes in and out", [
    ('rate(tpp_entries_put_bytes_total[$__rate_interval])', "stored"),
    ('rate(tpp_entries_fetched_bytes_total[$__rate_interval])', "fetched")], unit="Bps")
ts(16, 8, "Evicted and refused", [
    ('rate(tpp_entries_evicted_total[$__rate_interval])', "evicted"),
    ('sum by (reason) (rate(tpp_entries_refused_total[$__rate_interval]))', "refused: {{reason}}")], unit="ops")
y += 8
ts(0, 12, "Chunked uploads ended", [('sum by (kind, result) (rate(tpp_uploads_total[$__rate_interval]))', "{{kind}} {{result}}")], unit="ops")
ts(12, 12, "Uploads in progress", [
    ('tpp_uploads_in_progress', "uploads"),
    ('tpp_uploads_reserved_bytes', "reserved bytes")])
y += 8

row("Storage")
ts(0, 12, "Blob storage", [
    ('tpp_blob_used_bytes', "used"),
    ('tpp_blob_limit_bytes{scope="total"} > 0', "total limit"),
    ('tpp_blob_evicted_bytes_24h', "evicted, last 24 h")], unit="bytes")
ts(12, 12, "Store", [
    ('tpp_store_used_bytes', "used"),
    ('tpp_store_limit_bytes{scope="total"} > 0', "total limit")], unit="bytes")
y += 8
stat(0, 4, "Blob entries", 'tpp_blob_entries', thresholds=GREEN)
stat(4, 4, "Store items", 'tpp_store_items', thresholds=GREEN)
stat(8, 4, "Last sweep", 'tpp_sweep_last_success', mappings=[{"type": "value", "options": {"0": {"text": "FAILED", "color": "red"}, "1": {"text": "OK", "color": "green"}}}])
stat(12, 4, "Since last sweep", 'time() - tpp_sweep_last_run_timestamp_seconds', unit="s",
     thresholds=[{"color": "green", "value": None}, {"color": "orange", "value": 1200}, {"color": "red", "value": 1800}])
stat(16, 4, "Store saves refused, 24 h", 'sum(increase(tpp_store_saves_refused_total[24h])) or vector(0)',
     thresholds=[{"color": "green", "value": None}, {"color": "orange", "value": 1}])
stat(20, 4, "Scrape errors, 1 h", 'sum(increase(tpp_scrape_errors_total[1h])) or vector(0)',
     thresholds=[{"color": "green", "value": None}, {"color": "red", "value": 1}])
y += 4

row("Process")
ts(0, 8, "Memory", [
    ('process_resident_memory_bytes{job="tpp"}', "resident"),
    ('go_memstats_heap_inuse_bytes{job="tpp"}', "heap in use")], unit="bytes")
ts(8, 8, "CPU", [('rate(process_cpu_seconds_total{job="tpp"}[$__rate_interval])', "cores")], unit="short")
ts(16, 8, "Goroutines and open files", [
    ('go_goroutines{job="tpp"}', "goroutines"),
    ('process_open_fds{job="tpp"}', "open files")])

dash = {"uid": "tpp-relay", "title": "TwoPlacePaste relay", "tags": ["tpp"], "timezone": "browser",
        "schemaVersion": 41, "version": 1, "refresh": "30s", "time": {"from": "now-6h", "to": "now"},
        "panels": panels}
json.dump(dash, open(sys.argv[1], "w"), indent=2)
print(len(panels), "panels")
