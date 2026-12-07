data "centaur_principal" "ops_channel" {
  foreign_id = "slack-channel-c0513az0a9l"
}

data "centaur_static_secret" "pagerduty" {
  foreign_id = "pagerduty-token"
}

resource "centaur_principal_secret_grant" "ops_pagerduty" {
  principal_id = data.centaur_principal.ops_channel.id
  secret_id    = data.centaur_static_secret.pagerduty.id
}
