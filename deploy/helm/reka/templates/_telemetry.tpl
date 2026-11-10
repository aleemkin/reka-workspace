{{/* When observability is on, each service pod gets a native Collector sidecar
that reads its trace socket and JSON log file and forwards scrubbed data to the
gateway. The sidecar never gates the service's own probes. */}}

{{- define "reka.telemetryEnv" -}}
{{- if ne .Values.observability.mode "none" }}
- name: OTEL_SOCKET
  value: /run/reka/telemetry/otel.sock
- name: OTEL_METRICS_EXPORTER
  value: {{ ternary "otlp" "none" .Values.observability.metrics.enabled | quote }}
- name: LOG_PATH
  value: /var/log/reka/app.log
{{- end }}
{{- end }}

{{/* Render each Collector's enabled signal pipelines from its checked-in JSON. */}}
{{- define "reka.collectorConfig" -}}
{{- $config := fromJson (tpl (.root.Files.Get .file) .root) -}}
{{- if not .root.Values.observability.metrics.enabled -}}
{{- $_ := unset $config.service.pipelines "metrics" -}}
{{- $_ := unset $config.exporters "otlp_http/prometheus" -}}
{{- end -}}
{{- toJson $config -}}
{{- end -}}

{{- define "reka.telemetryMounts" -}}
{{- if ne .Values.observability.mode "none" }}
- name: otel-run
  mountPath: /run/reka
- name: otel-logs
  mountPath: /var/log/reka
{{- end }}
{{- end }}

{{- define "reka.telemetryVolumes" -}}
{{- if ne .Values.observability.mode "none" }}
- name: otel-run
  emptyDir: { sizeLimit: 8Mi }
- name: otel-logs
  emptyDir: { sizeLimit: 48Mi }
- name: otel-state
  emptyDir: { sizeLimit: 64Mi }
- name: otel-config
  configMap:
    name: reka-telemetry-agent
{{- end }}
{{- end }}

{{- define "reka.telemetrySidecar" -}}
{{- if ne .root.Values.observability.mode "none" }}
initContainers:
  - name: telemetry
    image: {{ .root.Values.observability.images.collector }}
    restartPolicy: Always
    args: ["--config=/etc/otel/agent.json"]
    env:
      - name: OTEL_SOCKET
        value: /run/reka/telemetry/otel.sock
      - name: APP_SERVICE
        value: {{ .service }}
      - name: OTEL_GATEWAY
        value: https://reka-telemetry:4318
      - name: GOMEMLIMIT
        value: 96MiB
    {{- include "reka.containerSecurity" . | nindent 4 }}
    resources:
      requests: { cpu: 20m, memory: 48Mi }
      limits: { cpu: 200m, memory: 128Mi }
    volumeMounts:
      - { name: otel-run, mountPath: /run/reka }
      - { name: otel-logs, mountPath: /var/log/reka }
      - { name: otel-state, mountPath: /var/lib/otelcol }
      - { name: otel-config, mountPath: /etc/otel, readOnly: true }
      - { name: rpc, mountPath: /etc/rpc, readOnly: true }
{{- end }}
{{- end }}
