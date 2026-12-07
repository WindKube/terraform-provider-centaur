# GitHub token from the proxy's GITHUB_TOKEN environment variable, swapped in
# for the GITHUB_TOKEN placeholder in the Authorization header.
resource "centaur_static_secret" "github_token" {
  foreign_id = "github-token"
  name       = "GitHub token"
  kind       = "github_token"

  replace_config = {
    proxy_value   = "GITHUB_TOKEN"
    match_headers = ["Authorization"]
    require       = false
  }

  source = {
    type = "env"
    var  = "GITHUB_TOKEN"
  }

  rules = [
    { host = "api.github.com" },
    { host = "github.com" },
  ]
}

# An API key stored in the Console itself, injected as a bearer token.
variable "example_api_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "centaur_static_secret" "example_api" {
  foreign_id  = "example-api"
  name        = "Example API"
  description = "Read-only key for api.example.com"
  labels      = { team = "platform" }

  inject_config = {
    header    = "Authorization"
    formatter = "Bearer {{ .Value }}"
  }

  source = {
    type             = "control_plane"
    value_wo         = var.example_api_key
    value_wo_version = 1
  }

  rules = [
    { host = "api.example.com", http_methods = ["GET"], paths = ["/v1/"] },
  ]
}

# A token read from AWS Secrets Manager.
resource "centaur_static_secret" "vendor" {
  foreign_id = "vendor-token"

  inject_config = {
    query_param = "token"
  }

  source = {
    type      = "aws_sm"
    secret_id = "prod/vendor"
    region    = "eu-west-1"
    json_key  = "token"
    ttl       = "5m"
  }

  rules = [
    { cidr = "10.20.0.0/16" },
  ]
}
