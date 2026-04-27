#!/usr/bin/env bash
# Build chaos-controller-manager with LLMRequestChaos sender.go (300s HTTP timeout) and export a tarball
# for docker load on each Kubernetes node that runs chaos-controller-manager.
#
# Usage:
#   ./hack/build-controller-for-llmrequestchaos-nodes.sh [OUTPUT_TAR]
# Default OUTPUT_TAR: /tmp/chaos-controller-manager-llmrequest.tar
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
# BUILD_TAG: tag produced by `make image-chaos-mesh`. RUN_TAG: tag saved to tarball / used in Helm (override for new rollouts).
BUILD_TAG="${LLMREQUEST_CONTROLLER_BUILD_TAG:-v2.8.1-llmrequest-timeout300}"
RUN_TAG="${LLMREQUEST_CONTROLLER_TAG:-v2.8.1-llmrequest}"
OUT="${1:-/tmp/chaos-controller-manager-llmrequest.tar}"

make image-chaos-mesh "IMAGE_TAG=${BUILD_TAG}"
# Same registry/name the Helm chart uses; retag so nodes with the old tag get the new binary after docker load.
docker tag "ghcr.io/chaos-mesh/chaos-mesh:${BUILD_TAG}" "ghcr.io/chaos-mesh/chaos-mesh:${RUN_TAG}"
docker save "ghcr.io/chaos-mesh/chaos-mesh:${RUN_TAG}" -o "${OUT}"
echo ""
echo "Saved: ${OUT}"
echo "On EVERY node that runs chaos-controller-manager pods:"
echo "  docker load -i ${OUT}"
echo "Then restart controllers:"
echo "  kubectl rollout restart deployment chaos-controller-manager -n chaos-mesh"
echo "  kubectl rollout status deployment chaos-controller-manager -n chaos-mesh --timeout=120s"
echo ""
echo "Helm values can keep controllerManager.image.tag=${RUN_TAG} (no chart change required)."
