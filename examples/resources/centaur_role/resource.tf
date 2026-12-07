resource "centaur_role" "platform" {
  foreign_id = "platform"
  name       = "Platform"

  labels = {
    team = "platform"
  }
}
