{{/* PodDisruptionBudget and optional CPU HorizontalPodAutoscaler for a component. */}}
{{- define "reka.availability" -}}
{{- $replicas := index .root.Values.replicas .component -}}
{{- if or (gt (int $replicas) 1) .root.Values.autoscaling.enabled }}
---
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: reka-{{ .component }}
  labels: {{- include "reka.labels" . | nindent 4 }}
spec:
  maxUnavailable: 1
  selector:
    matchLabels: {{- include "reka.selector" . | nindent 6 }}
{{- end }}
{{- if .root.Values.autoscaling.enabled }}
---
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: reka-{{ .component }}
  labels: {{- include "reka.labels" . | nindent 4 }}
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: reka-{{ .component }}
  minReplicas: {{ $replicas }}
  maxReplicas: {{ index .root.Values.autoscaling.maxReplicas .component }}
  metrics:
    - type: Resource
      resource:
        name: cpu
        target:
          type: Utilization
          averageUtilization: {{ .root.Values.autoscaling.targetCPUUtilization }}
  behavior:
    scaleUp:
      stabilizationWindowSeconds: 120
      policies: [{ type: Pods, value: 1, periodSeconds: 120 }]
    scaleDown:
      stabilizationWindowSeconds: 600
{{- end }}
{{- end }}
