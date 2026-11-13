{{/* Common labels for one component. */}}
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

{{/* Fully qualified in-cluster DNS name of a component Service. */}}
{{- define "reka.host" -}}
{{ printf "reka-%s.%s.svc.cluster.local" .component .root.Release.Namespace }}
{{- end }}

{{/* Pod-level security settings shared by every Reka workload. */}}
{{- define "reka.podSecurity" -}}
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

{{/* Spread replicas across nodes when more than one node exists. */}}
{{- define "reka.spread" -}}
topologySpreadConstraints:
  - maxSkew: 1
    topologyKey: kubernetes.io/hostname
    whenUnsatisfiable: ScheduleAnyway
    labelSelector:
      matchLabels:
        {{- include "reka.selector" . | nindent 8 }}
{{- end }}

{{/* Resources from values.memory for a component. */}}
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

{{/* Volumes for the service's mTLS identity and the PostgreSQL CA. */}}
{{- define "reka.identityVolumes" -}}
- name: tmp
  emptyDir:
    medium: Memory
    sizeLimit: 32Mi
- name: rpc
  secret:
    secretName: reka-{{ .identity }}-tls
    defaultMode: 0440
{{- end }}

{{- define "reka.identityEnv" -}}
- name: RPC_CERT_FILE
  value: /etc/rpc/tls.crt
- name: RPC_KEY_FILE
  value: /etc/rpc/tls.key
- name: RPC_CA_FILE
  value: /etc/rpc/ca.crt
- name: PROBE_ADDR
  value: ":8081"
- name: SERVICE_INSTANCE_ID
  valueFrom:
    fieldRef:
      fieldPath: metadata.uid
{{- end }}

{{- define "reka.identityMounts" -}}
- name: tmp
  mountPath: /tmp
- name: rpc
  mountPath: /etc/rpc
  readOnly: true
{{- end }}

{{/* Plain-HTTP probes on the private probe port. */}}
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

{{/* Validation that JSON Schema cannot express. */}}
{{- define "reka.validate" -}}
{{- $v := .Values -}}
{{- $surge := 1 -}}
{{- $api := ternary $v.autoscaling.maxReplicas.api $v.replicas.api $v.autoscaling.enabled -}}
{{- $worker := ternary $v.autoscaling.maxReplicas.worker $v.replicas.worker $v.autoscaling.enabled -}}
{{- $commerce := ternary $v.autoscaling.maxReplicas.commerce $v.replicas.commerce $v.autoscaling.enabled -}}
{{- /* Each API and worker holds one dedicated notification connection. */ -}}
{{- $core := add (mul (add $api $surge) (add $v.core.databaseConnections 1)) (mul (add $worker $surge) (add $v.core.databaseConnections 1)) -}}
{{- $total := add $core (mul (add $commerce $surge) $v.commerce.databaseConnections) $v.database.reservedConnections -}}
{{- if gt (int $total) (int $v.database.maxConnections) -}}
{{- fail (printf "database connection budget exceeded: %d needed at maximum scale, database.maxConnections is %d" (int $total) (int $v.database.maxConnections)) -}}
{{- end -}}
{{- range $task, $ceiling := $v.billing.taskNeuronCeilings -}}
{{- if gt (int $ceiling) (int $v.billing.maxCallNeurons) -}}
{{- fail (printf "billing.taskNeuronCeilings.%s exceeds billing.maxCallNeurons" $task) -}}
{{- end -}}
{{- end -}}
{{- range $name := list "api" "worker" "inference" "commerce" -}}
{{- if gt (int (index $v.memory $name).request) (int (index $v.memory $name).limit) -}}
{{- fail (printf "memory.%s.request exceeds its limit" $name) -}}
{{- end -}}
{{- if and $v.autoscaling.enabled (lt (int (index $v.autoscaling.maxReplicas $name)) (int (index $v.replicas $name))) -}}
{{- fail (printf "autoscaling.maxReplicas.%s is below its minimum replicas" $name) -}}
{{- end -}}
{{- end -}}
{{- if and (eq $v.billing.mode "enforced") (eq (len $v.billing.rates) 0) -}}
{{- fail "billing.mode=enforced requires at least one billing.rates entry" -}}
{{- end -}}
{{- if ne $v.observability.mode "none" -}}
{{- if not (regexMatch "@sha256:[a-f0-9]{64}$" $v.observability.images.collector) -}}
{{- fail "observability.images.collector must be pinned by digest" -}}
{{- end -}}
{{- end -}}
{{- if eq $v.observability.mode "local" -}}
{{- if and $v.observability.metrics.enabled (not (regexMatch "@sha256:[a-f0-9]{64}$" $v.observability.images.prometheus)) -}}
{{- fail "observability.images.prometheus must be pinned by digest when metrics are enabled" -}}
{{- end -}}
{{- range $name := list "grafana" "tempo" "loki" -}}
{{- if not (regexMatch "@sha256:[a-f0-9]{64}$" (index $v.observability.images $name)) -}}
{{- fail (printf "observability.images.%s must be pinned by digest" $name) -}}
{{- end -}}
{{- end -}}
{{- if not $v.secrets.grafanaAdminPassword -}}
{{- fail "observability.mode=local requires secrets.grafanaAdminPassword" -}}
{{- end -}}
{{- end -}}
{{- if eq $v.observability.mode "cloud" -}}
{{- if or (not $v.observability.cloud.endpoint) (not $v.secrets.telemetryCloudAuthorization) -}}
{{- fail "observability.mode=cloud requires observability.cloud.endpoint and secrets.telemetryCloudAuthorization" -}}
{{- end -}}
{{- end -}}
{{- end }}

{{/* Settings shared by the api and worker processes. */}}
{{- define "reka.coreEnv" -}}
- name: CHATGPT_CREDENTIAL_KEY
  valueFrom:
    secretKeyRef: { name: reka-core-config, key: CHATGPT_CREDENTIAL_KEY }
- name: INFERENCE_RPC_TARGET
  value: {{ printf "%s:9091" (include "reka.host" (dict "root" . "component" "inference")) | quote }}
- name: COMMERCE_RPC_TARGET
  value: {{ printf "%s:9093" (include "reka.host" (dict "root" . "component" "commerce")) | quote }}
- name: CORE_DB_MAX_CONNS
  value: {{ .Values.core.databaseConnections | quote }}
- name: PGSSLROOTCERT
  value: /etc/postgres-ca/ca.crt
- name: GOMAXPROCS
  value: "1"
{{- end }}

{{/* NetworkPolicy peer selecting one component. */}}
{{- define "reka.peer" -}}
podSelector:
  matchLabels:
    app.kubernetes.io/name: reka
    app.kubernetes.io/component: {{ . }}
{{- end }}
