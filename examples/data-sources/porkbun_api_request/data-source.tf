# Any read-only endpoint without a typed data source, e.g. the zone's restore points.
data "porkbun_api_request" "history" {
  path = "dns/history/example.com"
}

output "restore_points" {
  value = jsondecode(nonsensitive(data.porkbun_api_request.history.response_json))
}
