provider "centaur" {
  endpoint = "https://console.example.com"
  api_key  = var.centaur_api_key
}

variable "centaur_api_key" {
  type      = string
  sensitive = true
}
