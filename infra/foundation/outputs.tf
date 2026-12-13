output "ecr_repository_name" {
  value = aws_ecr_repository.backend.name
}

output "ecr_repository_url" {
  value = aws_ecr_repository.backend.repository_url
}

output "ingest_role" {
  value = { name = aws_iam_role.ingest.name, arn = aws_iam_role.ingest.arn }
}

output "worker_role" {
  value = { name = aws_iam_role.worker.name, arn = aws_iam_role.worker.arn }
}

output "certificate_arn" {
  value = aws_acm_certificate_validation.this.certificate_arn
}

output "domain_name" {
  value = var.domain_name
}

output "cloudflare_zone_id" {
  value = data.cloudflare_zone.this.zone_id
}

output "cloudflare_account_id" {
  value = var.cloudflare_account_id
}

output "google" {
  value = {
    project_id = var.gcp_project_id
    audience   = local.audience
    provider   = local.provider_name
  }
  depends_on = [google_iam_workload_identity_pool_provider.aws, google_project_iam_member.worker_vertex]
}

output "api_role" {
  value = { name = aws_iam_role.api.name, arn = aws_iam_role.api.arn }
}

output "repo_role" {
  value = { name = aws_iam_role.repo.name, arn = aws_iam_role.repo.arn }
}

output "web_certificate_arn" {
  value = aws_acm_certificate_validation.web.certificate_arn
}

output "web_domain_name" {
  value = var.web_domain_name
}

output "login_role" {
  value = { name = aws_iam_role.login.name, arn = aws_iam_role.login.arn }
}
