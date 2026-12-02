{{- define "reka.labels" -}}
app.kubernetes.io/name: reka
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .root.Chart.Name .root.Chart.Version }}
{{- end }}

{{- define "reka.selector" -}}
app.kubernetes.io/name: reka
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{- define "reka.host" -}}
{{ printf "reka-%s.%s.svc.cluster.local" .component .root.Release.Namespace }}
{{- end }}

{{- define "reka.imagePullSecrets" -}}
{{- with .Values.imagePullSecrets }}
imagePullSecrets:
{{- range . }}
  - name: {{ . | quote }}
{{- end }}
{{- end }}
{{- end }}

{{- define "reka.nodePlacement" -}}
{{- $stateful := or (eq .component "postgres") (eq .component "couchdb") -}}
{{- $amd64 := eq .component "tts" -}}
{{- if or $stateful $amd64 }}
nodeSelector:
  {{- if $stateful }}
  kubernetes.io/hostname: {{ .root.Values.nodeName | quote }}
  {{- end }}
  {{- if $amd64 }}
  kubernetes.io/arch: amd64
  {{- end }}
{{- end }}
{{- end }}

{{- define "reka.podDefaults" -}}
{{- with (include "reka.nodePlacement" . | trim) }}
{{ . }}
{{- end }}
{{- with (include "reka.imagePullSecrets" .root | trim) }}
{{ . }}
{{- end }}
automountServiceAccountToken: false
enableServiceLinks: false
securityContext:
  runAsNonRoot: true
  runAsUser: 10001
  runAsGroup: 10001
  fsGroup: 10001
  seccompProfile:
    type: RuntimeDefault
{{- end }}

{{- define "reka.containerSecurity" -}}
securityContext:
  allowPrivilegeEscalation: false
  readOnlyRootFilesystem: true
  capabilities:
    drop: ["ALL"]
{{- end }}

{{- define "reka.resources" -}}
{{- $m := index .root.Values.memory .component -}}
resources:
  requests:
    cpu: 50m
    memory: {{ $m.request }}Mi
  limits:
    cpu: 1000m
    memory: {{ $m.limit }}Mi
{{- end }}

{{- define "reka.gomemlimit" -}}
{{- $m := index .root.Values.memory .component -}}
{{ printf "%dMiB" (div (mul $m.limit 3) 4) }}
{{- end }}

{{- define "reka.processEnv" -}}
- name: PROBE_ADDR
  value: ":8081"
- name: SERVICE_INSTANCE_ID
  valueFrom:
    fieldRef:
      fieldPath: metadata.uid
{{- end }}

{{- define "reka.probes" -}}
startupProbe:
  httpGet: { path: /readyz, port: 8081 }
  periodSeconds: 5
  failureThreshold: 36
readinessProbe:
  httpGet: { path: /readyz, port: 8081 }
  periodSeconds: 10
livenessProbe:
  httpGet: { path: /livez, port: 8081 }
  periodSeconds: 20
  failureThreshold: 3
{{- end }}

{{- define "reka.validate" -}}
{{- $v := .Values -}}
{{- $surge := 1 -}}
{{- $api := ternary $v.autoscaling.maxReplicas.api $v.replicas.api $v.autoscaling.enabled -}}
{{- $worker := ternary $v.autoscaling.maxReplicas.learning $v.replicas.learning $v.autoscaling.enabled -}}
{{- $core := add (mul (add $api $surge) (add $v.core.databaseConnections 1)) (mul (add $worker $surge) (add $v.core.databaseConnections 1)) -}}
{{- $total := add $core (mul 2 (add $v.core.databaseConnections 1)) $v.database.reservedConnections -}}
{{- if gt (int $total) (int $v.database.maxConnections) -}}
{{- fail (printf "database connection budget exceeded: %d needed at maximum scale, database.maxConnections is %d" (int $total) (int $v.database.maxConnections)) -}}
{{- end -}}
{{- range $name := list "api" "learning" "ingest" "transcribe" -}}
{{- if gt (int (index $v.memory $name).request) (int (index $v.memory $name).limit) -}}
{{- fail (printf "memory.%s.request exceeds its limit" $name) -}}
{{- end -}}
{{- end -}}
{{- range $name := list "api" "learning" -}}
{{- if and $v.autoscaling.enabled (lt (int (index $v.autoscaling.maxReplicas $name)) (int (index $v.replicas $name))) -}}
{{- fail (printf "autoscaling.maxReplicas.%s is below its minimum replicas" $name) -}}
{{- end -}}
{{- end -}}
{{- if eq (add $v.core.workers.interactive $v.core.workers.background) 0 -}}
{{- fail "learning needs at least one River queue" -}}
{{- end -}}
{{- if ne $v.observability.mode "none" -}}
{{- if not (regexMatch "@sha256:[a-f0-9]{64}$" $v.observability.images.collector) -}}
{{- fail "observability.images.collector must be pinned by digest" -}}
{{- end -}}
{{- end -}}
{{- if eq $v.observability.mode "cloud" -}}
{{- if or (not $v.observability.cloud.endpoint) (not $v.secrets.telemetryCloudAuthorization) -}}
{{- fail "observability.mode=cloud requires observability.cloud.endpoint and secrets.telemetryCloudAuthorization" -}}
{{- end -}}
{{- end -}}
{{- end }}

{{- define "reka.coreEnv" -}}
- name: CORE_DB_MAX_CONNS
  value: {{ .Values.core.databaseConnections | quote }}
- name: GOMAXPROCS
  value: "1"
{{- end }}

{{- define "reka.peer" -}}
podSelector:
  matchLabels:
    app.kubernetes.io/name: reka
    app.kubernetes.io/component: {{ . }}
{{- end }}

{{- define "reka.telemetryEnv" -}}
{{- if eq .Values.observability.mode "cloud" }}
- name: OTEL_EXPORTER_OTLP_ENDPOINT
  value: http://reka-telemetry:4318
{{- end }}
{{- end }}
