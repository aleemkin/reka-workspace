"""Versioned Collector/backend configuration, shared by K3s and isolated tests.

JSON is accepted as YAML by these programs. Keep generation dependency-free.
"""
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent


def queue():
    return {"timeout": "3s", "sending_queue": {"enabled": True, "queue_size": 64, "num_consumers": 2},
            "retry_on_failure": {"enabled": True, "initial_interval": "1s", "max_interval": "5s", "max_elapsed_time": "30s"}}


def privacy():
    return {"error_mode": "propagate", "trace_statements": [
        {"context": "resource", "statements": ['keep_keys(attributes, ["service.name", "service.version", "service.instance.id"])']},
        {"context": "span", "statements": ['keep_keys(attributes, ["operation", "outcome", "route", "rpc.system", "rpc.service", "rpc.method", "error.type"])', 'set(status.message, "")']}],
        "metric_statements": [
            {"context": "resource", "statements": ['keep_keys(attributes, ["service.name", "service.version", "service.instance.id"])']},
            {"context": "datapoint", "statements": ['keep_keys(attributes, ["operation", "outcome", "route", "event", "priority", "state", "pool", "model", "category", "reason", "error.type", "processor", "type", "name"])']}],
        "log_statements": [
            {"context": "resource", "statements": ['keep_keys(attributes, ["service.name", "service.version", "service.instance.id"])']},
            {"context": "log", "statements": ['keep_keys(attributes, ["time", "level", "msg", "service", "instance_id", "trace_id", "span_id", "job_id", "operation_id", "invocation_id", "error_code", "event", "operation", "outcome"])', 'set(body, attributes)']}]}


def telemetry():
    # No pull/scrape endpoint or metrics storage in this local profile.
    return {"logs": {"level": "warn"}, "metrics": {"level": "none", "readers": []}}


def agent():
    exporter = {"endpoint": "${env:OTEL_GATEWAY}", "tls": {"ca_file": "/etc/rpc/ca.crt", "cert_file": "/etc/rpc/tls.crt", "key_file": "/etc/rpc/tls.key", "min_version": "1.3"}, **queue()}
    return {"extensions": {"file_storage": {"directory": "/var/lib/otelcol"}},
            "receivers": {"otlp": {"protocols": {"http": {"endpoint": "/run/reka/telemetry/otel.sock", "transport": "unix", "max_request_body_size": 4194304, "read_timeout": "5s", "write_timeout": "5s"}}},
                          "file_log": {"include": ["/var/log/reka/app*.log"], "start_at": "beginning", "include_file_name": False, "max_log_size": "64KiB", "max_concurrent_files": 4, "storage": "file_storage", "resource": {"service.name": "${env:APP_SERVICE}"},
                                       "operators": [{"type": "json_parser", "on_error": "drop", "timestamp": {"parse_from": "attributes.time", "layout_type": "gotime", "layout": "2006-01-02T15:04:05.999999999Z07:00"}, "severity": {"parse_from": "attributes.level"}}]}},
            "processors": {"memory_limiter": {"check_interval": "1s", "limit_mib": 96, "spike_limit_mib": 24}, "filter/private_events": {"error_mode": "propagate", "trace_conditions": [{"context": "spanevent", "conditions": ["true"]}]}, "transform/privacy": privacy(), "batch": {"timeout": "2s", "send_batch_size": 128, "send_batch_max_size": 256}},
            "exporters": {"otlp_http": exporter},
            "service": {"extensions": ["file_storage"], "telemetry": telemetry(), "pipelines": {signal: {"receivers": ["file_log" if signal == "logs" else "otlp"], "processors": ["memory_limiter"] + (["filter/private_events"] if signal == "traces" else []) + ["transform/privacy", "batch"], "exporters": ["otlp_http"]} for signal in ("traces", "logs")}}}


def gateway(cloud_endpoint=None):
    settings = {"receivers": {"otlp": {"protocols": {"http": {"endpoint": "0.0.0.0:4318", "max_request_body_size": 4194304, "read_timeout": "5s", "write_timeout": "5s", "tls": {"cert_file": "/etc/rpc/tls.crt", "key_file": "/etc/rpc/tls.key", "client_ca_file": "/etc/rpc/ca.crt", "min_version": "1.3"}}}}},
            "processors": {"memory_limiter": {"check_interval": "1s", "limit_mib": 192, "spike_limit_mib": 48}, "batch": {"timeout": "2s", "send_batch_size": 256, "send_batch_max_size": 512}},
            "exporters": {"otlp_http/tempo": {"endpoint": "http://reka-tempo:4318", **queue()}, "otlp_http/loki": {"endpoint": "http://reka-loki:3100/otlp", **queue()}},
            "service": {"telemetry": telemetry(), "pipelines": {"traces": {"receivers": ["otlp"], "processors": ["memory_limiter", "batch"], "exporters": ["otlp_http/tempo"]}, "logs": {"receivers": ["otlp"], "processors": ["memory_limiter", "batch"], "exporters": ["otlp_http/loki"]}}}}
    if cloud_endpoint is not None:
        settings["exporters"] = {"otlp_http/cloud": {
            "endpoint": cloud_endpoint,
            "headers": {"Authorization": "${env:OTEL_CLOUD_AUTHORIZATION}"},
            "tls": {"min_version": "1.2"}, **queue()}}
        # Reapply the sidecar allowlist at the external trust boundary.
        settings["processors"].update({
            "filter/private_events": {"error_mode": "propagate", "trace_conditions": [{"context": "spanevent", "conditions": ["true"]}]},
            "transform/privacy": privacy()})
        for signal, pipeline in settings["service"]["pipelines"].items():
            pipeline["processors"] = ["memory_limiter"] + (["filter/private_events"] if signal == "traces" else []) + ["transform/privacy", "batch"]
            pipeline["exporters"] = ["otlp_http/cloud"]
    return settings


def datasources():
    return {"apiVersion": 1, "prune": True, "datasources": [
        {"name": "Tempo", "uid": "reka-tempo", "type": "tempo", "access": "proxy", "url": "http://reka-tempo:3200", "jsonData": {"nodeGraph": {"enabled": True}, "tracesToLogsV2": {"datasourceUid": "reka-loki", "spanStartTimeShift": "-30s", "spanEndTimeShift": "30s", "customQuery": True, "query": '{service_name=~"reka-core|reka-llm|reka-whisper|reka-commerce"} | json | trace_id="$${__trace.traceId}"'}}},
        {"name": "Loki", "uid": "reka-loki", "type": "loki", "access": "proxy", "isDefault": True, "url": "http://reka-loki:3100", "jsonData": {"derivedFields": [{"name": "TraceID", "datasourceUid": "reka-tempo", "matcherRegex": '"trace_id"\\s*:\\s*"([a-f0-9]{32})"', "url": "$${__value.raw}", "urlDisplayLabel": "View trace"}]}}]}


def dashboard():
    return json.loads((ROOT / "grafana/dashboards/operations.json").read_text())



def write(directory):
    directory = Path(directory)
    directory.mkdir(parents=True, exist_ok=True)
    for name, data in {"agent": agent(), "gateway": gateway(), "datasources": datasources(), "dashboard": dashboard()}.items():
        (directory / (name + ".json")).write_text(json.dumps(data, indent=2) + "\n")


if __name__ == "__main__":
    import argparse
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--output", required=True)
    write(p.parse_args().output)
