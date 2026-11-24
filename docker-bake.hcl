variable "REGISTRY" { default = "ghcr.io/aleemkin" }
variable "TAG" { default = "dev" }

group "default" {
  targets = ["api", "learning", "transcribe"]
}

target "_service" {
  context    = "."
  dockerfile = "Dockerfile"
}

target "api" {
  inherits = ["_service"]
  target   = "api"
  tags     = ["${REGISTRY}/reka-api:${TAG}"]
}

target "learning" {
  inherits = ["_service"]
  target = "learning"
  tags = ["${REGISTRY}/reka-learning:${TAG}"]
}

target "transcribe" {
  inherits = ["_service"]
  target   = "transcribe"
  tags     = ["${REGISTRY}/reka-transcribe:${TAG}"]
}





target "tts" {
  context    = "."
  dockerfile = "deploy/images/tts/Dockerfile"
  platforms  = ["linux/amd64"]
  tags       = ["${REGISTRY}/reka-tts:${TAG}"]
}
