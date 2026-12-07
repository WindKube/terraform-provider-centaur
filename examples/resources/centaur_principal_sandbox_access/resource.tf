data "centaur_principal" "ops_channel" {
  foreign_id = "slack-channel-c0513az0a9l"
}

resource "centaur_principal_sandbox_access" "ops_channel" {
  principal_id            = data.centaur_principal.ops_channel.id
  repo_cache              = "public"
  workflows_read_enabled  = true
  workflows_write_enabled = false
}
