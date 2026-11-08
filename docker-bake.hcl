// Build all images:            docker buildx bake
// Publish multi-platform:      REGISTRY=ghcr.io/you TAG=v1.2.3 docker buildx bake --push --set "*.platform=linux/amd64,linux/arm64" --metadata-file dist/images.json
// The metadata file records each image's immutable digest for values.yaml.

variable "REGISTRY" { default = "ghcr.io/aleemkin" }
variable "TAG" { default = "dev" }

group "default" {
  targets = ["core", "inference", "commerce", "backup", "collector"]
}

target "_service" {
  context    = "."
  dockerfile = "Dockerfile"
}

target "core" {
  inherits = ["_service"]
  target   = "core"
  tags     = ["${REGISTRY}/reka-core:${TAG}"]
}

target "inference" {
  inherits = ["_service"]
  target   = "inference"
  tags     = ["${REGISTRY}/reka-inference:${TAG}"]
}

target "commerce" {
  inherits = ["_service"]
  target   = "commerce"
  tags     = ["${REGISTRY}/reka-commerce:${TAG}"]
}

target "backup" {
  context = "deploy/images/backup"
  tags    = ["${REGISTRY}/reka-backup:${TAG}"]
}

target "collector" {
  context = "deploy/images/collector"
  tags    = ["${REGISTRY}/reka-collector:${TAG}"]
}
