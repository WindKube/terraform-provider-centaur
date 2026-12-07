data "centaur_role" "infra" {
  foreign_id = "infra"
}

data "centaur_static_secret" "github_token" {
  foreign_id = "github-token"
}

resource "centaur_role_secret_grant" "infra_github_token" {
  role_id   = data.centaur_role.infra.id
  secret_id = data.centaur_static_secret.github_token.id
}
