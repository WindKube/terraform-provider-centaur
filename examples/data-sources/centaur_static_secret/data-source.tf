data "centaur_static_secret" "github_token" {
  foreign_id = "github-token"
}

output "github_token_hosts" {
  value = [for r in data.centaur_static_secret.github_token.rules : r.host]
}
