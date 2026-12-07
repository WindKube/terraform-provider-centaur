# The infra role is owned by api-rs: reference it, don't manage it.
data "centaur_role" "infra" {
  foreign_id = "infra"
}
