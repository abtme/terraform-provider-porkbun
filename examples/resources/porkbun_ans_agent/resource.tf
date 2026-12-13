# Public and permanent: listed in Porkbun's agent directory and transparency log.
resource "porkbun_ans_agent" "support" {
  endpoint_url     = "https://agent.example.com/mcp"
  identity_csr_pem = file("agent-identity.csr")
  protocol         = "MCP"
  version          = "1.0.0"
  display_name     = "Example support agent"
}
