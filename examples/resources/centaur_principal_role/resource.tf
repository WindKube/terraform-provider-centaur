data "centaur_principal" "ops_channel" {
  foreign_id = "slack-channel-c0513az0a9l"
}

resource "centaur_role" "platform" {
  foreign_id = "platform"
  name       = "Platform"
}

resource "centaur_principal_role" "ops_platform" {
  principal_id = data.centaur_principal.ops_channel.id
  role_id      = centaur_role.platform.id
}
