{{- define "argus.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "argus.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
app.kubernetes.io/name: argus
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/part-of: argus
{{- end -}}

{{/* Selector labels for one component: api, worker, combined or web. */}}
{{- define "argus.selector" -}}
app.kubernetes.io/name: argus
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{- define "argus.serverImage" -}}
{{ .Values.image.server.repository }}:{{ .Values.image.server.tag | default .Chart.AppVersion }}
{{- end -}}

{{- define "argus.webImage" -}}
{{ .Values.image.web.repository }}:{{ .Values.image.web.tag | default .Chart.AppVersion }}
{{- end -}}

{{- define "argus.secretName" -}}
{{ .Values.secrets.existingSecret | default (printf "%s-secrets" (include "argus.fullname" .)) }}
{{- end -}}

{{- define "argus.dbSecretName" -}}
{{ .Values.database.existingSecret | default (printf "%s-db" (include "argus.fullname" .)) }}
{{- end -}}

{{/* Components that serve the API: api in split mode, combined otherwise. */}}
{{- define "argus.apiComponent" -}}
{{ ternary "api" "combined" (eq .Values.mode "split") }}
{{- end -}}

{{/* Env shared by every argus server container. */}}
{{- define "argus.serverEnv" -}}
- name: ARGUS_DB_DSN
  valueFrom:
    secretKeyRef:
      name: {{ include "argus.dbSecretName" . }}
      key: {{ .Values.database.existingSecretKey }}
- name: ARGUS_INTERNAL_JWT_SECRET
  valueFrom:
    secretKeyRef:
      name: {{ include "argus.secretName" . }}
      key: internal-jwt-secret
- name: ARGUS_SECRETS_KEY
  valueFrom:
    secretKeyRef:
      name: {{ include "argus.secretName" . }}
      key: secrets-key
      optional: true
- name: ARGUS_SECRETS_KEY_PREVIOUS
  valueFrom:
    secretKeyRef:
      name: {{ include "argus.secretName" . }}
      key: secrets-key-previous
      optional: true
{{- with .Values.adminApi.existingSecret }}
- name: ARGUS_ADMIN_API_KEY
  valueFrom:
    secretKeyRef:
      name: {{ . }}
      key: api-key
{{- end }}
# Newer releases win config sync during a rolling upgrade.
- name: ARGUS_CONFIG_GENERATION
  value: {{ .Release.Revision | quote }}
- name: ARGUS_CONFIG
  value: /config
{{- with .Values.server.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{/* An argus server Deployment. Args: root, component, values, command. */}}
{{- define "argus.serverDeployment" -}}
{{- $root := .root -}}
{{- $v := .values -}}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "argus.fullname" $root }}-{{ .component }}
  labels:
    {{- include "argus.labels" $root | nindent 4 }}
    app.kubernetes.io/component: {{ .component }}
spec:
  {{- if not (and $v.hpa $v.hpa.enabled) }}
  replicas: {{ $v.replicas }}
  {{- end }}
  selector:
    matchLabels:
      {{- include "argus.selector" . | nindent 6 }}
  template:
    metadata:
      labels:
        {{- include "argus.selector" . | nindent 8 }}
        app.kubernetes.io/role: server
      annotations:
        checksum/config: {{ include (print $root.Template.BasePath "/configmap.yaml") $root | sha256sum }}
    spec:
      {{- with $root.Values.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      securityContext:
        {{- toYaml $root.Values.podSecurityContext | nindent 8 }}
      # Workers deregister on SIGTERM so others take over immediately.
      terminationGracePeriodSeconds: 30
      containers:
        - name: argus
          image: {{ include "argus.serverImage" $root }}
          imagePullPolicy: {{ $root.Values.image.pullPolicy }}
          args: [{{ .command | quote }}]
          env:
            {{- include "argus.serverEnv" $root | nindent 12 }}
          ports:
            {{- if ne .component "worker" }}
            - { name: public, containerPort: 8080 }
            - { name: private, containerPort: 8081 }
            {{- end }}
            - { name: ops, containerPort: 9090 }
          readinessProbe:
            httpGet: { path: /readyz, port: ops }
            periodSeconds: 5
          livenessProbe:
            httpGet: { path: /healthz, port: ops }
            periodSeconds: 10
          resources:
            {{- toYaml $v.resources | nindent 12 }}
          securityContext:
            {{- $sc := deepCopy $root.Values.securityContext }}
            {{- if and (ne .component "api") $root.Values.worker.privilegedIcmp }}
            {{- $_ := set $sc "capabilities" (dict "drop" (list "ALL") "add" (list "NET_RAW")) }}
            {{- end }}
            {{- toYaml $sc | nindent 12 }}
          volumeMounts:
            - { name: config, mountPath: /config, readOnly: true }
            {{- with $root.Values.server.extraVolumeMounts }}
            {{- toYaml . | nindent 12 }}
            {{- end }}
      volumes:
        - name: config
          configMap:
            name: {{ include "argus.fullname" $root }}-config
        {{- with $root.Values.server.extraVolumes }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
      {{- with $v.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $v.tolerations }}
      tolerations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $v.affinity }}
      affinity:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- if $root.Values.topologySpread.enabled }}
      topologySpreadConstraints:
        - maxSkew: 1
          topologyKey: kubernetes.io/hostname
          whenUnsatisfiable: ScheduleAnyway
          labelSelector:
            matchLabels:
              {{- include "argus.selector" . | nindent 14 }}
        - maxSkew: 1
          topologyKey: topology.kubernetes.io/zone
          whenUnsatisfiable: ScheduleAnyway
          labelSelector:
            matchLabels:
              {{- include "argus.selector" . | nindent 14 }}
      {{- end }}
{{- end -}}
