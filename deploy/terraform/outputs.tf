output "public_ip" {
  description = "Namecheap: A record, host @"
  value       = aws_eip.amplifly.public_ip
}

output "instance_id" {
  value = aws_instance.amplifly.id
}

output "shell" {
  description = "Shell on the server through SSM (no SSH port needed)"
  value       = "aws ssm start-session --target ${aws_instance.amplifly.id} --profile ${var.aws_profile} --region ${var.region}"
}

output "ssh_config" {
  description = "Add to ~/.ssh/config, then: ssh amplifly (ssh and scp tunnel through SSM)"
  value       = <<-EOT
    Host amplifly
      HostName ${aws_instance.amplifly.id}
      User ubuntu
      IdentityFile ${replace(var.ssh_public_key_path, ".pub", "")}
      ProxyCommand sh -c "aws ssm start-session --target %h --document-name AWS-StartSSHSession --parameters portNumber=%p --profile ${var.aws_profile} --region ${var.region}"
  EOT
}
