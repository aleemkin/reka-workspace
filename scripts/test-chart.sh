#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
chart=deploy/helm/reka
go test -count=1 ./deploy/helm/reka
for mode in none local cloud; do
  flags=()
  if [[ "$mode" != none ]]; then flags=(-f "$chart/ci/$mode.yaml"); fi
  helm lint "$chart" --kube-version 1.33.4 -f "$chart/ci/base.yaml" "${flags[@]}"
  helm template reka "$chart" --kube-version 1.33.4 -n reka -f "$chart/ci/base.yaml" "${flags[@]}" |
    kubeconform -strict -summary -kubernetes-version 1.33.4 -skip Certificate,Issuer
done
