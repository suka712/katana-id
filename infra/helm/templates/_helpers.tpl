{{- define "katana.labels" -}}
app.kubernetes.io/name: katana-{{ .part }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
{{- end }}

{{- define "katana.image" -}}
{{- $repo := required (printf "image.%s is needed" .part) (get .root.Values.image .part) -}}
{{- $tag := required "image.tag is needed: a full commit SHA" .root.Values.image.tag -}}
{{ $repo }}:{{ $tag }}
{{- end }}

{{/* What every pod here has in common: no root, no writing, no way into the cluster. */}}
{{- define "katana.pod" -}}
automountServiceAccountToken: false
enableServiceLinks: false
terminationGracePeriodSeconds: 30
securityContext:
  runAsNonRoot: true
  runAsUser: 65532
  seccompProfile: { type: RuntimeDefault }
topologySpreadConstraints:
  - maxSkew: 1
    topologyKey: kubernetes.io/hostname
    whenUnsatisfiable: ScheduleAnyway
    labelSelector:
      matchLabels: {{- include "katana.labels" . | nindent 8 }}
{{- end }}

{{- define "katana.container" -}}
image: {{ include "katana.image" . }}
imagePullPolicy: {{ .root.Values.image.pullPolicy }}
securityContext:
  allowPrivilegeEscalation: false
  readOnlyRootFilesystem: true
  capabilities: { drop: [ALL] }
{{- end }}

{{/* Kubernetes takes a stopping pod out of the Service and tells it to stop at
the same time. The sleep lets the first happen before the second. */}}
{{- define "katana.lifecycle" -}}
lifecycle: { preStop: { sleep: { seconds: 5 } } }
{{- end }}

{{/* Autoscaling, and never more than one pod away at a time for maintenance. */}}
{{- define "katana.scaling" -}}
{{- $v := get .root.Values .part -}}
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: katana-{{ .part }}
  labels: {{- include "katana.labels" . | nindent 4 }}
spec:
  scaleTargetRef: { apiVersion: apps/v1, kind: Deployment, name: katana-{{ .part }} }
  minReplicas: {{ $v.replicas.min }}
  maxReplicas: {{ $v.replicas.max }}
  metrics:
    - type: Resource
      resource: { name: cpu, target: { type: Utilization, averageUtilization: {{ $v.targetCPU }} } }
---
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: katana-{{ .part }}
  labels: {{- include "katana.labels" . | nindent 4 }}
spec:
  maxUnavailable: 1
  selector:
    matchLabels: {{- include "katana.labels" . | nindent 6 }}
{{- end }}
