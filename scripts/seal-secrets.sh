#!/usr/bin/env bash
# Writes the two Grafana passwords into the chart as SealedSecrets. The database
# one is generated; the admin one is asked for. The plain values are never
# written to disk or passed as arguments.
#
#   scripts/seal-secrets.sh /path/to/k3s-infra/cluster/sealed-secrets-cert.pem
set -euo pipefail

cert=${1:?usage: $0 <sealed-secrets-cert.pem>}
namespace=pogocalc
out="$(dirname "$0")/../chart/templates"
[[ -r $cert ]] || { echo "cannot read $cert" >&2; exit 1; }
for tool in kubectl kubeseal openssl; do
  command -v "$tool" >/dev/null || { echo "$tool is not installed" >&2; exit 1; }
done

ask() { # sets $password
  local again
  read -rsp "$1: " password; echo >&2
  read -rsp "$1 (again): " again; echo >&2
  [[ -n $password && $password == "$again" ]] || { echo "empty or not equal" >&2; exit 1; }
}

# seal <secret name> <output file> <label or ""> <extra kubectl arguments...>
seal() {
  local name=$1 file=$2 label=$3
  shift 3
  printf %s "$password" |
    kubectl create secret generic "$name" --namespace "$namespace" \
      --from-file=password=/dev/stdin "$@" --dry-run=client -o json |
    { if [[ -n $label ]]; then kubectl label --local -f - "$label" -o json; else cat; fi; } |
    kubeseal --cert "$cert" --scope strict --format yaml >"$file.tmp"
  mv "$file.tmp" "$file"
  echo "wrote $file" >&2
}

# Ask first, so that a typo stops the script before anything is written.
ask "Grafana admin password"
admin_password=$password

# Nobody types this one: CloudNativePG and Grafana both read it from the Secret.
# The label makes the operator apply a changed password.
password=$(openssl rand -hex 24)
seal pogocalc-grafana-db "$out/sealed-grafana-db.yaml" cnpg.io/reload=true \
  --type=kubernetes.io/basic-auth --from-literal=username=grafana

password=$admin_password
seal pogocalc-grafana-admin "$out/sealed-grafana-admin.yaml" ""
